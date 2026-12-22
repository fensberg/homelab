package console

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Output that is not going to a terminal carries no colour codes. They once
// went out unconditionally and reached a pull request comment as literal
// "^[[32m[ok]^[[0m", which nobody could read.
func TestNothingPrintedToAPipeCarriesAnEscapeCode(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	useColor = isTerminal(w) && os.Getenv("NO_COLOR") == ""
	Phase("render", "a description")
	Elapsed(3 * time.Second)
	Info("info")
	Ok("ok")
	Warn("warn")
	Fail("fail")
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)

	if strings.Contains(string(out), "\033") {
		t.Errorf("output to a pipe carries escape codes:\n%q", out)
	}
	for _, want := range []string{"RENDER", "(3s)", "-> info", "[ok] ok", "[!!] warn", "[FAIL] fail"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

// A run in Actions, or anywhere that says it is CI, prints where anybody
// can read; a run that says neither does not.
func TestARunIsPublishedOnlyWhereItSaysItIsInCI(t *testing.T) {
	for name, c := range map[string]struct {
		actions, ci string
		want        bool
	}{
		"a workstation":      {"", "", false},
		"Actions":            {"true", "", true},
		"some other CI":      {"", "true", true},
		"a variable set off": {"false", "false", false},
	} {
		t.Setenv(ActionsVariable, c.actions)
		t.Setenv("CI", c.ci)
		if got := Published(); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

// What a step hands on is added to what it handed on before, a value of two
// lines is refused, and so is a file that cannot be written.
func TestAStepHandsItsOutputsOnALineEach(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	t.Setenv(OutputVariable, out)
	for _, name := range []string{"first", "second"} {
		if err := HandOn(name, "[]"); err != nil {
			t.Fatal(err)
		}
	}
	if err := HandOn("third", "a\nfourth=b"); err == nil {
		t.Error("a value of two lines was handed on, and the second is another output")
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "first=[]\nsecond=[]\n" {
		t.Errorf("handed on %q (%v)", b, err)
	}
	t.Setenv(OutputVariable, filepath.Join(t.TempDir(), "no", "such", "place"))
	if err := HandOn("first", "[]"); err == nil {
		t.Error("an output that could not be written was said to be")
	}
	t.Setenv(OutputVariable, "")
	if err := HandOn("first", "[]"); err != nil {
		t.Errorf("at a terminal there is nobody to hand it to, and that failed: %v", err)
	}
}
