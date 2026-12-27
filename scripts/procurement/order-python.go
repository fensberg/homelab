// Which newer Python packages Renovate proposes, in a pull request they have
// between them (#1034).
//
// The tools' lock names some 160 packages no person chose, and Renovate reads
// each like any other version. What it cannot tell is which of them the tools
// can do with: Semgrep takes mcp at one version and no other. So before a run
// they are resolved together, and it is told the newest version of each that
// fits all the tools, and to leave alone what has none. It then finds the
// release notes and the dates, and the order writes the lock from exactly
// what it moved.
//
// None is younger than a week, but for one that mends a vulnerability in what
// is held. That waits a day, as in the npm lock (locked-fixes.go).
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"homelab/details/deliveries"
)

// moveRule tells Renovate of one package's newest version, or that some have
// none.
type moveRule struct {
	Description string `json:"description"`
	deliveries.Rule
	AllowedVersions string `json:"allowedVersions,omitempty"`
	// Age is how long the version waits, where it is not the week.
	Age string `json:"minimumReleaseAge,omitempty"`
}

func pythonPackagesVerb(args []string) int {
	root, err := repositoryRoot()
	if err != nil {
		return refuses("python-packages", err)
	}
	return pythonPackagesTo(args, root, index{pipResolve, pypiReleases()}, overTheWeb(os.Getenv("GITHUB_TOKEN")), os.Stdout)
}

func pythonPackagesTo(args []string, root string, x index, ask asking, out io.Writer) int {
	if err := flag.NewFlagSet("python-packages", flag.ContinueOnError).Parse(args); err != nil {
		return 2
	}
	rules, notes, err := pythonPackages(root, x, &library{ask: ask}, time.Now())
	say(notes)
	if err != nil {
		return refuses("python-packages", err)
	}
	body, err := json.Marshal(rules)
	if err != nil {
		return refuses("python-packages", err)
	}
	fmt.Fprintln(out, string(body))
	return 0
}

func pythonPackages(root string, x index, l *library, now time.Time) ([]moveRule, []string, error) {
	declared, err := declaredDeliveries(root)
	if err != nil {
		return nil, nil, err
	}
	tools := slices.DeleteFunc(declared, func(d declaredDelivery) bool {
		return d.Unordered || d.Kind != "pypi" && d.Kind != "library"
	})
	lock, err := lockHeld(root)
	if err != nil {
		return nil, nil, err
	}
	held, err := heldPackages(lock)
	if err != nil {
		return nil, nil, err
	}
	if len(held) == 0 {
		return nil, nil, errors.New(lockPath + " names no Python package, so none was looked up")
	}
	var oldest []string
	for _, name := range slices.Sorted(maps.Keys(held)) {
		oldest = append(oldest, name+">="+held[name].Version)
	}
	early := map[string]bool{}
	set, err := x.aged(tools, held, oldest, func(name, version string) (bool, error) {
		its, err := x.release(name, version)
		if err != nil {
			return false, fmt.Errorf("looking up %s %s: %w", name, version, err)
		}
		age := now.Sub(its.At)
		if age >= aWeek || age < firstDay {
			return age < aWeek, nil
		}
		early[name+"=="+version], err = mendsOne(l, name, held[name].Version, version)
		return !early[name+"=="+version], err
	})
	if err != nil {
		return nil, nil, err
	}
	var rules []moveRule
	var still []string
	for _, name := range slices.Sorted(maps.Keys(held)) {
		to, stays := set[name].Version, held[name].Version
		if to == "" || to == stays {
			still = append(still, name)
			continue
		}
		rule := moveRule{
			Description:     name + " " + to + " is the newest that every tool here can do with",
			Rule:            deliveries.Rule{Files: []string{lockPath}, Names: []string{name}},
			AllowedVersions: exactly("", to),
		}
		if early[name+"=="+to] {
			rule.Description += ", and mends a vulnerability"
			rule.Age = "1 day"
		}
		rules = append(rules, rule)
	}
	notes := []string{fmt.Sprintf("Resolved the %d Python packages of the tools' lock: %d have a newer version every tool can do with.", len(held), len(rules))}
	if len(still) > 0 {
		off := false
		rules = append(rules, moveRule{
			Description: "No newer version that every tool here can do with and that is old enough",
			Rule:        deliveries.Rule{Files: []string{lockPath}, Names: still, On: &off},
		})
	}
	return rules, notes, nil
}

// mendsOne is whether a version is without a flaw that the one held has.
func mendsOne(l *library, name, held, to string) (bool, error) {
	from, ok := versionOf(held)
	next, ok2 := versionOf(to)
	if !ok || !ok2 {
		return false, nil
	}
	flaws, err := l.of("pypi", name)
	if err != nil {
		return false, fmt.Errorf("the vulnerabilities of %s: %w", strings.TrimSpace(name), err)
	}
	in, _ := bearing(from, flaws)
	after, _ := bearing(next, in)
	return len(after) < len(in), nil
}
