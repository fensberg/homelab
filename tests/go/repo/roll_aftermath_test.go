package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// stoppedRollStep is the name of the step that opens the issue for a roll
// that stopped, found by that name in whichever workflow has it.
const stoppedRollStep = "Say the roll stopped"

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
    done ;;
  *) echo "the stand-in gh does not answer: $*" >&2; exit 1 ;;
esac
`

// stoppedRollIssue runs the step as shipped and is the issue it opened.
func stoppedRollIssue(t *testing.T, env ...string) (title, body string) {
	t.Helper()
	var script string
	for _, rel := range repository(t).Files(t) {
		if !runnable(rel) || filepath.Base(rel) == "action.yml" {
			continue
		}
		var wf struct {
			Jobs map[string]jobOf `yaml:"jobs"`
		}
		repository(t).YAMLInto(t, rel, &wf)
		for _, job := range wf.Jobs {
			for _, step := range job.Steps {
				if step.Name == stoppedRollStep {
					if script != "" {
						t.Fatalf("two steps are called %q, so which opens the roll's issue is not decided", stoppedRollStep)
					}
					script = step.Run
				}
			}
		}
	}
	if script == "" {
		t.Fatalf("no step is called %q, so nothing says a roll stopped", stoppedRollStep)
	}
	scratch, bin, out := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeIssues), 0o755); err != nil {
		t.Fatal(err)
	}
	run := parsed.Run{In: scratch, Bare: true, Env: append(env,
		"PATH="+bin+":"+os.Getenv("PATH"), "HOME="+scratch, "OUT="+out,
		"GH_TOKEN=x", "VERSION=v1.13.11", "RUN_URL=https://example.invalid/run")}
	if stdout, stderr, err := repository(t).Invoke(run, "bash", "-eo", "pipefail", "-c", script); err != nil {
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
			title:  "The machine roll to Talos v1.13.11 stopped after its machines",
			says:   []string{"No machine is mid-roll"},
			unsaid: []string{"left cordoned", "stopped on"},
		},
		"on a machine it could not bring back": {
			env:    []string{"TOUCHED=true", "MACHINE=wk-200", "CORDONED=true"},
			title:  "The machine roll to Talos v1.13.11 stopped on wk-200",
			says:   []string{"**wk-200 is left cordoned**"},
			unsaid: []string{"given its work back"},
		},
		"on a machine whose drain was refused": {
			env:    []string{"TOUCHED=true", "MACHINE=wk-200", "CORDONED=false"},
			title:  "The machine roll to Talos v1.13.11 stopped on wk-200",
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
