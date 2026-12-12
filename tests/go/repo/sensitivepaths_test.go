package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"homelab/contractor/config"
	"homelab/tests/parsed"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The sensitive-path list is a rule, so it is checked like one.
//
// A tripwire that names a directory which no longer exists does not fail. It
// simply stops matching, and the pull request that renames the directory is
// also the pull request that silently disarms the alarm covering it. That is
// the failure this file catches, and it is the same shape as every other rule
// in this package: a check on the repository's own files, because nothing else
// in the pipeline has an opinion about it.

type sensitiveEntry = parsed.SensitiveEntry

func loadSensitivePaths(t *testing.T) (*parsed.Tree, []sensitiveEntry) {
	t.Helper()
	tree := repository(t)
	entries := tree.SensitivePathList(t)
	if len(entries) < 5 {
		t.Fatalf("only %d paths declared; this is reading the wrong file or the list was gutted", len(entries))
	}
	return tree, entries
}

// sensor runs the script CI runs, from the tree being judged, in a
// directory - a fixture repository the test made, or the tree itself when
// it is "" - with the changed files on its standard input.
func sensor(t *testing.T, in string, env []string, changed string) (stdout, stderr string, err error) {
	t.Helper()
	out, errs, err := repository(t).Invoke(parsed.Run{In: in, Env: env, Stdin: changed}, "bash", parsed.Here(".github/scripts/sensitive-paths.sh"))
	return string(out), string(errs), err
}

func TestEverySensitivePathExists(t *testing.T) {
	light(t)
	tree, entries := loadSensitivePaths(t)
	for _, e := range entries {
		if !tree.Exists(e.Path) {
			t.Errorf(`line %d: %s is declared sensitive but does not exist.

A tripwire pointed at a missing path does not fail - it stops matching, and
whoever renamed the path also disarmed the alarm on it without noticing.
Update this line in the same change that moved the file.`, e.Line, e.Path)
		}
	}
}

// Every entry has to say why, and say something. The reason is the whole
// payload: a banner reading "this is sensitive" is noise, while one reading
// "probe.go returns a Status and never the value it read" is a reviewer being
// told what to look for.
func TestEverySensitivePathExplainsItself(t *testing.T) {
	light(t)
	_, entries := loadSensitivePaths(t)
	for _, e := range entries {
		if e.Why == "" {
			t.Errorf("line %d: %s is declared sensitive with no reason given", e.Line, e.Path)
			continue
		}
		if len(e.Why) < 40 {
			t.Errorf(`line %d: %s has a reason too short to be useful: %q

Name the property that breaks, not the fact that one exists.`, e.Line, e.Path, e.Why)
		}
	}
}

// The building code must all be covered. Adding a rule to this package without
// covering it here would leave the newest guard as the least protected one.
func TestTheCodeLawsAreCoveredBySensitivePaths(t *testing.T) {
	light(t)
	tree, entries := loadSensitivePaths(t)

	covered := func(rel string) bool {
		for _, e := range entries {
			p := strings.TrimSuffix(e.Path, "/")
			if rel == p || strings.HasPrefix(rel, p+"/") {
				return true
			}
		}
		return false
	}

	// Discovered by reading the directory, not from a list, so a new guard
	// cannot be added without being covered.
	found := 0
	for _, rel := range tree.Files(t) {
		if filepath.Dir(rel) != guardsDir || !strings.HasSuffix(rel, "_test.go") {
			continue
		}
		found++
		if !covered(rel) {
			t.Errorf("%s is a building code but no sensitive path covers it", rel)
		}
	}
	if found < 3 {
		t.Fatalf("only %d guard tests found; this test is looking in the wrong place", found)
	}

	// The files existing rules name explicitly. If a rule guards a file, a
	// change to that file deserves the alarm.
	// The file that refuses a bad config, wherever it is: found by what it
	// declares, so a rule keeps covering it when it moves.
	invariants := declaring(t, declInvariants).File
	for _, rel := range []string{
		"scripts/details/onepassword/probe.go",
		config.TemplateRel,
		invariants,
	} {
		if !covered(rel) {
			t.Errorf("%s is named by a building code but no sensitive path covers it", rel)
		}
	}
}

// --- the script CI actually runs -------------------------------------------

// The shell script is the thing that fires the alarm, so it is tested rather
// than trusted. Testing the Go parser alone would prove the list is well
// formed while the script that reads it could still match nothing - and a
// tripwire that matches nothing fails silently, which is the whole class of
// bug this package exists for.
func runSensor(t *testing.T, changed string) (string, error) {
	t.Helper()
	// Given the list as it is, which is what the parser reads, so the two
	// readers are compared on the same file.
	out, errs, err := sensor(t, "", []string{"SENSITIVE_PATHS_FILE=" + parsed.Here(parsed.SensitivePaths)}, changed)
	if err != nil {
		t.Logf("stderr: %s", errs)
	}
	return out, err
}

func TestSensorTripsOnAGuardedPath(t *testing.T) {
	light(t)
	out, err := runSensor(t, "tests/go/repo/vaultcheck_test.go\nREADME.md\n")
	if err != nil {
		t.Fatalf("sensor failed: %v", err)
	}
	if !strings.Contains(out, "tripped=true") {
		t.Errorf("a change to a guard test must trip the alarm:\n%s", out)
	}
	// The reason is the payload - a report that names the file but not the
	// property tells a reviewer nothing they did not already see in the diff.
	if !strings.Contains(out, "green build") {
		t.Errorf("the report should carry the reason from the list:\n%s", out)
	}
}

func TestSensorIsQuietOnAnInnocuousChange(t *testing.T) {
	light(t)
	out, err := runSensor(t, "README.md\ndocs/ideas.md\n")
	if err != nil {
		t.Fatalf("sensor failed: %v", err)
	}
	if !strings.Contains(out, "tripped=false") {
		t.Errorf("an innocuous change must not trip the alarm:\n%s", out)
	}
}

// The match must be anchored. Unanchored, `vendor/tests/go/repo/x` trips the
// alarm for `tests/go/repo/` and every unrelated change starts crying wolf -
// which is how a tripwire becomes wallpaper and stops being read.
//
// The decoy is derived from the list rather than hardcoded. The first version
// of this test used a real path as innocuous filler, and the moment that path
// was added to the list the test failed for a reason that had nothing to do
// with anchoring.
func TestSensorDoesNotMatchAPathPrefixedElsewhere(t *testing.T) {
	light(t)
	_, entries := loadSensitivePaths(t)

	var decoys []string
	for _, e := range entries {
		if strings.HasSuffix(e.Path, "/") {
			decoys = append(decoys, "vendor/"+e.Path+"x.go")
		} else {
			decoys = append(decoys, "vendor/"+e.Path)
		}
	}
	if len(decoys) == 0 {
		t.Fatal("no directory entries to build a decoy from")
	}

	out, err := runSensor(t, strings.Join(decoys, "\n")+"\n")
	if err != nil {
		t.Fatalf("sensor failed: %v", err)
	}
	if !strings.Contains(out, "tripped=false") {
		t.Errorf("every declared path prefixed with vendor/ must be ignored:\n%s", out)
	}
}

// An entry without a trailing slash names one file, not a prefix.
func TestSensorFileEntryMatchesOnlyItself(t *testing.T) {
	light(t)
	hit, err := runSensor(t, "config/management.tpl.json\n")
	if err != nil {
		t.Fatalf("sensor failed: %v", err)
	}
	if !strings.Contains(hit, "tripped=true") {
		t.Errorf("the exact file must trip:\n%s", hit)
	}

	miss, err := runSensor(t, "config/management.tpl.json.bak\n")
	if err != nil {
		t.Fatalf("sensor failed: %v", err)
	}
	if !strings.Contains(miss, "tripped=false") {
		t.Errorf("a longer name must not trip:\n%s", miss)
	}
}

// The Go parser above and the shell script are two readers of one file. They
// have to agree about which paths exist, or the list means one thing to the
// test and another to CI.
func TestSensorAndParserAgreeOnEveryPath(t *testing.T) {
	heavy(t, "runs the shell sensor once per listed path, seconds")
	_, entries := loadSensitivePaths(t)
	for _, e := range entries {
		probe := e.Path
		if strings.HasSuffix(probe, "/") {
			probe += "probe-file"
		}
		out, err := runSensor(t, probe+"\n")
		if err != nil {
			t.Fatalf("sensor failed for %s: %v", e.Path, err)
		}
		if !strings.Contains(out, "tripped=true") {
			t.Errorf("the parser accepts %q but the script does not match %q", e.Path, probe)
		}
	}
}

// A proof cannot be removed from the mutation ledger without the change
// saying so.
//
// The ledger was one list with a count at its head, and a change that took
// an entry away without lowering the count failed. The count went because
// every change adding a guard raised it and so conflicted with every other.
// What it gave is kept here, by the check that already reads what a change
// touched: a proof that is gone, and that no commit of the change names in a
// Removes-proof trailer with a reason, stops the check. Without this, a proof
// that is one of two for its guard could be deleted and nothing would fail.
//
// The reason travels in the commit that removes the proof, not in a list
// kept beside the ledger, which only grew and was read once (#814).
func TestAProofCannotBeRemovedWithoutSayingSo(t *testing.T) {
	light(t)
	site := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = site
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(site, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	git("config", "user.name", "whoever opened the piece")
	git("config", "user.email", "piece@example.invalid")
	const gone = ledgerEntries + "/WasProved.9.yml"
	write("list", "docs/  # nothing here is touched\n")
	write(ledgerEntries+"/StillHere.1.yml", "guard: StillHere\n")
	write(gone, "guard: WasProved\n")
	git("add", ".")
	git("commit", "-qm", "where the piece leaves main")
	base := git("rev-parse", "HEAD")

	// The piece, once for each way of saying it: each run starts from main.
	run := func(message string, files ...string) (string, error) {
		t.Helper()
		git("checkout", "-q", "-B", "piece", base)
		for _, f := range files {
			write(f, "changed\n")
		}
		if err := os.Remove(filepath.Join(site, filepath.FromSlash(gone))); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if message == "" {
			write(gone, "guard: WasProved\n")
		}
		git("add", "-A")
		git("commit", "-q", "--allow-empty", "-m", "the piece\n\n"+message)
		head := git("rev-parse", "HEAD")
		_, said, err := sensor(t, site, []string{"SENSITIVE_PATHS_FILE=" + filepath.Join(site, "list"), "BASE=" + base, "HEAD=" + head},
			git("diff", "--name-only", base+"..."+head)+"\n")
		return said, err
	}

	if said, err := run("", ledgerEntries+"/StillHere.1.yml", "README.md"); err != nil {
		t.Errorf("a change to a proof that is still there was refused: %v\n%s", err, said)
	}
	said, err := run("Nothing said about it.")
	if err == nil || !strings.Contains(said, gone) {
		t.Errorf("a proof was removed and the change was not refused, or what was removed was not named: %v\n%s", err, said)
	}
	if said, err := run("Removes-proof: WasProved.9.yml: the guard it proved was removed with the thing it guarded"); err != nil {
		t.Errorf("a removal named with its reason in a trailer was refused: %v\n%s", err, said)
	}
	if _, err := run("Removes-proof: WasProved.9.yml:"); err == nil {
		t.Error("a removal named with no reason was let through, which is a line anybody can add")
	}
	if _, err := run("Removes-proof: AnotherWasProved.9.yml: it names a different proof"); err == nil {
		t.Error("a removal was let through on the strength of a trailer naming some other proof")
	}
	// And with no commits to read, nothing can say it.
	_, said, err = sensor(t, site, []string{"SENSITIVE_PATHS_FILE=" + filepath.Join(site, "list")}, gone+"\n")
	if err == nil {
		t.Errorf("a removal was let through with no commits to read its reason from:\n%s", said)
	}
}

// A branch that main has moved on from is judged by what it changed, and not
// by what main gained while it was open.
//
// Between the base and the head, everything main gained since reads as
// something the branch took away. A proof main added looked removed, and
// the change was refused for it; a sensitive file main touched looked
// touched, and the conversation opened for it was anchored to a file the
// pull request did not hold, which GitHub refused on every attempt (#692).
func TestABranchBehindMainIsJudgedByItsOwnChanges(t *testing.T) {
	light(t)
	site := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = site
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(site, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "commit.gpgsign", "false")
	git("config", "user.name", "whoever opened the piece")
	git("config", "user.email", "piece@example.invalid")
	write("list", "guarded/  # what breaks if this is wrong\n")
	write("guarded/kept", "as it was\n")
	write("notes", "as they were\n")
	git("add", ".")
	git("commit", "-qm", "where the branch leaves main")

	git("checkout", "-q", "-b", "piece")
	write("notes", "the piece's own change\n")
	git("commit", "-qam", "the piece")
	head := git("rev-parse", "HEAD")

	git("checkout", "-q", "main")
	write("guarded/kept", "changed on main since\n")
	write(ledgerEntries+"/AddedOnMain.1.yml", "guard: AddedOnMain\n")
	git("add", ".")
	git("commit", "-qm", "main moves on")
	base := git("rev-parse", "HEAD")
	git("checkout", "-q", "piece")

	// What the caller hands over: every file that differs between the two.
	out, said, err := sensor(t, site, []string{"SENSITIVE_PATHS_FILE=" + filepath.Join(site, "list"), "BASE=" + base, "HEAD=" + head},
		git("diff", "--name-only", base, head)+"\n")
	if err != nil {
		t.Fatalf("a branch main has moved on from was refused for what main gained: %v\n%s", err, said)
	}
	if !strings.Contains(out, "tripped=false") {
		t.Errorf("a branch that touched nothing sensitive tripped the alarm for what main touched:\n%s", out)
	}
}

// The gate, run whole: task review:sensitive-paths as shipped, in a fixture
// repository with a sensitive path of its own, the real sensor reading it,
// and `go` and `gh` stood in by programs that say what they were asked. What
// the gate does is what it hands the estate's programs, in order: the
// standing order first; the acknowledgement asked for only when the tripwire
// fires, keyed to a digest of the sensitive files alone; the keys a change
// hands out worked out on every change, and asked about under a topic of
// their own only when there are some. A refusal from any of them fails the
// gate, and the gate never touches a label.
//
// These were properties of the workflow's steps - which step ran, under what
// condition, handed what - read by five configuration rules. The steps are
// one task now (epoch 16, decision 18), so they are asked of what it does.

const gateStandIns = `echo "$(basename "$0") $*" >> "$ASKED"
case "$*" in
  *"scripts/superintendent . enforce-standing-order"*) exit "${FAKE_ORDER:-0}" ;;
  *"scripts/security . challenge-keys"*) printf '%s\n' "$FAKE_KEYS" ;;
  *"scripts/attestation ."*) exit "${FAKE_ATTEST:-0}" ;;
esac`

type gateRun struct {
	ok           bool
	asked        []string
	logs         string
	base, head   string
	sensitiveSum string // the digest of the sensitive files' diff alone
	wholeSum     string // the digest of the whole diff
}

// runSensitiveGate runs the gate over a change to the files given, from a base that
// holds both a sensitive file and an ordinary one.
func runSensitiveGate(t *testing.T, changes map[string]string, env ...string) gateRun {
	t.Helper()
	root := repository(t).CopyOf(t, ".github/scripts/sensitive-paths.sh")
	root.Write(t, ".github/sensitive-paths", "guarded/   # What the fixture guards.\n")
	root.Write(t, "guarded/a.txt", "one\n")
	root.Write(t, "other/b.txt", "one\n")
	root.Commit(t, "base")
	for rel, body := range changes {
		root.Write(t, rel, body)
	}
	root.Commit(t, "head")
	rev := func(args ...string) string {
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	sum := func(args ...string) string {
		out := rev(append([]string{"diff", "HEAD~1...HEAD", "--"}, args...)...) + "\n"
		if out == "\n" {
			out = ""
		}
		h := sha256.Sum256([]byte(out))
		return hex.EncodeToString(h[:])[:12]
	}
	run := gateRun{base: rev("rev-parse", "HEAD~1"), head: rev("rev-parse", "HEAD")}
	run.sensitiveSum, run.wholeSum = sum("guarded/a.txt"), sum()

	asked := filepath.Join(t.TempDir(), "asked")
	path := fakeTools(t, map[string]string{"go": gateStandIns, "gh": gateStandIns})
	scratch := t.TempDir()
	stdout, stderr, err := root.Invoke(parsed.Run{Bare: true, Env: append(env,
		"PATH="+path, "HOME="+scratch, "ASKED="+asked,
		"BASE="+run.base, "HEAD="+run.head, "PR=7", "REPO=example/homelab",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")},
		"bash", "-c", taskScript(t, "review/sensitive-paths.sh"))
	run.ok = err == nil
	run.logs = string(stdout) + string(stderr)
	said, _ := os.ReadFile(asked)
	for _, line := range strings.Split(strings.TrimSpace(string(said)), "\n") {
		if line != "" {
			run.asked = append(run.asked, line)
		}
	}
	return run
}

// asking is each call of the gate's that line names, by what it contains.
func (g gateRun) asking(words string) []string {
	var out []string
	for _, line := range g.asked {
		if strings.Contains(line, words) {
			out = append(out, line)
		}
	}
	return out
}

const keysAsked = "asked=true\ndigest=k3ys\nanchor=scripts/x.go\nreport<<END\na key\nEND"

func TestTheGateAsksAboutWhatAChangeTouchesAndHandsOut(t *testing.T) {
	light(t)
	sensitive := map[string]string{"guarded/a.txt": "two\n", "other/b.txt": "two\n"}
	ordinary := map[string]string{"other/b.txt": "two\n"}

	t.Run("a sensitive change is acknowledged against its own diff", func(t *testing.T) {
		g := runSensitiveGate(t, sensitive, "FAKE_KEYS=asked=false")
		if !g.ok {
			t.Fatalf("the gate failed:\n%s", g.logs)
		}
		if len(g.asked) == 0 || !strings.Contains(g.asked[0], "enforce-standing-order -base "+g.base+" -head "+g.head) {
			t.Errorf("the standing order is not what the gate asks first, of the change's base and head: %q", g.asked)
		}
		convo := g.asking("scripts/attestation .")
		if len(convo) != 1 || strings.Contains(convo[0], "-topic") {
			t.Fatalf("a sensitive change opens one conversation of no topic of its own; the gate asked %q", convo)
		}
		for _, want := range []string{"-digest " + g.sensitiveSum + " ", "-anchor guarded/a.txt ", "-head " + g.head + " ", "-pr 7 "} {
			if !strings.Contains(convo[0]+" ", want) {
				t.Errorf("the acknowledgement is not asked with %q: %s", want, convo[0])
			}
		}
		if g.sensitiveSum == g.wholeSum || strings.Contains(convo[0], g.wholeSum) {
			t.Errorf("the acknowledgement is keyed to the whole diff, not to the sensitive files' part of it: %s", convo[0])
		}
		if len(g.asking("challenge-keys -base "+g.base+" -head "+g.head)) != 1 {
			t.Errorf("the keys the change hands out were not worked out from its base and head: %q", g.asked)
		}
	})

	t.Run("an ordinary change asks nobody", func(t *testing.T) {
		g := runSensitiveGate(t, ordinary, "FAKE_KEYS=asked=false")
		if !g.ok {
			t.Fatalf("the gate failed:\n%s", g.logs)
		}
		if convo := g.asking("scripts/attestation ."); len(convo) != 0 {
			t.Errorf("a change that touches no sensitive path opened a conversation: %q", convo)
		}
		if len(g.asking("scripts/security . challenge-keys")) != 1 {
			t.Errorf("the keys a change hands out are worked out on every change, and this one's were not: %q", g.asked)
		}
	})

	t.Run("a key handed out is asked about in its own conversation", func(t *testing.T) {
		g := runSensitiveGate(t, ordinary, "FAKE_KEYS="+keysAsked)
		if !g.ok {
			t.Fatalf("the gate failed:\n%s", g.logs)
		}
		convo := g.asking("scripts/attestation .")
		if len(convo) != 1 || !strings.Contains(convo[0], "-topic keys") {
			t.Fatalf("a key handed out opens one conversation under its own topic; the gate asked %q", convo)
		}
		for _, want := range []string{"-digest k3ys ", "-anchor scripts/x.go "} {
			if !strings.Contains(convo[0]+" ", want) {
				t.Errorf("the keys' conversation is not asked with %q: %s", want, convo[0])
			}
		}
	})

	t.Run("both, as two conversations", func(t *testing.T) {
		g := runSensitiveGate(t, sensitive, "FAKE_KEYS="+keysAsked)
		if convo := g.asking("scripts/attestation ."); len(convo) != 2 || len(g.asking("-topic keys")) != 1 {
			t.Errorf("a sensitive change that hands out a key opens two conversations, one of them about keys: %q", convo)
		}
	})

	t.Run("a refusal fails the gate", func(t *testing.T) {
		for name, env := range map[string][]string{
			"the standing order":  {"FAKE_ORDER=1", "FAKE_KEYS=asked=false"},
			"the acknowledgement": {"FAKE_ATTEST=1", "FAKE_KEYS=asked=false"},
		} {
			if g := runSensitiveGate(t, sensitive, env...); g.ok {
				t.Errorf("%s refused and the gate passed: %q", name, g.asked)
			}
		}
		if g := runSensitiveGate(t, sensitive, "FAKE_ORDER=1", "FAKE_KEYS=asked=false"); len(g.asking("scripts/attestation .")) != 0 {
			t.Errorf("a change beyond the standing order was asked about all the same: %q", g.asked)
		}
	})

	t.Run("no label is touched", func(t *testing.T) {
		g := runSensitiveGate(t, sensitive, "FAKE_KEYS="+keysAsked)
		for _, line := range g.asked {
			if strings.Contains(line, "label") {
				t.Errorf("the gate touches a label: %s. The acknowledgement is a conversation; a label beside it is a second, weaker gate", line)
			}
		}
	})
}
