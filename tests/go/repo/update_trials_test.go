package repo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

const (
	pinsBefore = "# renovate: a\nA_VERSION=1\nB_VERSION=1\n"
	pinsAfter  = "# renovate: a\nA_VERSION=2\nB_VERSION=2\n"
	lockBefore = "# head\n\n# [fetch: a A_VERSION=1]\nurl-a1\n# [end]\n\n# [fetch: a-keygen A_VERSION=1]\nurl-k1\n# [end]\n\n# [pypi: b B_VERSION=1]\nb==1\n# [end]\n"
	lockAfter  = "# head\n\n# [fetch: a A_VERSION=2]\nurl-a2\n# [end]\n\n# [fetch: a-keygen A_VERSION=2]\nurl-k2\n# [end]\n\n# [pypi: b B_VERSION=2]\nb==2\nnew==1\n# [end]\n"
)

// sharedPullRequest is a checkout of main with the shared pull request beside
// it, which moves two pins, one directory and the Node packages.
func sharedPullRequest(t *testing.T, scripts ...string) (*parsed.Tree, func(args ...string) string) {
	t.Helper()
	root := repository(t).CopyOf(t, scripts...)
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(pins, lock, provider, node string) {
		root.Write(t, "scripts/versions.env", pins)
		root.Write(t, "scripts/deliveries.lock", lock)
		root.Write(t, "management/a-root/.terraform.lock.hcl", provider)
		root.Write(t, deliveries.NodePath, node)
		root.Write(t, deliveries.NodeLockPath, node)
	}
	write(pinsBefore, lockBefore, "version 1\n", "node 1\n")
	root.Commit(t, "main")
	base := git("rev-parse", "HEAD")
	write(pinsAfter, lockAfter, "version 2\n", "node 2\n")
	root.Commit(t, "the shared pull request")
	git("update-ref", "refs/heads/renovate/all-minor-patch", git("rev-parse", "HEAD"))
	git("checkout", "--quiet", "--detach", base)
	git("remote", "add", "origin", ".")
	return root, git
}

// A trial holds one update and nothing else the shared pull request moves: a
// pin with every section ordered at it, a directory, or the Node packages with
// their lock. It is one commit on
// main, so a check that compares a change with its base finds only that.
func TestATrialHoldsOneUpdateAlone(t *testing.T) {
	light(t)
	for _, c := range []struct{ update, pins, lock, provider, node string }{
		{"A_VERSION", strings.Replace(pinsBefore, "A_VERSION=1", "A_VERSION=2", 1),
			strings.NewReplacer("A_VERSION=1", "A_VERSION=2", "url-a1", "url-a2", "url-k1", "url-k2").Replace(lockBefore), "version 1\n", "node 1\n"},
		{"B_VERSION", strings.Replace(pinsBefore, "B_VERSION=1", "B_VERSION=2", 1),
			strings.NewReplacer("B_VERSION=1", "B_VERSION=2", "b==1\n", "b==2\nnew==1\n").Replace(lockBefore), "version 1\n", "node 1\n"},
		{"management/a-root", pinsBefore, lockBefore, "version 2\n", "node 1\n"},
		{"npm", pinsBefore, lockBefore, "version 1\n", "node 2\n"},
		{"none", pinsBefore, lockBefore, "version 1\n", "node 1\n"},
	} {
		root, git := sharedPullRequest(t, "scripts/tasks/update/take.sh")
		main := git("rev-parse", "HEAD")
		if out, errs, err := root.Invoke(parsed.Run{}, "bash", "scripts/tasks/update/take.sh", c.update); err != nil {
			t.Errorf("%s: %v\n%s%s", c.update, err, out, errs)
			continue
		}
		for file, want := range map[string]string{"scripts/versions.env": c.pins, "scripts/deliveries.lock": c.lock, "management/a-root/.terraform.lock.hcl": c.provider, deliveries.NodePath: c.node, deliveries.NodeLockPath: c.node} {
			if got := root.OwnText(t, file); got != want {
				t.Errorf("%s: %s is\n%s\nwant\n%s", c.update, file, got, want)
			}
		}
		if parent := git("rev-parse", "HEAD^"); parent != main || git("status", "--porcelain") != "" {
			t.Errorf("%s: the update is not one commit on main", c.update)
		}
	}
	for _, no := range []string{"C_VERSION", "../elsewhere", "a;b"} {
		root, _ := sharedPullRequest(t, "scripts/tasks/update/take.sh")
		if out, _, err := root.Invoke(parsed.Run{}, "bash", "scripts/tasks/update/take.sh", no); err == nil {
			t.Errorf("%q was taken as an update:\n%s", no, out)
		}
	}
}

// The check a trial runs is one of a pull request's own, told what it was
// told there; anything else it is handed is refused. It says what the check
// made of the update and passes either way, and fails only when the check did
// not run, which says nothing of the update.
func TestATrialRunsThePullRequestsOwnCheck(t *testing.T) {
	light(t)
	root, git := sharedPullRequest(t, "scripts/tasks/update/try.sh")
	path := fakeTools(t, map[string]string{"task": `echo "ran $* shard=${SHARD-unset} since=$PROOFS_CHANGED_SINCE"; exit "$ENDS"`})
	root.Write(t, "scripts/versions.env", pinsAfter)
	root.Commit(t, "try A_VERSION")
	// What task exits with (docs: https://taskfile.dev/docs/reference/cli):
	// 201 when a command of the task failed, 200 when there is no such task.
	for _, c := range []struct{ check, shard, ends, want, says string }{
		{"test:policy", "2/3", "0", "ran test:policy shard=2/3 since=" + git("rev-parse", "HEAD^"), "passed"},
		{"lint:shell", "", "0", "ran lint:shell shard=unset", "passed"},
		{"lint:shell", "", "201", "ran lint:shell shard=unset", "refused"},
		{"lint:shell", "", "200", "", ""},
		{"lint:shell", "", "137", "", ""},
		{"update:versions", "", "0", "", ""},
		{"lint:shell; id", "", "0", "", ""},
	} {
		out, errs, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "CHECK=" + c.check, "SHARD=" + c.shard, "ENDS=" + c.ends}}, "bash", "scripts/tasks/update/try.sh")
		if (err == nil) != (c.want != "") || !strings.Contains(string(out), c.want) {
			t.Errorf("%q: got %v and\n%s%s\nwant %q", c.check, err, out, errs, c.want)
		}
		if _, said, _ := strings.Cut(string(out), "::notice title=Trial::"); strings.TrimSpace(said) != c.says {
			t.Errorf("%q, ended %s, said the update was %q, want %q", c.check, c.ends, said, c.says)
		}
	}
}

// Something is tried only when the shared pull request's checks have ended
// and failed, and could still say something: nothing while they run, and
// nothing when it conflicts with main. What it moves is handed on whole.
func TestTrialsAreListedOnlyForAFinishedRedPullRequest(t *testing.T) {
	light(t)
	const listed = `[{"name":"try A_VERSION against lint / shell"}]`
	for name, c := range map[string]struct{ open, mergeable, run, says string }{
		"red":           {`[{"number":7}]`, "true", `{"id":9,"status":"completed","conclusion":"failure"}`, "trials=" + listed},
		"green":         {`[{"number":7}]`, "true", `{"id":9,"status":"completed","conclusion":"success"}`, "trials=[]"},
		"still running": {`[{"number":7}]`, "true", `{"id":9,"status":"in_progress","conclusion":null}`, "trials=[]"},
		"never checked": {`[{"number":7}]`, "true", ``, "trials=[]"},
		"in conflict":   {`[{"number":7}]`, "false", `{"id":9,"status":"completed","conclusion":"failure"}`, "trials=[]"},
		"none is open":  {`[]`, "true", ``, "trials=[]"},
	} {
		t.Run(name, func(t *testing.T) {
			root, git := sharedPullRequest(t, "scripts/tasks/update/trials.sh", "scripts/tasks/update/github.sh")
			given := filepath.Join(t.TempDir(), "given")
			path := fakeTools(t, map[string]string{
				"curl": `case "${!#}" in
*pulls?state=open*) echo "$OPEN" ;;
*/pulls/7) echo "{\"mergeable\":$MERGEABLE,\"head\":{\"sha\":\"$HEAD_SHA\"}}" ;;
*/runs?*) echo "{\"workflow_runs\":[$RUN]}" ;;
*/runs/9/jobs?*) echo '{"total_count":0,"jobs":[]}' ;;
*) exit 22 ;;
esac`,
				"go": `printf '%s\n' "$@" >"$GIVEN"; echo '` + listed + `'`,
			})
			out, errs, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, "OPEN=" + c.open, "MERGEABLE=" + c.mergeable, "RUN=" + c.run,
				"HEAD_SHA=" + git("rev-parse", "refs/heads/renovate/all-minor-patch"), "GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r", "GITHUB_OUTPUT=/dev/stdout"}}, "bash", "scripts/tasks/update/trials.sh")
			if err != nil || !strings.Contains(string(out), c.says) {
				t.Fatalf("got %v and\n%s%s\nwant %s", err, out, errs, c.says)
			}
			if args, _ := os.ReadFile(given); name == "red" && !strings.Contains(string(args), "A_VERSION B_VERSION management/a-root npm") {
				t.Errorf("not told everything the pull request moves:\n%s", args)
			}
		})
	}
}

// What is set aside is read from this repository's open pull requests, and
// from nobody's fork, which can name a branch anything. An answer that could
// be missing one is refused.
func TestOnlyThisRepositorysPullRequestsSetAnUpdateAside(t *testing.T) {
	light(t)
	pull := func(repo, ref string) string {
		return `{"head":{"ref":"` + ref + `","repo":{"full_name":"` + repo + `"}}}`
	}
	run := func(pulls, total string) (string, string, error) {
		root, _ := sharedPullRequest(t, "scripts/tasks/update/set-aside.sh", "scripts/tasks/update/github.sh")
		given := filepath.Join(t.TempDir(), "given")
		path := fakeTools(t, map[string]string{
			"curl": `case "${!#}" in */runs/5/jobs?*) echo "{\"total_count\":$TOTAL,\"jobs\":[]}" ;; *pulls?*) printf '%s' "$PULLS" ;; *) exit 22 ;; esac`,
			"go":   `printf '%s\n' "$@" >"$GIVEN"; echo '[]'`,
		})
		out, errs, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, "PULLS=" + pulls, "TOTAL=" + total,
			"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r", "GITHUB_RUN_ID=5"}}, "bash", "scripts/tasks/update/set-aside.sh")
		args, _ := os.ReadFile(given)
		return string(args), string(out) + string(errs), err
	}
	args, said, err := run("["+pull("o/r", "renovate/parked-a-version")+","+pull("fork/r", "renovate/parked-b-version")+","+pull("o/r", "renovate/all-minor-patch")+"]", "0")
	if err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	if !strings.Contains(args, "-parked\nrenovate/parked-a-version\n") {
		t.Errorf("want this repository's one update set aside, and it was handed:\n%s", args)
	}
	if _, said, err := run("["+strings.TrimSuffix(strings.Repeat(pull("o/r", "x")+",", 100), ",")+"]", "0"); err == nil {
		t.Errorf("a page that could be missing a pull request was read as every one:\n%s", said)
	}
	if _, said, err := run("[]", "101"); err == nil {
		t.Errorf("a run read in part was taken as whole, so a trial that failed could be missed:\n%s", said)
	}
}

// What a trial said is read from its own job and handed on beside how the job
// ended, and nothing else a job said is taken for it. A job that is no trial
// is not asked.
func TestWhatATrialSaidIsReadFromItsJob(t *testing.T) {
	light(t)
	root, _ := sharedPullRequest(t, "scripts/tasks/update/set-aside.sh", "scripts/tasks/update/github.sh")
	given := filepath.Join(t.TempDir(), "given")
	path := fakeTools(t, map[string]string{
		"curl": `case "${!#}" in
*/runs/5/jobs?*) echo '{"total_count":3,"jobs":[{"id":1,"name":"Work out what to try"},{"id":2,"name":"try A","conclusion":"success"},{"id":3,"name":"try B","conclusion":"failure"}]}' ;;
*/check-runs/2/annotations?*) echo '[{"title":"","message":"passed"},{"title":"Trial","message":"refused"}]' ;;
*/check-runs/3/annotations?*) echo '[]' ;;
*pulls?*) echo '[]' ;;
*) exit 22 ;;
esac`,
		"go": `while [ $# -gt 0 ]; do [ "$1" != -jobs ] || cat "$2" >"$GIVEN"; shift; done; echo '[]'`,
	})
	out, errs, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, `TRIALS=[{"name":"try A"},{"name":"try B"}]`,
		"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r", "GITHUB_RUN_ID=5"}}, "bash", "scripts/tasks/update/set-aside.sh")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errs)
	}
	var run struct {
		Jobs []struct {
			Name string
			Said []string
		}
	}
	handed, _ := os.ReadFile(given)
	if err := json.Unmarshal(handed, &run); err != nil {
		t.Fatalf("what was handed on is not JSON: %v\n%s", err, handed)
	}
	said := map[string]string{}
	for _, j := range run.Jobs {
		said[j.Name] = strings.Join(j.Said, " ")
	}
	if len(said) != 3 || said["try A"] != "refused" || said["try B"] != "" {
		t.Errorf("want try A refused and try B silent, and it was handed:\n%s", handed)
	}
}
