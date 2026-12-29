package repo

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

const (
	anAction     = ".github/workflows/an-action"
	orderedImage = ".github/an-image/Dockerfile"
	pinsBefore   = "# renovate: a\nA_VERSION=1\nB_VERSION=1\n"
	pinsAfter    = "# renovate: a\nA_VERSION=2\nB_VERSION=2\n"
	lockBefore   = "# head\n\n# [fetch: a A_VERSION=1]\nurl-a1\n# [end]\n\n# [fetch: a-keygen A_VERSION=1]\nurl-k1\n# [end]\n\n# [pypi: b B_VERSION=1]\nb==1\n# [end]\n"
	lockAfter    = "# head\n\n# [fetch: a A_VERSION=2]\nurl-a2\n# [end]\n\n# [fetch: a-keygen A_VERSION=2]\nurl-k2\n# [end]\n\n# [pypi: b B_VERSION=2]\nb==2\nnew==1\n# [end]\n"
	uvBefore     = "version = 1\n\n[options]\nspan = 1\n\n[[package]]\nname = \"b\"\nversion = \"1\"\n\n[[package]]\nname = \"beside\"\nversion = \"1\"\n"
	uvAfter      = "version = 1\n\n[options]\nspan = 1\n\n[[package]]\nname = \"b\"\nversion = \"2\"\n\n[[package]]\nname = \"beside\"\nversion = \"2\"\n\n[[package]]\nname = \"new\"\nversion = \"1\"\n"
	askedBefore  = "[dependency-groups]\nb = [\"b==1\"]\nbeside = [\"beside==1\"]\n"
	askedAfter   = "[dependency-groups]\nb = [\"b==2\"]\nbeside = [\"beside==2\"]\n"
)

// sharedPullRequest is a checkout of main with the shared pull request beside
// it, which moves two pins, an image the order writes, two directories and the
// Node packages.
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
	write := func(pins, lock, asked, uv, provider, action, node string) {
		root.Write(t, "scripts/versions.env", pins)
		root.Write(t, "scripts/deliveries.lock", lock)
		root.Write(t, deliveries.PythonProjectPath, asked)
		root.Write(t, deliveries.PythonLockPath, uv)
		root.Write(t, "management/a-root/.terraform.lock.hcl", provider)
		root.Write(t, anAction+"/action.yml", action)
		root.Write(t, orderedImage, "FROM scratch\n"+pins)
		root.Write(t, deliveries.NodePath, node)
		root.Write(t, deliveries.NodeLockPath, node)
	}
	write(pinsBefore, lockBefore, askedBefore, uvBefore, "version 1\n", "action 1\n", "node 1\n")
	root.Commit(t, "main")
	base := git("rev-parse", "HEAD")
	write(pinsAfter, lockAfter, askedAfter, uvAfter, "version 2\n", "action 2\n", "node 2\n")
	root.Commit(t, "the shared pull request")
	git("update-ref", "refs/heads/renovate/all-minor-patch", git("rev-parse", "HEAD"))
	git("checkout", "--quiet", "--detach", base)
	git("remote", "add", "origin", ".")
	return root, git
}

// A trial holds one update and nothing else the shared pull request moves: a
// pin with every section ordered at it, and for a Python tool its line and its
// packages in uv's two files; a directory, or the Node packages with
// their lock. It is one commit on
// main, so a check that compares a change with its base finds only that.
func TestATrialHoldsOneUpdateAlone(t *testing.T) {
	light(t)
	for _, c := range []struct{ update, pins, lock, provider, action, node string }{
		{"A_VERSION", strings.Replace(pinsBefore, "A_VERSION=1", "A_VERSION=2", 1),
			strings.NewReplacer("A_VERSION=1", "A_VERSION=2", "url-a1", "url-a2", "url-k1", "url-k2").Replace(lockBefore), "version 1\n", "action 1\n", "node 1\n"},
		{"B_VERSION", strings.Replace(pinsBefore, "B_VERSION=1", "B_VERSION=2", 1),
			strings.NewReplacer("B_VERSION=1", "B_VERSION=2", "b==1\n", "b==2\nnew==1\n").Replace(lockBefore), "version 1\n", "action 1\n", "node 1\n"},
		{"management/a-root", pinsBefore, lockBefore, "version 2\n", "action 1\n", "node 1\n"},
		{anAction, pinsBefore, lockBefore, "version 1\n", "action 2\n", "node 1\n"},
		{"npm", pinsBefore, lockBefore, "version 1\n", "action 1\n", "node 2\n"},
		{"none", pinsBefore, lockBefore, "version 1\n", "action 1\n", "node 1\n"},
	} {
		root, git := sharedPullRequest(t, "scripts/tasks/update/take.sh")
		main := git("rev-parse", "HEAD")
		if out, errs, err := root.Invoke(parsed.Run{}, "bash", "scripts/tasks/update/take.sh", c.update); err != nil {
			t.Errorf("%s: %v\n%s%s", c.update, err, out, errs)
			continue
		}
		asked, uv := askedBefore, uvBefore
		if c.update == "B_VERSION" {
			asked = strings.Replace(askedBefore, `"b==1"`, `"b==2"`, 1)
			uv = strings.Replace(uvAfter, "name = \"beside\"\nversion = \"2\"", "name = \"beside\"\nversion = \"1\"", 1)
		}
		for file, want := range map[string]string{deliveries.PythonProjectPath: asked, deliveries.PythonLockPath: uv, "scripts/versions.env": c.pins, "scripts/deliveries.lock": c.lock, "management/a-root/.terraform.lock.hcl": c.provider, anAction + "/action.yml": c.action, deliveries.NodePath: c.node, deliveries.NodeLockPath: c.node} {
			if got := root.OwnText(t, file); got != want {
				t.Errorf("%s: %s is\n%s\nwant\n%s", c.update, file, got, want)
			}
		}
		if parent := git("rev-parse", "HEAD^"); parent != main || git("status", "--porcelain") != "" {
			t.Errorf("%s: the update is not one commit on main", c.update)
		}
	}
	for _, no := range []string{"C_VERSION", "../elsewhere", ".", "a/../b", "a;b"} {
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
// nothing when it conflicts with main, which is found here: GitHub says so
// only once it has worked it out. What it moves is handed on whole, but for
// what the order writes, which moves with a pin. What nothing has run is asked
// of the rule whatever the checks say, since no check of theirs refuses it, and
// a red pull request is never said to have failed none.
func TestTrialsAreListedOnlyForAFinishedRedPullRequest(t *testing.T) {
	light(t)
	const listed = `[{"name":"try A_VERSION against lint / shell"}]`
	for name, c := range map[string]struct{ open, run, says string }{
		"red":           {`[{"number":7,"head":{"sha":"HEAD"}}]`, `{"id":9,"status":"completed","conclusion":"failure"}`, "trials=" + listed},
		"green":         {`[{"number":7,"head":{"sha":"HEAD"}}]`, `{"id":9,"status":"completed","conclusion":"success"}`, "trials=[]"},
		"still running": {`[{"number":7,"head":{"sha":"HEAD"}}]`, `{"id":9,"status":"in_progress","conclusion":null}`, "trials=[]"},
		"never checked": {`[{"number":7,"head":{"sha":"HEAD"}}]`, ``, "trials=[]"},
		"in conflict":   {`[{"number":7,"head":{"sha":"HEAD"}}]`, `{"id":9,"status":"completed","conclusion":"failure"}`, "trials=[]"},
		"none is open":  {`[]`, ``, "trials=[]"},
	} {
		t.Run(name, func(t *testing.T) {
			root, git := sharedPullRequest(t, "scripts/tasks/update/trials.sh", "scripts/tasks/update/github.sh", deliveries.UpdatesPath)
			shared := git("rev-parse", "refs/heads/renovate/all-minor-patch")
			// It asks for main besides, as the gate does in a job.
			root.Write(t, "scripts/tasks/gate/weakening.sh", `git fetch --quiet origin HEAD
[ "$ASK $BASE $HEAD" = "refused $(git rev-parse HEAD) `+shared+`" ] && printf '["A_VERSION", "`+orderedImage+`", "x/x"]\n'
`)
			if name == "in conflict" {
				root.Write(t, "management/a-root/.terraform.lock.hcl", "version 3\n")
				root.Commit(t, "main moves on")
			}
			given := filepath.Join(t.TempDir(), "given")
			path := fakeTools(t, map[string]string{
				"curl": `case "${!#}" in
*pulls?state=open*) echo "$OPEN" ;;
*/runs?*) echo "{\"workflow_runs\":[$RUN]}" ;;
*/runs/9/jobs?*) echo '{"total_count":0,"jobs":[]}' ;;
*) exit 22 ;;
esac`,
				"go": `printf '%s\n' "$@" >"$GIVEN"; echo '` + listed + `'`,
			})
			out, errs, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, "OPEN=" + strings.ReplaceAll(c.open, "HEAD", shared), "RUN=" + c.run,
				"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r", "GITHUB_OUTPUT=/dev/stdout"}}, "bash", "scripts/tasks/update/trials.sh")
			if err != nil || !strings.Contains(string(out), c.says) {
				t.Fatalf("got %v and\n%s%s\nwant %s", err, out, errs, c.says)
			}
			refused := `refused=["A_VERSION","x/x"]`
			if name == "none is open" {
				refused = "refused=[]"
			}
			if !strings.Contains(string(out), refused+"\n") {
				t.Errorf("what nothing has run was not handed on, less what the order writes; want %s in\n%s", refused, out)
			}
			if strings.Contains(string(out), "did not fail") {
				t.Errorf("it says of checks it did not read that they passed:\n%s", out)
			}
			if name != "red" {
				return
			}
			args, _ := os.ReadFile(given)
			_, rest, _ := strings.Cut(string(args), "-updates\n")
			moved, _, _ := strings.Cut(rest, "\n")
			got := strings.Fields(moved)
			slices.Sort(got)
			if want := []string{anAction, "A_VERSION", "B_VERSION", "management/a-root", "npm"}; !slices.Equal(got, want) {
				t.Errorf("told the pull request moves %q, want %q", got, want)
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
			`REFUSED=["A_VERSION","x/x"]`, "GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r", "GITHUB_RUN_ID=5"}}, "bash", "scripts/tasks/update/set-aside.sh")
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
	if !strings.Contains(args, "-refused\nA_VERSION x/x\n") {
		t.Errorf("want what nothing has run set aside with no trial, and it was handed:\n%s", args)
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
	out, errs, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, `TRIALS=[{"name":"try A"},{"name":"try B"}]`, "REFUSED=[]",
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

// A pull request of Renovate's whose lock could not be written is built again,
// by the label Renovate reads. One whose lock is there is left alone, and so
// is one that is not this repository's or not Renovate's. The token is in no
// command line, where any process on the machine could read it.
func TestAPullRequestWithNoLockIsBuiltAgain(t *testing.T) {
	light(t)
	const token = "a-token-of-this-test"
	pull := func(number, repo, ref, head string) string {
		return `{"number":` + number + `,"head":{"ref":"` + ref + `","sha":"` + head + `","repo":{"full_name":"` + repo + `"}}}`
	}
	given := filepath.Join(t.TempDir(), "given")
	path := fakeTools(t, map[string]string{"curl": `printf '%s ' "$@" >>"$GIVEN"; echo >>"$GIVEN"
grep -q "Bearer $RENOVATE_TOKEN" || exit 22
case "${!#}" in
*/pulls?*) printf '%s' "$PULLS" ;;
*/commits/bad/status) echo '{"statuses":[{"context":"renovate/artifacts","state":"failure"}]}' ;;
*/commits/good/status) echo '{"statuses":[{"context":"renovate/stability-days","state":"failure"}]}' ;;
*/labels) ;;
*) exit 22 ;;
esac`})
	pulls := "[" + strings.Join([]string{pull("1", "o/r", "renovate/a", "bad"), pull("2", "o/r", "renovate/b", "good"),
		pull("3", "fork/r", "renovate/c", "bad"), pull("4", "o/r", "feat/d", "bad"), pull("5", "o/r", "renovate/e", "bad")}, ",") + "]"
	out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, "PULLS=" + pulls, "RENOVATE_TOKEN=" + token, "GITHUB_REPOSITORY=o/r"}},
		"bash", parsed.Here("scripts/tasks/update/rebuild.sh"))
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errs)
	}
	args, _ := os.ReadFile(given)
	var labelled []string
	for _, line := range strings.Split(string(args), "\n") {
		if _, after, ok := strings.Cut(line, "/issues/"); ok && strings.Contains(line, `{"labels":["rebase"]}`) {
			number, _, _ := strings.Cut(after, "/")
			labelled = append(labelled, number)
		}
	}
	if !slices.Equal(labelled, []string{"1", "5"}) {
		t.Errorf("built again: %q, want 1 and 5:\n%s", labelled, args)
	}
	if strings.Contains(string(args), token) {
		t.Errorf("the token is written on a command line:\n%s", args)
	}
}

// Every label Renovate meant a pull request to have is on it after a run. It
// leaves out its own when it finds one of somebody else's there, and notes it
// as given all the same, so it never comes back to it. A label nobody meant is
// left where it is, and so is a pull request that is not this repository's or
// not Renovate's. One that does not say what was meant fails, since a label
// may be missing from it.
func TestALabelRenovateMeantIsPutBack(t *testing.T) {
	light(t)
	const token = "a-token-of-this-test"
	const critical = `["severity:critical"]`
	pull := func(number, repo, ref, meant, has string) string {
		body, err := json.Marshal("text\n<!--renovate-debug:" + base64.StdEncoding.EncodeToString([]byte(`{"createdInVer":"1","labels":`+meant+`}`)) + "-->\n")
		if err != nil {
			t.Fatal(err)
		}
		return `{"number":` + number + `,"body":` + string(body) + `,"labels":[` + has + `],"head":{"ref":"` + ref + `","repo":{"full_name":"` + repo + `"}}}`
	}
	path := fakeTools(t, map[string]string{"curl": `printf '%s ' "$@" >>"$GIVEN"; echo >>"$GIVEN"
case "${!#}" in
*/pulls?*) printf '%s' "$PULLS" ;;
*/labels) grep -q "Bearer $RENOVATE_TOKEN" ;;
*) exit 22 ;;
esac`})
	for name, c := range map[string]struct {
		pulls []string
		put   []string
		fails string
	}{
		"each kind of pull request": {[]string{
			pull("1", "o/r", "renovate/a", critical, `{"name":"rebase"}`),
			pull("2", "o/r", "renovate/b", critical, `{"name":"severity:critical"}`),
			pull("3", "o/r", "renovate/c", `[]`, `{"name":"rebase"}`),
			pull("4", "fork/r", "renovate/d", critical, ""),
			pull("5", "o/r", "feat/e", critical, ""),
			pull("6", "o/r", "renovate/f", critical, ""),
		}, []string{"1", "6"}, ""},
		"one that says nothing": {[]string{`{"number":7,"body":null,"labels":[],"head":{"ref":"renovate/g","repo":{"full_name":"o/r"}}}`}, nil, "#7"},
		"none open":             {nil, nil, ""},
	} {
		given := filepath.Join(t.TempDir(), "given")
		out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path, "GIVEN=" + given, "PULLS=[" + strings.Join(c.pulls, ",") + "]",
			"RENOVATE_TOKEN=" + token, "GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r"}}, "bash", parsed.Here("scripts/tasks/update/labels.sh"))
		if (err != nil) != (c.fails != "") || !strings.Contains(string(out)+string(errs), c.fails) {
			t.Errorf("%s: %v, want a failure about %q:\n%s%s", name, err, c.fails, out, errs)
		}
		args, _ := os.ReadFile(given)
		var put []string
		for _, line := range strings.Split(string(args), "\n") {
			if _, after, ok := strings.Cut(line, "/issues/"); ok && strings.Contains(line, `{"labels":`+critical+`}`) {
				number, _, _ := strings.Cut(after, "/")
				put = append(put, number)
			}
		}
		if !slices.Equal(put, c.put) {
			t.Errorf("%s: a label was put back on %q, want %q:\n%s", name, put, c.put, args)
		}
		if strings.Contains(string(args), token) {
			t.Errorf("%s: the token is written on a command line:\n%s", name, args)
		}
	}
}
