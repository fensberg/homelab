package main

import (
	"reflect"
	"testing"
)

// The required list is read from OpenTofu with its comments left out, and
// a source without one has none.
func TestTheRequiredChecksAreReadFromTheirDeclaration(t *testing.T) {
	source := "x = 1\nrequired_checks = [\n  # \"not this\"\n  \"one\",\n  \"two\", \"three\",\n]\ny = [\"after\"]\n"
	if got := requiredIn(source); !reflect.DeepEqual(got, []string{"one", "two", "three"}) {
		t.Errorf("got %v", got)
	}
	if got := requiredIn("nothing here"); got != nil {
		t.Errorf("got %v from a source with no list", got)
	}
}

// Each issue a comment names is read once, in order, and only a test whose
// own comment cites one is a guard.
func TestAGuardIsATestWhoseCommentCitesAnIssue(t *testing.T) {
	if got := cited("see #12, then #3 and #12 again; not a#4b or #x"); !reflect.DeepEqual(got, []int{12, 3}) {
		t.Errorf("got %v", got)
	}
	source := "// Cites #7.\nfunc TestCites(t *testing.T) {}\n\n// Cites nothing.\nfunc TestQuiet(t *testing.T) {}\n\nfunc TestBare(t *testing.T) {}\n"
	want := []guard{{Kind: "Go test", Name: "TestCites", File: "g_test.go", Issues: []int{7}}}
	if got := goGuardsIn("g_test.go", source); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// The history gives each required set from the day it landed, each guard
// and rule citing an issue with the day it landed, and each edit to a file.
func TestTheHistoryIsReadFromGit(t *testing.T) {
	h := history{smallHistory(t), "HEAD"}

	reqs, err := h.requirements()
	if err != nil || len(reqs) != 1 || !reqs[0].From.Equal(at("2026-01-10T00:00:00Z")) ||
		!reflect.DeepEqual(reqs[0].Checks, []string{"tests passed", "Gate"}) {
		t.Errorf("got %+v, %v", reqs, err)
	}

	guards, err := h.guards("guards", "rules")
	want := []guard{
		{Kind: "Go test", Name: "TestNothingTwice", File: "guards/a_test.go", Issues: []int{12}, Added: at("2026-01-01T00:00:00Z")},
		{Kind: "Conftest rule", Name: "kept", File: "rules/kept/kept.rego", Issues: []int{13, 99}, Added: at("2026-01-01T00:00:00Z")},
	}
	if err != nil || len(guards) != 2 {
		t.Fatalf("got %+v, %v", guards, err)
	}
	for i := range want {
		if !reflect.DeepEqual(guards[i].Issues, want[i].Issues) || guards[i].Name != want[i].Name ||
			guards[i].File != want[i].File || !guards[i].Added.Equal(want[i].Added) {
			t.Errorf("guard %d: got %+v, want %+v", i, guards[i], want[i])
		}
	}

	edits, err := h.edits("GUIDE.md")
	if err != nil || len(edits) != 3 {
		t.Errorf("got %v, %v; want three edits", edits, err)
	}

	gone := history{t.TempDir(), "HEAD"}
	if _, err := gone.requirements(); err == nil {
		t.Error("a directory that is not a repository should be an error")
	}
	if _, err := gone.guards("guards", "rules"); err == nil {
		t.Error("a directory that is not a repository should be an error")
	}
	if _, err := gone.edits("GUIDE.md"); err == nil {
		t.Error("a directory that is not a repository should be an error")
	}
	if _, err := times("not-a-date"); err == nil {
		t.Error("a date that is not one should be an error")
	}
}

// A guard whose commit took another test away may be that test under a new
// name, and says so; one moved between files under its own name does not.
func TestAGuardThatMayReplaceAnotherSaysSo(t *testing.T) {
	const moved = "package guards\n\n// Kept (#1).\nfunc TestKept(t *testing.T) {}\n"
	dir := fixture(t, []struct {
		When  string
		Files map[string]string
	}{
		{"2026-01-01T00:00:00Z", map[string]string{"guards/a_test.go": "package guards\n\nfunc TestOld(t *testing.T) {}\n", "elsewhere/k_test.go": moved}},
		{"2026-01-02T00:00:00Z", map[string]string{"guards/a_test.go": "package guards\n\n// New (#2).\nfunc TestNew(t *testing.T) {}\n"}},
		{"2026-01-03T00:00:00Z", map[string]string{"elsewhere/k_test.go": "package elsewhere\n", "guards/k_test.go": moved}},
	})
	h := history{dir, "HEAD"}
	guards, err := h.guards("guards", "rules")
	if err != nil || len(guards) != 2 {
		t.Fatalf("got %+v, %v", guards, err)
	}
	if g := guards[0]; g.Name != "TestNew" || !g.Replaces {
		t.Errorf("a guard added as another went should say it may replace it: %+v", g)
	}
	if g := guards[1]; g.Name != "TestKept" || g.Replaces || !g.Added.Equal(at("2026-01-01T00:00:00Z")) {
		t.Errorf("a guard moved under its own name keeps its first day: %+v", g)
	}
	if moving, err := h.retires("HEAD"); err != nil || moving {
		t.Errorf("a move under the same name is not a retirement: %v, %v", moving, err)
	}
	if got, err := h.declaredTests(); err != nil || !reflect.DeepEqual(got, map[string]bool{"TestNew": true, "TestKept": true}) {
		t.Errorf("got %v, %v", got, err)
	}
	gone := history{t.TempDir(), "HEAD"}
	if _, err := gone.declaredTests(); err == nil {
		t.Error("a directory that is not a repository should be an error")
	}
	if _, err := gone.retires("HEAD"); err == nil {
		t.Error("a directory that is not a repository should be an error")
	}
}
