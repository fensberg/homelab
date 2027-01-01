package repo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// The action every command that reaches the vault runs through (#970).
var maskedAction = workflowPath("masked/action.yml")

// maskedValue is the one value the stand-in vault holds.
const maskedValue = "valueofthevault"

// fakeVault is 1Password as the action uses it: one vault, one item with a
// value and an empty field, and `op run`, which hands the command the value
// and masks it - everywhere, or only where it stands as a word of its own,
// as FAKE_MASKING says.
const fakeVault = `#!/usr/bin/env bash
set -euo pipefail
value=` + maskedValue + `
case "$1 ${2:-}" in
  "vault list") echo '[{"id":"v1"}]' ;;
  "item list") if [ -n "${FAKE_EMPTY:-}" ]; then echo '[]'; else echo '[{"id":"i1"}]'; fi ;;
  "item get") echo "{\"id\":\"i1\",\"fields\":[{\"id\":\"f1\",\"value\":\"$value\"},{\"id\":\"f2\",\"value\":\"\"}]}" ;;
  "run --env-file")
    file="$3"; shift 4
    while IFS='=' read -r name ref; do
      [ "$ref" = op://v1/i1/f1 ] || { echo "no such reference" >&2; exit 1; }
      export "$name=$value"
    done < "$file"
    case "$FAKE_MASKING" in
      everywhere) pattern="$value" ;;
      word) pattern="\\b$value\\b" ;;
    esac
    set +e
    "$@" 2>>"$HOME/beside" | sed -uE "s/$pattern/<concealed by 1Password>/g"
    exit "${PIPESTATUS[0]}" ;;
  *) echo "the stand-in vault does not answer: $*" >&2; exit 1 ;;
esac
`

// maskedRun runs the action's step as shipped against the stand-in vault,
// with a command that leaves a mark, prints a machine named for the value,
// says the same as an output, and exits 3.
func maskedRun(t *testing.T, env ...string) (code int, ran bool, said, record, logs string) {
	t.Helper()
	if !repository(t).Exists(maskedAction) {
		t.Fatalf("%s does not exist: no job can reach the vault with its values masked", maskedAction)
	}
	var action struct {
		Runs struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	repository(t).YAMLInto(t, maskedAction, &action)
	if len(action.Runs.Steps) != 1 {
		t.Fatalf("%s has %d steps; the proof and the command it guards are one step, so neither runs without the other", maskedAction, len(action.Runs.Steps))
	}
	scratch, bin := t.TempDir(), t.TempDir()
	parsed.WriteProgram(t, filepath.Join(bin, "op"), fakeVault)
	run := parsed.Run{In: scratch, Bare: true, Env: append(env,
		"PATH="+bin+":"+os.Getenv("PATH"), "HOME="+scratch, "RUNNER_TEMP="+scratch,
		"GITHUB_OUTPUT="+filepath.Join(scratch, "output"),
		"MASKED_RECORD=record",
		"OP_SERVICE_ACCOUNT_TOKEN=x",
		`MASKED_RUN=touch ran; echo "machine $MASKED_1-wk-201"; echo "warns" >&2; echo "machine=$MASKED_1-wk-201" >> "$GITHUB_OUTPUT"; exit 3`)}
	stdout, stderr, runErr := repository(t).Invoke(run, "bash", "-eo", "pipefail", "-c", action.Runs.Steps[0].Run)
	// The step's exit is what it says; failing to run it at all is the test's.
	var exit *exec.ExitError
	switch {
	case runErr == nil:
	case errors.As(runErr, &exit):
		code = exit.ExitCode()
	default:
		t.Fatal(runErr)
	}
	// A file the action did not write is a file it refused to write, and
	// reads as nothing; any other failure to read it is the test's.
	written := func(name string) string {
		body, err := os.ReadFile(filepath.Join(scratch, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(body)
	}
	_, statErr := os.Stat(filepath.Join(scratch, "ran"))
	if statErr != nil && !os.IsNotExist(statErr) {
		t.Fatal(statErr)
	}
	output, kept := written("output"), written("record")
	left, err := os.ReadDir(scratch)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		if strings.HasPrefix(e.Name(), "masked.") {
			t.Errorf("the action left %s behind: the references it read stay on the runner", e.Name())
		}
	}
	// op hides values in two streams at once, and stops dead when both write in
	// the same moment: a converge was cut off by it on 2027-01-01.
	if beside := written("beside"); beside != "" {
		t.Errorf("1Password was given a second stream to mask, and it crashes on two:\n%s", beside)
	}
	return code, statErr == nil, output, kept, string(stdout) + string(stderr)
}

// A value 1Password masks wherever it appears is masked inside a machine's
// name, in the log, the record and the outputs, and the command's own exit
// is the step's.
func TestAVaultValueInsideAMachinesNameIsMaskedEverywhereTheActionWrites(t *testing.T) {
	light(t)
	code, ran, said, record, logs := maskedRun(t, "FAKE_MASKING=everywhere")
	if !ran {
		t.Fatalf("the command did not run, though every value was masked:\n%s", logs)
	}
	if code != 3 {
		t.Errorf("the step exited %d; the command exited 3, and a converge's verdict is its exit", code)
	}
	for what, text := range map[string]string{"the log": logs, "the record": record, "the outputs": said} {
		if strings.Contains(text, maskedValue) {
			t.Errorf("a vault value reached %s:\n%s", what, text)
		}
		if !strings.Contains(text, "<concealed by 1Password>-wk-201") {
			t.Errorf("%s does not hold what the command said, masked:\n%s", what, text)
		}
	}
	if !strings.HasPrefix(said, "said={") {
		t.Errorf("the outputs are not one JSON object under said:\n%s", said)
	}
}

// 1Password that masks a value only where it stands alone leaves a machine
// named for it showing. The action proves that before the command and does
// not run it, and says so without printing what it saw.
func TestAVaultValueLeftShowingInsideAWordStopsTheCommand(t *testing.T) {
	light(t)
	code, ran, said, record, logs := maskedRun(t, "FAKE_MASKING=word")
	if ran {
		t.Errorf("the command ran though 1Password left a value showing inside a longer word")
	}
	if code == 0 || code == 3 {
		t.Errorf("the step exited %d; it should refuse, not pass on the command's own exit", code)
	}
	if strings.Contains(logs+record+said, maskedValue) {
		t.Errorf("refusing, the action printed the value it found showing:\n%s", logs)
	}
	if !strings.Contains(logs, "Refusing to run") {
		t.Errorf("the action did not say why it refused:\n%s", logs)
	}
}

// A token that reads nothing proves nothing about masking, so nothing runs.
func TestATokenThatReadsNoValueRunsNothing(t *testing.T) {
	light(t)
	code, ran, _, _, logs := maskedRun(t, "FAKE_MASKING=everywhere", "FAKE_EMPTY=1")
	if ran || code == 0 {
		t.Errorf("with no value to mask the command ran (exit %d):\n%s", code, logs)
	}
	if !strings.Contains(logs, "reads no value") {
		t.Errorf("the action did not refuse for having nothing to mask:\n%s", logs)
	}
}
