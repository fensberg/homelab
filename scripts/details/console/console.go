// Package console prints what a lifecycle program is doing: the banner between
// phases, and the one-line [ok] / [!!] / [FAIL] marks under it. Shared, so the
// contractor and the lawyer read the same way in a terminal and in a pull
// request comment.
package console

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Colour is written only to a terminal.
//
// These codes used to go out unconditionally, so a converge's output reached a
// pull request comment as literal escape sequences - "^[[32m[ok]^[[0m" - which
// is unreadable and made a comment nobody could act on. A pipe is not a
// terminal and never wants them.
//
// NO_COLOR is honoured because it is the convention, and because it gives
// anyone debugging a captured log a way to reproduce what CI sees.
var useColor = isTerminal(os.Stdout) && os.Getenv("NO_COLOR") == ""

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// paint wraps s in a colour, or returns it untouched when nothing will render
// the escape sequences.
func paint(color, s string) string {
	if !useColor {
		return s
	}
	return color + s + colorReset
}

const (
	colorCyan   = "\033[36m"
	colorGray   = "\033[90m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorRed    = "\033[31m"
	colorReset  = "\033[0m"
)

var phaseNum int

// WritePhase prints the banner between phases. Numbering is process-global,
// matching the original script's behaviour of counting phases as they run
// rather than their fixed position in the full sequence - so `-from Compute`
// prints "PHASE 1: COMPUTE", not "PHASE 5".
func Phase(name, description string) {
	phaseNum++
	bar := strings.Repeat("=", 72)
	fmt.Println()
	fmt.Println(paint(colorCyan, bar))
	fmt.Println(paint(colorCyan, fmt.Sprintf(" PHASE %d : %s", phaseNum, strings.ToUpper(name))))
	fmt.Println(paint(colorGray, " "+description))
	fmt.Println(paint(colorCyan, bar))
}

// Elapsed reports how long a phase took.
//
// Added because "that takes a long time" was the only thing anyone could say
// about a run: the banners say what is happening and nothing says for how
// long, so there is no way to tell a phase that is slow from one that is
// stuck without watching it.
func Elapsed(d time.Duration) {
	fmt.Printf("  %s\n", paint(colorGray, fmt.Sprintf("(%s)", d.Round(time.Second))))
}

// Published reports whether what this run prints is world-readable. A run in
// Actions lands in a public repository's log; the same command on a
// workstation does not, and the two are owed different amounts of detail.
func Published() bool {
	return InActions() || os.Getenv("CI") == "true"
}

// InActions reports whether this run is a job in GitHub Actions, by the
// variable the platform sets on every one.
func InActions() bool {
	return os.Getenv(ActionsVariable) == "true"
}

// ActionsVariable is the variable the platform sets to "true" on every job,
// named once so a test that sets it and the code that reads it cannot part.
const ActionsVariable = "GITHUB_ACTIONS"

// OutputVariable names the file a step of GitHub Actions writes its outputs
// to, one name=value a line. It is not set anywhere else.
const OutputVariable = "GITHUB_OUTPUT"

// HandOn writes one output of the step this runs in, for a later step or job
// to read. At a terminal there is nobody to hand it to, and it does nothing.
// The value is one line: a second would be read as another output.
func HandOn(name, value string) error {
	path := os.Getenv(OutputVariable)
	if path == "" {
		return nil
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("the output %s is more than one line", name)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s=%s\n", name, value)
	return errors.Join(err, f.Close())
}

func Info(msg string) { fmt.Printf("  -> %s\n", msg) }
func Ok(msg string)   { fmt.Printf("  %s %s\n", paint(colorGreen, "[ok]"), msg) }
func Warn(msg string) { fmt.Printf("  %s %s\n", paint(colorYellow, "[!!]"), msg) }
func Fail(msg string) { fmt.Printf("  %s %s\n", paint(colorRed, "[FAIL]"), msg) }
