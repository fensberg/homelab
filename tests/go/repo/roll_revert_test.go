package repo

import (
	"os"
	"os/exec"
	"path/filepath"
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

// revertTools is gh, answering as GitHub would for the given state, and go,
// building a signedpush that records what it was asked to publish; both
// log what they were asked in the directory returned.
func revertTools(t *testing.T) (path, logs string) {
	t.Helper()
	logs = t.TempDir()
	path = fakeTools(t, map[string]string{
		"gh": `echo "$*" >> "` + logs + `/gh"
case "$*" in
"api repos/"*"/git/ref/heads/"*) [ "${OFFERED:-false}" = true ] ;;
"api repos/"*"/commits/"*"/pulls"*) echo "${ORIGIN_PR:-}" ;;
"pr list"*"--json url"*) echo "${URL:-}" ;;
"pr list"*"--json number"*) echo "${OPEN:-}" ;;
"pr close"*) ;;
*) echo "gh was asked something it was not expected to be: $*" >&2; exit 1 ;;
esac
`,
		"go": `while [ $# -gt 0 ]; do [ "$1" = -o ] && out="$2"; shift; done
printf '%s\n' '#!/usr/bin/env bash' 'printf "%s\n" "$@" > "` + logs + `/signedpush"' \
  'while [ $# -gt 0 ]; do [ "$1" = -body-file ] && cp "$2" "` + logs + `/body"; shift; done' > "$out"
chmod +x "$out"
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

// A revert is offered for a merge main failed after only when it would take
// that merge back: not twice, not of a revert, whose failing says the cause
// was elsewhere, and not once main has moved on so far that it no longer
// reverts cleanly. What failed is one word, which names the offer's branch.
func TestARevertIsOfferedOnlyForAMergeItWouldTakeBack(t *testing.T) {
	light(t)
	path, _ := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	if out, err := runRevert(t, root, "scripts/tasks/revert/offer-plan.sh", path, sha); err != nil || !strings.Contains(out, "offer=true\n") {
		t.Errorf("a merge main failed after was not offered back: %v\n%s", err, out)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/offer-plan.sh", path, sha, "OFFERED=true"); err != nil || !strings.Contains(out, "offer=false\n") {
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

// The revert offered is the merge taken back onto main, on the branch named
// for what failed and the commit, published signed as a pull request that
// says what to do first and names the pull request it takes back. Published
// and no pull request open from it is a failure, not an offer.
func TestTheRevertOfferedTakesBackTheMergeAndSaysWhatToDo(t *testing.T) {
	light(t)
	path, logs := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	short := sha[:8]
	out, err := runRevert(t, root, "scripts/tasks/revert/offer.sh", path, sha, "SIGNEDPUSH_TOKEN=s", "ORIGIN_PR=42", "URL=https://example.test/pull/43")
	if err != nil {
		t.Fatalf("the offer failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "url=https://example.test/pull/43\n") {
		t.Errorf("the offer does not say where it is:\n%s", out)
	}
	branch := "revert/main-failed-" + short
	asked, _ := os.ReadFile(filepath.Join(logs, "signedpush"))
	for _, want := range []string{"-branch\n" + branch + "\n", "-open-pr\n", "-title\nrevert: #42 broke main (" + short + ")\n"} {
		if !strings.Contains(string(asked), want) {
			t.Errorf("signedpush was not asked for %q:\n%s", want, asked)
		}
	}
	body, _ := os.ReadFile(filepath.Join(logs, "body"))
	for _, want := range []string{"## Actions for you", "Read the failed run first: https://github.com/o/r/actions/runs/9", "It takes #42, " + short + " out"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the offer's body does not say %q:\n%s", want, body)
		}
	}
	tree := func(rev string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", "rev-parse", rev+"^{tree}")
		if err != nil {
			t.Fatalf("%s: %v\n%s", rev, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	if tree(branch) != tree(sha+"^") {
		t.Errorf("the offer's branch is not main with the merge taken back")
	}
	message, _, _ := root.Invoke(parsed.Run{}, "git", "log", "-1", "--format=%B", branch)
	if !strings.HasPrefix(string(message), "revert: feat: the change\n") || !strings.Contains(string(message), "This reverts commit "+sha) {
		t.Errorf("the revert's message does not say what it takes back:\n%s", message)
	}

	again, asha := revertFixture(t, "feat: the change", false)
	if out, err := runRevert(t, again, "scripts/tasks/revert/offer.sh", path, asha, "SIGNEDPUSH_TOKEN=s"); err == nil || !strings.Contains(out, "no pull request is open from it") {
		t.Errorf("an offer that opened no pull request passed: %v\n%s", err, out)
	}
	if out, err := runRevert(t, again, "scripts/tasks/revert/offer.sh", path, asha); err == nil || !strings.Contains(out, "an App installation token, which gets a commit signed") {
		t.Errorf("an offer with no token to publish with was not refused: %v\n%s", err, out)
	}
}

// An offer is withdrawn when what failed passes run again: the open pull
// request from the offer's branch is found, and closed with its branch, saying
// why.
func TestARevertOfferIsWithdrawnWhenMainPassesAgain(t *testing.T) {
	light(t)
	path, logs := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	branch := "revert/main-failed-" + sha[:8]
	if out, err := runRevert(t, root, "scripts/tasks/revert/withdraw-plan.sh", path, sha, "OPEN=17"); err != nil || !strings.Contains(out, "number=17\n") {
		t.Errorf("the open offer was not found: %v\n%s", err, out)
	}
	if out, err := runRevert(t, root, "scripts/tasks/revert/withdraw-plan.sh", path, sha); err != nil || !strings.Contains(out, "number=\n") {
		t.Errorf("with no offer open, one was found: %v\n%s", err, out)
	}
	if asked, _ := os.ReadFile(filepath.Join(logs, "gh")); !strings.Contains(string(asked), "--head "+branch+" --state open") {
		t.Errorf("the offer was not looked for on its own branch, %s:\n%s", branch, asked)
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

// What every revert task reads: the branch an offer is made on, named for
// what failed and the commit it failed after, so one kind passing again
// never withdraws the offer another still needs; and what failed as one
// lower-case word, which a branch name can carry.
func TestARevertsBranchIsNamedForWhatFailedAndTheCommit(t *testing.T) {
	light(t)
	path, _ := revertTools(t)
	root, sha := revertFixture(t, "feat: the change", false)
	for failed, want := range map[string]string{"main": "branch=revert/main-failed-" + sha[:8] + " run=https://github.com/o/r/actions/runs/9", "estate": "branch=revert/estate-failed-" + sha[:8]} {
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "FAILED=" + failed, "WHAT=w", "GITHUB_REPOSITORY=o/r", "GITHUB_SHA=" + sha, "GITHUB_RUN_ID=9"}},
			"bash", "-c", `source scripts/tasks/revert/context.sh && echo "branch=$branch run=$RUN_URL"`)
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("FAILED=%s: %v, said %q, and was to say %q\n%s", failed, err, out, want, errs)
		}
	}
	for _, failed := range []string{"Main", "main checks", "main/x", ""} {
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "FAILED=" + failed, "WHAT=w", "GITHUB_REPOSITORY=o/r", "GITHUB_SHA=" + sha}},
			"bash", "-c", `source scripts/tasks/revert/context.sh && echo "branch=$branch"`)
		if err == nil || strings.Contains(string(out), "branch=") {
			t.Errorf("FAILED=%q named a branch: %s%s", failed, out, errs)
		}
	}
}
