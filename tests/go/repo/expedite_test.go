package repo

import (
	"encoding/base64"
	"encoding/json"
	"homelab/tests/parsed"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/details/applications"
)

// The expediter keeps each application on the build its supplier publishes,
// and its pull requests are merged without a review. Its jobs run tasks
// whose scripts are in scripts/tasks/update, and they are run here as
// shipped - executed against stand-ins for Steam and GitHub - because what
// they write is what the standing order then has to judge, and a step nobody
// ran is a pull request nobody has seen the shape of.
//
// Against applications written here: the workflow knows none by name, so what
// is proved has to hold for any.
// expediteFixture is a repository with two applications that declare an
// upstream and one that does not.
func expediteFixture(t *testing.T) *parsed.Tree {
	t.Helper()
	root := repository(t).CopyOf(t, "scripts/retry.sh")
	for rel, body := range map[string]string{
		applications.Dir + "/alpha/" + applications.Declaration: `{"upstream": {"kind": "steam", "app": "111", "news": "112", "pin": "ALPHA_BUILD_VERSION"}}`,
		applications.Dir + "/alpha/" + applications.Pins:        "# what alpha is built from\nALPHA_TOOL_VERSION=1.0\nALPHA_BUILD_VERSION=500\n",
		applications.Dir + "/zeta/" + applications.Declaration:  `{"upstream": {"kind": "steam", "app": "221", "news": "222", "pin": "ZETA_SERVER_BUILD"}}`,
		applications.Dir + "/zeta/" + applications.Pins:         "ZETA_SERVER_BUILD=700\n",
		applications.Dir + "/quiet/" + applications.Declaration: `{}`,
	} {
		root.Write(t, rel, body)
	}
	return root
}

// The list every job works through, as procurement would print it for the
// fixture.
const expediteUpstreams = `[{"name":"alpha","app":"111","news":"112","pin":"ALPHA_BUILD_VERSION","pins":"` + applications.Dir + `/alpha/` + applications.Pins + `"},` +
	`{"name":"zeta","app":"221","news":"222","pin":"ZETA_SERVER_BUILD","pins":"` + applications.Dir + `/zeta/` + applications.Pins + `"}]`

func runExpediteStep(t *testing.T, step string, dir *parsed.Tree, path string, env []string) (ok bool, outputs map[string]string, summary, logs string) {
	t.Helper()
	scratch := t.TempDir()
	run := parsed.Run{Bare: true, Env: append(env, "PATH="+path, "HOME="+scratch, "RUNNER_TEMP="+scratch,
		"REPO=example/homelab", "GITHUB_OUTPUT="+filepath.Join(scratch, "output"), "GITHUB_STEP_SUMMARY="+filepath.Join(scratch, "summary"),
		"FIXTURE_ROOT="+parsed.Here("."))}
	stdout, stderr, err := dir.Invoke(run, "bash", "-eo", "pipefail", "-c", taskScript(t, step))
	out := append(stdout, stderr...)
	outputs = map[string]string{}
	written, _ := os.ReadFile(filepath.Join(scratch, "output"))
	for _, line := range strings.Split(string(written), "\n") {
		if k, v, found := strings.Cut(line, "="); found {
			outputs[k] = v
		}
	}
	said, _ := os.ReadFile(filepath.Join(scratch, "summary"))
	return err == nil, outputs, string(said), string(out)
}

// What the workflow works through is what procurement lists: task
// update:check is run as shipped, in the repository - dispatched, so it asks
// no doorbell - and has to hand the later jobs one entry for
// every application that declares an upstream - each with the five things
// those jobs read from it - and an empty list when none does.
func TestTheExpediterListsWhatDeclaresAnUpstream(t *testing.T) {
	heavy(t, "runs procurement's verb through go run")
	tree := repository(t)
	scratch := t.TempDir()
	run := parsed.Run{Env: []string{"DISPATCHED=true", "GITHUB_OUTPUT=" + filepath.Join(scratch, "output"), "GITHUB_STEP_SUMMARY=" + filepath.Join(scratch, "summary")}}
	if out, errs, err := tree.Invoke(run, "bash", parsed.Here("scripts/tasks/update/check.sh")); err != nil {
		t.Fatalf("the step failed: %v\n%s%s", err, out, errs)
	}
	written, err := os.ReadFile(filepath.Join(scratch, "output"))
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	found := false
	for _, line := range strings.Split(string(written), "\n") {
		if v, ok := strings.CutPrefix(line, "upstreams="); ok {
			raw, found = v, true
		}
	}
	if !found {
		t.Fatalf("the step wrote no upstreams output: %q", written)
	}
	var listed []map[string]string
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatalf("the step's upstreams are not a JSON list (%v): %s", err, raw)
	}
	apps := tree.Applications(t)
	want := map[string]applications.Application{}
	for _, a := range apps {
		if a.Upstream != nil {
			want[a.Name] = a
		}
	}
	if len(listed) != len(want) {
		t.Errorf("%d application(s) declare an upstream and the step lists %d: %s", len(want), len(listed), raw)
	}
	for _, u := range listed {
		a, declared := want[u["name"]]
		if !declared {
			t.Errorf("the step lists %q, which declares no upstream", u["name"])
			continue
		}
		if len(u) != 5 || u["app"] != a.Upstream.App || u["news"] != a.Upstream.News || u["pin"] != a.Upstream.Pin || u["pins"] != a.PinsFile() {
			t.Errorf("%s is listed as %v, and it declares %+v with its pins in %s", a.Name, u, *a.Upstream, a.PinsFile())
		}
	}
	// And the list these tests hand the later steps is the same shape.
	var fixture []map[string]string
	if err := json.Unmarshal([]byte(expediteUpstreams), &fixture); err != nil || len(fixture) != 2 || len(fixture[0]) != 5 {
		t.Fatalf("the fixture's list is not two entries of five fields each: %v", err)
	}
	for _, field := range []string{"name", "app", "news", "pin", "pins"} {
		if fixture[0][field] == "" {
			t.Errorf("the fixture's entries have no %s, which the steps read", field)
		}
	}
}

// The doorbell is asked once per application, about the appid that
// application declares, and any of them ringing is a reason to look. The
// daily pass does not ask it at all, and an estate with nothing to expedite
// looks at nothing.
func TestTheDoorbellIsRungForEachApplication(t *testing.T) {
	light(t)
	// A `go` that answers for procurement: the upstreams it lists, whether
	// this is the daily pass, and its check, where the announcements of one
	// appid are fresh and every other's are not; and it records what its
	// check was asked.
	doorbell := func(t *testing.T, ringing string) (string, string) {
		asked := filepath.Join(t.TempDir(), "asked")
		return fakeTools(t, map[string]string{"go": `case "$*" in
  *" expedite-upstreams"*) printf '%s\n' "$FAKE_UPSTREAMS"; exit 0 ;;
  *" expedite-release-due "*) [ "$FAKE_DAILY" = true ] && echo due || echo not-due; exit 0 ;;
esac
echo "$*" >> "` + asked + `"
case "$*" in
  *"expedite-check -appid ` + ringing + ` "*) echo look ;;
  *"expedite-check -appid "*) echo idle ;;
  *) echo "fake go: unexpected $*" >&2; exit 64 ;;
esac`}), asked
	}
	for name, c := range map[string]struct {
		upstreams, ringing, authoritative string
		wantLook                          string
		wantAsked                         []string
	}{
		"nothing published":              {expediteUpstreams, "none", "false", "false", []string{"-appid 112 ", "-appid 222 "}},
		"the first application's rings":  {expediteUpstreams, "112", "false", "true", []string{"-appid 112 ", "-appid 222 "}},
		"the second application's rings": {expediteUpstreams, "222", "false", "true", []string{"-appid 112 ", "-appid 222 "}},
		"the daily pass":                 {expediteUpstreams, "none", "true", "true", nil},
		"nothing to expedite":            {"[]", "112", "false", "false", nil},
		"nothing to expedite, daily":     {"[]", "112", "true", "false", nil},
	} {
		t.Run(name, func(t *testing.T) {
			path, asked := doorbell(t, c.ringing)
			root := parsed.Empty(t)
			root.Write(t, config.TemplateRel, `{"sites": {"site0": {"timezone": "UTC"}}}`)
			ok, outputs, _, logs := runExpediteStep(t, "update/check.sh", root, path,
				[]string{"FAKE_UPSTREAMS=" + c.upstreams, "FAKE_DAILY=" + c.authoritative})
			if !ok {
				t.Fatalf("the step failed:\n%s", logs)
			}
			if outputs["look"] != c.wantLook {
				t.Errorf("look=%q, want %q", outputs["look"], c.wantLook)
			}
			said, _ := os.ReadFile(asked)
			for _, want := range c.wantAsked {
				if !strings.Contains(string(said), want) {
					t.Errorf("the doorbell was not asked about %q:\n%s", want, said)
				}
			}
			if c.wantAsked == nil && len(said) != 0 {
				t.Errorf("the doorbell was asked, and this pass does not ask it:\n%s", said)
			}
		})
	}
}

// steam is a SteamCMD that reports a public build for each appid, and the
// tools the step uses to install it.
func steam(t *testing.T, builds map[string]string) string {
	t.Helper()
	var cases strings.Builder
	for app, build := range builds {
		cases.WriteString(`  *"+app_info_print ` + app + ` "*) printf '%s\n' '"branches"' '{' '"public"' '{' '"buildid" "` + build + `"' '}' '}' ;;` + "\n")
	}
	steamcmd := "#!/bin/bash\ncase \"$* \" in\n" + cases.String() + "  *) : ;;\nesac\n"
	script := filepath.Join(t.TempDir(), "steamcmd.sh")
	if err := os.WriteFile(script, []byte(steamcmd), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeTools(t, map[string]string{
		"sudo": `exit 0`,
		"curl": `exit 0`,
		// Unpacking the download puts SteamCMD where the step looks for it.
		"tar": `dir=""; while [ $# -gt 0 ]; do if [ "$1" = "-C" ]; then dir="$2"; fi; shift; done
cp "` + script + `" "$dir/steamcmd.sh"`,
		"sleep": `exit 0`,
	})
}

// SteamCMD is asked about each application's own appid, and a delivery is
// taken for exactly those whose public build is not the one their own pins
// file records - each carrying the line to move and the file it is in.
func TestADeliveryIsTakenForEachApplicationWhoseBuildMoved(t *testing.T) {
	light(t)
	root := expediteFixture(t)
	ok, outputs, summary, logs := runExpediteStep(t, "update/plan.sh", root,
		steam(t, map[string]string{"111": "500", "221": "701"}), []string{"UPSTREAMS=" + expediteUpstreams})
	if !ok {
		t.Fatalf("the step failed:\n%s", logs)
	}
	var deliveries []map[string]string
	if err := json.Unmarshal([]byte(outputs["deliveries"]), &deliveries); err != nil {
		t.Fatalf("the step's deliveries are not JSON (%v): %q", err, outputs["deliveries"])
	}
	if outputs["deliver"] != "true" || len(deliveries) != 1 {
		t.Fatalf("one application's build moved, and the step reports deliver=%s with %v\n%s", outputs["deliver"], deliveries, summary)
	}
	d := deliveries[0]
	if d["name"] != "zeta" || d["build"] != "701" || d["recorded"] != "700" || d["pin"] != "ZETA_SERVER_BUILD" || d["pins"] != applications.Dir+"/zeta/"+applications.Pins {
		t.Errorf("the delivery is %v", d)
	}

	// Nothing moved: nothing to deliver, and that is not a failure.
	ok, outputs, _, logs = runExpediteStep(t, "update/plan.sh", root,
		steam(t, map[string]string{"111": "500", "221": "700"}), []string{"UPSTREAMS=" + expediteUpstreams})
	if !ok || outputs["deliver"] != "false" || outputs["deliveries"] != "[]" {
		t.Errorf("with every build as recorded: ok=%v, %v\n%s", ok, outputs, logs)
	}

	// Steam reporting no build for one of them is not "nothing to do".
	ok, outputs, _, logs = runExpediteStep(t, "update/plan.sh", root,
		steam(t, map[string]string{"111": "500"}), []string{"UPSTREAMS=" + expediteUpstreams})
	if ok || outputs["deliver"] != "" || !strings.Contains(logs, "no public build for app 221") {
		t.Errorf("with no build reported for one application: ok=%v, %v\n%s", ok, outputs, logs)
	}
}

// submitted is a GitHub that serves the fixture's files and records the one
// commit the step makes.
func submitted(t *testing.T) (path, dir string) {
	t.Helper()
	dir = t.TempDir()
	return fakeTools(t, map[string]string{"gh": `fake="` + dir + `"
echo "$*" >> "$fake/calls"
case "$1 $2" in
  "pr list") ;;
  "api repos/example/homelab/git/ref/heads/main") echo mainsha ;;
  "api repos/example/homelab/git/commits/mainsha") echo treesha ;;
  "api repos/example/homelab/contents/"*)
    path="${2#repos/example/homelab/contents/}"
    base64 -w0 "$FIXTURE_ROOT/${path%%\?*}" ;;
  "api repos/example/homelab/git/blobs")
    for a in "$@"; do case "$a" in content=*) printf '%s' "${a#content=}" >> "$fake/blobs"; echo >> "$fake/blobs" ;; esac; done
    echo blobsha ;;
  "api repos/example/homelab/git/trees") echo "$*" >> "$fake/trees"; echo newtree ;;
  "api repos/example/homelab/git/commits") echo "$*" >> "$fake/commits"; echo commitsha ;;
  "api repos/example/homelab/git/refs") echo "$*" >> "$fake/refs" ;;
  "pr create") echo "$*" >> "$fake/opened"; echo https://example.invalid/pull/9 ;;
  *) echo "fake gh: unexpected $*" >&2; exit 64 ;;
esac`}), dir
}

// What the expediter submits is what its standing order covers and nothing
// else: one file, the application's own pins, with the one line the
// application declared moved to the new build and every other line as it
// was - on a branch and under a title that name the application.
func TestTheExpediterSubmitsTheDeclaredPinAndNothingElse(t *testing.T) {
	light(t)
	root := expediteFixture(t)
	path, fake := submitted(t)
	pins := applications.Dir + "/alpha/" + applications.Pins
	delivery := `[{"name":"alpha","app":"111","news":"112","pin":"ALPHA_BUILD_VERSION","pins":"` + pins + `","build":"501","recorded":"500"}]`
	ok, _, summary, logs := runExpediteStep(t, "update/submit.sh", root, path,
		[]string{"GH_TOKEN=x", "DELIVERIES=" + delivery, "RUN_URL=https://example.invalid/run"})
	if !ok {
		t.Fatalf("the step failed:\n%s", logs)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(fake, name))
		if err != nil {
			return ""
		}
		return string(b)
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(read("blobs")))
	if err != nil {
		t.Fatalf("what was committed is not one base64 file (%v): %q", err, read("blobs"))
	}
	if string(blob) != "# what alpha is built from\nALPHA_TOOL_VERSION=1.0\nALPHA_BUILD_VERSION=501\n" {
		t.Errorf("the pins file was submitted as:\n%s", blob)
	}
	if trees := read("trees"); strings.Count(trees, "tree[][path]=") != 1 || !strings.Contains(trees, "tree[][path]="+pins+" ") {
		t.Errorf("the commit changes more than the application's own pins file, or another file: %s", trees)
	}
	if refs := read("refs"); !strings.Contains(refs, "ref=refs/heads/expedite/alpha-501") {
		t.Errorf("the branch is not named for the application and the build: %s", refs)
	}
	opened := read("opened")
	if !strings.Contains(opened, "--title feat(alpha): take delivery of build 501") || !strings.Contains(opened, "--head expedite/alpha-501") {
		t.Errorf("the pull request is not one for this application and build: %s", opened)
	}
	if !regexp.MustCompile(`alpha: opened \S*9`).MatchString(summary) {
		t.Errorf("the run does not say what it opened: %q", summary)
	}

	// A pins file that has lost the line the application declares is a
	// failure, not an empty commit.
	root.Write(t, pins, "ALPHA_TOOL_VERSION=1.0\n")
	path, fake = submitted(t)
	ok, _, _, logs = runExpediteStep(t, "update/submit.sh", root, path,
		[]string{"GH_TOKEN=x", "DELIVERIES=" + delivery, "RUN_URL=https://example.invalid/run"})
	if _, err := os.Stat(filepath.Join(fake, "opened")); ok || err == nil || !strings.Contains(logs, "could not find the ALPHA_BUILD_VERSION line") {
		t.Errorf("with the declared line gone from the pins file: ok=%v\n%s", ok, logs)
	}
}

// The release window's merges are judged where they merge: task update:merge
// run as shipped, with gh, git and go stood in. A merge under the bypass
// skips review and required checks alike, so the commit judged must be the
// commit merged (--match-head-commit), and the standing order must judge it
// itself, against that head, before the merge - the Sensitive Paths check
// cannot bound a merge the bypass skips. One refused merges nothing; one
// somebody else opened is not merged under the order at all.
//
// This was a configuration rule over the workflow's steps; the steps are one
// task now (epoch 16, decision 18), so it is asked of what the task does.
const releaseStandIns = `echo "$(basename "$0") $*" >> "$ASKED"
case "$(basename "$0") $*" in
  "gh api repos/example/homelab/pulls?state=open"*expedite/*) echo "${FAKE_EXPEDITE:-}" ;;
  "gh api repos/example/homelab/pulls?state=open"*deliver/*) echo "${FAKE_DELIVER:-}" ;;
  "gh api repos/example/homelab/pulls/"*) echo "${FAKE_AUTHOR:-bot} head${2##*/} main" ;;
  "gh api repos/example/homelab/compare/"*) echo "base" ;;
  "gh pr view "*"mergeCommit"*) echo "merged" ;;
  "gh pr view "*) echo "a title" ;;
  "gh run list "*) echo "41" ;;
  "go run -C scripts/superintendent . enforce-standing-order "*) exit "${FAKE_ORDER:-0}" ;;
esac
exit 0`

func TestEveryBypassMergeIsJudgedWhereItMerges(t *testing.T) {
	light(t)
	release := func(t *testing.T, env ...string) (ok bool, asked []string, logs string) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "asked")
		path := fakeTools(t, map[string]string{"gh": releaseStandIns, "git": releaseStandIns, "go": releaseStandIns, "sleep": "exit 0"})
		ok, _, _, logs = runExpediteStep(t, "update/merge.sh", parsed.Empty(t), path,
			append(env, "ASKED="+file, "HOLDER=bot", "RUNS_TOKEN=x", "GH_TOKEN=x"))
		said, _ := os.ReadFile(file)
		for _, line := range strings.Split(strings.TrimSpace(string(said)), "\n") {
			if line != "" {
				asked = append(asked, line)
			}
		}
		return ok, asked, logs
	}
	// merges is each merge asked for, and whether the standing order had
	// judged its head, under the bypass, before it.
	merges := func(asked []string) (out []string, judged map[string]bool) {
		judged = map[string]bool{}
		heads := map[string]bool{}
		for _, line := range asked {
			if strings.HasPrefix(line, "go run -C scripts/superintendent . enforce-standing-order -bypass ") {
				if _, head, ok := strings.Cut(line, " -head "); ok {
					heads[strings.Fields(head)[0]] = true
				}
			}
			if strings.HasPrefix(line, "gh pr merge ") {
				out = append(out, line)
				if _, head, ok := strings.Cut(line, " --match-head-commit "); ok {
					judged[line] = heads[strings.Fields(head)[0]]
				}
			}
		}
		return out, judged
	}

	t.Run("each merge is of the commit the standing order judged", func(t *testing.T) {
		ok, asked, logs := release(t, "FAKE_EXPEDITE=11", "FAKE_DELIVER=21 22")
		if !ok {
			t.Fatalf("the window failed:\n%s", logs)
		}
		got, judged := merges(asked)
		if len(got) != 3 {
			t.Fatalf("the window merged %d pull requests, want the expedite and its two deliveries: %q", len(got), asked)
		}
		for _, line := range got {
			if !strings.Contains(line, " --admin ") {
				continue
			}
			if !strings.Contains(line, " --match-head-commit ") {
				t.Errorf("a merge under the bypass does not name the commit it merges: %s\n"+
					"A bypass skips review and required checks alike, so the commit judged must be the commit merged.", line)
				continue
			}
			if !judged[line] {
				t.Errorf("a merge under the bypass is of a head the standing order never judged under -bypass: %s\n"+
					"The Sensitive Paths check cannot bound this merge: the bypass skips it.", line)
			}
		}
	})

	t.Run("a refusal merges nothing", func(t *testing.T) {
		_, asked, _ := release(t, "FAKE_EXPEDITE=11", "FAKE_DELIVER=21", "FAKE_ORDER=1")
		if got, _ := merges(asked); len(got) != 0 {
			t.Errorf("the standing order refused and the window merged all the same: %q", got)
		}
	})

	t.Run("nothing somebody else opened is merged under the order", func(t *testing.T) {
		ok, asked, _ := release(t, "FAKE_EXPEDITE=11", "FAKE_AUTHOR=somebody")
		if ok {
			t.Error("a pull request somebody other than the holder opened was released")
		}
		if got, _ := merges(asked); len(got) != 0 {
			t.Errorf("a pull request somebody other than the holder opened was merged under the bypass: %q", got)
		}
	})
}

// The bypass belongs to the expediting duty, not to procurement.
//
// Procurement is one program with several duties. Expediting is the only one
// that holds elevated permission - its App may merge its own delivery without
// a review, bounded by `superintendent enforce-standing-order`. Delivering
// holds the same credential to open a pull request moving a release pin, and
// never merges one: the standing order refuses a delivery under -bypass.
// Ordering writes scripts/deliveries.lock and holds nothing; its output is
// committed through an ordinary review, and no workflow runs it.
//
// So the credential never runs a verb outside its duty, and a merge under the
// bypass - wherever it is written - names the commit it merges and is judged
// by the standing order in the job that merges it. The workflows holding the
// credential are found by the secret they read, and what each runs is read
// through its jobs' tasks: a job's work is one task (epoch 16, decision 18),
// so the verbs are in the taskfile and its scripts, not in the workflow. The
// task the release window runs is also run whole, by
// TestEveryBypassMergeIsJudgedWhereItMerges.
var (
	expediteSecret  = regexp.MustCompile(`secrets\.PROCUREMENT_BOT_[A-Z_]+`)
	procurementVerb = regexp.MustCompile(`^(?:go run -C scripts/procurement \.|\S*toolshed/procurement) ([a-z][a-z0-9-]*)`)
)

func TestOnlyTheExpediteDutyRunsUnderItsCredential(t *testing.T) {
	light(t)
	tree := repository(t)
	holders, expedites, bypasses := 0, 0, 0
	for _, rel := range tree.Files(t) {
		if path.Dir(rel) != ".github/workflows" || !strings.HasSuffix(rel, ".yml") {
			continue
		}
		workflow := path.Base(rel)
		var doc any
		tree.YAMLInto(t, rel, &doc)
		holds := false
		for _, s := range stringsIn(doc) {
			holds = holds || expediteSecret.MatchString(s)
		}
		if holds {
			holders++
		}
		for job, commands := range jobCommands(t, workflow) {
			judges := false
			var bypassMerges []string
			for _, c := range commands {
				line := strings.Join(c.Words, " ")
				if strings.HasPrefix(line, "go run -C scripts/superintendent . enforce-standing-order -bypass") {
					judges = true
				}
				if strings.HasPrefix(line, "gh pr merge ") && slices.Contains(c.Words, "--admin") {
					bypassMerges = append(bypassMerges, line)
					bypasses++
				}
				m := procurementVerb.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				verb := m[1]
				delivers := verb == "deliver" || strings.HasPrefix(verb, "deliver-")
				switch {
				case verb == "order":
					t.Errorf("%s/%s runs `procurement order`. Ordering writes scripts/deliveries.lock, which decides what every lane and workstation installs. It is run by a person and committed through review; no workflow orders, and above all not one that could hold the expedite credential.", workflow, job)
				case delivers && !holds:
					t.Errorf("%s/%s runs `procurement %s` and its workflow holds no procurement credential, so the pull request it would open has nothing to open it with", workflow, job, verb)
				case strings.HasPrefix(verb, "expedite-"):
					expedites++
					if !holds {
						t.Errorf("%s/%s runs `procurement %s` and its workflow holds no expedite credential; expediting runs in the workflow that does, so the duty and its bounds stay in one place", workflow, job, verb)
					}
				case !delivers && holds:
					t.Errorf("%s/%s runs `procurement %s` in a workflow that holds the expedite credential, and it is not an expedite-* verb. The bypass belongs to the expediting duty, not to procurement. Run it somewhere that holds no such credential.", workflow, job, verb)
				}
			}
			for _, line := range bypassMerges {
				if !strings.Contains(line, " --match-head-commit ") {
					t.Errorf("%s/%s merges under a bypass without --match-head-commit:\n  %s\nA bypass skips review and required checks alike, so the commit judged must be the commit merged.", workflow, job, line)
				}
				if !judges {
					t.Errorf("%s/%s merges under a bypass and never runs enforce-standing-order -bypass. The Sensitive Paths check cannot bound this merge: the bypass skips it. The job that merges must judge the standing order itself, against the head it merges.", workflow, job)
				}
			}
		}
	}
	if holders == 0 {
		t.Error("no workflow reads a PROCUREMENT_BOT_ secret, so this cannot tell which one holds the credential - the secret was renamed, and this asserts nothing")
	}
	if expedites == 0 {
		t.Error("no workflow runs a procurement expedite-* verb through its jobs, so the reading of procurement's verbs has stopped matching and nothing was checked")
	}
	if bypasses == 0 {
		t.Error("no job merges with `gh pr merge --admin` through its task, so the bypass checks checked nothing - either the expedite release stopped using the bypass or the reading stopped matching")
	}
}

// stringsIn is every string a decoded YAML document holds, at any depth.
func stringsIn(node any) []string {
	switch v := node.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, stringsIn(x)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, x := range v {
			out = append(out, stringsIn(x)...)
		}
		return out
	}
	return nil
}

// The release window is the first site's 4am, asked of the program in that
// site's own zone; a dispatch by hand is always due and asks nothing.
func TestTheReleaseIsDueInTheFirstSitesWindowOrByHand(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/update/due.sh")
	root.Write(t, config.TemplateRel, `{"sites": {"site1": {"timezone": "Asia/Tokyo"}, "site0": {"timezone": "Europe/London"}}}`)
	asked := filepath.Join(t.TempDir(), "asked")
	path := fakeTools(t, map[string]string{"go": `printf '%s\n' "$*" >> "` + asked + `"; echo "$VERDICT"`})
	due := func(env ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "GITHUB_OUTPUT=/dev/stdout"}, env...)},
			"bash", "scripts/tasks/update/due.sh")
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", env, err, out, errs)
		}
		return string(out)
	}
	if out := due("VERDICT=due"); !strings.Contains(out, "due=true\n") {
		t.Errorf("in the window, said:\n%s", out)
	}
	if out := due("VERDICT=not due"); !strings.Contains(out, "due=false\n") {
		t.Errorf("outside the window, said:\n%s", out)
	}
	if got, _ := os.ReadFile(asked); !strings.Contains(string(got), "expedite-release-due -zone Europe/London") || strings.Contains(string(got), "Asia/Tokyo") {
		t.Errorf("the window was not asked in the first site's zone:\n%s", got)
	}
	if err := os.Remove(asked); err != nil {
		t.Fatal(err)
	}
	if out := due("DISPATCHED=true", "VERDICT=not due"); !strings.Contains(out, "due=true\n") {
		t.Errorf("dispatched by hand, said:\n%s", out)
	}
	if _, err := os.Stat(asked); err == nil {
		t.Error("a dispatch by hand asked the program anyway")
	}
}
