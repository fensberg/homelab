package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// mainFailing runs the script with curl replaced on PATH by one that answers
// the two questions it asks. An empty answer fails, as curl does on an error.
func mainFailing(t *testing.T, event, runs, jobs string, before ...string) (string, error) {
	t.Helper()
	bin := t.TempDir()
	fake := `#!/usr/bin/env bash
case "$*" in
*/attempts/*/jobs*) answer="$BEFORE" ;;
*/runs/*/jobs*) answer="$JOBS" ;;
*) answer="$RUNS" ;;
esac
[ -n "$answer" ] || exit 22
printf '%s' "$answer"
`
	parsed.WriteProgram(t, filepath.Join(bin, "curl"), fake)
	out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{
		"PATH=" + bin + ":" + os.Getenv("PATH"),
		"EVENT=" + event, "REPO=o/r", "GITHUB_TOKEN=t", "RUNS=" + runs, "JOBS=" + jobs,
		"BEFORE=" + strings.Join(before, ""),
	}, Bare: true}, "bash", "scripts/tasks/gate/main-failing.sh")
	return strings.TrimSpace(string(out)) + string(errs), err
}

func TestAPullRequestRunsWhatMainIsFailing(t *testing.T) {
	light(t)
	const finished = `{"workflow_runs":[{"id":7,"status":"in_progress","conclusion":null},{"id":6,"status":"completed","conclusion":"cancelled"},{"id":5,"status":"completed","conclusion":"failure"}]}`
	for _, c := range []struct {
		name, event, runs, jobs string
		want                    []string
	}{
		{"main is green", "pull_request", finished, `{"jobs":[{"name":"test / app removal","conclusion":"success"}]}`,
			[]string{"removal=false"}},
		{"main has never run", "pull_request", `{"workflow_runs": []}`, "",
			[]string{"removal=false"}},
		{"the removal check is failing", "pull_request", finished, `{"jobs":[{"name":"test / app removal","conclusion":"failure"}]}`,
			[]string{"removal=true"}},
		{"a mutation lane failing on main is owed by nobody", "merge_group", finished, `{"jobs":[{"name":"test / mutation","conclusion":"failure"}]}`,
			[]string{"removal=false"}},
		{"on main", "push", "", "",
			[]string{"removal=true"}},
	} {
		out, err := mainFailing(t, c.event, c.runs, c.jobs)
		if err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, out)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: said %q, want %q", c.name, out, w)
			}
		}
		// The mutation tests run in full at night, and a surviving mutant
		// there holds no pull request (epoch 16, decision 20).
		if strings.Contains(out, "mutation=") {
			t.Errorf("%s: said %q, which makes a pull request owe the mutation tests that only the night runs in full", c.name, out)
		}
	}
}

// A failed run on main being rerun is not finished, so the run before it
// would be read instead, and a pull request would owe nothing for as long as
// the rerun took (#856). It is read as the attempt before it.
func TestARerunOfAFailureOnMainStillCounts(t *testing.T) {
	light(t)
	const rerunning = `{"workflow_runs":[{"id":7,"status":"in_progress","conclusion":null,"run_attempt":2},{"id":6,"status":"completed","conclusion":"success","run_attempt":1}]}`
	out, err := mainFailing(t, "pull_request", rerunning, `{"jobs":[]}`, `{"jobs":[{"name":"test / app removal","conclusion":"timed_out"}]}`)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "removal=true") {
		t.Errorf("main's failed run is being rerun and a pull request was told %q, want removal=true", out)
	}
}

// Not knowing is not green: a merge is not let through because GitHub did not
// answer.
func TestNotKnowingWhatMainIsFailingFails(t *testing.T) {
	light(t)
	out, err := mainFailing(t, "pull_request", "", "")
	if err == nil {
		t.Errorf("no answer from GitHub passed: %s", out)
	}
	if !strings.Contains(out, "::error title=This should not continue::GitHub did not answer") {
		t.Errorf("it does not say why: %s", out)
	}
}

// The gate passes a run only when every lane it owes passed: read from the
// lanes' own results, with what a push to main owes, what the removal check
// is owed only while main fails it, and the queue landing exactly what a
// pull request passed. What main is failing is asked again as the gate
// runs, and a run that did not run a lane main now fails is refused. The
// tree that passed is written down for the queue to find.
func TestTheGatePassesOnlyWhatEveryOwedLaneSays(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/gate/all-passed.sh")
	root.Write(t, "scripts/tasks/gate/main-failing.sh", `printf '%s\n' "removal=${NOW_REMOVAL:-false}"`+"\n")
	root.Commit(t, "base")
	const passed = `{"already-tested":{"result":"success"},"main-failing":{"result":"success"},"unit":{"result":"success"},"shards":{"result":"success","outputs":{"mutation":"[{\"i\":1,\"n\":1}]"}},"mutation":{"result":"success"},"removal":{"result":"success"},"updates-to-try":{"result":"success","outputs":{"sites":"[]"}},"mock-up":{"result":"skipped"}}`
	failing := func(lane, result string) string {
		return strings.Replace(passed, `"`+lane+`":{"result":"success"}`, `"`+lane+`":{"result":"`+result+`"}`, 1)
	}
	// The shards the counting job said, and the shards' own result.
	counted := func(said, shards, result string) string {
		return strings.Replace(strings.Replace(passed,
			`"shards":{"result":"success","outputs":{"mutation":"[{\"i\":1,\"n\":1}]"}}`,
			`"shards":{"result":"`+result+`","outputs":{"mutation":"`+said+`"}}`, 1),
			`"mutation":{"result":"success"}`, `"mutation":{"result":"`+shards+`"}`, 1)
	}
	// The sites an update is owed a mock-up of, whether that could be said,
	// and what became of the mock-up.
	owes := func(sites, result, mockUp string) string {
		return strings.Replace(passed, `"updates-to-try":{"result":"success","outputs":{"sites":"[]"}},"mock-up":{"result":"skipped"}`,
			`"updates-to-try":{"result":"`+result+`","outputs":{"sites":"`+sites+`"}},"mock-up":{"result":"`+mockUp+`"}`, 1)
	}
	without := func(job string) string { return strings.Replace(passed, `"`+job+`":`, `"another":`, 1) }
	gate := func(env ...string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GITHUB_OUTPUT=/dev/stdout",
			"EVENT=pull_request", "NEEDS=" + passed, "IDENTICAL=false",
			"GATE=skipped", "REMOVAL=false",
		}, env...)}, "bash", "scripts/tasks/gate/all-passed.sh")
		return string(out) + string(errs), err
	}
	for _, c := range []struct {
		name, refusal string
		env           []string
	}{
		{"every lane passed", "", nil},
		{"a lane failed", "unit finished as failure", []string{"NEEDS=" + failing("unit", "failure")}},
		{"a lane was cancelled", "unit finished as cancelled", []string{"NEEDS=" + failing("unit", "cancelled")}},
		{"the removal check owed nothing", "", []string{"NEEDS=" + failing("removal", "skipped")}},
		{"the removal check owed and failed", "removal finished as failure", []string{"REMOVAL=true", "NEEDS=" + failing("removal", "failure")}},
		{"the comparison is not read on a pull request", "", []string{"NEEDS=" + failing("already-tested", "skipped")}},
		{"on main, a lane only a pull request runs", "", []string{"EVENT=push", "NEEDS=" + failing("unit", "skipped")}},
		{"on main, the removal check failed", "removal finished as failure", []string{"EVENT=push", "REMOVAL=true", "NEEDS=" + failing("removal", "failure")}},
		{"on main, the mutation lane does not run", "", []string{"EVENT=push", "NEEDS=" + failing("mutation", "skipped")}},
		{"the mutation lane failed", "mutation finished as failure", []string{"NEEDS=" + failing("mutation", "failure")}},
		{"the mutation lane skipped", "mutation finished as skipped", []string{"NEEDS=" + failing("mutation", "skipped")}},
		{"the change reaches no mutant", "", []string{"NEEDS=" + counted("[]", "skipped", "success")}},
		{"the shards were skipped, and some were counted", "mutation finished as skipped", []string{"NEEDS=" + counted(`[{\"i\":1,\"n\":1}]`, "skipped", "success")}},
		{"the count failed, and the shards were skipped", "mutation finished as skipped", []string{"NEEDS=" + counted("[]", "skipped", "failure")}},
		{"the count said none, and a shard failed", "mutation finished as failure", []string{"NEEDS=" + counted("[]", "failure", "success")}},
		{"the change has no update to try", "", []string{"NEEDS=" + owes("[]", "success", "skipped")}},
		{"an update was tried and works", "", []string{"NEEDS=" + owes(`[\"site0\"]`, "success", "success")}},
		{"an update was tried and does not work", "mock-up finished as failure", []string{"NEEDS=" + owes(`[\"site0\"]`, "success", "failure")}},
		{"an update was owed a mock-up and got none", "mock-up finished as skipped", []string{"NEEDS=" + owes(`[\"site0\"]`, "success", "skipped")}},
		{"nobody said whether there is an update to try", "mock-up finished as skipped", []string{"NEEDS=" + owes("", "success", "skipped")}},
		{"it could not be told whether there is an update to try", "mock-up finished as skipped", []string{"NEEDS=" + owes("[]", "failure", "skipped")}},
		{"the run has no mock-up", "this run has no mock-up, so nobody said", []string{"NEEDS=" + without("mock-up")}},
		{"the run does not ask for updates", "this run has no updates-to-try, so nobody said", []string{"NEEDS=" + without("updates-to-try")}},
		{"on main, no update is tried", "", []string{"EVENT=push", "NEEDS=" + without("mock-up")}},
		{"an update set aside owes the mutation lane to the queue", "", []string{"HEAD_BRANCH=renovate/parked-a-version", "NEEDS=" + failing("mutation", "skipped")}},
		{"an update set aside, with a lane that failed", "unit finished as failure", []string{"HEAD_BRANCH=renovate/parked-a-version", "NEEDS=" + failing("unit", "failure")}},
		{"the queue, where that update owes it", "mutation finished as skipped", []string{"EVENT=merge_group", "HEAD_BRANCH=renovate/parked-a-version", "NEEDS=" + failing("mutation", "skipped")}},
		{"another of Renovate's branches", "mutation finished as skipped", []string{"HEAD_BRANCH=renovate/all-minor-patch", "NEEDS=" + failing("mutation", "skipped")}},
		{"the queue lands what passed", "", []string{"GATE=success", "IDENTICAL=true", "NEEDS=" + failing("mutation", "skipped")}},
		{"main came to fail the removal check since the run began", "main is now failing the removal check", []string{"NOW_REMOVAL=true"}},
	} {
		out, err := gate(c.env...)
		switch {
		case c.refusal == "" && err != nil:
			t.Errorf("%s: the gate refused it: %v\n%s", c.name, err, out)
		case c.refusal != "" && err == nil:
			t.Errorf("%s: the gate passed it, and was to refuse it with %q\n%s", c.name, c.refusal, out)
		case c.refusal != "" && !strings.Contains(out, c.refusal):
			t.Errorf("%s: the gate refused it without saying %q\n%s", c.name, c.refusal, out)
		}
	}
	out, err := gate()
	tree, errs, terr := root.Invoke(parsed.Run{}, "git", "rev-parse", "HEAD^{tree}")
	if err != nil || terr != nil {
		t.Fatalf("%v %v\n%s%s", err, terr, out, errs)
	}
	want := strings.TrimSpace(string(tree))
	if !strings.Contains(out, "tree="+want) || strings.TrimSpace(root.OwnText(t, "tested/tree")) != want {
		t.Errorf("the gate did not write down the tree that passed, %s:\n%s", want, out)
	}
}

// The mock-up the gate above excuses is one main's gate said there is nothing
// for. Another gate's sites, or a mock-up built for sites of its own or not
// built at all, or told of other charts, and an update nothing has tried is
// passed for one that was.
func TestTheMergeGateBuildsTheMockUpThatIsOwed(t *testing.T) {
	light(t)
	var workflow struct {
		Jobs map[string]struct {
			Outputs  map[string]string `yaml:"outputs"`
			Strategy struct {
				Matrix map[string]any `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	repository(t).YAMLInto(t, workflowPath("pr-validation.yml"), &workflow)
	jobs := jobsOf(t, "pr-validation.yml")

	asked := ""
	for _, s := range jobs["updates-to-try"].Steps {
		if s.Uses == "$/.github/workflows/main-gate" && s.With["run"] == "task gate:updates-to-try" {
			asked = s.ID
		}
	}
	if said := workflow.Jobs["updates-to-try"].Outputs["sites"]; asked == "" || said != "${{ steps."+asked+".outputs.sites }}" {
		t.Errorf("the sites that are owed a mock-up are %q, and are to be what main's gate:updates-to-try says", said)
	}
	if said := workflow.Jobs["updates-to-try"].Outputs["updates"]; said != "${{ steps."+asked+".outputs.updates }}" {
		t.Errorf("the charts that are owed a mock-up are %q, and are to be what main's gate:updates-to-try says", said)
	}
	if on := workflow.Jobs["mock-up"].Strategy.Matrix["site"]; on != "${{ fromJSON(needs.updates-to-try.outputs.sites) }}" {
		t.Errorf("a mock-up is built for %v, and is to be built for the sites that are owed one", on)
	}
	if of := workflow.Jobs["mock-up"].Strategy.Matrix["update"]; of != "${{ fromJSON(needs.updates-to-try.outputs.updates) }}" {
		t.Errorf("a mock-up is built for the charts %v, and is to be built for each that is owed one", of)
	}
	built := false
	for _, s := range jobs["mock-up"].Steps {
		if s.Run != "task mock-up" || s.If != "" || s.Env["SITE"] != "${{ matrix.site }}" {
			continue
		}
		built = true
		if tries := s.Env["UPDATES"]; tries != "${{ matrix.update }}" {
			t.Errorf("the mock-up is told to try %q, and is to try the chart it is built for", tries)
		}
	}
	if !built {
		t.Error("the job the merge gate waits for builds no mock-up of its site")
	}
}

// Whether the queue is being asked to test what a pull request already
// passed: the pull request at the queue's head, by the tree its run kept,
// and only while main is failing nothing.
func TestTheQueueSkipsOnlyWhatThePullRequestAlreadyPassed(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/gate/already-tested.sh")
	root.Commit(t, "the pull request")
	rev := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	head := rev("rev-parse", "HEAD")
	rev("update-ref", "refs/pull/7/head", head)
	rev("remote", "add", "origin", ".")
	// The queue's commit is the pull request on top of main, so its tree is
	// not the tree at the pull request's head: the tree that counts is the
	// one the queue would land, which the pull request's run kept by name.
	root.Write(t, "main-moved", "main, merged under the pull request\n")
	root.Commit(t, "the queue")
	queued, alone := rev("rev-parse", "HEAD^{tree}"), rev("rev-parse", head+"^{tree}")
	path := fakeTools(t, map[string]string{"curl": `case "$*" in
*"name=tested-tree-$TREE&"*) printf '%s' "$KEPT" ;;
*name=tested-tree-*) printf '{"artifacts":[]}' ;;
*) exit 22 ;;
esac
`})
	kept := func(sha string) string {
		return `{"artifacts":[{"expired":false,"workflow_run":{"head_sha":"` + sha + `"}}]}`
	}
	const none = `{"artifacts":[]}`
	expired := `{"artifacts":[{"expired":true,"workflow_run":{"head_sha":"` + head + `"}}]}`
	run := func(env ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{
			"PATH=" + path, "HOME=" + t.TempDir(), "GITHUB_OUTPUT=/dev/stdout", "GIT_CONFIG_GLOBAL=/dev/null",
			"GITHUB_TOKEN=t", "REPO=o/r", "QUEUED=refs/heads/gh-readonly-queue/main/pr-7-0123abcd",
			"MAIN_REMOVAL=false", "KEPT=" + kept(head), "TREE=" + queued,
		}, env...)}, "bash", "scripts/tasks/gate/already-tested.sh")
		if err != nil {
			t.Fatalf("the step failed with %v: %v\n%s%s", env, err, out, errs)
		}
		return string(out)
	}
	for _, c := range []struct {
		name, want string
		env        []string
	}{
		{"what passed at the pull request's head", "identical=true", nil},
		{"a tree passed at another head", "identical=false", []string{"KEPT=" + kept(strings.Repeat("0", 40))}},
		{"no tree kept", "identical=false", []string{"KEPT=" + none}},
		{"the tree kept only in an expired artifact", "identical=false", []string{"KEPT=" + expired}},
		{"only the pull request's own tree kept, main having moved", "identical=false", []string{"TREE=" + alone}},
		{"main failing the removal check", "identical=false", []string{"MAIN_REMOVAL=true"}},
		{"a queue branch of no one pull request", "identical=false", []string{"QUEUED=refs/heads/gh-readonly-queue/main/something-else"}},
	} {
		if out := run(c.env...); !strings.Contains(out, c.want+"\n") {
			t.Errorf("%s: said\n%s\nand was to say %s", c.name, out, c.want)
		}
	}
}
