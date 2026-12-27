// What the uv that Renovate runs may take before it is a week old (#1034).
//
// uv holds the whole lock to the week. So it is told of what main's lock holds
// already, or it would move that back, and of each version that mends a flaw
// in one, which waits a day as npm's do (locked-fixes.go).
//
// A tool may not do with the version that mends what it brings, and then
// nothing moves. So each such flaw is said by name in every run.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"homelab/details/deliveries"
)

const pypiRegistry = "https://pypi.org/pypi/"

// afterwards is what Python adds to a version released again with nothing of
// its code changed.
var afterwards = regexp.MustCompile(`\.post[0-9]+$`)

var pypi = registry{"pip", "PyPI", func(text string) (version, bool) { return versionOf(afterwards.ReplaceAllString(text, "")) }, reachedPyPI}

func pythonLetPastVerb([]string) int {
	return pythonLetPastTo(overTheWeb(os.Getenv("GITHUB_TOKEN")), time.Now(), os.Stdout)
}

func pythonLetPastTo(ask asking, now time.Time, out io.Writer) int {
	root, err := repositoryRoot()
	if err != nil {
		return refuses("python-let-past", err)
	}
	past, notes, err := pythonLetPast(root, ask, now)
	say(notes)
	if past != nil {
		// What main holds is given even when no advisory could be read: without
		// it uv would move those back.
		body, _ := json.Marshal(past)
		fmt.Fprintln(out, string(body))
	}
	if err != nil {
		return refuses("python-let-past", err)
	}
	return 0
}

// pythonLetPast is each package let past, as uv is told of it, or nothing
// when the lock could not be read.
func pythonLetPast(root string, ask asking, now time.Time) (past, notes []string, err error) {
	lock, err := os.ReadFile(filepath.Join(root, deliveries.PythonLockPath))
	if err != nil {
		return nil, nil, err
	}
	held, err := deliveries.PythonPackages(string(lock))
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", deliveries.PythonLockPath, err)
	}
	tools, err := declaredDeliveries(root)
	if err != nil {
		return nil, nil, err
	}
	until := young(held, tools, now)
	var brought []string
	for name, p := range held {
		// A tool's own flaws are looked up by its pin.
		if !slices.ContainsFunc(tools, func(t declaredDelivery) bool { return t.Name == name }) {
			brought = append(brought, name+"@"+p.Version)
		}
	}
	slices.Sort(brought)
	mends, notes, err := pypi.fixes(brought, ask, now)
	for _, m := range mends {
		name := normalizeName(m.name)
		notes = append(notes, fmt.Sprintf("::warning title=A vulnerability in what a Python tool brings::%s %s: %s. Mended in %s, which the Python packages' pull request takes once every tool can do with it", name, held[name].Version, m.page, m.to))
		if after := m.since.Add(time.Second); now.Sub(m.since) < theWeek && after.After(until[name]) {
			until[name] = after
		}
	}
	return letPast(until), notes, err
}

// reachedPyPI is when PyPI had the last file of a version.
func reachedPyPI(name, at string, ask asking) (time.Time, error) {
	body, _, err := ask(pypiRegistry+name+"/"+at+"/json", "")
	if err != nil {
		return time.Time{}, fmt.Errorf("when %s %s reached PyPI: %w", name, at, err)
	}
	var said struct {
		Files []struct {
			At time.Time `json:"upload_time_iso_8601"`
		} `json:"urls"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return time.Time{}, fmt.Errorf("when %s %s reached PyPI: %w", name, at, err)
	}
	var since time.Time
	for _, f := range said.Files {
		if f.At.After(since) {
			since = f.At
		}
	}
	if since.IsZero() {
		return time.Time{}, fmt.Errorf("PyPI does not say when %s %s reached it", name, at)
	}
	return since, nil
}
