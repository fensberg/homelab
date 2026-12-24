package repo

import (
	"fmt"
	"homelab/tests/parsed"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The gate that enforces coverage, tested by running it.
//
// It was on the block list, and it was the entry that mattered most: this
// script decides whether every other coverage number is acceptable, and
// nothing had ever executed it. The only test that mentioned it read one line
// of the workflow that calls it - which is a change detector, and passes
// forever while the behaviour rots.
//
// Run against a fixture baseline rather than the repository's own, so the
// cases are chosen rather than whatever the project's floors happen to be
// today, and so raising a real floor cannot turn this red.
func runGate(t *testing.T, baseline, language, current string) (stdout, stderr string, code int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "baseline.json")
	if err := os.WriteFile(path, []byte(baseline), 0o600); err != nil {
		t.Fatalf("writing the fixture baseline: %v", err)
	}

	// Every input this depends on is stated, so the result is about the script
	// rather than about the machine: no inherited GITHUB_STEP_SUMMARY to write
	// into, and the tolerance pinned rather than taken from the environment.
	out, errb, err := repository(t).Invoke(parsed.Run{Env: []string{
		"BASELINE_FILE=" + path,
		"COVERAGE_TOLERANCE=0.5",
		"GITHUB_STEP_SUMMARY=" + filepath.Join(dir, "summary.md"),
	}}, "bash", parsed.Here("scripts/coverage-gate.sh"), language, current)
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return string(out), string(errb), exit.ExitCode()
		}
		t.Fatalf("running the gate: %v", err)
	}
	return string(out), string(errb), 0
}

const gateFixture = `{"baselines": {"go/example": 40, "js": 0}}`

func TestTheCoverageGateHoldsItsFloor(t *testing.T) {
	light(t)
	for _, tc := range []struct {
		name     string
		current  string
		wantCode int
		why      string
	}{
		{
			name: "above the baseline passes", current: "55.0", wantCode: 0,
			why: "an improvement must not fail, or nobody adds tests",
		},
		{
			name: "exactly at the baseline passes", current: "40.0", wantCode: 0,
			why: "the ratchet holds ground; standing still is explicitly allowed",
		},
		{
			// The tolerance exists because the same code measures a shade
			// differently run to run. It is a tolerance, not a second floor.
			name: "inside the tolerance passes", current: "39.6", wantCode: 0,
			why: "run-to-run wobble must not fail a change that added nothing",
		},
		{
			name: "below the floor fails", current: "39.4", wantCode: 1,
			why: "this is the entire point of the script",
		},
		{
			name: "far below the floor fails", current: "1.0", wantCode: 1,
			why: "a collapse must not be reported as a pass",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := runGate(t, gateFixture, "go/example", tc.current)
			if code != tc.wantCode {
				t.Errorf("coverage %s against a baseline of 40 exited %d, want %d - %s\n%s",
					tc.current, code, tc.wantCode, tc.why, stderr)
			}
		})
	}
}

// The failures that are not about the number, and each must be loud rather
// than treated as a pass. A gate that cannot tell whether it should pass has
// to refuse: "I was not told what belongs here" and "nothing is wrong" look
// identical in an exit code, and only one of them is ever true.
func TestTheCoverageGateRefusesWhatItCannotJudge(t *testing.T) {
	light(t)
	for _, tc := range []struct {
		name, baseline, language, current, mentions string
	}{
		{
			name: "a language with no baseline", baseline: gateFixture,
			language: "go/nothing-declares-this", current: "50",
			mentions: "declares no baseline",
		},
		{
			name: "a percentage that is not a number", baseline: gateFixture,
			language: "go/example", current: "not-a-number",
			mentions: "is not a percentage",
		},
		{
			name: "no baseline file at all", baseline: "", language: "go/example", current: "50",
			mentions: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			var stderr string
			if tc.baseline == "" {
				// Point it at a path that does not exist, which is the case a
				// typo in the workflow would produce.
				_, errb, err := repository(t).Invoke(parsed.Run{Env: []string{"BASELINE_FILE=" + filepath.Join(t.TempDir(), "absent.json")}},
					"bash", parsed.Here("scripts/coverage-gate.sh"), tc.language, tc.current)
				exit, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatalf("a missing baseline file did not fail the gate at all: %v", err)
				}
				code, stderr = exit.ExitCode(), string(errb)
			} else {
				_, stderr, code = runGate(t, tc.baseline, tc.language, tc.current)
			}

			if code != 2 {
				t.Errorf("exited %d, want 2. A gate that cannot judge must say so distinctly from one that judged and failed - %s", code, stderr)
			}
			if tc.mentions != "" && !strings.Contains(stderr, tc.mentions) {
				t.Errorf("the message does not say %q, so nobody can tell what was wrong:\n%s", tc.mentions, stderr)
			}
		})
	}
}

// The job summary says what changed. A module holding at its floor said so
// fifteen times over and hid the one that had moved.
func TestTheCoverageGateOnlyWritesWhatChangedToTheSummary(t *testing.T) {
	light(t)
	dir := t.TempDir()
	baseline := filepath.Join(dir, "baseline.json")
	if err := os.WriteFile(baseline, []byte(gateFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	summary := filepath.Join(dir, "summary.md")
	gate := func(current string) {
		if _, errb, err := repository(t).Invoke(parsed.Run{Env: []string{
			"BASELINE_FILE=" + baseline, "COVERAGE_TOLERANCE=0.5", "GITHUB_STEP_SUMMARY=" + summary,
		}}, "bash", parsed.Here("scripts/coverage-gate.sh"), "go/example", current); err != nil {
			t.Fatalf("running the gate: %v\n%s", err, errb)
		}
	}
	gate("40.0")
	if _, err := os.Stat(summary); !os.IsNotExist(err) {
		t.Error("a module holding at its floor wrote to the job summary")
	}
	gate("55.0")
	if _, err := os.Stat(summary); err != nil {
		t.Errorf("a module above its floor did not reach the job summary: %v", err)
	}
}

// toolLog is a directory stand-ins write what they were asked into, one file
// each, and a way to read one back.
func toolLog(t *testing.T) (dir string, read func(name string) string) {
	t.Helper()
	dir = t.TempDir()
	return dir, func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
}

// The unit tier tests every Go module, found and not listed, and holds each
// to its own floor; then the test module's helpers to theirs, the guards that
// own this lane, and every root's tofu test. A floor the gate refuses fails
// the tier.
func TestTheUnitTierTestsEveryModuleAndHoldsEachToItsFloor(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/test/unit.sh")
	root.Write(t, "scripts/alpha/go.mod", "module alpha\n")
	root.Write(t, "scripts/notes/README.md", "no module\n")
	root.Write(t, ".github/workflows/shared/beta/go.mod", "module beta\n")
	root.Write(t, "modules/thing/tests/one.tftest.hcl", "run \"x\" {}\n")
	root.Write(t, "management/root/tests/two.tftest.hcl", "run \"y\" {}\n")
	root.Write(t, "management/thing/.terraform.lock.hcl", "the root's\n")
	root.WriteExecutable(t, "scripts/coverage-gate.sh", `echo "$*" >> "`+logs+`/gate"; [ "$1" != "$REFUSE" ]`+"\n")
	root.Commit(t, "fixture")
	path := fakeTools(t, map[string]string{
		"go": `echo "$*" >> "` + logs + `/go"
for a in "$@"; do case "$a" in -coverprofile=*) touch "${a#-coverprofile=}" ;; esac; done
case "$*" in
*"tool cover"*alpha*) echo "total: (statements) 41.5%" ;;
*"tool cover"*beta*) echo "total: (statements) 62.0%" ;;
*"tool cover"*) echo "total: (statements) 70.25%" ;;
*" list "*) printf 'homelab/tests/parsed\nhomelab/tests/fixture\n' ;;
esac
`,
		"tofu": `echo "$*" >> "` + logs + `/tofu"
if [ "$*" = "-chdir=modules/thing test" ]; then cat modules/thing/.terraform.lock.hcl > "` + logs + `/locks" || true; fi`,
	})
	run := func(env ...string) error {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir(),
			"GIT_CONFIG_GLOBAL=/dev/null", "OWN_LANE_TESTS=^TestOwn$", "GO_COVERAGE_PROFILES=" + t.TempDir()}, env...)},
			"bash", "scripts/tasks/test/unit.sh")
		if err != nil {
			return fmt.Errorf("%w\n%s%s", err, out, errs)
		}
		return nil
	}
	if err := run(); err != nil {
		t.Fatalf("the unit tier failed: %v", err)
	}
	gate := read("gate")
	for _, want := range []string{"go/alpha 41.5\n", "go/beta 62.0\n", "go/tests-helpers 70.25\n"} {
		if !strings.Contains(gate, want) {
			t.Errorf("the gate was not asked %q:\n%s", want, gate)
		}
	}
	if strings.Contains(gate, "notes") {
		t.Errorf("a directory with no module was held to a floor:\n%s", gate)
	}
	gotGo := read("go")
	for _, want := range []string{"test -C scripts/alpha/ -covermode=atomic", "test -C .github/workflows/shared/beta/ -covermode=atomic",
		"homelab/tests/parsed homelab/tests/fixture", "test -C tests/go ./repo/ -run ^TestOwn$"} {
		if !strings.Contains(gotGo, want) {
			t.Errorf("go was not asked %q:\n%s", want, gotGo)
		}
	}
	tofu := read("tofu")
	for _, want := range []string{"-chdir=modules/thing test", "-chdir=management/root test",
		// A lock that does not hold a provider is refused, not added to.
		"-chdir=modules/thing init -backend=false -input=false -lockfile=readonly"} {
		if !strings.Contains(tofu, want) {
			t.Errorf("tofu was not asked %q:\n%s", want, tofu)
		}
	}
	if got := read("locks"); got != "the root's\n" {
		t.Errorf("the module was tested on the providers of %q, not of the root that runs it", got)
	}
	if err := run("REFUSE=go/beta"); err == nil {
		t.Error("a module the gate refused passed the tier")
	}
}

// The frontend tier installs from the lockfile, typechecks, tests with
// coverage, and holds the coverage to its floor; a coverage it cannot read
// is handed to the gate as nothing, which the gate refuses, rather than
// skipping the gate.
func TestTheFrontendTierHoldsTheCoverageItMeasured(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/test/frontend.sh")
	root.WriteExecutable(t, "scripts/coverage-gate.sh", `echo "$*" >> "`+logs+`/gate"`+"\n")
	path := fakeTools(t, map[string]string{
		"pnpm": `echo "$*" >> "` + logs + `/pnpm"; [ "$1" != "${FAIL:-}" ]`,
		"node": `[ -n "${PCT:-}" ] || exit 1; echo "$PCT"`,
	})
	run := func(env ...string) error {
		t.Helper()
		_, _, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir()}, env...)},
			"bash", "scripts/tasks/test/frontend.sh")
		return err
	}
	if err := run("PCT=81.2"); err != nil {
		t.Fatalf("the frontend tier failed: %v", err)
	}
	if got := read("pnpm"); got != "install --frozen-lockfile\ntypecheck\ntest:coverage\n" {
		t.Errorf("pnpm was asked\n%s", got)
	}
	if got := read("gate"); got != "js 81.2\n" {
		t.Errorf("the gate was asked %q", got)
	}
	if err := run(); err != nil || !strings.HasSuffix(read("gate"), "js 0\n") {
		t.Errorf("a coverage that could not be read was not handed to the gate as nothing: %v\n%s", err, read("gate"))
	}
	if err := run("PCT=90", "FAIL=typecheck"); err == nil {
		t.Error("a typecheck that failed passed the tier")
	}
}
