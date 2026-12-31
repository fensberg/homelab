package repo

import (
	"os"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// The weakening gate, whole (#1067): main's rule judging a change by what it
// takes away from the checks, read by git, Semgrep, OPA and Conftest. Run as
// a person runs it at a terminal, with the rule taken from the commit the
// change left: the same script a job runs, minus the image it runs it in.
func TestAWeakeningComesAlone(t *testing.T) {
	heavy(t, "runs Semgrep, OPA and Conftest over four changes, seconds each")
	// covers: shell:scripts/tasks/gate/weakening.sh
	// covers: shell:scripts/tasks/gate/weakening/judge.sh
	root := repository(t).CopyOf(t,
		"scripts/tasks/gate/weakening.sh",
		"scripts/tasks/gate/weakening/judge.sh",
		"scripts/tasks/gate/weakening/go-tests.yml",
		"policy/conftest/lib/lib.rego",
		"policy/conftest/rules/weakening/replaced.rego",
		"policy/conftest/rules/weakening/weakening.rego",
		"policy/conftest/rules/site_updates_are_run/site_updates_are_run.rego",
	)
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	guards := func(tests ...string) string {
		body := "package x\n\nimport \"testing\"\n"
		for _, name := range tests {
			body += "\nfunc " + name + "(t *testing.T) {\n\tif 1 != 1 {\n\t\tt.Errorf(\"no\")\n\t}\n}\n"
		}
		return body
	}
	root.Write(t, "tests/go/x/x_test.go", guards("TestKept", "TestGoes"))
	root.Write(t, "scripts/x/x.go", "package x\n\nvar before = true\n")
	root.Commit(t, "main")
	main := git("rev-parse", "HEAD")
	// The code changes rather than only grows, so taking it back gains a
	// line: a revert of it is not a retirement, and only being read as the
	// revert it is lets it through.
	root.Write(t, "tests/go/x/y_test.go", guards("TestAdded"))
	root.Write(t, "scripts/x/x.go", "package x\n\nvar gained = true\n")
	root.Commit(t, "main gains a guard, and the code it guards")
	gained := git("rev-parse", "HEAD")

	// judge runs the gate as task gate:weakening does, or, judging, the
	// script it hands the judging to, which a job runs in the checks image.
	judge := func(name, from string, judging bool, change func()) (string, error) {
		t.Helper()
		git("checkout", "-q", "-b", name, from)
		change()
		run := parsed.Run{Env: []string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GITHUB_ACTIONS=false",
			"BASE=" + gained, "HEAD=" + git("rev-parse", "HEAD"), "RULES_FROM=" + main,
		}, Bare: true}
		var out, errs []byte
		var err error
		if judging {
			out, errs, err = root.Invoke(run, "bash", "scripts/tasks/gate/weakening/judge.sh")
		} else {
			out, errs, err = root.Invoke(run, "bash", "scripts/tasks/gate/weakening.sh")
		}
		return string(out) + string(errs), err
	}

	out, err := judge("beside", gained, false, func() {
		root.Write(t, "tests/go/x/x_test.go", guards("TestKept"))
		root.Write(t, "scripts/x/x.go", "package x\n\nvar changed = true\n")
		root.Commit(t, "a guard goes, and code changes beside it")
	})
	if err == nil || !strings.Contains(out, "TestGoes gone") || !strings.Contains(out, "scripts/x/x.go") {
		t.Errorf("a guard removed beside a change to code was not refused naming both:\n%s", out)
	}

	out, err = judge("alone", gained, false, func() {
		root.Write(t, "tests/go/x/x_test.go", guards("TestKept"))
		root.Commit(t, "a guard goes, alone")
	})
	if err != nil || !strings.Contains(out, "TestGoes gone") {
		t.Errorf("a guard removed alone was refused, or passed without saying what it weakens: %v\n%s", err, out)
	}

	// A retirement: the guard goes with the code it guarded, and the code
	// only loses (#1135). Neither could go first.
	out, err = judge("retired", gained, false, func() {
		root.Remove(t, "tests/go/x/y_test.go")
		root.Write(t, "scripts/x/x.go", "package x\n")
		root.Commit(t, "the guard goes with what it guarded")
	})
	if err != nil || !strings.Contains(out, "TestAdded gone") || !strings.Contains(out, "only loses: scripts/x/x.go") {
		t.Errorf("a guard retired with the code it guarded, and nothing gained, was refused, or passed without saying so: %v\n%s", err, out)
	}

	// Between main's tip and the change, everything main gained since the
	// change left it reads as something the change took away: a guard main
	// added looked removed, and the change was refused for it (#692).
	out, err = judge("behind", main, false, func() {
		root.Write(t, "docs/x.md", "the change's own\n")
		root.Commit(t, "a change main has moved on from")
	})
	if err != nil || strings.Contains(out, "TestAdded") {
		t.Errorf("a change main has moved on from was judged by what main gained since: %v\n%s", err, out)
	}

	out, err = judge("revert", gained, true, func() {
		// Its guard and its code go together, which is refused unless the
		// change is read as the revert it is: by what git revert writes.
		root.Remove(t, "tests/go/x/y_test.go")
		root.Write(t, "scripts/x/x.go", "package x\n\nvar before = true\n")
		root.Commit(t, "Revert \"main gains a guard, and the code it guards\"\n\nThis reverts commit "+gained+".")
	})
	if err != nil || !strings.Contains(out, "a revert of "+gained) {
		t.Errorf("a revert of the commit that added a guard and its code was refused, or not read as a revert: %v\n%s", err, out)
	}

	// Where the change left main cannot be read - a shallow checkout hides
	// it, as a change with no commit in common with main does - and the
	// judge says so rather than failing without a word (#1145).
	git("checkout", "-q", "--orphan", "unrelated")
	root.Commit(t, "a history of its own")
	out, err = judge("shares-nothing", git("rev-parse", "HEAD"), true, func() {})
	if err == nil || !strings.Contains(out, "is the checkout shallow?") {
		t.Errorf("a change with no commit in common with main was not refused saying why: %v\n%s", err, out)
	}
}

// At push a weakening is told of and never refused, because one may be meant.
// What the judge said is shown whole, and a change that weakens nothing is
// told of nothing.
func TestAPushIsWarnedOfAWeakeningAndGoesOn(t *testing.T) {
	light(t)
	const judge = "scripts/tasks/gate/weakening/judge.sh"
	for name, c := range map[string]struct{ judged, says string }{
		"a weakening": {"echo 'one guard is gone'; exit 1", "one guard is gone"},
		"none":        {"echo 'nothing is weakened'", ""},
	} {
		tree := repository(t).CopyOf(t, "scripts/tasks/gate/weakening.sh", judge)
		tree.Write(t, judge, c.judged+"\n")
		stdout, stderr, err := tree.Invoke(parsed.Run{Env: []string{"GITHUB_ACTIONS="}}, "bash", "scripts/tasks/gate/weakening.sh", "--warn")
		if err != nil {
			t.Errorf("%s stopped the push, and it is only to warn: %v\n%s", name, err, stderr)
		}
		if said := string(stdout); !strings.Contains(said, c.says) || (c.says == "") != (said == "") {
			t.Errorf("%s: the push was told %q, and it should be told %q", name, said, c.says)
		}
	}
}
