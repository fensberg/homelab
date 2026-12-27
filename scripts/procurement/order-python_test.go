package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"homelab/details/deliveries"
)

var today = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// uvPackage is one package as uv writes it in its lock.
func uvPackage(name, version, since string) string {
	return "\n[[package]]\nname = \"" + name + "\"\nversion = \"" + version + "\"\nsource = { registry = \"https://pypi.org/simple\" }\nwheels = [\n" +
		"    { url = \"https://x/2.whl\", hash = \"sha256:" + strings.Repeat("b", 64) + "\", size = 1, upload-time = \"" + since + "\" },\n" +
		"    { url = \"https://x/1.whl\", hash = \"sha256:" + strings.Repeat("a", 64) + "\", size = 1, upload-time = \"" + since + "\" },\n]\n"
}

const (
	longAgo   = "2026-01-01T06:00:00Z"
	yesterday = "2026-12-19T10:00:00.25Z"
)

var twoTools = []declaredDelivery{
	{Kind: "library", Name: "tool", VersionKey: "ORDERED_KEY", Version: "1.0"},
	{Kind: "pypi", Name: "a-tool", VersionKey: "AN_ORDERED_KEY", Version: "2.0"},
}

func holding(t *testing.T, lock string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts/python"), 0o755); err != nil {
		t.Fatal(err)
	}
	if lock != "" {
		if err := os.WriteFile(filepath.Join(root, deliveries.PythonLockPath), []byte(lock), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// uv is given what main holds, and told what of it is too young for it to
// take by itself: each to the moment it came out, and no tool. What it
// answers is written as the lock's sections, and into the two files it keeps,
// without what it was let past: that changes from day to day.
func TestThePythonToolsAreLockedByUV(t *testing.T) {
	held := "version = 1\n" + uvPackage("a-tool", "2.0", yesterday) + uvPackage("brings", "1.0", yesterday) + uvPackage("brings-more", "1.0", longAgo)
	root := holding(t, held)
	var asked []string
	uv := func(dir string, args ...string) (string, error) {
		asked = append(asked, strings.Join(args, " "))
		if args[0] == "lock" {
			project, err := os.ReadFile(filepath.Join(dir, filepath.Base(deliveries.PythonProjectPath)))
			if err != nil || !strings.Contains(string(project), "a-tool = [\"a-tool==2.0\"]\ntool = [\"tool==1.0\"]\n") || !strings.Contains(string(project), "\na-tool = false\ntool = false\n") ||
				!strings.Contains(string(project), "no-build = true\n") || !strings.Contains(string(project), "exclude-newer = \"7 days\"\n") {
				t.Errorf("uv is asked for the wrong thing (%v):\n%s", err, project)
			}
			lock := filepath.Join(dir, "uv.lock")
			if was, err := os.ReadFile(lock); err != nil || string(was) != held {
				t.Errorf("uv is not given what is held (%v):\n%s", err, was)
			}
			return "", os.WriteFile(lock, []byte("version = 1\n\n[options.exclude-newer-package]\na-tool = false\nbrings = \"2026-12-19T10:00:01Z\"\n"+
				strings.TrimPrefix(held, "version = 1\n")+uvPackage("tool", "1.0", longAgo)), 0o600)
		}
		if slices.Contains(args, "a-tool") {
			return "a-tool==2.0 ; sys_platform == 'linux'\nbrings-more==1.0 ; sys_platform == 'linux'\nbrings[extra]==1.0 ; sys_platform == 'linux'\n", nil
		}
		return "tool==1.0\n", nil
	}
	o := &pythonOrder{root: root, uv: uv, now: today}
	got, err := o.sections(twoTools)
	if err != nil {
		t.Fatal(err)
	}
	if asked[0] != "lock --exclude-newer-package brings=2026-12-19T10:00:01Z" {
		t.Errorf("uv is run as %q", asked[0])
	}
	hashes := " --hash=sha256:" + strings.Repeat("a", 64) + " --hash=sha256:" + strings.Repeat("b", 64)
	want := "# [library: tool ORDERED_KEY=1.0]\ntool==1.0" + hashes + "\n# [end]\n\n# [pypi: a-tool AN_ORDERED_KEY=2.0]\na-tool==2.0" + hashes + "\nbrings==1.0" + hashes + "\nbrings-more==1.0" + hashes + "\n# [end]\n"
	if body := formatDeliveriesLock(got); !strings.HasSuffix(body, want) {
		t.Errorf("the lock is\n%s\nwant it to end\n%s", body, want)
	}
	lockNow := func() string {
		body, _ := os.ReadFile(filepath.Join(root, deliveries.PythonLockPath))
		return string(body)
	}
	if lockNow() != held {
		t.Error("the lock was written before the order was finished")
	}
	if err := o.write(); err != nil {
		t.Fatal(err)
	}
	if now := lockNow(); strings.Contains(now, "2026-12-19T10:00:01Z") || !strings.Contains(now, "a-tool = false") || !strings.Contains(now, `name = "tool"`) {
		t.Errorf("uv's lock is written with what it was let past, or without what it says:\n%s", now)
	}
}

func TestAnOrderUVCannotAnswerIsRefused(t *testing.T) {
	good := "version = 1\n" + uvPackage("tool", "1.0", longAgo)
	for name, c := range map[string]struct{ held, writes, says, fails, want string }{
		"uv finds no way":              {"", good, "", "lock", "no way"},
		"uv will not say what it is":   {"", good, "", "export", "no way"},
		"a held lock nobody can read":  {"words", good, "tool==1.0\n", "", "scripts/python/uv.lock: it holds no package"},
		"a new lock nobody can read":   {"", "words", "tool==1.0\n", "", "the lock uv wrote: it holds no package"},
		"a package its lock has not":   {"", good, "tool==1.0\nother==1\n", "", "which its lock does not hold"},
		"a package at another version": {"", good, "tool==1.1\n", "", "which its lock does not hold"},
		"a tool that is not in it":     {"", good, "", "", "does not say that tool brings itself"},
	} {
		uv := func(dir string, args ...string) (string, error) {
			if args[0] == c.fails {
				return "", errors.New("no way")
			}
			if args[0] == "lock" {
				return "", os.WriteFile(filepath.Join(dir, "uv.lock"), []byte(c.writes), 0o600)
			}
			return c.says, nil
		}
		o := &pythonOrder{root: holding(t, c.held), uv: uv, now: today}
		if _, err := o.sections(twoTools[:1]); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if len(o.writes) != 0 {
			t.Errorf("%s: an order that was refused still writes", name)
		}
	}
	o := &pythonOrder{}
	if got, err := o.sections(nil); got != nil || err != nil {
		t.Errorf("no Python tool at all: %v (%v)", got, err)
	}
}

// uv says on its error output why it finds no way, and that is what whoever
// ordered reads.
func TestWhatUVSaysIsPassedOn(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "uv"), []byte("#!/bin/sh\n[ \"$1\" = lock ] && { echo because >&2; exit 2; }\necho \"$UV_PYTHON_DOWNLOADS $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if _, err := runUV(bin, "lock"); err == nil || !strings.Contains(err.Error(), "because") {
		t.Errorf("a refusal reads %v", err)
	}
	if out, err := runUV(bin, "export", "--quiet"); err != nil || out != "never export --quiet\n" {
		t.Errorf("uv answers %q (%v)", out, err)
	}
}
