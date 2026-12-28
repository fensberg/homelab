package repo

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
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

// There is no "a plan lane declares no environment" check here, and now
// there does not need to be: plans run on GitHub's runner against the
// as-built record and name no environment at all (#554), and
// policy/conftest/rules/pull_request_runners/pull_request_runners.rego holds the reason that is safe.
// #158 - deployment records accumulating on a lane that never deploys -
// closes with it.

// Which sites a change is planned for is asked of a list of places, and of the
// change and not of the commit: a change under one of them plans every site
// the change's own config declares, and a change beside them, even one sharing
// a prefix, plans none. A file that leaves one of them is a change to it, and
// so is one whose name git would quote. What cannot be read is not "none":
// a base that is not there, a config with no site, or no word of what the
// modules read, fails.
//
// The modules read files from outside their own directory, the versions the
// machines run among them, and those are the places the platform's manifest
// holds. A new Kubernetes was once green with nothing planned (#1402).
func TestAChangeIsPlannedWhenItTouchesWhatASiteIsBuiltFrom(t *testing.T) {
	light(t)
	const sites = `{"sites": {"site1": {}, "site0": {}}}`
	fixture := func() *parsed.Tree {
		root := repository(t).CopyOf(t, "scripts/tasks/gate/sites-to-plan.sh")
		root.Write(t, config.TemplateRel, sites)
		root.Write(t, platform.Manifest, manifestOf(t, platform.ModulesDir, "shared/a-fact.json", "things/*/declared.json"))
		root.Write(t, fluxCore+"leaving.yaml", "a file long enough to be found again\nunder another name\n")
		root.Commit(t, "base")
		return root
	}
	with := func(base string) parsed.Run {
		return parsed.Run{Bare: true, Env: []string{"PATH=" + os.Getenv("PATH"), base,
			"GITHUB_OUTPUT=/dev/stdout", "GIT_CONFIG_GLOBAL=/dev/null"}}
	}
	said := func(out, errs []byte, err error) (string, error) {
		if err != nil {
			return string(errs), err
		}
		return strings.TrimSpace(string(out)), nil
	}
	say := func(root *parsed.Tree, base string) (string, error) {
		return said(root.Invoke(with(base), "bash", "scripts/tasks/gate/sites-to-plan.sh"))
	}
	for _, c := range []struct {
		file    string
		touched bool
	}{
		{"management/a-root/a-fixture.tf", true},
		{"modules/infrastructure/a-module/a-fixture.tf", true},
		{"modules/applications/thing/application.json", true},
		{fluxTree + "/site0/applications.yaml", true},
		{fluxTree + "/site0/\u00e9.yaml", true},
		{fluxCore + "controllers/x.yaml", true},
		{"environments/staging/infrastructure/main.tf", true},
		{config.TemplateRel, true},
		{"config/management.tpl.json.bak", false},
		{"config/estate.tpl.json", false},
		{"environments/staging/notes.md", false},
		{"docs/managing.md", false},
		{"docs/clusters/x.md", false},
		{"scripts/contractor/main.go", false},
		{"shared/a-fact.json", true},
		{"shared/other.json", false},
		{"things/one/declared.json", true},
		{"things/one/notes.json", false},
		{"things/one/deeper/declared.json", false},
	} {
		root := fixture()
		root.Write(t, c.file, sites+"\n")
		root.Commit(t, "the change")
		for _, base := range []string{"BASE=HEAD~1", "UNSET=1"} {
			want := "sites=" + map[bool]string{true: `["site0","site1"]`, false: "[]"}[c.touched]
			if got, err := say(root, base); err != nil || got != want {
				t.Errorf("a change to %s (%s) said %q (%v), and was to say %q", c.file, base, got, err, want)
			}
		}
	}

	// As the repository is: a version the machines run is planned by itself.
	real := repository(t).CopyOf(t, "scripts/tasks/gate/sites-to-plan.sh", platform.Manifest, versionPins, config.TemplateRel)
	real.Commit(t, "base")
	real.Write(t, versionPins, "KUBERNETES_VERSION=0.0.1\n")
	real.Commit(t, "the change")
	if got, err := say(real, "UNSET=1"); err != nil || !strings.HasPrefix(got, `sites=["`) {
		t.Errorf("a change to %s alone said %q (%v), and was to be planned: which Kubernetes and which Talos the machines run is in it", versionPins, got, err)
	}

	for says, manifest := range map[string]string{"holds nothing": manifestOf(t), "no list": `{}`, "not JSON": "holds"} {
		unsaid := fixture()
		unsaid.Write(t, platform.Manifest, manifest)
		unsaid.Commit(t, "the change")
		if got, err := say(unsaid, "UNSET=1"); err == nil || !strings.Contains(got, "what the modules read") {
			t.Errorf("a manifest that %s was answered %q (%v), and was to be refused", says, got, err)
		}
	}

	left := fixture()
	left.Write(t, "docs/leaving.yaml", left.OwnText(t, fluxCore+"leaving.yaml"))
	left.Remove(t, fluxCore+"leaving.yaml")
	left.Commit(t, "the change")
	if got, err := say(left, "UNSET=1"); err != nil || got != `sites=["site0","site1"]` {
		t.Errorf("a file moved out of what a site is built from said %q (%v), and was to be planned", got, err)
	}

	alone := fixture()
	if got, err := say(alone, "UNSET=1"); err == nil {
		t.Errorf("a commit with nothing before it was answered %q, and was to fail: what it changes cannot be read", got)
	}

	none := fixture()
	none.Write(t, config.TemplateRel, `{"sites": {}, "organization": {}}`)
	none.Commit(t, "the change")
	if got, err := say(none, "UNSET=1"); err == nil || !strings.Contains(got, "the config declares no site") {
		t.Errorf("a config that declares no site was answered %q (%v), and was to be refused", got, err)
	}
}

// The required plan answers for every change, and passes only what it knows
// needs no plan or was planned: the gate's own [], or a plan that came out
// well. A gate that failed, one that said nothing, and a plan refused or
// skipped are each not that. And what is planned is main's to say: the
// workflow asks main's gate, and nothing of the change's own.
func TestTheRequiredPlanPassesOnlyWhatWasPlannedOrNeedsNone(t *testing.T) {
	light(t)
	jobs := jobsOf(t, "plan-infrastructure.yml")
	asked := false
	for _, s := range jobs["sites"].Steps {
		if s.Uses == "$/.github/workflows/main-gate" {
			asked = s.With["run"] == "task gate:sites-to-plan"
		}
	}
	if !asked {
		t.Error("the plan's sites are not asked of main's gate, so the change says itself whether it is planned (#1171)")
	}
	script := ""
	for _, s := range jobs["held"].Steps {
		script += s.Run
	}
	for _, c := range []struct {
		gate, toPlan, plan string
		passes             bool
	}{
		{"success", "[]", "skipped", true},
		{"success", `["site0"]`, "success", true},
		{"success", `["site0"]`, "failure", false},
		{"success", `["site0"]`, "skipped", false},
		{"success", `["site0"]`, "cancelled", false},
		{"success", "", "skipped", false},
		{"failure", "", "skipped", false},
		{"failure", "[]", "skipped", false},
	} {
		out, errs, err := repository(t).Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + os.Getenv("PATH"),
			"SITES=" + c.gate, "TO_PLAN=" + c.toPlan, "PLAN=" + c.plan}}, "bash", "-c", script)
		if (err == nil) != c.passes {
			t.Errorf("the gate %s with %q and the plan %s: passed is %v, and was to be %v\n%s%s", c.gate, c.toPlan, c.plan, err == nil, c.passes, out, errs)
		}
	}
}

// The sites a workflow's matrix runs are the config's, read from the
// template, which holds no credential; one site asked for by name is that
// site alone, and a site the config does not declare is refused rather than
// handed to a matrix that would wait for a runner of nobody's.
func TestTheSitesAreTheOnesTheConfigDeclares(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/sites.sh")
	root.Write(t, config.TemplateRel, `{"sites": {"site1": {"octet": 11}, "site0": {"octet": 10}}}`)
	run := func(env ...string) (string, error) {
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + os.Getenv("PATH"),
			"GITHUB_OUTPUT=/dev/stdout"}, env...)}, "bash", "scripts/tasks/sites.sh")
		return strings.TrimSpace(string(out) + string(errs)), err
	}
	if out, err := run(); err != nil || out != `sites=["site0","site1"]` {
		t.Errorf("every site: %v, said %q", err, out)
	}
	if out, err := run("SITE=site1"); err != nil || out != `sites=["site1"]` {
		t.Errorf("one site by name: %v, said %q", err, out)
	}
	if out, err := run("SITE=site9"); err == nil || !strings.Contains(out, "site site9 is not declared") {
		t.Errorf("a site the config does not declare was not refused: %v, said %q", err, out)
	}
	root.Write(t, config.TemplateRel, `{"organization": {}, "sites": {}}`)
	if out, err := run(); err == nil || !strings.Contains(out, "the config declares no site") {
		t.Errorf("a config that declares no site was not refused: %v, said %q", err, out)
	}
}

// manifestOf is the platform's manifest as a fixture writes it.
func manifestOf(t *testing.T, holds ...string) string {
	t.Helper()
	raw, err := json.Marshal(platform.Release{Holds: append([]string{}, holds...)})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// sitePinnedTo is a site's line, naming the release it runs by a digest of one
// character repeated.
func sitePinnedTo(of string) string {
	return `{"site0": {"platform": "v2026.1.1@sha256:` + strings.Repeat(of, 64) + `"}}` + "\n"
}

// What main did since the change's branch was cut, for planFixture.
const (
	mainStayed  = "stayed"
	mainMovedOn = "moved on"
	mainClashed = "clashed"
)

// planFixture is a pull request as its plan sees it: a merge commit whose
// second parent is the change, two commits, the first adding g. Main has
// stayed where it was since, moved on, adding h and moving the site to another
// release, or clashed, adding a g of its own too, which the change no longer
// merges with. origin is the repository itself.
func planFixture(t *testing.T, main string) *parsed.Tree {
	t.Helper()
	root := repository(t).CopyOf(t, "scripts/tasks/plan/as-built.sh", signature.VerifyScript, deliveries.TrustFile, "scripts/retry.sh")
	git := func(args ...string) {
		t.Helper()
		if _, errs, err := root.Invoke(parsed.Run{Env: []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=f", "GIT_AUTHOR_EMAIL=f@example.test",
			"GIT_COMMITTER_NAME=f", "GIT_COMMITTER_EMAIL=f@example.test"}}, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
	}
	root.WriteExecutable(t, "scripts/take-delivery.sh", "exit 0\n")
	root.Write(t, platform.VersionsFile, sitePinnedTo("b"))
	root.Write(t, "f", "base\n")
	root.Commit(t, "base")
	git("branch", "-M", "main")
	git("checkout", "-q", "-b", "change")
	root.Write(t, "g", "the change\n")
	root.Commit(t, "the change")
	root.Write(t, "i", "more of it\n")
	root.Commit(t, "more of the change")
	git("checkout", "-q", "-b", "pr", "main")
	git("merge", "-q", "--no-ff", "-m", "merge", "change")
	if main != mainStayed {
		git("checkout", "-q", "main")
		if main == mainClashed {
			root.Write(t, "g", "main's own\n")
		}
		root.Write(t, "h", "main moved on\n")
		root.Write(t, platform.VersionsFile, sitePinnedTo("c"))
		root.Commit(t, "main moves on")
	}
	git("checkout", "-q", "pr")
	git("remote", "add", "origin", ".")
	return root
}

// offlineDocker runs the command it is given with what -e hands it and nothing
// else, as a container would; what it runs reads NETWORK to know that it has
// none.
const offlineDocker = `[ "$1" = run ] || exit 0
handed=(PATH="$PATH" HOME="$HOME" GIT_CONFIG_GLOBAL=/dev/null)
while [ "$1" != image ]; do
case "$1" in
--network) handed+=(NETWORK="$2") ;;
-w) cd "$2" || exit 1 ;;
-e) case "$2" in *=*) handed+=("$2") ;; *) [ -z "${!2+x}" ] || handed+=("$2=${!2}") ;; esac ;;
esac
shift
done
shift
exec env -i "${handed[@]}" "$@"
`

// theRecord is what the newest record of a site was published as.
var theRecord = "sha256:" + strings.Repeat("e", 64)

// planTools are the programs a plan runs, replaced: the network answers with
// the record and the release main published, or refuses the package named, and
// says what it was asked in ran; the contractor and the engineer say how they
// were run. A container with no network has no oras that works.
func planTools(t *testing.T, ran, refused string) string {
	t.Helper()
	served := t.TempDir()
	var record, release bytes.Buffer
	tw := tar.NewWriter(&record)
	if err := errors.Join(tw.WriteHeader(&tar.Header{Name: "./record.json", Mode: 0o644, Size: 3}),
		func() error { _, err := tw.Write([]byte("{}\n")); return err }(), tw.Close()); err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(&release)
	if _, err := zw.Create("a-module.tf"); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(zw.Close(), os.WriteFile(filepath.Join(served, "record.tar"), record.Bytes(), 0o644),
		os.WriteFile(filepath.Join(served, "package.zip"), release.Bytes(), 0o644)); err != nil {
		t.Fatal(err)
	}
	if refused == "" {
		refused = "nothing is refused"
	}
	return fakeTools(t, map[string]string{
		"sleep": "exit 0\n",
		"task":  "exit 0\n",
		"oras": `echo "oras $*" >> "` + ran + `"
[ "$NETWORK" != none ] || exit 1
case "$*" in *"` + refused + `"*) exit 1 ;; *-as-built@*) file=record.tar ;; *) file=package.zip ;; esac
while [ $# -gt 0 ]; do [ "$1" = -o ] && mkdir -p "$2" && cp "` + served + `/$file" "$2/"; shift; done
`,
		"cosign": `echo "cosign $*" >> "` + ran + `"
case "$2" in *"${UNSIGNED:-nothing}"*) exit 10 ;; *@*) digest="${2#*@}" ;; *) digest=` + theRecord + ` ;; esac
echo '[{"critical":{"image":{"docker-manifest-digest":"'"$digest"'"}}}]'
`,
		"docker": offlineDocker,
		"go": `while [ $# -gt 0 ]; do case "$1" in -C) dir="$2" ;; -o) out="$2" ;; esac; shift; done
bin="$dir/$out"; mkdir -p "$(dirname "$bin")"
case "$bin" in
*contractor) printf '%s\n' '#!/usr/bin/env bash' 'echo "contractor $* g=$(cat g 2>/dev/null) h=$(cat h 2>/dev/null)" >> "` + ran + `"' 'while [ $# -gt 0 ]; do case "$1" in -record | -release) echo "$1 holds $(ls "$2")" >> "` + ran + `" ;; esac; shift; done' '[ -z "$COMMENT" ] || echo "$COMMENT" > plan-comment.md' 'exit "${PLAN_EXIT:-0}"' > "$bin" ;;
*engineer) printf '%s\n' '#!/usr/bin/env bash' 'echo "engineer $* onto=$(git show "HEAD^1:f")$(git show "HEAD^1:g" 2>/dev/null)$(git show "HEAD^1:h" 2>/dev/null)" >> "` + ran + `"' 'echo "$STAMP_SAYS"' 'exit "${STAMP_EXIT:-0}"' > "$bin" ;;
esac
chmod +x "$bin"
`,
	})
}

// planOffline is the plan job's one step of its own, as the workflow hands it
// to the offline action.
func planOffline(t *testing.T) map[string]string {
	t.Helper()
	for _, s := range jobsOf(t, "plan-infrastructure.yml")["plan"].Steps {
		if s.Uses == offlineAction {
			return s.With
		}
	}
	t.Fatalf("the plan job runs nothing through %s", offlineAction)
	return nil
}

// offlineSteps is the offline action from the merge on, as one script: every
// step of it but the two that find and pull the image, in their order. The
// merge is left out where it is told of no branch, as the action's own `if`
// leaves it.
func offlineSteps(t *testing.T, onto string) string {
	t.Helper()
	var action struct {
		Runs struct {
			Steps []struct {
				ID  string            `yaml:"id"`
				If  string            `yaml:"if"`
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	repository(t).YAMLInto(t, workflowPath("offline/action.yml"), &action)
	var script strings.Builder
	script.WriteString("export GITHUB_WORKSPACE=\"$PWD\"\n")
	merges := false
	for _, s := range action.Runs.Steps {
		_, merge := s.Env["ONTO"]
		_, fetch := s.Env["TOOLS"]
		if merge {
			if s.If != "${{ inputs.onto != '' }}" {
				t.Errorf("the change is brought onto its base if %q, and was to be whenever a base is named", s.If)
			}
			if merges = true; onto == "" {
				continue
			}
		}
		if s.ID == "image" && !merges {
			t.Error("the image is found before the change is brought onto its base, so it is an old base's")
		}
		if merge || fetch || s.ID == "check" {
			// Not `( ... ) || exit`, which would have the shell ignore
			// the step's own set -e.
			script.WriteString("(\n" + s.Run + "\n)\nif [ $? -ne 0 ]; then exit 1; fi\n")
		}
	}
	return script.String()
}

// A pull request's plan is made with no network, against the as-built record
// main last published of the site and the release the site's line names, with
// the change merged onto its base as it is now. A person's own run fetches
// the same two and plans the checkout. The plan, which is the run's summary,
// carries what the engineer says when it does not stamp the change. A plan
// refused, or a change not stamped, fails with the plan shown; a plan that
// failed with nothing to say, no record, or a change that no longer merges,
// fails before there is any.
func TestAPullRequestIsPlannedAgainstTheNewestRecordMainPublished(t *testing.T) {
	light(t)
	with := planOffline(t)
	for name, want := range map[string]string{"onto": "${{ github.event.pull_request.base.ref }}",
		"record": "${{ matrix.site }}", "release": "${{ matrix.site }}"} {
		if with[name] != want {
			t.Errorf("the plan job hands the offline action %s as %q, and was to hand it %q", name, with[name], want)
		}
	}
	const byHand = "a person's run"
	plan := func(root *parsed.Tree, onto, site, refused string, env ...string) (bool, string, string, string) {
		t.Helper()
		logs := t.TempDir()
		ran, summary := filepath.Join(logs, "ran"), filepath.Join(logs, "summary")
		if err := os.WriteFile(summary, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		script := "bash scripts/tasks/plan/as-built.sh"
		if onto != byHand {
			script = offlineSteps(t, onto)
		}
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + planTools(t, ran, refused), "HOME=" + t.TempDir(),
			"GIT_CONFIG_GLOBAL=/dev/null", "SITE=" + site, "GITHUB_REPOSITORY=O/r", "COMMENT=the plan", "GITHUB_STEP_SUMMARY=" + summary,
			"IMAGE=image", "OFFLINE=" + filepath.Join(logs, "offline"), "TOOLS=", "ONTO=" + onto, "RECORD_OF=" + site, "RELEASE_OF=" + site,
			"COMMAND=bash scripts/tasks/plan/as-built.sh", "WORKING_DIRECTORY=.",
			"NAMES=" + with["env"] + " COMMENT PLAN_EXIT STAMP_EXIT STAMP_SAYS"}, env...)}, "bash", "-c", script)
		asked, _ := os.ReadFile(ran)
		comment := ""
		if root.Exists("plan-comment.md") {
			comment = root.OwnText(t, "plan-comment.md")
		}
		// The plan goes to the run's summary, whole: a job a pull request
		// runs holds no token to comment with (#1104). What was asked
		// again is said there too, and is not the plan's.
		if shown, _ := os.ReadFile(summary); !strings.HasSuffix(string(shown), comment) {
			t.Errorf("the run's summary is %q, and was to end with the plan as written, %q", shown, comment)
		}
		return err == nil, string(asked), comment, string(out) + string(errs)
	}

	for _, c := range []struct{ onto, main, release, h, base string }{
		{byHand, mainMovedOn, "b", "", "base"},
		{"", mainMovedOn, "b", "", "base"},
		{"main", mainMovedOn, "c", "main moved on", "basemain moved on"},
		{"main", mainStayed, "b", "", "base"},
	} {
		ok, ran, comment, out := plan(planFixture(t, c.main), c.onto, "site0", "")
		if !ok || comment != "the plan\n" {
			t.Errorf("onto %q, main %s: the plan failed, or did not leave its comment (%q):\n%s", c.onto, c.main, comment, out)
			continue
		}
		for _, want := range []string{"contractor plan-as-built -site site0 -record /", " -base HEAD^1 -comment-out plan-comment.md g=the change h=" + c.h + "\n",
			"-record holds record.json\n", "-release holds a-module.tf\n", "ghcr.io/o/r-as-built@" + theRecord + "\n",
			"cosign verify ghcr.io/o/r-as-built:site0 --certificate-identity https://github.com/O/r/.github/workflows/deploy-infrastructure.yml@refs/heads/main ",
			"cosign verify ghcr.io/o/r-platform-release@sha256:" + strings.Repeat(c.release, 64) + " --certificate-identity https://github.com/O/r/.github/workflows/fabricator.yml@refs/heads/main ",
			"ghcr.io/o/r-platform-release@sha256:" + strings.Repeat(c.release, 64), " -base HEAD^1 onto=" + c.base + "\n"} {
			if !strings.Contains(ran, want) {
				t.Errorf("onto %q, main %s: the plan did not run %q:\n%s", c.onto, c.main, want, ran)
			}
		}
	}

	for name, c := range map[string]struct {
		onto, site, refused string
		env                 []string
		says, comment       string
	}{
		"no record":                  {"", "site0", "-as-built@", nil, "as-built record ghcr.io/o/r-as-built@" + theRecord + " could not be pulled", ""},
		"no record, by hand":         {byHand, "site0", "-as-built@", nil, "as-built record of site0 could not be pulled", ""},
		"no release named":           {"", "site1", "", nil, "names no release of site1 by its digest", ""},
		"no release named, by hand":  {byHand, "site1", "", nil, "names no release of site1 by its digest", ""},
		"a record unsigned":          {"", "site0", "", []string{"UNSIGNED=-as-built:"}, "main did not sign the as-built record of site0", ""},
		"a record unsigned, by hand": {byHand, "site0", "", []string{"UNSIGNED=-as-built:"}, "main did not sign the as-built record of site0", ""},
		"an unsigned release":        {"", "site0", "", []string{"UNSIGNED=-release@"}, "main did not sign the release site0 is pinned to", ""},
		"unsigned, by hand":          {byHand, "site0", "", []string{"UNSIGNED=-release@"}, "main did not sign the release site0 is pinned to", ""},
		"a release not there":        {"", "site0", "-release@", nil, "could not be pulled", ""},
		"a release gone, by hand":    {byHand, "site0", "-release@", nil, "could not be pulled", ""},
		"a site that is no key":      {"", "../x", "", nil, "'../x' is not one", ""},
		"a change that cannot merge": {"main", "site0", "", nil, "no longer merges with main", ""},
		"a plan that said nothing":   {"", "site0", "", []string{"PLAN_EXIT=1", "COMMENT="}, "failed before it had anything to report", ""},
		"a plan refused":             {"", "site0", "", []string{"PLAN_EXIT=1"}, "the plan refused this change", "the plan\n"},
		"a change not stamped": {"", "site0", "", []string{"STAMP_EXIT=1", "STAMP_SAYS=over capacity"}, "the engineer did not stamp this change",
			"the plan\n\n### site0 cannot hold this change\n\n```text\nover capacity\n```\n"},
	} {
		main := mainMovedOn
		if c.onto != "" && c.onto != byHand {
			main = mainClashed
		}
		ok, _, comment, out := plan(planFixture(t, main), c.onto, c.site, c.refused, c.env...)
		if ok || !strings.Contains(out, c.says) || comment != c.comment {
			t.Errorf("%s: ok=%v, the comment is %q and was to be %q:\n%s", name, ok, comment, c.comment, out)
		}
	}
}
