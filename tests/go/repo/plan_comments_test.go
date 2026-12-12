package repo

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/tests/parsed"
)

// Every comment this workflow posts replaces itself rather than appending.
//
// A surface that accumulates is one that teaches a reader to stop looking at
// it, which costs far more than the thing being reported.

// There is no "a plan lane declares no environment" check here, and now
// there does not need to be: plans run on GitHub's runner against the
// as-built record and name no environment at all (#554), and
// policy/conftest/rules/pull_request_runners/pull_request_runners.rego holds the reason that is safe.
// #158 - deployment records accumulating on a lane that never deploys -
// closes with it.

// Every comment the workflow posts is found and replaced, not appended.
//
// Two of the three paths already did this. The workload plan's did not: it
// called createComment unconditionally, so every `synchronize` added another
// and the oldest sat at the top (#160). Nobody had seen it because the job
// gates on `environments/` and `modules/`, which did not exist when it was
// written - so it would have started spamming on the first pull request of
// epoch 02, which is exactly when nobody would remember it was known.
//
// Asserted as a class rather than as "the workload plan has a marker", because
// the failure is not that one path was missed. It is that a new comment path
// looks complete without one, and the next one added would go the same way.
func TestEveryCommentPathReplacesItselfRatherThanAppending(t *testing.T) {
	// Every script the workflows run. They were inline `script:` blocks in
	// deploy-infrastructure.yml, and are files beside
	// $/.github/workflows/github-script now - so this reads the files, and
	// would read a new one the moment it existed.
	heavy(t, "semgrep reads the shared scripts for their comment calls, a few seconds")
	scripts := sharedScripts(t)

	// Where each call is, script by script, found by Semgrep.
	calls := map[string]any{
		"id": "comment-calls", "languages": []string{"generic"}, "severity": "INFO",
		"message": "$CALL", "metadata": map[string]any{"about": "calls"},
		"pattern-regex": `(?P<CALL>issues\.createComment|listComments|body\.startsWith\(|deleteComment)`,
	}
	var files []string
	nameOf := map[string]string{}
	for name, rel := range scripts {
		files = append(files, rel)
		nameOf[rel] = name
	}
	sort.Strings(files)
	at := map[string]map[string][]int{} // script -> call -> lines
	for _, f := range scanText(t, repository(t), []map[string]any{calls}, files) {
		name := nameOf[f.Path]
		if at[name] == nil {
			at[name] = map[string][]int{}
		}
		at[name][f.Text] = append(at[name][f.Text], f.Line)
	}

	total := 0
	var names []string
	for name := range scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		creates := at[name]["issues.createComment"]
		sort.Ints(creates)
		total += len(creates)
		for _, line := range creates {
			// Everything up to the post, in the same script. A marker and a
			// lookup have to appear before it.
			before := func(call string) bool {
				return slices.ContainsFunc(at[name][call], func(l int) bool { return l <= line })
			}
			if !before("listComments") {
				t.Errorf(`%s.js:%d posts a comment without looking for an earlier one.

There is then nothing to find it by on the next push, so every run adds
another. That is noise of the specific kind that makes a reviewer stop reading
the comments - on the lane that comments about changes to real infrastructure.`, name, line)
				continue
			}
			if !before("body.startsWith(") {
				t.Errorf(`%s.js:%d lists the comments and matches none of them against a
marker.

Reading the comments and then posting regardless is the same appending
behaviour with an extra API call in front of it.`, name, line)
			}
			if !before("deleteComment") {
				t.Errorf(`%s.js:%d finds the previous comment and does not remove it.

Editing in place is the other half of this and was rejected for a stated
reason (#246): an edited comment keeps the position it was first posted at
while its contents change underneath, so it ends up sitting beside a push that
no longer produced it.`, name, line)
			}
		}
	}

	// Two: the estate's plan and its absence. The workload tier's plan went
	// with its job (#554).
	if total < 2 {
		t.Fatalf(`found %d createComment call(s) across the shared scripts, and there are
two plan comments.

The read has stopped matching, so a path that appends could be added without
this noticing.`, total)
	}
}

// Whether a change touches what a site is built from is a list of places,
// asked of the change and not of the commit: a change under one of them
// plans, and a change beside them, even one sharing a prefix, does not.
func TestAChangeIsPlannedWhenItTouchesWhatASiteIsBuiltFrom(t *testing.T) {
	light(t)
	for _, c := range []struct {
		file    string
		touched bool
	}{
		{"management/a-root/a-fixture.tf", true},
		{"modules/infrastructure/a-module/a-fixture.tf", true},
		{"modules/applications/thing/application.json", true},
		{fluxTree + "/site0/applications.yaml", true},
		{fluxCore + "controllers/x.yaml", true},
		{"environments/staging/infrastructure/main.tf", true},
		{config.TemplateRel, true},
		{"config/management.tpl.json.bak", false},
		{"config/estate.tpl.json", false},
		{"docs/managing.md", false},
		{"scripts/contractor/main.go", false},
	} {
		root := repository(t).CopyOf(t, "scripts/tasks/changes.sh")
		root.Commit(t, "base")
		root.Write(t, c.file, "changed\n")
		root.Commit(t, "the change")
		for _, base := range []string{"BASE=HEAD~1", "UNSET=1"} {
			out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + os.Getenv("PATH"), base,
				"GITHUB_OUTPUT=/dev/stdout", "GIT_CONFIG_GLOBAL=/dev/null"}}, "bash", "scripts/tasks/changes.sh")
			if err != nil {
				t.Fatalf("%s (%s): %v\n%s", c.file, base, err, errs)
			}
			if got, want := strings.TrimSpace(string(out)), "touched="+map[bool]string{true: "true", false: "false"}[c.touched]; got != want {
				t.Errorf("a change to %s (%s) said %q, and was to say %q", c.file, base, got, want)
			}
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

// planFixture is a pull request as its plan sees it: a merge commit whose
// second parent is the change, which added g, and main moved on since,
// adding h - or adding a g of its own, which the change no longer merges
// with. origin is the repository itself.
func planFixture(t *testing.T, conflicting bool) *parsed.Tree {
	t.Helper()
	root := repository(t).CopyOf(t, "scripts/tasks/plan/as-built.sh")
	git := func(args ...string) {
		t.Helper()
		if _, errs, err := root.Invoke(parsed.Run{Env: []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=f", "GIT_AUTHOR_EMAIL=f@example.test",
			"GIT_COMMITTER_NAME=f", "GIT_COMMITTER_EMAIL=f@example.test"}}, "git", args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
	}
	root.Write(t, "f", "base\n")
	root.Commit(t, "base")
	git("branch", "-M", "main")
	git("checkout", "-q", "-b", "change")
	root.Write(t, "g", "the change\n")
	root.Commit(t, "the change")
	git("checkout", "-q", "-b", "pr", "main")
	git("merge", "-q", "--no-ff", "-m", "merge", "change")
	git("checkout", "-q", "main")
	if conflicting {
		root.Write(t, "g", "main's own\n")
	} else {
		root.Write(t, "h", "main moved on\n")
	}
	root.Commit(t, "main moves on")
	git("checkout", "-q", "pr")
	git("remote", "add", "origin", ".")
	return root
}

// A pull request's plan is made against the newest as-built record main
// published of the site, from this repository and not a fork, with the
// change merged onto its base as it is now. The plan's comment carries what
// the engineer says when it does not stamp the change. A plan refused, or a
// change not stamped, fails with the comment kept; a plan that failed with
// nothing to say, no record, or a change that no longer merges, fails before
// any comment.
func TestAPullRequestIsPlannedAgainstTheNewestRecordMainPublished(t *testing.T) {
	light(t)
	var zipped bytes.Buffer
	w := zip.NewWriter(&zipped)
	f, err := w.Create("record.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "record.zip")
	if err := os.WriteFile(archive, zipped.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	const listed = `{"artifacts":[
{"id":1,"expired":true,"created_at":"2026-03-01","workflow_run":{"head_branch":"main","head_repository_id":7}},
{"id":2,"expired":false,"created_at":"2026-03-01","workflow_run":{"head_branch":"feature","head_repository_id":7}},
{"id":3,"expired":false,"created_at":"2026-03-01","workflow_run":{"head_branch":"main","head_repository_id":999}},
{"id":4,"expired":false,"created_at":"2026-01-01","workflow_run":{"head_branch":"main","head_repository_id":7}},
{"id":5,"expired":false,"created_at":"2026-02-01","workflow_run":{"head_branch":"main","head_repository_id":7}}]}`
	plan := func(root *parsed.Tree, env ...string) (bool, string, string, string) {
		t.Helper()
		logs := t.TempDir()
		path := fakeTools(t, map[string]string{
			"curl": `echo "$*" >> "` + logs + `/curl"
case "$*" in
*/zip*) while [ $# -gt 0 ]; do [ "$1" = -o ] && cp "` + archive + `" "$2"; shift; done ;;
*) printf '%s' "$LISTED" ;;
esac
`,
			"go": `while [ $# -gt 0 ]; do case "$1" in -C) dir="$2" ;; -o) out="$2" ;; esac; shift; done
bin="$dir/$out"; mkdir -p "$(dirname "$bin")"
case "$bin" in
*contractor) printf '%s\n' '#!/usr/bin/env bash' 'echo "contractor $* g=$(cat g 2>/dev/null) h=$(cat h 2>/dev/null) record=$(ls as-built-record)" >> "` + logs + `/ran"' '[ -z "$COMMENT" ] || echo "$COMMENT" > plan-comment.md' 'exit "${PLAN_EXIT:-0}"' > "$bin" ;;
*engineer) printf '%s\n' '#!/usr/bin/env bash' 'echo "engineer $*" >> "` + logs + `/ran"' 'echo "$STAMP_SAYS"' 'exit "${STAMP_EXIT:-0}"' > "$bin" ;;
esac
chmod +x "$bin"
`,
		})
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"GIT_CONFIG_GLOBAL=/dev/null", "SITE=site0", "GH_TOKEN=t", "GITHUB_REPOSITORY=o/r", "GITHUB_REPOSITORY_ID=7",
			"LISTED=" + listed, "COMMENT=the plan"}, env...)}, "bash", "scripts/tasks/plan/as-built.sh")
		ran, _ := os.ReadFile(filepath.Join(logs, "ran"))
		curl, _ := os.ReadFile(filepath.Join(logs, "curl"))
		comment := ""
		if root.Exists("plan-comment.md") {
			comment = root.OwnText(t, "plan-comment.md")
		}
		return err == nil, string(ran) + string(curl), comment, string(out) + string(errs)
	}

	ok, ran, comment, out := plan(planFixture(t, false))
	if !ok || comment != "the plan\n" {
		t.Fatalf("the plan failed, or did not leave its comment (%q):\n%s", comment, out)
	}
	for _, want := range []string{"contractor plan-as-built -site site0 -record as-built-record -comment-out plan-comment.md g=the change h= record=record.json",
		"engineer stamp -site site0 -record as-built-record -base HEAD^1", "/repos/o/r/actions/artifacts/5/zip"} {
		if !strings.Contains(ran, want) {
			t.Errorf("the plan did not run %q:\n%s", want, ran)
		}
	}

	if ok, ran, _, out := plan(planFixture(t, false), "BASE=main"); !ok || !strings.Contains(ran, "g=the change h=main moved on") {
		t.Errorf("the change was not planned merged onto its base as it is now: %v\n%s\n%s", ok, ran, out)
	}
	for name, c := range map[string]struct {
		env           []string
		says, comment string
		conflicting   bool
	}{
		"no record":                  {[]string{`LISTED={"artifacts":[]}`}, "no as-built record of site0", "", false},
		"a change that cannot merge": {[]string{"BASE=main"}, "no longer merges with main", "", true},
		"a plan that said nothing":   {[]string{"PLAN_EXIT=1", "COMMENT="}, "failed before it had anything to report", "", false},
		"a plan refused":             {[]string{"PLAN_EXIT=1"}, "the plan refused this change", "the plan\n", false},
		"a change not stamped": {[]string{"STAMP_EXIT=1", "STAMP_SAYS=over capacity"}, "the engineer did not stamp this change",
			"the plan\n\n### site0 cannot hold this change\n\n```text\nover capacity\n```\n", false},
	} {
		ok, _, comment, out := plan(planFixture(t, c.conflicting), c.env...)
		if ok || !strings.Contains(out, c.says) || comment != c.comment {
			t.Errorf("%s: ok=%v, the comment is %q and was to be %q:\n%s", name, ok, comment, c.comment, out)
		}
	}
}
