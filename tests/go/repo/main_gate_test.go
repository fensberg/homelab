package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/superintendent/signature"
	"homelab/tests/parsed"
)

// main-gate fetches main to run the gate as main has it, and leaves the
// checkout as deep as the job made it. A job that checked out the whole
// history did so because its gate reads it: the weakening judge asks git
// where the change left main. Fetched one deep into a whole checkout, main
// becomes a shallow commit whose parents git no longer sees, so a change
// that main has moved on from has no fork point, and git merge-base fails
// without a word (#1144's run). A checkout already shallow stays shallow
// and is still served.
func TestMainGateKeepsTheHistoryTheJobCheckedOut(t *testing.T) {
	heavy(t, "clones a repository twice and runs the action's script in each")
	var action struct {
		Runs struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	repository(t).YAMLInto(t, ".github/workflows/main-gate/action.yml", &action)
	if len(action.Runs.Steps) != 1 || action.Runs.Steps[0].Run == "" {
		t.Fatalf("main-gate has %d step(s); this guard runs its one script", len(action.Runs.Steps))
	}
	script := action.Runs.Steps[0].Run

	upstream := repository(t).CopyOf(t, "taskfile.yml")
	git := func(run parsed.Run, args ...string) string {
		t.Helper()
		out, errs, err := upstream.Invoke(run, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	upstream.Write(t, "scripts/tasks/gate/x.sh", "true\n")
	upstream.Write(t, signature.VerifyScript, "main's\n")
	upstream.Commit(t, "where the change leaves main")
	git(parsed.Run{}, "branch", "-M", "main")
	fork := git(parsed.Run{}, "rev-parse", "HEAD")
	git(parsed.Run{}, "checkout", "-q", "-b", "change")
	upstream.Write(t, "scripts/x/x.go", "package x\n")
	upstream.Write(t, signature.VerifyScript, "the change's\n")
	upstream.Commit(t, "the change")
	git(parsed.Run{}, "checkout", "-q", "main")
	for _, later := range []string{"main moves on", "and on"} {
		upstream.Write(t, "scripts/tasks/gate/x.sh", "true # "+later+"\n")
		upstream.Commit(t, later)
	}
	tip := git(parsed.Run{}, "rev-parse", "HEAD")
	from := "file://" + strings.TrimSpace(git(parsed.Run{}, "rev-parse", "--show-toplevel"))

	// task stands in for the gate, and asks what the judge asks first.
	bin := t.TempDir()
	stand := "#!/usr/bin/env bash\nset -euo pipefail\necho \"runs $(cat " + signature.VerifyScript + ")\"\n" +
		"if [ \"$(git rev-parse --is-shallow-repository)\" = true ]; then echo shallow; else git merge-base \"$BASE\" HEAD; fi\n"
	parsed.WriteProgram(t, filepath.Join(bin, "task"), stand)

	for _, c := range []struct {
		name  string
		depth []string
		want  string
	}{
		{"a whole checkout", nil, fork},
		{"a shallow checkout", []string{"--depth=1"}, "shallow"},
	} {
		dir := filepath.Join(t.TempDir(), "checkout")
		git(parsed.Run{}, append(append([]string{"clone", "-q", "--branch", "change"}, c.depth...), from, dir)...)
		out, errs, err := upstream.Invoke(parsed.Run{In: dir, Env: []string{
			"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(),
			"COMMAND=task gate:x", "MAIN=main", "BASE=" + tip,
		}}, "bash", "-c", script)
		if err != nil {
			t.Errorf("%s: main-gate failed: %v\n%s%s", c.name, err, out, errs)
			continue
		}
		if !strings.Contains(string(out), c.want) {
			t.Errorf("%s: the gate saw %q, want %q", c.name, out, c.want)
		}
		if !strings.Contains(string(out), "runs main's\n") {
			t.Errorf("%s: a script the gate runs is the change's and not main's: %q", c.name, out)
		}
	}
}
