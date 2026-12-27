package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
)

// uv is let past the week for what main holds, and for what mends a flaw once
// it is a day old, each to the moment it came out. The tools are not named: a
// tool is a week old, or was picked. A flaw is said, with where it is mended.
func TestUVIsLetPastWhatIsHeldAndWhatMends(t *testing.T) {
	const twoDays, hours = "2026-12-18T10:00:00.5Z", "2026-12-20T09:00:00Z"
	advisory := func(name, fix string) string {
		return `[{"html_url":"https://a/1","vulnerabilities":[{"package":{"name":"` + name + `"},"vulnerable_version_range":"< 9","first_patched_version":` + fix + `}]}]`
	}
	for name, c := range map[string]struct {
		advisories, since string
		want, says        string
	}{
		"nothing announced":       {"[]", longAgo, `["held=2026-12-19T10:00:01Z"]`, "0 fixes"},
		"a fix of two days":       {advisory("Old.One", `"9"`), twoDays, `["held=2026-12-19T10:00:01Z","old-one=2026-12-18T10:00:01Z"]`, "::warning title=A vulnerability in what a Python tool brings::old-one 1.0"},
		"a fix older than a week": {advisory("old-one", `"9"`), longAgo, `["held=2026-12-19T10:00:01Z"]`, "Mended in 9"},
		"a fix of hours":          {advisory("old-one", `"9"`), hours, `["held=2026-12-19T10:00:01Z"]`, "Waiting out its first day::old-one@9"},
		"no fix":                  {advisory("old-one", `null`), longAgo, `["held=2026-12-19T10:00:01Z"]`, "no fix announced::old-one 1.0"},
		"what is held is younger": {advisory("held", `"9"`), twoDays, `["held=2026-12-19T10:00:01Z"]`, "held 1.0.post1"},
	} {
		t.Run(name, func(t *testing.T) {
			root := pythonRepository(t)
			ask := func(address, _ string) ([]byte, string, error) {
				if strings.HasPrefix(address, pypiRegistry) {
					return []byte(`{"urls":[{"upload_time_iso_8601":"` + longAgo + `"},{"upload_time_iso_8601":"` + c.since + `"}]}`), "", nil
				}
				if !strings.Contains(address, "ecosystem=pip&") || strings.Contains(address, "tool") {
					t.Errorf("asks %s", address)
				}
				return []byte(strings.ReplaceAll(c.advisories, "Old.One", "old-one")), "", nil
			}
			past, notes, err := pythonLetPast(root, ask, today)
			if got := `["` + strings.Join(past, `","`) + `"]`; err != nil || got != c.want {
				t.Errorf("lets past %s, want %s (%v)", got, c.want, err)
			}
			if !strings.Contains(strings.Join(notes, "\n"), c.says) {
				t.Errorf("does not say %q: %v", c.says, notes)
			}
		})
	}
}

func pythonRepository(t *testing.T) string {
	t.Helper()
	root := holding(t, "version = 1\n"+uvPackage("tool", "1.0", yesterday)+uvPackage("held", "1.0.post1", yesterday)+uvPackage("old-one", "1.0", longAgo))
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{suppliersPath: "tools:\n  - source: a/tool\n    version: ORDERED_KEY\n    pypi: tool\n", versionsPath: "ORDERED_KEY=1.0\n"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// With no advisory to be read uv is still told what main holds, or it would
// move that back, and the run fails at its end. With no lock there is nothing
// to tell it.
func TestWhatIsHeldIsLetPastWithNoAdvisories(t *testing.T) {
	down := func(string, string) ([]byte, string, error) { return nil, "", errors.New("down") }
	root := pythonRepository(t)
	t.Chdir(root)
	var out strings.Builder
	if code := pythonLetPastTo(down, today, &out); code != 1 || out.String() != "[\"held=2026-12-19T10:00:01Z\"]\n" {
		t.Errorf("exits %d and prints %q", code, out.String())
	}
	quiet := func(string, string) ([]byte, string, error) { return []byte("[]"), "", nil }
	out.Reset()
	if code := pythonLetPastTo(quiet, today, &out); code != 0 || out.String() != "[\"held=2026-12-19T10:00:01Z\"]\n" {
		t.Errorf("exits %d and prints %q", code, out.String())
	}
	if err := os.WriteFile(filepath.Join(root, deliveries.PythonLockPath), []byte("words"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := pythonLetPastTo(quiet, today, &out); code != 1 || out.String() != "" {
		t.Errorf("a lock nobody can read: exits %d and prints %q", code, out.String())
	}
}

func TestADatePyPIDoesNotGiveIsAnError(t *testing.T) {
	for _, said := range []string{`{"urls":[]}`, `{`, ""} {
		ask := func(string, string) ([]byte, string, error) {
			if said == "" {
				return nil, "", errors.New("down")
			}
			return []byte(said), "", nil
		}
		if _, err := reachedPyPI("a", "1", ask); err == nil {
			t.Errorf("%q was taken for a date", said)
		}
	}
}

// Outside a checkout there is no lock to read.
func TestNothingIsLetPastOutsideACheckout(t *testing.T) {
	t.Chdir(t.TempDir())
	if code := pythonLetPastVerb(nil); code != 1 {
		t.Errorf("exits %d with no checkout to read", code)
	}
}
