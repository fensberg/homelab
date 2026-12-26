package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A fix of a package only the lock names is let past the week, by its name
// and version. Nothing else is: not a version that mends nothing, not a fix
// of a line the lock does not hold, and not one that is under a day old.
func TestAFixInTheLockDoesNotWaitTheWeek(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	advisory := func(name, in, fix string) string {
		return `{"html_url":"https://a/1","vulnerabilities":[{"package":{"name":"` + name + `"},"vulnerable_version_range":"` + in + `","first_patched_version":` + fix + `}]}`
	}
	const old, young = "2026-12-18T00:00:00Z", "2026-12-20T00:00:00Z"
	for name, c := range map[string]struct {
		held     []string
		advisory string
		since    string
		want     []string
		says     string
	}{
		"a fix of two days":            {[]string{"p@1.0.0"}, advisory("p", "< 1.0.1", `"1.0.1"`), old, []string{"p@1.0.1"}, "1 fixes do not wait"},
		"a package in a scope":         {[]string{"@s/p@1.0.0"}, advisory("@s/p", "< 1.0.1", `"1.0.1"`), old, []string{"@s/p@1.0.1"}, ""},
		"a fix of twelve hours":        {[]string{"p@1.0.0"}, advisory("p", "< 1.0.1", `"1.0.1"`), young, nil, "Waiting out its first day::p@1.0.1"},
		"no fix announced":             {[]string{"p@1.0.0"}, advisory("p", "<= 1.0.0", `null`), old, nil, "no fix announced::p 1.0.0"},
		"another line's fix":           {[]string{"p@1.0.0"}, advisory("p", ">= 2.0.0, < 2.0.1", `"2.0.1"`), old, nil, "0 fixes"},
		"a package beside it":          {[]string{"p@1.0.0"}, advisory("p-rails", "< 1.0.1", `"1.0.1"`), old, nil, "0 fixes"},
		"a range nobody here can read": {[]string{"p@1.0.0"}, advisory("p", "some of them", `"1.0.1"`), old, nil, "not clear about this version::p 1.0.0"},
	} {
		t.Run(name, func(t *testing.T) {
			ask := func(address, _ string) ([]byte, string, error) {
				if strings.HasPrefix(address, npmRegistry) {
					return []byte(`{"time":{"1.0.1":"` + c.since + `","2.0.1":"` + c.since + `"}}`), "", nil
				}
				return []byte("[" + c.advisory + "]"), "", nil
			}
			got, notes, err := lockedFixes(c.held, ask, now)
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("lets %v past the week, want %v (%v)", got, c.want, err)
			}
			if !strings.Contains(strings.Join(notes, "\n"), c.says) {
				t.Errorf("does not say %q: %v", c.says, notes)
			}
		})
	}
}

// pnpm is told of what this prints, so it is a list of names and versions and
// nothing else, and an empty list where nothing is to be let past.
func TestTheFixesArePrintedAsAList(t *testing.T) {
	for advisories, want := range map[string]string{
		"[]": "[]\n",
		`[{"vulnerabilities":[{"package":{"name":"p"},"vulnerable_version_range":"< 1.0.1","first_patched_version":"1.0.1"}]}]`: `["p@1.0.1"]` + "\n",
	} {
		ask := func(address, _ string) ([]byte, string, error) {
			if strings.HasPrefix(address, npmRegistry) {
				return []byte(`{"time":{"1.0.1":"2020-01-01T00:00:00Z"}}`), "", nil
			}
			return []byte(advisories), "", nil
		}
		var out strings.Builder
		if code := lockedFixesTo([]string{"-held", `["p@1.0.0"]`}, ask, &out); code != 0 || out.String() != want {
			t.Errorf("exits %d and prints %q, want %q", code, out.String(), want)
		}
	}
}

// Every package is asked about, and every page read.
func TestTheWholeLockIsLookedUp(t *testing.T) {
	held := make([]string, 0, 2*aRequest+1)
	for range cap(held) {
		held = append(held, "p@1.0."+strconv.Itoa(len(held)))
	}
	asked, pages := 0, 0
	ask := func(address, _ string) ([]byte, string, error) {
		if strings.Contains(address, "page=2") {
			pages++
			return []byte("[]"), "", nil
		}
		asked += strings.Count(address, "p%40")
		return []byte("[]"), address + "&page=2", nil
	}
	if _, _, err := lockedFixes(held, ask, time.Now()); err != nil || asked != len(held) || pages != 3 {
		t.Errorf("asked about %d of %d packages and read %d second pages of 3: %v", asked, len(held), pages, err)
	}
}

// What cannot be looked up is never taken for nothing wrong.
func TestALockThatCannotBeLookedUpIsAnError(t *testing.T) {
	down := func(string, string) ([]byte, string, error) { return nil, "", errors.New("down") }
	text := func(string, string) ([]byte, string, error) { return []byte("<html>"), "", nil }
	undated := func(address, _ string) ([]byte, string, error) {
		if strings.HasPrefix(address, npmRegistry) {
			return []byte(`{"time":{}}`), "", nil
		}
		return []byte(`[{"vulnerabilities":[{"package":{"name":"p"},"vulnerable_version_range":"< 2","first_patched_version":"2.0.0"}]}]`), "", nil
	}
	for name, c := range map[string]struct {
		held []string
		ask  asking
	}{
		"an empty lock":               {nil, text},
		"a package with no version":   {[]string{"@s/p"}, text},
		"a place that is down":        {[]string{"p@1.0.0"}, down},
		"an answer that is not one":   {[]string{"p@1.0.0"}, text},
		"a fix npm gives no date for": {[]string{"p@1.0.0"}, undated},
	} {
		if got, _, err := lockedFixes(c.held, c.ask, time.Now()); err == nil {
			t.Errorf("%s: no error, and %v", name, got)
		}
	}
	if code := lockedFixesVerb([]string{"-held", "nothing"}); code != 1 {
		t.Errorf("a -held that is no list exits %d, want 1", code)
	}
	if code := lockedFixesVerb([]string{"-other"}); code != 2 {
		t.Errorf("a flag there is not exits %d, want 2", code)
	}
}
