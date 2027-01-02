package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/details/deliveries"
	"homelab/details/platform"
	"homelab/superintendent/signature"
	"homelab/tests/parsed"
)

// stoppedRollTask is the task that opens the issue for a roll that stopped,
// which the roll's report job runs.
const stoppedRollTask = "report/roll.sh"

// stoppedUpgradeTask is the same for an upgrade.
const stoppedUpgradeTask = "report/upgrade.sh"

// fakeIssues is gh as the step uses it: no issue is open, and the one it
// creates is written into $OUT, a file for each of its title, labels and
// body.
const fakeIssues = `#!/usr/bin/env bash
set -euo pipefail
case "$1 $2" in
  "issue list") ;;
  "issue create")
    shift 2
    while [ $# -gt 0 ]; do
      case "$1" in
        --title) printf '%s' "$2" > "$OUT/title" ;;
        --label) printf '%s' "$2" > "$OUT/labels" ;;
        --body) printf '%s' "$2" > "$OUT/body" ;;
        *) echo "gh issue create: unknown flag $1" >&2; exit 1 ;;
      esac
      shift 2
    done
    echo https://example.invalid/issues/1 ;;
  "issue edit") printf '%s' "$*" > "$OUT/edit" ;;
  *) echo "the stand-in gh does not answer: $*" >&2; exit 1 ;;
esac
`

// stoppedRollIssue runs the task's script as shipped and is the issue it opened.
func stoppedRollIssue(t *testing.T, env ...string) (title, body string) {
	t.Helper()
	scratch, bin, out := t.TempDir(), t.TempDir(), t.TempDir()
	parsed.WriteProgram(t, filepath.Join(bin, "gh"), fakeIssues)
	run := parsed.Run{In: scratch, Bare: true, Env: append(env,
		"PATH="+bin+":"+os.Getenv("PATH"), "HOME="+scratch, "OUT="+out,
		"GH_TOKEN=x", "RUN_URL=https://example.invalid/run")}
	if stdout, stderr, err := repository(t).Invoke(run, "bash", "-eo", "pipefail", "-c", taskScript(t, stoppedRollTask)); err != nil {
		t.Fatalf("the step failed: %v\n%s%s", err, stdout, stderr)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatalf("the step opened no issue with a %s: %v", name, err)
		}
		return string(b)
	}
	return read("title"), read("body")
}

// A roll that stopped after its machines names none and says none is left
// cordoned; one that stopped on a machine names it and says what became of
// it (#1001, #980).
func TestAStoppedRollsIssueNamesOnlyAMachineItStoppedOn(t *testing.T) {
	light(t)
	for name, c := range map[string]struct {
		env          []string
		title        string
		says, unsaid []string
	}{
		"after its machines": {
			env:    []string{"TOUCHED=true", "MACHINE=", "CORDONED="},
			title:  "The roll stopped after its machines",
			says:   []string{"No machine is mid-roll"},
			unsaid: []string{"left cordoned", "stopped on"},
		},
		"on a machine it could not bring back": {
			env:    []string{"TOUCHED=true", "MACHINE=wk-200", "CORDONED=true"},
			title:  "The roll stopped on wk-200",
			says:   []string{"**wk-200 is left cordoned**"},
			unsaid: []string{"given its work back"},
		},
		"on a machine whose drain was refused": {
			env:    []string{"TOUCHED=true", "MACHINE=wk-200", "CORDONED=false"},
			title:  "The roll stopped on wk-200",
			says:   []string{"**wk-200 was given its work back**"},
			unsaid: []string{"left cordoned"},
		},
	} {
		title, body := stoppedRollIssue(t, c.env...)
		if title != c.title {
			t.Errorf("%s: the issue is titled %q, want %q", name, title, c.title)
		}
		for _, want := range c.says {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the issue does not say %q:\n%s", name, want, body)
			}
		}
		for _, never := range c.unsaid {
			if strings.Contains(body, never) {
				t.Errorf("%s: the issue says %q:\n%s", name, never, body)
			}
		}
	}
}

// An upgrade is asked for every hour. What stops it is said once, in an issue
// that names each machine left without new work, and again only when it stops
// for another reason.
func TestAnUpgradeThatStoppedIsReportedOnceForEachReason(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	path := fakeTools(t, map[string]string{"gh": `case "$1 $2" in
"issue list") [ ! -e "` + logs + `/open" ] || echo 7 ;;
"issue create") touch "` + logs + `/open"; printf '%s\n' "$@" >> "` + logs + `/said"; echo https://example.invalid/issues/7 ;;
"issue comment") echo commented >> "` + logs + `/comments"; printf '%s\n' "$@" >> "` + logs + `/said" ;;
"issue view") cat "` + logs + `/said" ;;
"issue edit") ;;
*) exit 1 ;;
esac`})
	stop := func(why string) {
		t.Helper()
		root := repository(t).CopyOf(t, "scripts/tasks/"+stoppedUpgradeTask)
		root.Write(t, "logs/upgrade-site0.log", "ok: [localhost]\nfatal: [localhost]: FAILED! => {\"msg\": \""+why+"\"}\nfatal: [localhost]: FAILED! => {\"msg\": \"the same again\"}\n")
		if out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "TOUCHED=true", "CORDONED=wk-200 wk-201",
			"RUN_URL=https://example.test/run/1"}}, "bash", "scripts/tasks/"+stoppedUpgradeTask); err != nil {
			t.Fatalf("%v\n%s%s", err, out, errs)
		}
	}
	stop("Tuppr gave up")
	if said := read("said"); !strings.Contains(said, "Tuppr gave up") || !strings.Contains(said, "**Closed to new work: wk-200 wk-201.**") {
		t.Errorf("the issue does not say why, or which machines take no new work:\n%s", said)
	}
	stop("Tuppr gave up")
	if got := read("comments"); got != "" {
		t.Errorf("the same reason was said again: %q", got)
	}
	stop("Not in 30 minutes")
	if got := read("comments"); got != "commented\n" {
		t.Errorf("another reason was to be said once: %q", got)
	}
}

// --- what a converge leaves -------------------------------------------------

// A converge of one site records the site's verdict, the as-built record and
// what is behind, and fails as the converge did, except when main had moved
// on: a converge superseded is not a failure. With no site named, the
// config's only site is the one; a config of more must be told which.
func TestAConvergeRecordsItsVerdictAndASupersededOneIsNotAFailure(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/converge/site.sh", signature.VerifyScript, deliveries.TrustFile)
	path := fakeTools(t, map[string]string{"cosign": `echo "$2 ${OP_SERVICE_ACCOUNT_TOKEN:-no token}" >> "` + logs + `/cosign"
[ -z "${UNSIGNED:-}" ] || exit "$UNSIGNED"
` + checkedAs(aDigest)})
	root.Write(t, platform.VersionsFile, `{"site0": {"platform": "v2026.1.1@`+aDigest+`"}, "site1": {"platform": "v2026.1.1@`+aDigest+`"}, "site2": {}}`)
	root.WriteExecutable(t, "toolshed/contractor", `echo "$*" >> "`+logs+`/contractor"; exit "${CODE:-0}"`+"\n")
	root.Write(t, config.TemplateRel, `{"sites": {"site0": {}}}`)
	run := func(env ...string) error {
		t.Helper()
		_, _, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"GITHUB_REPOSITORY=O/r", "OP_SERVICE_ACCOUNT_TOKEN=the-token"}, env...)}, "bash", "scripts/tasks/converge/site.sh")
		return err
	}
	for _, c := range []struct {
		code  string
		fails bool
	}{{"0", false}, {"2", true}, {"3", false}, {"4", true}, {"1", true}} {
		err := run("CODE=" + c.code)
		if (err != nil) != c.fails {
			t.Errorf("a converge that exited %s: the task failed=%v, and was to fail=%v", c.code, err != nil, c.fails)
		}
		if got := strings.TrimSpace(root.OwnText(t, "verdict/site0")); got != c.code {
			t.Errorf("a converge that exited %s recorded the verdict %q", c.code, got)
		}
	}
	if !strings.Contains(read("contractor"), "converge-site -site site0 -record-out as-built/site0 -behind-out behind/site0.json") {
		t.Errorf("the contractor was not asked to converge the config's only site:\n%s", read("contractor"))
	}
	if got := read("cosign"); !strings.HasPrefix(got, "ghcr.io/o/r-platform-release@"+aDigest+" no token\n") {
		t.Errorf("the release the site runs was to be checked before the converge, by a program not handed the vault's token: %q", got)
	}
	// Nothing was applied, and the verdict says that and not success.
	before := read("contractor")
	for name, env := range map[string][]string{"a release main did not sign": {"UNSIGNED=10"}, "a registry that is down": {"UNSIGNED=1"}, "a site pinned to nothing": {"SITE=site2"}} {
		site := "site0"
		if strings.HasPrefix(env[0], "SITE=") {
			site = env[0][len("SITE="):]
		}
		if err := run(env...); err == nil || read("contractor") != before || strings.TrimSpace(root.OwnText(t, "verdict/"+site)) != "2" {
			t.Errorf("%s: err=%v, the verdict is %q, and the contractor was to be left alone:\n%s", name, err, root.OwnText(t, "verdict/"+site), read("contractor"))
		}
	}
	root.Write(t, config.TemplateRel, `{"sites": {"site0": {}, "site1": {}}}`)
	if err := run(); err == nil {
		t.Error("with two sites and none named, a converge ran")
	}
	if err := run("SITE=site1"); err != nil || !strings.Contains(read("contractor"), "-site site1 ") {
		t.Errorf("the site named was not the one converged: %v\n%s", err, read("contractor"))
	}
}

// The verdict across every site of a failed converge says whether main can
// be returned exactly: only when no site applied anything. A site main moved
// past and a cluster not ready each say so instead; a site that left no verdict, or failed some other way, may have
// written something and is never returned automatically. The converge's own
// words from where it halted are carried, without their colours.
func TestAFailedConvergesVerdictSaysWhetherMainCanBeReturnedExactly(t *testing.T) {
	light(t)
	for _, c := range []struct {
		name     string
		verdicts map[string]string
		exact    string
		detail   []string
	}{
		{"every site failed before applying", map[string]string{"site0": "2", "site1": "0"}, "true", []string{"- site0: failed before anything was applied", "- site1: converged"}},
		{"main had moved on", map[string]string{"site0": "3", "site1": "2"}, "none", []string{"superseded"}},
		{"the cluster was not ready", map[string]string{"site0": "4", "site1": "0"}, "waiting", []string{"the cluster was not ready"}},
		{"a site that may have written", map[string]string{"site0": "1", "site1": "2"}, "false", []string{"- site0: failed with exit 1"}},
		{"a site that left no verdict", map[string]string{"site0": "2"}, "false", []string{"- site1: no verdict recorded"}},
	} {
		root := repository(t).CopyOf(t, "scripts/tasks/rollback/converge-plan.sh")
		for site, code := range c.verdicts {
			root.Write(t, "verdicts/"+site, code+"\n")
		}
		root.Write(t, "logs/converge-site0.log", "applying\n\x1b[31mHALTED:\x1b[0m the database is restarting\nnext line\n")
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + os.Getenv("PATH"), `SITES=["site0","site1"]`}},
			"bash", "scripts/tasks/rollback/converge-plan.sh")
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, errs)
		}
		said := string(out)
		if !strings.Contains(said, "exact="+c.exact+"\n") {
			t.Errorf("%s: said\n%s\nand was to say exact=%s", c.name, said, c.exact)
		}
		for _, want := range append(c.detail, "site0:\nHALTED: the database is restarting\nnext line") {
			if !strings.Contains(said, want) {
				t.Errorf("%s: does not say %q:\n%s", c.name, want, said)
			}
		}
	}
}

// returnFixture is a repository whose last merge changed a site's root and
// the estate's, and the gh that would publish its return, logging what it
// was asked and answering as GitHub would.
func returnFixture(t *testing.T, subject string, files map[string]string) (root *parsed.Tree, sha, logs string, path string) {
	t.Helper()
	root = repository(t).CopyOf(t, "scripts/tasks/rollback/converge.sh")
	root.Write(t, "management/a-root/a-fixture.tf", "before\n")
	root.Write(t, estateRoot+"/a-fixture.tf", "before\n")
	root.Write(t, "docs/a.md", "before\n")
	root.Commit(t, "feat: the base")
	for rel, body := range files {
		root.Write(t, rel, body)
	}
	root.Commit(t, subject)
	out, _, err := root.Invoke(parsed.Run{}, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	logs = t.TempDir()
	path = fakeTools(t, map[string]string{"gh": `echo "$*" >> "` + logs + `/gh"
case "$*" in
"pr list"*headRefName*) echo "${SOURCE:-}" ;;
"pr list"*number*) echo "${ORIGIN:-}" ;;
*git/trees*) echo "tree-$RANDOM" ;;
*git/commits*) echo the-commit ;;
*git/refs*) ;;
"pr create"*) echo https://example.test/pull/60 ;;
"pr comment"*) ;;
*) exit 1 ;;
esac
`})
	return root, strings.TrimSpace(string(out)), logs, path
}

// A converge that failed before it applied anything is answered by returning
// management/ to what the site last converged, and nothing else: not the
// estate's root, which no site's converge applies, and not the rest of the
// merge. Offered as a pull request, with the merge's own pull request told.
// A merge that changed nothing a site's converge applies, or was itself such
// a return, is left alone.
func TestAConvergeThatAppliedNothingReturnsOnlyManagement(t *testing.T) {
	light(t)
	run := func(root *parsed.Tree, path, sha string, env ...string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "SHA=" + sha, "REPO=o/r",
			"RUN_URL=https://example.test/run/1", "DETAIL=- site0: failed before anything was applied"}, env...)},
			"bash", "scripts/tasks/rollback/converge.sh")
		return string(out) + string(errs), err
	}
	rev := func(root *parsed.Tree, spec string) string {
		t.Helper()
		out, _, err := root.Invoke(parsed.Run{}, "git", "rev-parse", spec)
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		return strings.TrimSpace(string(out))
	}

	root, sha, logs, path := returnFixture(t, "feat: the change", map[string]string{
		"management/a-root/a-fixture.tf": "after\n", estateRoot + "/a-fixture.tf": "after\n", "docs/a.md": "after\n"})
	if out, err := run(root, path, sha, "ORIGIN=41"); err != nil {
		t.Fatalf("the return failed: %v\n%s", err, out)
	}
	gh, _ := os.ReadFile(filepath.Join(logs, "gh"))
	asked := string(gh)
	for _, want := range []string{
		"base_tree=" + rev(root, sha+"^{tree}") + " -f tree[][path]=management -f tree[][mode]=040000 -f tree[][type]=tree -f tree[][sha]=" + rev(root, sha+"^:management"),
		"tree[][path]=management/estate -f tree[][mode]=040000 -f tree[][type]=tree -f tree[][sha]=" + rev(root, sha+":management/estate"),
		"parents[]=" + sha,
		"ref=refs/heads/revert/converge-failed-" + sha[:8] + " -f sha=the-commit",
		"pr create --base main --head revert/converge-failed-" + sha[:8],
		"pr comment 41 --body",
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("gh was not asked %q:\n%s", want, asked)
		}
	}

	for name, c := range map[string]struct {
		subject string
		files   map[string]string
		env     []string
	}{
		"a change only to the estate":    {"feat: the estate", map[string]string{estateRoot + "/a-fixture.tf": "after\n"}, nil},
		"a change to nothing it applies": {"docs: words", map[string]string{"docs/a.md": "after\n"}, nil},
		"a return that failed itself":    {"revert: the converge for 0123abcd failed before it applied anything", map[string]string{"management/a-root/a-fixture.tf": "after\n"}, nil},
		"a merge from a return's branch": {"feat: x", map[string]string{"management/a-root/a-fixture.tf": "after\n"}, []string{"SOURCE=revert/converge-failed-0123abcd"}},
	} {
		root, sha, logs, path := returnFixture(t, c.subject, c.files)
		if out, err := run(root, path, sha, c.env...); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
		if gh, _ := os.ReadFile(filepath.Join(logs, "gh")); strings.Contains(string(gh), "git/") || strings.Contains(string(gh), "pr create") {
			t.Errorf("%s was returned:\n%s", name, gh)
		}
	}
}

// What cannot be returned exactly is reported as an issue that says which
// case it is and what to do: a cluster not at rest, and a converge that may have applied something, which is the
// first to read. A converge returned exactly, or superseded, opens none.
func TestAConvergeThatCannotBeReturnedOpensTheIssueItsVerdictNames(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/report/converge.sh")
	for exact, want := range map[string]string{
		"waiting": "A converge gave up waiting for the cluster, and applied nothing (0123abcd)\n--label\nseverity:high,reach:delivery,priority:P2,epoch:01",
		"false":   "A converge failed after it may have applied something (0123abcd)\n--label\nseverity:high,reach:site,priority:P1,epoch:01",
		"true":    "",
		"none":    "",
	} {
		logs, read := toolLog(t)
		path := fakeTools(t, map[string]string{"gh": `printf '%s\n' "$@" >> "` + logs + `/gh"`})
		if out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "EXACT=" + exact, "SHA=0123abcdef",
			"RUN_URL=https://example.test/run/1", "DETAIL=- site0: converged", "WHY=HALTED: words"}}, "bash", "scripts/tasks/report/converge.sh"); err != nil {
			t.Fatalf("%s: %v\n%s%s", exact, err, out, errs)
		}
		got := read("gh")
		if want == "" && got != "" || want != "" && (!strings.Contains(got, "issue\ncreate\n--title\n"+want) || !strings.Contains(got, "https://example.test/run/1")) {
			t.Errorf("EXACT=%s: gh was asked\n%s\nand was to open %q", exact, got, want)
		}
	}
}
