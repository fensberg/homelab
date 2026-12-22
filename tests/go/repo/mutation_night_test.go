package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// mutationNightTask keeps the one issue a night's surviving mutant opens
// (epoch 16, decision 20).
const mutationNightTask = "report/mutation-night.sh"

// fakeNightIssues is gh as the step uses it. OPEN is the issue already open,
// if any, and GREEN the commit the last green night tested; what the step
// does is written into $OUT, one file for each verb.
const fakeNightIssues = `#!/usr/bin/env bash
set -euo pipefail
case "$1 $2" in
  "issue list") printf '%s' "${OPEN:-}" ;;
  "run list") printf '%s' "${GREEN:-}" ;;
  "issue create"|"issue comment"|"issue close")
    verb="$2"; shift 2
    [ "$verb" = create ] || { printf '%s' "$1" > "$OUT/$verb-number"; shift; }
    while [ $# -gt 0 ]; do
      case "$1" in
        --title) printf '%s' "$2" > "$OUT/$verb-title" ;;
        --label) printf '%s' "$2" > "$OUT/$verb-labels" ;;
        --body|--comment) printf '%s' "$2" > "$OUT/$verb-body" ;;
        *) echo "gh issue $verb: unknown flag $1" >&2; exit 1 ;;
      esac
      shift 2
    done ;;
  "issue edit") printf '%s' "$*" > "$OUT/edit" ;;
  *) echo "the stand-in gh does not answer: $*" >&2; exit 1 ;;
esac
`

// whatANightDid runs a nightly report against the stand-in gh, and is each
// thing it did there, by the file fakeNightIssues writes it to.
func whatANightDid(t *testing.T, root *parsed.Tree, task string, env ...string) map[string]string {
	t.Helper()
	bin, out := t.TempDir(), t.TempDir()
	parsed.WriteProgram(t, filepath.Join(bin, "gh"), fakeNightIssues)
	run := parsed.Run{Bare: true, Env: append([]string{
		"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "OUT=" + out,
		"GIT_CONFIG_GLOBAL=/dev/null", "GH_TOKEN=x", "RUN_URL=https://example.invalid/run",
	}, env...)}
	if stdout, stderr, err := root.Invoke(run, "bash", "scripts/tasks/"+task); err != nil {
		t.Fatalf("the step failed with %v: %v\n%s%s", env, err, stdout, stderr)
	}
	did := map[string]string{}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(out, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		did[e.Name()] = string(b)
	}
	return did
}

// A night that kills every mutant closes the open issue; one a mutant
// survives opens it, or comments on the one open, naming the merges since
// the last green night; one that did not finish says nothing.
func TestTheNightKeepsOneIssueOpenWhileAMutantSurvives(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/"+mutationNightTask)
	root.Commit(t, "the last green night")
	green, errs, err := root.Invoke(parsed.Run{}, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("%v\n%s", err, errs)
	}
	root.Write(t, "x", "y\n")
	root.Commit(t, "a merge since")

	night := func(env ...string) map[string]string {
		t.Helper()
		return whatANightDid(t, root, mutationNightTask, env...)
	}

	if did := night("RESULT=success"); len(did) != 0 {
		t.Errorf("a green night with no issue open did %v, want nothing", did)
	}
	if did := night("RESULT=success", "OPEN=12"); did["close-number"] != "12" {
		t.Errorf("a green night left the open issue open: %v", did)
	}

	did := night("RESULT=failure", "GREEN="+strings.TrimSpace(string(green)))
	if did["create-title"] == "" || did["comment-body"] != "" {
		t.Fatalf("a red night with none open did not open one issue: %v", did)
	}
	if !strings.Contains(did["create-body"], "a merge since") || strings.Contains(did["create-body"], "the last green night\n") {
		t.Errorf("the issue does not name only the merges since the last green night:\n%s", did["create-body"])
	}
	if !strings.Contains(did["create-body"], "https://example.invalid/run") {
		t.Errorf("the issue does not link the night's run:\n%s", did["create-body"])
	}

	did = night("RESULT=failure", "OPEN=12", "GREEN="+strings.TrimSpace(string(green)))
	if did["comment-number"] != "12" || did["create-title"] != "" {
		t.Errorf("a second red night did not add to the issue open: %v", did)
	}

	if did := night("RESULT=failure"); !strings.Contains(did["create-body"], "No night has killed every mutant yet") {
		t.Errorf("a red night with no green one before it does not say so:\n%s", did["create-body"])
	}

	for _, r := range []string{"cancelled", "skipped"} {
		if did := night("RESULT="+r, "OPEN=12"); len(did) != 0 {
			t.Errorf("a night that finished as %s did %v; it says nothing about a mutant", r, did)
		}
	}
}
