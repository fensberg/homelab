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
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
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
			[]string{"mutation=false", "removal=false"}},
		{"main has never run", "pull_request", `{"workflow_runs": []}`, "",
			[]string{"mutation=false", "removal=false"}},
		{"the removal check is failing", "pull_request", finished, `{"jobs":[{"name":"test / app removal","conclusion":"failure"}]}`,
			[]string{"mutation=false", "removal=true"}},
		{"a part of the ledger is failing", "merge_group", finished, `{"jobs":[{"name":"test / mutation (3 of 4)","conclusion":"timed_out"}]}`,
			[]string{"mutation=true", "removal=false"}},
		{"on main", "push", "", "",
			[]string{"mutation=true", "removal=true"}},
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
	}
}

// A failed run on main being rerun is not finished, so the run before it
// would be read instead, and a pull request would owe nothing for as long as
// the rerun took (#856). It is read as the attempt before it.
func TestARerunOfAFailureOnMainStillCounts(t *testing.T) {
	light(t)
	const rerunning = `{"workflow_runs":[{"id":7,"status":"in_progress","conclusion":null,"run_attempt":2},{"id":6,"status":"completed","conclusion":"success","run_attempt":1}]}`
	out, err := mainFailing(t, "pull_request", rerunning, `{"jobs":[]}`, `{"jobs":[{"name":"test / mutation (2 of 4)","conclusion":"failure"},{"name":"test / app removal","conclusion":"timed_out"}]}`)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, w := range []string{"mutation=true", "removal=true"} {
		if !strings.Contains(out, w) {
			t.Errorf("main's failed run is being rerun and a pull request was told %q, want %q", out, w)
		}
	}
}

// Not knowing is not green: a merge is not let through because GitHub did not
// answer.
func TestNotKnowingWhatMainIsFailingFails(t *testing.T) {
	light(t)
	if out, err := mainFailing(t, "pull_request", "", ""); err == nil {
		t.Errorf("no answer from GitHub passed: %s", out)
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
	root.Write(t, "scripts/tasks/gate/main-failing.sh", `printf '%s\n' "mutation=${NOW_MUTATION:-false}" "removal=${NOW_REMOVAL:-false}"`+"\n")
	root.Commit(t, "base")
	const passed = `{"already-tested":{"result":"success"},"main-failing":{"result":"success"},"unit":{"result":"success"},"meta":{"result":"success"},"removal":{"result":"success"}}`
	failing := func(lane, result string) string {
		return strings.Replace(passed, `"`+lane+`":{"result":"success"}`, `"`+lane+`":{"result":"`+result+`"}`, 1)
	}
	gate := func(env ...string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GITHUB_OUTPUT=/dev/stdout",
			"EVENT=pull_request", "NEEDS=" + passed, "IDENTICAL=false", "WHOLE=false",
			"LEDGER=success", "GATE=skipped", "REMOVAL=false", "MUTATION=false",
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
		{"on main, the ledger failed", "meta finished as failure", []string{"EVENT=push", "NEEDS=" + failing("meta", "failure")}},
		{"the ledger skipped because it passed on this tree", "", []string{"LEDGER=skipped", "WHOLE=true", "NEEDS=" + failing("meta", "skipped")}},
		{"the ledger skipped and never passed", "meta finished as skipped", []string{"LEDGER=skipped", "NEEDS=" + failing("meta", "skipped")}},
		{"the queue lands what passed", "", []string{"GATE=success", "IDENTICAL=true", "NEEDS=" + failing("unit", "skipped")}},
		{"the queue lands what passed, the whole ledger already proved", "", []string{"GATE=success", "IDENTICAL=true", "LEDGER=skipped", "WHOLE=true", "NEEDS=" + failing("unit", "skipped")}},
		{"the queue lands what passed, and the whole ledger failed", "the whole ledger finished as failure", []string{"GATE=success", "IDENTICAL=true", "LEDGER=failure"}},
		{"main came to fail the ledger since the run began", "main is now failing the ledger", []string{"NOW_MUTATION=true"}},
		{"main came to fail the ledger, and this run ran all of it", "", []string{"NOW_MUTATION=true", "MUTATION=true"}},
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

// Whether the queue is being asked to test what a pull request already
// passed: the pull request at the queue's head, by the tree its run kept,
// and only while main is failing nothing. And whether the whole ledger has
// already passed on this tree, so the queue does not prove it again.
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
	path := fakeTools(t, map[string]string{"curl": `case "$*" in
*name=whole-ledger-*) printf '%s' "$WHOLE" ;;
*name=tested-tree-*) printf '%s' "$KEPT" ;;
*) exit 22 ;;
esac
`})
	kept := func(sha string) string {
		return `{"artifacts":[{"expired":false,"workflow_run":{"head_sha":"` + sha + `"}},{"expired":true,"workflow_run":{"head_sha":"` + head + `"}}]}`
	}
	const none = `{"artifacts":[]}`
	run := func(env ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{
			"PATH=" + path, "HOME=" + t.TempDir(), "GITHUB_OUTPUT=/dev/stdout", "GIT_CONFIG_GLOBAL=/dev/null",
			"GITHUB_TOKEN=t", "REPO=o/r", "QUEUED=refs/heads/gh-readonly-queue/main/pr-7-0123abcd",
			"MAIN_MUTATION=false", "MAIN_REMOVAL=false", "WHOLE=" + none, "KEPT=" + kept(head),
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
		{"a tree kept only in an expired artifact", "identical=false", []string{"KEPT=" + none}},
		{"main failing the ledger", "identical=false", []string{"MAIN_MUTATION=true"}},
		{"main failing the removal check", "identical=false", []string{"MAIN_REMOVAL=true"}},
		{"a queue branch of no one pull request", "identical=false", []string{"QUEUED=refs/heads/gh-readonly-queue/main/something-else"}},
		{"the whole ledger not yet passed", "whole-ledger=false", nil},
		{"the whole ledger passed on this tree", "whole-ledger=true", []string{"WHOLE=" + kept(head)}},
	} {
		if out := run(c.env...); !strings.Contains(out, c.want+"\n") {
			t.Errorf("%s: said\n%s\nand was to say %s", c.name, out, c.want)
		}
	}
}
