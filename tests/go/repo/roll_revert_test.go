package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"homelab/details/gitenv"
	"homelab/tests/parsed"
)

// rollHistory is a repository whose machines were moved from one Talos
// version to another, and whose versions file then changed for some other
// tool: the bump is the commit that moved the version, not the last one to
// touch the file.
func rollHistory(t *testing.T, before, after, upgradesFrom string) (dir, bump string) {
	t.Helper()
	dir = t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	git("config", "user.name", "whoever bumped it")
	git("config", "user.email", "bump@example.invalid")
	write("modules/infrastructure/image/declares.tf", "locals {\n  talos_upgrades_from = \""+upgradesFrom+"\"\n}\n")
	write("scripts/versions.env", "TALOS_VERSION="+before+"\nTASK_VERSION=3.53.1\n")
	git("add", ".")
	git("commit", "-qm", "where the machines were")
	write("scripts/versions.env", "TALOS_VERSION="+after+"\nTASK_VERSION=3.53.1\n")
	git("commit", "-qam", "the bump")
	bump = git("rev-parse", "HEAD")
	write("scripts/versions.env", "TALOS_VERSION="+after+"\nTASK_VERSION=3.54.0\n")
	git("commit", "-qam", "another tool moves")
	return dir, bump
}

func rollRevert(t *testing.T, dir, touched string) (string, error) {
	t.Helper()
	out, errs, err := repository(t).Invoke(parsed.Run{In: dir, Env: []string{"TOUCHED=" + touched}}, "bash", parsed.Here("scripts/tasks/rollback/upgrade-plan.sh"))
	return strings.TrimSpace(string(out)) + string(errs), err
}

func TestAStoppedRollOffersToPutBackOnlyItsVersion(t *testing.T) {
	light(t)
	for _, c := range []struct {
		name, before, after, from, touched string
		want                               []string
	}{
		{"a patch bump that moved a machine", "v1.13.9", "v1.13.11", "v1.13", "true",
			[]string{"version=v1.13.11", "previous=v1.13.9", "revertible=true"}},
		{"a patch bump that moved nothing", "v1.13.9", "v1.13.11", "v1.13", "false",
			[]string{"previous=v1.13.9", "revertible=false"}},
		{"a bump across a minor version", "v1.13.11", "v1.14.0", "v1.14", "true",
			[]string{"version=v1.14.0", "previous=v1.13.11", "revertible=false"}},
	} {
		dir, bump := rollHistory(t, c.before, c.after, c.from)
		out, err := rollRevert(t, dir, c.touched)
		if err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, out)
			continue
		}
		for _, w := range append(c.want, "sha="+bump) {
			if !strings.Contains(out, w) {
				t.Errorf("%s: said %q, want %q", c.name, out, w)
			}
		}
	}
}

// A version that cannot be read is not a version to offer: an empty one is
// what made every stopped roll offer nothing, and say so to nobody (#853).
func TestARollWhoseVersionCannotBeReadIsNotAnswered(t *testing.T) {
	light(t)
	dir, _ := rollHistory(t, "v1.13.9", "v1.13.11", "v1.13")
	if err := os.WriteFile(filepath.Join(dir, "scripts", "versions.env"), []byte("TASK_VERSION=3.54.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := rollRevert(t, dir, "true"); err == nil {
		t.Errorf("a versions file with no Talos version was answered: %s", out)
	}
}

// --- the revert offered for a merge main failed after -----------------------

// revertFixture is a repository holding the revert tasks, with a change
// merged after a base and main where the change left it, or moved on to a
// commit that rewrites what the change wrote. The change's commit is sha.
func revertFixture(t *testing.T, subject string, mainMovedOn bool) (root *parsed.Tree, sha string) {
	t.Helper()
	root = repository(t).CopyOf(t, "scripts/tasks/revert/context.sh", "scripts/tasks/revert/offer-plan.sh",
		"scripts/tasks/revert/offer.sh", "scripts/tasks/revert/withdraw-plan.sh", "scripts/tasks/revert/withdraw.sh")
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Env: []string{"GIT_CONFIG_GLOBAL=/dev/null"}}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	root.Write(t, "f", "one\n")
	root.Commit(t, "feat: the base")
	root.Write(t, "f", "two\n")
	root.Commit(t, subject)
	sha = git("rev-parse", "HEAD")
	if mainMovedOn {
		root.Write(t, "f", "three\n")
		root.Commit(t, "feat: main moved on")
	}
	git("update-ref", gitenv.RemoteMain, "HEAD")
	return root, sha
}

// revertTools is gh, answering as GitHub would from the JSON in MERGED (the
// pull requests a commit is in), OPEN (the open pull requests) and REVERTED
// (what revertPullRequest returns), and running the script's own --jq over
// it, as gh does. It logs every call in the directory returned, and the
// arguments of a GraphQL call one per line.
func revertTools(t *testing.T) (path, logs string) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Fatal("jq is not on PATH; gh's --jq is jq, and this test runs the scripts' own with it")
	}
	logs = t.TempDir()
	path = fakeTools(t, map[string]string{
		"gh": `echo "$*" >> "` + logs + `/gh"
expr=""
args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do [ "${args[i]}" = --jq ] && expr="${args[i+1]}"; done
answer() { if [ -n "$expr" ]; then jq -r "$expr"; else cat; fi; }
case "$*" in
"api repos/"*"/commits/"*"/pulls"*) printf '%s' "${MERGED:-[]}" | answer ;;
"api graphql"*) printf '%s\n' "$@" > "` + logs + `/graphql"
	none='{"data":{"revertPullRequest":{"revertPullRequest":null}}}'
	printf '%s' "${REVERTED:-$none}" | answer ;;
"pr list"*) printf '%s' "${OPEN:-[]}" | answer ;;
"pr close"*) ;;
*) echo "gh was asked something it was not expected to be: $*" >&2; exit 1 ;;
esac
`,
	})
	return path, logs
}

func runRevert(t *testing.T, root *parsed.Tree, script, path, sha string, env ...string) (string, error) {
	t.Helper()
	scratch := t.TempDir()
	out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{
		"PATH=" + path, "HOME=" + scratch, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"FAILED=main", "WHAT=main's checks", "GITHUB_REPOSITORY=o/r", "GITHUB_SHA=" + sha, "GITHUB_RUN_ID=9",
		"GITHUB_OUTPUT=/dev/stdout", "GITHUB_STEP_SUMMARY=" + filepath.Join(scratch, "summary"),
	}, env...)}, "bash", script)
	return string(out) + string(errs), err
}

// openOffers is OPEN for gh: the offer of this commit's revert for main's
// checks as number, the estate converge's offer of the same commit, an offer
// for another commit, and a pull request that is not a revert, whose title
// ends the same.
func openOffers(short string, number int) string {
	offer := func(n int, title string) string {
		return `{"number":` + strconv.Itoa(n) + `,"title":"` + title + `"}`
	}
	list := []string{
		offer(90, "revert: #42 broke estate ("+short+")"),
		offer(91, "revert: #41 broke main (00000000)"),
		offer(92, "fix: what broke main ("+short+")"),
	}
	if number > 0 {
		list = append(list, offer(number, "revert: #42 broke main ("+short+")"))
	}
	return "OPEN=[" + strings.Join(list, ",") + "]"
}

// A revert is offered for a merge main failed after only when it would take
// that merge back: not while its offer for the same failure is open, not of
// a revert, whose failing says the cause was elsewhere, and not once main has
// moved on so far that it no longer reverts cleanly. Another kind of
// failure's offer of the same commit is not this one's.
func TestARevertIsOfferedOnlyForAMergeItWouldTakeBack(t *testing.T) {
	light(t)
	path, _ := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	if out, err := runRevert(t, root, "scripts/tasks/revert/offer-plan.sh", path, sha, openOffers(sha[:8], 0)); err != nil || !strings.Contains(out, "offer=true\n") {
		t.Errorf("a merge main failed after was not offered back: %v\n%s", err, out)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/offer-plan.sh", path, sha, openOffers(sha[:8], 17)); err != nil || !strings.Contains(out, "offer=false\n") || !strings.Contains(out, "already offered as #17") {
		t.Errorf("a merge whose revert is already offered was offered again: %v\n%s", err, out)
	}
	reverted, rsha := revertFixture(t, "revert: feat: the change", false)
	if out, err := runRevert(t, reverted, "scripts/tasks/revert/offer-plan.sh", path, rsha); err == nil || !strings.Contains(out, "is itself a revert") || strings.Contains(out, "offer=true") {
		t.Errorf("a revert main failed after was offered back: %v\n%s", err, out)
	}
	moved, msha := revertFixture(t, "feat: the change", true)
	if out, err := runRevert(t, moved, "scripts/tasks/revert/offer-plan.sh", path, msha); err == nil || !strings.Contains(out, "no longer reverts cleanly") || strings.Contains(out, "offer=true") {
		t.Errorf("a merge main has rewritten since was offered back: %v\n%s", err, out)
	}
}

// The revert offered is GitHub's own revert of the pull request that merged
// the commit, titled for that pull request, what failed and the commit, and
// saying what to do first. A commit no pull request merged has nothing for
// GitHub to revert, and asking and getting no pull request back is a
// failure, not an offer.
func TestTheRevertOfferedTakesBackTheMergeAndSaysWhatToDo(t *testing.T) {
	light(t)
	path, logs := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	short := sha[:8]
	merged := `MERGED=[{"number":40,"node_id":"PR_open","title":"feat: another","merged_at":null},` +
		`{"number":42,"node_id":"PR_x","title":"feat: the change","merged_at":"2026-12-11T00:00:00Z"}]`
	reverted := `REVERTED={"data":{"revertPullRequest":{"revertPullRequest":{"url":"https://example.test/pull/43"}}}}`
	out, err := runRevert(t, root, "scripts/tasks/revert/offer.sh", path, sha, merged, reverted)
	if err != nil {
		t.Fatalf("the offer failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "url=https://example.test/pull/43\n") {
		t.Errorf("the offer does not say where it is:\n%s", out)
	}
	asked, _ := os.ReadFile(filepath.Join(logs, "graphql"))
	for _, want := range []string{"revertPullRequest(input: {pullRequestId: $id", "id=PR_x\n", "title=revert: #42 broke main (" + short + ")\n"} {
		if !strings.Contains(string(asked), want) {
			t.Errorf("GitHub was not asked for %q:\n%s", want, asked)
		}
	}
	for _, want := range []string{"## Actions for you", "Read the failed run first: https://github.com/o/r/actions/runs/9",
		"It takes #42, " + short + " out", "failed after " + short + " merged: feat: the change"} {
		if !strings.Contains(string(asked), want) {
			t.Errorf("the offer's body does not say %q:\n%s", want, asked)
		}
	}

	unmerged := `MERGED=[{"number":40,"node_id":"PR_open","title":"feat: another","merged_at":null}]`
	if out, err := runRevert(t, root, "scripts/tasks/revert/offer.sh", path, sha, unmerged, reverted); err == nil || !strings.Contains(out, "no pull request merged "+short) || strings.Contains(out, "url=") {
		t.Errorf("a commit no pull request merged was offered back: %v\n%s", err, out)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/offer.sh", path, sha, merged); err == nil || !strings.Contains(out, "opened no pull request") {
		t.Errorf("an offer GitHub opened no pull request for passed: %v\n%s", err, out)
	}
}

// An offer is withdrawn when what failed passes run again: the open offer of
// this commit's revert for this kind of failure is found by its title, and
// no other, and closed with its branch, saying why.
func TestARevertOfferIsWithdrawnWhenMainPassesAgain(t *testing.T) {
	light(t)
	path, logs := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	if out, err := runRevert(t, root, "scripts/tasks/revert/withdraw-plan.sh", path, sha, openOffers(sha[:8], 17)); err != nil || !strings.Contains(out, "number=17\n") {
		t.Errorf("the open offer was not found: %v\n%s", err, out)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/withdraw-plan.sh", path, sha, openOffers(sha[:8], 0)); err != nil || !strings.Contains(out, "number=\n") {
		t.Errorf("with no offer open for main's checks and this commit, another was found: %v\n%s", err, out)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/withdraw.sh", path, sha, "NUMBER=17"); err != nil {
		t.Fatalf("withdrawing failed: %v\n%s", err, out)
	}
	asked, _ := os.ReadFile(filepath.Join(logs, "gh"))
	if !strings.Contains(string(asked), "pr close 17 --repo o/r --delete-branch --comment main's checks passed when run again (https://github.com/o/r/actions/runs/9)") {
		t.Errorf("the offer was not closed with its branch, saying why:\n%s", asked)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/withdraw.sh", path, sha); err == nil || !strings.Contains(out, "the offer to withdraw") {
		t.Errorf("withdrawing no offer was not refused: %v\n%s", err, out)
	}
}
