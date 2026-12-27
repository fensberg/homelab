// The PyPI kind of delivery: how a Python tool's declared version becomes
// pinned, hashed lines in scripts/deliveries.lock.
//
// ONE RESOLUTION, NOT ONE PER TOOL. The tools share a user install on a
// workstation, so two tools resolved apart could pin one dependency at two
// versions and overwrite each other. They are resolved together, once, and
// each tool's section is its own closure within that one consistent set - so a
// CI lane installs only what its tool needs, and installing several conflicts
// with nothing.
//
// FOR THE PYTHONS THAT RUN THEM. Resolution can depend on the interpreter, so
// it runs for each version in lockedPythons and refuses to order if they
// disagree. Which interpreter moves is a decision for a person, not something
// to paper over with environment markers.
//
// WHAT THE LOCK NAMES STAYS. Every order used to take the newest release of
// whatever the tools need, so an update of OPA brought five Python packages
// nobody had asked for, one of them an hour old, and two pull requests built
// either side of a release were in conflict (#1034). Now a package moves for
// one of two reasons: a tool that moved cannot do with what is held, or
// Renovate moved it in the pull request the Python packages have between them
// (order-python.go).
//
// AND WHAT IS NEW IS A WEEK OLD, as every update here is. Not for a tool that
// is younger itself: a bot proposes none, so that one was chosen, or mends a
// vulnerability, and what it needs may have come out with it.
//
// NO NEW SUPPLIER. pip resolves for a foreign interpreter without installing
// (`--dry-run --report`), and PyPI's JSON API publishes the SHA256 of every file
// it serves. Both were already in use.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab/details/deliveries"
)

// lockedPythons are the interpreters the PyPI sections must hold for.
//
// 3.12 is python3 on ubuntu-24.04 (Ubuntu 24.04), where CI installs the tools.
// 3.13 is python3 on Debian 13, the workstation scripts/install-dependencies.sh
// provisions. Moving either is a change to this list and a new order.
var lockedPythons = []string{"3.12", "3.13"}

// lockedGlibc is the oldest C library among the machines the lock serves:
// glibc 2.39 on ubuntu-24.04 (Ubuntu 24.04); Debian 13 has 2.41. A wheel
// built for any glibc up to it runs on both, so pip is told every one of
// those, down to manylinux2014's 2.17. Naming fewer hid every release of a
// tool built for a newer glibc than the list named: Semgrep's wheels moved
// to manylinux_2_35 at 1.158.0, and a list that stopped at 2_28 resolved
// nothing newer.
const lockedGlibc = 39

// lockedPlatforms is the wheel platforms pip may choose from, newest first.
// pip does not extend a manylinux_2_X tag downward itself, so each is named.
func lockedPlatforms() []string {
	var platforms []string
	for minor := lockedGlibc; minor >= 17; minor-- {
		platforms = append(platforms, fmt.Sprintf("manylinux_2_%d_x86_64", minor))
	}
	return append(platforms, "manylinux2014_x86_64", "linux_x86_64")
}

// resolvedPackage is one package pip chose, with what it requires.
type resolvedPackage struct {
	Name     string
	Version  string
	Requires []string
}

// resolveFunc resolves the given requirements for one interpreter version, with
// every package kept to the constraints. Where nothing satisfies them all, the
// error is errNoFit.
type resolveFunc func(python string, requirements, constraints []string) (map[string]resolvedPackage, error)

// errNoFit is that no set of versions satisfies what was asked. A place that
// could not be reached is another error: it is no reason to move anything.
var errNoFit = errors.New("no versions satisfy every tool")

// published is what PyPI serves for one version of a package: the SHA256 of every
// file, and when the last of them was put there.
type published struct {
	Hashes []string
	At     time.Time
}

// releaseFunc looks one up.
type releaseFunc func(name, version string) (published, error)

// aWeek is how old a version is before it is taken, as .github/renovate.json
// has it for everything else.
const aWeek = 7 * 24 * time.Hour

// index is where Python packages come from.
type index struct {
	resolve resolveFunc
	release releaseFunc
}

// heldPackage is a package as the lock has it.
type heldPackage struct {
	Version string
	Hashes  []string
}

var heldLine = regexp.MustCompile(`^([a-z0-9-]+)==(\S+)((?: --hash=sha256:[0-9a-zA-Z-]+)+)$`)

// heldPackages is every Python package the lock names. The tools are resolved
// together, so one at two versions is a lock nobody ordered.
func heldPackages(lock map[string]deliveries.Section) (map[string]heldPackage, error) {
	held := map[string]heldPackage{}
	for _, s := range lock {
		if s.Kind != "pypi" && s.Kind != "library" {
			continue
		}
		for _, line := range s.Lines {
			m := heldLine.FindStringSubmatch(line)
			if m == nil {
				return nil, fmt.Errorf("%s: %q is not a package, its version and its hashes", lockPath, line)
			}
			if was, ok := held[m[1]]; ok && was.Version != m[2] {
				return nil, fmt.Errorf("%s holds %s at %s and at %s", lockPath, m[1], was.Version, m[2])
			}
			held[m[1]] = heldPackage{m[2], strings.Split(strings.TrimPrefix(m[3], " --hash=sha256:"), " --hash=sha256:")}
		}
	}
	return held, nil
}

// requirementsOf is what pip is asked for: each tool at its version.
func requirementsOf(tools []declaredDelivery) []string {
	var out []string
	for _, t := range tools {
		out = append(out, t.Spec+"=="+t.Version)
	}
	return out
}

// forEveryPython resolves for each interpreter the lock serves, and refuses
// when they disagree.
func (x index) forEveryPython(requirements, constraints []string) (map[string]resolvedPackage, error) {
	sets, errs := make([]map[string]resolvedPackage, len(lockedPythons)), make([]error, len(lockedPythons))
	// At the same time: each is ten seconds of pip.
	var done sync.WaitGroup
	for i, py := range lockedPythons {
		done.Go(func() {
			if sets[i], errs[i] = x.resolve(py, requirements, constraints); errs[i] != nil {
				errs[i] = fmt.Errorf("resolving for Python %s: %w", py, errs[i])
			}
		})
	}
	done.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for i, py := range lockedPythons {
		if diff := differences(sets[0], sets[i]); len(diff) > 0 {
			return nil, fmt.Errorf("Python %s and %s resolve differently:\n  %s\n\n"+
				"one lock cannot serve both. Decide which interpreter moves, change lockedPythons, and regenerate",
				lockedPythons[0], py, strings.Join(diff, "\n  "))
		}
	}
	return sets[0], nil
}

// aged resolves the tools with no package that is new here and too young. What
// is held already, or is a tool itself, is not asked its age.
func (x index) aged(tools []declaredDelivery, held map[string]heldPackage, constraints []string, tooYoung func(name, version string) (bool, error)) (map[string]resolvedPackage, error) {
	var left []string
	for {
		set, err := x.forEveryPython(requirementsOf(tools), slices.Concat(constraints, left))
		if err != nil {
			if len(left) > 0 {
				err = fmt.Errorf("%w\nThese are too young to be taken: %s", err, strings.Join(left, ", "))
			}
			return nil, err
		}
		found := len(left)
		for _, name := range slices.Sorted(maps.Keys(set)) {
			version := set[name].Version
			if held[name].Version == version || slices.ContainsFunc(tools, func(t declaredDelivery) bool { return normalizeName(t.Spec) == name }) {
				continue
			}
			young, err := tooYoung(name, version)
			if err != nil {
				return nil, err
			}
			if young {
				left = append(left, name+"<"+version)
			}
		}
		if len(left) == found {
			return set, nil
		}
	}
}

// settled is every package the tools need. With no tool moved it is what the
// lock names and nothing else. With one moved, that still holds if the tool
// can do with it. If not, what the tool brought before is let go, and only
// then the rest.
func (x index) settled(tools []declaredDelivery, lock map[string]deliveries.Section, now time.Time) (map[string]resolvedPackage, map[string]heldPackage, error) {
	held, err := heldPackages(lock)
	if err != nil {
		return nil, nil, err
	}
	moved, brought, chosen := map[string]bool{}, map[string]bool{}, false
	for _, t := range tools {
		was := lock[t.Kind+":"+t.Name]
		if was.Version == t.Version {
			continue
		}
		moved[normalizeName(t.Spec)] = true
		for _, line := range was.Lines {
			name, _, _ := strings.Cut(line, "==")
			brought[name] = true
		}
		its, err := x.release(t.Spec, t.Version)
		if err != nil {
			return nil, nil, fmt.Errorf("looking up %s %s: %w", t.Spec, t.Version, err)
		}
		chosen = chosen || now.Sub(its.At) < aWeek
	}
	tooYoung := func(name, version string) (bool, error) {
		if chosen {
			return false, nil
		}
		its, err := x.release(name, version)
		if err != nil {
			return false, fmt.Errorf("looking up %s %s: %w", name, version, err)
		}
		return now.Sub(its.At) < aWeek, nil
	}
	keeping := func(let ...map[string]bool) []string {
		var out []string
		for _, name := range slices.Sorted(maps.Keys(held)) {
			if !slices.ContainsFunc(let, func(names map[string]bool) bool { return names[name] }) {
				out = append(out, name+"=="+held[name].Version)
			}
		}
		return out
	}
	set, err := x.aged(tools, held, keeping(moved), tooYoung)
	if len(moved) == 0 || !errors.Is(err, errNoFit) {
		return set, held, err
	}
	if set, err = x.aged(tools, held, keeping(moved, brought), tooYoung); errors.Is(err, errNoFit) {
		set, err = x.aged(tools, held, nil, tooYoung)
	}
	return set, held, err
}

// pypiSections resolves every PyPI tool together and returns each one's section.
func pypiSections(tools []declaredDelivery, lock map[string]deliveries.Section, x index) ([]lockSection, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	set, held, err := x.settled(tools, lock, time.Now())
	if err != nil {
		return nil, err
	}

	closures := map[string][]string{}
	covered := map[string]bool{}
	for _, t := range tools {
		c, err := closureOf(t.Name, set)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		closures[t.Name] = c
		for _, n := range c {
			covered[n] = true
		}
	}
	var stray []string
	for n := range set {
		if !covered[n] {
			stray = append(stray, n)
		}
	}
	if len(stray) > 0 {
		sort.Strings(stray)
		return nil, fmt.Errorf("pip resolved %s, which no tool's dependency closure reaches.\n\n"+
			"The closure is computed from requires_dist, so this means it has missed a requirement - and a lock "+
			"section missing a package fails at install time rather than here. Fix the closure, not the lock",
			strings.Join(stray, ", "))
	}

	hashed := map[string][]string{}
	for n, p := range set {
		its, err := x.release(p.Name, p.Version)
		if err != nil {
			return nil, fmt.Errorf("hashing %s %s: %w", p.Name, p.Version, err)
		}
		if len(its.Hashes) == 0 {
			return nil, fmt.Errorf("PyPI lists no files for %s %s, so it cannot be locked", p.Name, p.Version)
		}
		hashed[n] = its.Hashes
		// A file added to a release after it was locked is not taken with it. A
		// line Renovate moved still has the hashes of the version before, which
		// this one does not serve.
		was := held[n]
		if was.Version == p.Version && !slices.ContainsFunc(was.Hashes, func(h string) bool { return !slices.Contains(its.Hashes, h) }) {
			hashed[n] = was.Hashes
		}
	}

	var sections []lockSection
	for _, t := range tools {
		s := lockSection{Kind: t.Kind, Name: t.Name, VersionKey: t.VersionKey, Version: t.Version}
		for _, n := range closures[t.Name] {
			p := set[n]
			line := normalizeName(p.Name) + "==" + p.Version
			for _, h := range hashed[n] {
				line += " --hash=sha256:" + h
			}
			s.Lines = append(s.Lines, line)
		}
		sections = append(sections, s)
	}
	return sections, nil
}

var nonAlnum = regexp.MustCompile(`[-_.]+`)

// normalizeName is PEP 503's name normalisation.
func normalizeName(name string) string {
	return strings.ToLower(nonAlnum.ReplaceAllString(name, "-"))
}

var requirementName = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)\s*(?:\[([^\]]*)\])?`)
var extraMarker = regexp.MustCompile(`extra\s*==\s*["']([^"']+)["']`)

// closureOf is every package in set that name needs, including itself.
//
// A requirement guarded by `extra == "x"` counts only when something asked for
// that extra. Any other marker is left to the resolution: a requirement pip did
// not resolve is not in set, and is skipped by being absent.
func closureOf(name string, set map[string]resolvedPackage) ([]string, error) {
	if _, ok := set[name]; !ok {
		return nil, fmt.Errorf("it was requested and pip did not resolve it")
	}
	extras := map[string]map[string]bool{}
	seen := map[string]bool{}
	queue := []string{name}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		seen[n] = true
		for _, req := range set[n].Requires {
			spec, marker, _ := strings.Cut(req, ";")
			if m := extraMarker.FindStringSubmatch(marker); m != nil && !extras[n][normalizeName(m[1])] {
				continue
			}
			rm := requirementName.FindStringSubmatch(spec)
			if rm == nil {
				continue
			}
			dep := normalizeName(rm[1])
			if _, ok := set[dep]; !ok {
				continue
			}
			grew := false
			for _, e := range strings.Split(rm[2], ",") {
				if e = normalizeName(strings.TrimSpace(e)); e != "" {
					if extras[dep] == nil {
						extras[dep] = map[string]bool{}
					}
					if !extras[dep][e] {
						extras[dep][e] = true
						grew = true
					}
				}
			}
			if !seen[dep] || grew {
				queue = append(queue, dep)
			}
		}
	}
	var out []string
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

// differences lists how two resolutions disagree.
func differences(a, b map[string]resolvedPackage) []string {
	var out []string
	for n, p := range a {
		q, ok := b[n]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s %s only on the first", n, p.Version))
		case p.Version != q.Version:
			out = append(out, fmt.Sprintf("%s %s against %s", n, p.Version, q.Version))
		}
	}
	for n, q := range b {
		if _, ok := a[n]; !ok {
			out = append(out, fmt.Sprintf("%s %s only on the second", n, q.Version))
		}
	}
	sort.Strings(out)
	return out
}

// pipResolve asks pip what it would install for one interpreter, installing nothing.
func pipResolve(python string, requirements, constraints []string) (map[string]resolvedPackage, error) {
	dir, err := os.MkdirTemp("", "order-pypi-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	report, kept := filepath.Join(dir, "report.json"), filepath.Join(dir, "constraints.txt")
	if err := os.WriteFile(kept, []byte(strings.Join(constraints, "\n")+"\n"), 0o600); err != nil {
		return nil, err
	}
	args := []string{"-m", "pip", "install", "--dry-run", "--ignore-installed", "--quiet",
		"--report", report, "--constraint", kept, "--target", filepath.Join(dir, "target"),
		"--python-version", python, "--implementation", "cp", "--abi", "cp" + strings.ReplaceAll(python, ".", ""),
		"--only-binary=:all:"}
	for _, platform := range lockedPlatforms() {
		args = append(args, "--platform", platform)
	}
	args = append(args, requirements...)
	cmd := exec.Command("python3", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, pipRefused(err, string(out))
	}
	body, err := os.ReadFile(report)
	if err != nil {
		return nil, err
	}
	return parsePipReport(body)
}

// pipRefused is what pip said, told apart by the words it ends with when the
// versions asked for exclude each other.
func pipRefused(err error, said string) error {
	if strings.Contains(said, "ResolutionImpossible") {
		return fmt.Errorf("%w: pip: %v\n%s", errNoFit, err, said)
	}
	return fmt.Errorf("pip: %v\n%s", err, said)
}

// parsePipReport reads pip's --report output.
func parsePipReport(body []byte) (map[string]resolvedPackage, error) {
	var r struct {
		Install []struct {
			Metadata struct {
				Name         string   `json:"name"`
				Version      string   `json:"version"`
				RequiresDist []string `json:"requires_dist"`
			} `json:"metadata"`
		} `json:"install"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("reading pip's report: %w", err)
	}
	if len(r.Install) == 0 {
		return nil, errors.New("pip's report installs nothing, so the resolution did not happen")
	}
	out := map[string]resolvedPackage{}
	for _, i := range r.Install {
		out[normalizeName(i.Metadata.Name)] = resolvedPackage{
			Name: i.Metadata.Name, Version: i.Metadata.Version, Requires: i.Metadata.RequiresDist,
		}
	}
	return out, nil
}

// pypiReleases asks PyPI for each release, once.
func pypiReleases() releaseFunc {
	client, known := &http.Client{Timeout: 30 * time.Second}, map[string]published{}
	return func(name, version string) (published, error) {
		key := normalizeName(name) + "==" + version
		if its, ok := known[key]; ok {
			return its, nil
		}
		resp, err := client.Get("https://pypi.org/pypi/" + name + "/" + version + "/json")
		if err != nil {
			return published{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return published{}, fmt.Errorf("PyPI answered %s", resp.Status)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return published{}, err
		}
		its, err := parsePypiRelease(body)
		if err != nil {
			return published{}, err
		}
		known[key] = its
		return its, nil
	}
}

// parsePypiRelease reads the file digests from PyPI's release JSON, and when the
// last file came. A file put there with no date says nothing of its age, so the
// release is refused.
func parsePypiRelease(body []byte) (published, error) {
	var r struct {
		URLs []struct {
			At      time.Time `json:"upload_time_iso_8601"`
			Digests struct {
				SHA256 string `json:"sha256"`
			} `json:"digests"`
		} `json:"urls"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return published{}, fmt.Errorf("reading PyPI's release: %w", err)
	}
	seen := map[string]bool{}
	var its published
	for _, u := range r.URLs {
		if u.At.IsZero() {
			return published{}, errors.New("PyPI does not say when a file of it was put there")
		}
		if u.At.After(its.At) {
			its.At = u.At
		}
		if h := u.Digests.SHA256; h != "" && !seen[h] {
			seen[h] = true
			its.Hashes = append(its.Hashes, h)
		}
	}
	sort.Strings(its.Hashes)
	return its, nil
}
