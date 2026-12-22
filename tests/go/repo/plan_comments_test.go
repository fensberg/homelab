package repo

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/details/platform"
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
// a base that is not there, or a config with no site, fails. task changes
// says the same answer as touched=, until the plan's workflow asks the gate.
func TestAChangeIsPlannedWhenItTouchesWhatASiteIsBuiltFrom(t *testing.T) {
	light(t)
	const sites = `{"sites": {"site1": {}, "site0": {}}}`
	fixture := func() *parsed.Tree {
		root := repository(t).CopyOf(t, "scripts/tasks/gate/sites-to-plan.sh", "scripts/tasks/changes.sh")
		root.Write(t, config.TemplateRel, sites)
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
	} {
		root := fixture()
		root.Write(t, c.file, sites+"\n")
		root.Commit(t, "the change")
		for _, base := range []string{"BASE=HEAD~1", "UNSET=1"} {
			want := "sites=" + map[bool]string{true: `["site0","site1"]`, false: "[]"}[c.touched]
			if got, err := say(root, base); err != nil || got != want {
				t.Errorf("a change to %s (%s) said %q (%v), and was to say %q", c.file, base, got, err, want)
			}
			want = "touched=" + map[bool]string{true: "true", false: "false"}[c.touched]
			if got, err := said(root.Invoke(with(base), "bash", "scripts/tasks/changes.sh")); err != nil || got != want {
				t.Errorf("a change to %s (%s): task changes said %q (%v), and was to say %q", c.file, base, got, err, want)
			}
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

// sitePinnedTo is a site's line, naming the release it runs by a digest of one
// character repeated.
func sitePinnedTo(of string) string {
	return `{"site0": {"platform": "v2026.1.1@sha256:` + strings.Repeat(of, 64) + `"}}` + "\n"
}

// planFixture is a pull request as its plan sees it: a merge commit whose
// second parent is the change, which added g, and main moved on since,
// adding h - or adding a g of its own, which the change no longer merges
// with. Main also moved the site to another release. origin is the repository
// itself.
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
	root.WriteExecutable(t, "scripts/take-delivery.sh", "exit 0\n")
	root.Write(t, platform.VersionsFile, sitePinnedTo("b"))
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
	root.Write(t, platform.VersionsFile, sitePinnedTo("c"))
	root.Commit(t, "main moves on")
	git("checkout", "-q", "pr")
	git("remote", "add", "origin", ".")
	return root
}

// A pull request's plan is made against the newest as-built record main
// published of the site, from this repository and not a fork, with the
// change merged onto its base as it is now. The plan, which is the run's
// summary, carries what the engineer says when it does not stamp the change.
// A plan refused, or a change not stamped, fails with the plan shown; a plan
// that failed with nothing to say, no record, or a change that no longer
// merges, fails before there is any.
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
	// The release, as the fabricator packs one: a zip of the repository's
	// files at their own paths.
	release := filepath.Join(t.TempDir(), "package.zip")
	if err := os.WriteFile(release, zipped.Bytes(), 0o644); err != nil {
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
		summary := filepath.Join(logs, "summary")
		path := fakeTools(t, map[string]string{
			"curl": `echo "$*" >> "` + logs + `/curl"
case "$*" in
*/zip*) while [ $# -gt 0 ]; do [ "$1" = -o ] && cp "` + archive + `" "$2"; shift; done ;;
*) printf '%s' "$LISTED" ;;
esac
`,
			"oras": `echo "oras $* token=${GH_TOKEN:-none}" >> "` + logs + `/ran"
[ -z "$ORAS_EXIT" ] || exit "$ORAS_EXIT"
while [ $# -gt 0 ]; do [ "$1" = -o ] && mkdir -p "$2" && cp "` + release + `" "$2/package.zip"; shift; done
`,
			"go": `while [ $# -gt 0 ]; do case "$1" in -C) dir="$2" ;; -o) out="$2" ;; esac; shift; done
bin="$dir/$out"; mkdir -p "$(dirname "$bin")"
case "$bin" in
*contractor) printf '%s\n' '#!/usr/bin/env bash' 'echo "contractor $* g=$(cat g 2>/dev/null) h=$(cat h 2>/dev/null) record=$(ls as-built-record)" >> "` + logs + `/ran"' 'while [ $# -gt 0 ]; do [ "$1" = -release ] && echo "release holds $(ls "$2")" >> "` + logs + `/ran"; shift; done' '[ -z "$COMMENT" ] || echo "$COMMENT" > plan-comment.md' 'exit "${PLAN_EXIT:-0}"' > "$bin" ;;
*engineer) printf '%s\n' '#!/usr/bin/env bash' 'echo "engineer $*" >> "` + logs + `/ran"' 'echo "$STAMP_SAYS"' 'exit "${STAMP_EXIT:-0}"' > "$bin" ;;
esac
chmod +x "$bin"
`,
		})
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"GIT_CONFIG_GLOBAL=/dev/null", "SITE=site0", "GH_TOKEN=t", "GITHUB_REPOSITORY=o/r", "GITHUB_REPOSITORY_ID=7",
			"LISTED=" + listed, "COMMENT=the plan", "GITHUB_STEP_SUMMARY=" + summary}, env...)}, "bash", "scripts/tasks/plan/as-built.sh")
		ran, _ := os.ReadFile(filepath.Join(logs, "ran"))
		curl, _ := os.ReadFile(filepath.Join(logs, "curl"))
		comment := ""
		if root.Exists("plan-comment.md") {
			comment = root.OwnText(t, "plan-comment.md")
		}
		// The plan goes to the run's summary, whole: a job a pull request
		// runs holds no token to comment with (#1104).
		if shown, _ := os.ReadFile(summary); string(shown) != comment {
			t.Errorf("the run's summary is %q, and was to be the plan as written, %q", shown, comment)
		}
		return err == nil, string(ran) + string(curl), comment, string(out) + string(errs)
	}

	ok, ran, comment, out := plan(planFixture(t, false))
	if !ok || comment != "the plan\n" {
		t.Fatalf("the plan failed, or did not leave its comment (%q):\n%s", comment, out)
	}
	for _, want := range []string{"contractor plan-as-built -site site0 -record as-built-record -release /", " -comment-out plan-comment.md g=the change h= record=record.json",
		"release holds record.json", "oras pull ", "ghcr.io/o/r-platform-release@sha256:" + strings.Repeat("b", 64) + " token=none",
		"engineer stamp -site site0 -record as-built-record -base HEAD^1", "/repos/o/r/actions/artifacts/5/zip"} {
		if !strings.Contains(ran, want) {
			t.Errorf("the plan did not run %q:\n%s", want, ran)
		}
	}

	if ok, ran, _, out := plan(planFixture(t, false), "BASE=main"); !ok || !strings.Contains(ran, "g=the change h=main moved on") || !strings.Contains(ran, "@sha256:"+strings.Repeat("c", 64)) {
		t.Errorf("the change was not planned merged onto its base as it is now, with the release that names: %v\n%s\n%s", ok, ran, out)
	}
	for name, c := range map[string]struct {
		env           []string
		says, comment string
		conflicting   bool
	}{
		"no record":                  {[]string{`LISTED={"artifacts":[]}`}, "no as-built record of site0", "", false},
		"no release named":           {[]string{"SITE=site1"}, "names no release of site1 by its digest", "", false},
		"a release not there":        {[]string{"ORAS_EXIT=1"}, "could not be pulled", "", false},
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
