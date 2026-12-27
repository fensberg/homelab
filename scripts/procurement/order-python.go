// How a Python tool's declared version becomes pinned, hashed lines in
// scripts/deliveries.lock: uv works out and locks every package the tools
// bring, and the lines are written from its lock (#1034).
//
// WHAT IS HELD STAYS. uv moves only what a changed version makes it move, so
// an update of one tool no longer brings new versions of what the others use.
// Those move in a pull request of their own, which Renovate makes by having uv
// lock everything again.
//
// ONE RESOLUTION, NOT ONE PER TOOL. The tools share one environment, so two
// resolved apart could pin one package at two versions and overwrite each
// other. Each tool's section is what it brings within the one set.
//
// NOTHING NEWER THAN A WEEK, which uv holds every package to but the tools
// themselves: which version of those to take is decided in versions.env. What
// the lock holds already is let past, to the day it was published and no
// further, or uv would move it back.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"homelab/details/deliveries"
)

// theWeek is how long a version waits before it is taken.
const theWeek = 7 * 24 * time.Hour

// uvFunc runs uv in a directory and returns what it printed.
type uvFunc func(dir string, args ...string) (string, error)

// sectionsFunc is a resolver: the sections of the tools of one kind.
type sectionsFunc func(tools []declaredDelivery) ([]lockSection, error)

// pythonOrder is one order of the Python tools. What it writes is kept until
// the whole order has succeeded.
type pythonOrder struct {
	root   string
	uv     uvFunc
	now    time.Time
	writes map[string]string
}

// project is what uv is told of the tools. For Python 3.12, which is python3
// on ubuntu-24.04, where CI installs them, and 3.13, on Debian 13, the
// workstation. Nothing is built: a package with no
// wheel would run code of its own to say what it needs.
func project(tools []declaredDelivery) string {
	var groups, picked strings.Builder
	for _, t := range slices.SortedFunc(slices.Values(tools), func(a, b declaredDelivery) int { return strings.Compare(a.Name, b.Name) }) {
		groups.WriteString(deliveries.PythonTool(t.Name, t.Version) + "\n")
		picked.WriteString(t.Name + " = false\n")
	}
	return `# GENERATED - do not edit. Written by task order-deliveries from the versions in
# scripts/versions.env. uv keeps the lock beside it, of these tools and every
# package they bring, and scripts/deliveries.lock is written from that.

[project]
name = "delivered-python-tools"
version = "0"
requires-python = ">=3.12"

[dependency-groups]
` + groups.String() + `
[tool.uv]
package = false
default-groups = []
no-build = true
environments = ["python_full_version < '3.14' and sys_platform == 'linux' and platform_machine == 'x86_64'"]
exclude-newer = "7 days"

# Which version of a tool to take is decided in versions.env.
[tool.uv.exclude-newer-package]
` + picked.String()
}

// young is every package a lock holds that is under a week old, by the moment
// from which uv may not see it: just after it was published. The tools are
// not among them.
func young(held map[string]deliveries.LockedPackage, tools []declaredDelivery, now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for name, p := range held {
		tool := slices.ContainsFunc(tools, func(t declaredDelivery) bool { return t.Name == name })
		if !tool && now.Sub(p.Since) < theWeek {
			out[name] = p.Since.Add(time.Second)
		}
	}
	return out
}

// letPast is what uv is told of those, as it reads it.
func letPast(until map[string]time.Time) []string {
	out := []string{}
	for _, name := range slices.Sorted(maps.Keys(until)) {
		out = append(out, name+"="+until[name].UTC().Format("2006-01-02T15:04:05Z"))
	}
	return out
}

// uv writes what it was let past into its lock. That changes from day to day
// with nothing moved, so it is taken out, and uv keeps what it holds.
var letPastLine = regexp.MustCompile(`(?m)^[a-z0-9-]+ = "[0-9-]+T[0-9:]+Z"\n`)

var exported = regexp.MustCompile(`(?m)^([a-z0-9-]+)(?:\[[^\]]*\])?==(\S+)`)

func (o *pythonOrder) sections(tools []declaredDelivery) ([]lockSection, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "order-python-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	asked, lock := project(tools), filepath.Join(dir, filepath.Base(deliveries.PythonLockPath))
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(deliveries.PythonProjectPath)), []byte(asked), 0o600); err != nil {
		return nil, err
	}
	args := []string{"lock"}
	held, err := os.ReadFile(filepath.Join(o.root, deliveries.PythonLockPath))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		packages, err := deliveries.PythonPackages(string(held))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", deliveries.PythonLockPath, err)
		}
		for _, one := range letPast(young(packages, tools, o.now)) {
			args = append(args, "--exclude-newer-package", one)
		}
		if err := os.WriteFile(lock, held, 0o600); err != nil {
			return nil, err
		}
	}
	if _, err := o.uv(dir, args...); err != nil {
		return nil, err
	}
	written, err := os.ReadFile(lock)
	if err != nil {
		return nil, err
	}
	locked := letPastLine.ReplaceAllString(string(written), "")
	packages, err := deliveries.PythonPackages(locked)
	if err != nil {
		return nil, fmt.Errorf("the lock uv wrote: %w", err)
	}
	var out []lockSection
	for _, t := range tools {
		s := lockSection{Kind: t.Kind, Name: t.Name, VersionKey: t.VersionKey, Version: t.Version}
		brings, err := o.uv(dir, "export", "--quiet", "--frozen", "--only-group", t.Name, "--no-header", "--no-annotate", "--no-hashes", "--no-emit-project")
		if err != nil {
			return nil, err
		}
		named := exported.FindAllStringSubmatch(brings, -1)
		slices.SortFunc(named, func(a, b []string) int { return strings.Compare(a[1], b[1]) })
		for _, m := range named {
			p, ok := packages[m[1]]
			if !ok || p.Version != m[2] {
				return nil, fmt.Errorf("uv says %s brings %s %s, which its lock does not hold", t.Name, m[1], m[2])
			}
			hashes := slices.Compact(slices.Sorted(slices.Values(p.Hashes)))
			s.Lines = append(s.Lines, m[1]+"=="+m[2]+" --hash=sha256:"+strings.Join(hashes, " --hash=sha256:"))
		}
		if !slices.ContainsFunc(s.Lines, func(l string) bool { return strings.HasPrefix(l, t.Name+"=="+t.Version+" ") }) {
			return nil, fmt.Errorf("uv does not say that %s brings itself at %s", t.Name, t.Version)
		}
		out = append(out, s)
	}
	o.writes = map[string]string{deliveries.PythonProjectPath: asked, deliveries.PythonLockPath: locked}
	return out, nil
}

func (o *pythonOrder) write() error {
	for path, body := range o.writes {
		file := filepath.Join(o.root, path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// runUV runs the uv the lock delivers. It may not download a Python: the one
// that is there only has to start.
func runUV(dir string, args ...string) (string, error) {
	cmd := exec.Command("uv", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "UV_PYTHON_DOWNLOADS=never")
	var out, said strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &said
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("uv %s: %w\n%s", args[0], err, said.String())
	}
	return out.String(), nil
}
