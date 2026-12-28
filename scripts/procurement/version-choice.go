// Which version to be on, by one rule for everything pinned here (#1299).
//
// No version is proposed that has a serious flaw the one we have is free of,
// that was reported as malicious, or that is of a release line nobody mends
// any more. A serious flaw is one rated high or critical. A lesser one, and
// one nobody has rated (#1375), is named and decides nothing.
//
// Talos and Kubernetes go one release line at a time, as both say to: to the
// newest patch of the line we are on, and then to the next line. So one version
// of each is proposed and never two to choose between.
//
// Where the version we have has a serious flaw and nothing newer is free of
// one, the newest older version that is free is the one to be on. A tool goes
// back to it by a pull request. A part of the platform, a provider and a chart
// are only named: what they saved is often in a form the older one cannot read.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

// choiceRule tells Renovate which versions of a thing are left out, or which
// older one to go back to. Renovate reads .github/renovate.json after it, so
// what a rule there would undo goes in Force.
type choiceRule struct {
	Description string `json:"description"`
	deliveries.Rule
	MatchCurrentVersion string `json:"matchCurrentVersion,omitempty"`
	// Updates is which kinds of update it is of, where it is not of every one.
	Updates []string `json:"matchUpdateTypes,omitempty"`
	// AllowedVersions is not in force, so that a fix wins over it: one of
	// ours, and one Renovate makes of an alert of GitHub's.
	AllowedVersions string   `json:"allowedVersions,omitempty"`
	Notes           []string `json:"prBodyNotes,omitempty"`
	Force           *forced  `json:"force,omitempty"`
}

// forced is what no rule in .github/renovate.json undoes: that a thing is left
// out, or a way back. Renovate takes a way back only when it does not find the
// version we have, so it is shown the one to go back to and no other.
type forced struct {
	deliveries.Rule
	Back      bool     `json:"rollbackPrs,omitempty"`
	Shown     string   `json:"extractVersion,omitempty"`
	GroupName string   `json:"groupName,omitempty"`
	Schedule  []string `json:"schedule,omitempty"`
}

// malicious is whether a version was reported as one made to do harm.
func (f flaw) malicious() bool {
	return slices.ContainsFunc(f.Names, func(name string) bool { return strings.HasPrefix(name, "MAL-") })
}

func (f flaw) serious() bool { return f.rank() >= slices.Index(severities, "high") }

func seriousOf(flaws []flaw) []flaw {
	return slices.DeleteFunc(slices.Clone(flaws), func(f flaw) bool { return !f.serious() })
}

// bar is one reason to leave versions out.
type bar struct {
	why string
	// at is each version where it can start or stop to hold.
	at    []version
	holds func(version) bool
}

func barOf(f flaw) bar {
	b := bar{why: fmt.Sprintf("%s (%s, %s)", plain(f.Names[0]), severities[f.rank()], f.Page), holds: func(v version) bool { in, _ := f.known(v); return in }}
	for _, s := range f.In {
		for _, l := range s {
			b.at = append(b.at, l.at)
		}
	}
	for _, fix := range f.Fixed {
		// A fix holds to the end of its line (known).
		b.at = append(b.at, fix, version{numbers: [4]int{fix.numbers[0], fix.numbers[1] + 1}})
	}
	return b
}

// after is a version between one and every other that comes after it.
func (v version) after() version {
	if v.before != "" {
		v.before += ".0"
	} else {
		v.numbers[3]++
	}
	return v
}

// changes is the version we have and each later one where a bar starts or
// stops to hold. Between two of them nothing changes.
func changes(v version, bars []bar) []version {
	at := []version{v}
	for _, b := range bars {
		for _, a := range b.at {
			if a.compare(v) > 0 {
				at = append(at, a)
			}
		}
	}
	slices.SortFunc(at, version.compare)
	return slices.CompactFunc(at, func(a, b version) bool { return a.compare(b) == 0 })
}

// later is whether a bar holds for any version after this one.
func (b bar) later(v version) bool {
	for i, at := range changes(v, []bar{b}) {
		if i > 0 && b.holds(at) || b.holds(at.after()) {
			return true
		}
	}
	return false
}

func barred(v version, bars []bar) bool {
	return slices.ContainsFunc(bars, func(b bar) bool { return b.holds(v) })
}

// let is the versions no bar holds for, as npm writes a range, which Renovate
// reads for whatever has no way of its own to write one.
func let(v version, bars []bar) string {
	var ranges []string
	from, open := "", true
	turn := func(free bool, starts, ends string, at version) {
		switch {
		case open && !free:
			ranges = append(ranges, strings.TrimSpace(from+" "+limitOf(ends, at)))
		case !open && free:
			from = limitOf(starts, at)
		}
		open = free
	}
	for i, at := range changes(v, bars) {
		if i > 0 {
			turn(!barred(at, bars), ">=", "<", at)
		}
		turn(!barred(at.after(), bars), ">", "<=", at)
	}
	if open && from != "" {
		ranges = append(ranges, from)
	}
	return strings.Join(ranges, " || ")
}

// limitOf is one end of a range. npm has no fourth number, so an end that has
// one leaves out every version that differs in it alone.
func limitOf(by string, v version) string {
	if v.numbers[3] != 0 {
		by, v.numbers[3] = by[:1], 0
	}
	return by + v.String()
}

// lineToTake is a bar for every later version that is not of the one line to
// go to now, and nil when there is no later version. That is the line we are
// on while it has a later patch, and else the next. The next comes first when
// ours is over, or when it alone has a version free of serious flaws.
//
// A patch counts from the day it is out, though it is proposed a week later:
// the next line would else be proposed for that week and withdrawn again.
func lineToTake(v version, all []published, out []bar, serious []flaw, over bool) *bar {
	var later []version
	for _, r := range all {
		if at, ok := versionOf(r.Tag); ok && !r.Test && at.before == "" && at.compare(v) > 0 && !barred(at, out) {
			later = append(later, at)
		}
	}
	if len(later) == 0 {
		return nil
	}
	slices.SortFunc(later, version.compare)
	to := later[0]
	free := func(line version) bool {
		return slices.ContainsFunc(later, func(at version) bool {
			return at.near(line) == sameMinor && !slices.ContainsFunc(serious, func(f flaw) bool { in, _ := f.known(at); return in })
		})
	}
	next := slices.IndexFunc(later, func(at version) bool { return at.near(v) != sameMinor })
	if next > 0 && (over || !free(v) && free(later[next])) {
		to = later[next]
	}
	why := fmt.Sprintf("a later line waits for the newest patch of %d.%d", v.numbers[0], v.numbers[1])
	if to.near(v) != sameMinor {
		why = "it moves one minor version at a time"
	}
	from, end := version{numbers: [4]int{to.numbers[0], to.numbers[1]}}, version{numbers: [4]int{to.numbers[0], to.numbers[1] + 1}}
	return &bar{why: why, at: []version{from, end}, holds: func(at version) bool {
		return at.compare(v) > 0 && (at.compare(from) < 0 || at.compare(end) >= 0)
	}}
}

// movesByLines is whether a version goes one release line at a time: Talos,
// Kubernetes, and the client that is pinned beside it.
func movesByLines(p pinned, names map[string]string) bool {
	return p.File == versionsPath && slices.ContainsFunc([]string{deliveries.TalosVersion, deliveries.KubernetesVersion, deliveries.KubectlVersion},
		func(key string) bool { return names[key] == p.Name })
}

// allBut is a pattern for every version but these, as exactly is for them.
func allBut(now string, not []string) string { return "!" + exactly(now, not...) }

// choiceOf is the rule that leaves out what the bars hold for, and nothing
// when they hold for none after the version we have.
//
// A provider's versions are read in a way that takes no such range and says
// so as a problem, and in a range an image's own ending reads as a version not
// out yet. For those each version left out is named, of the ones there are.
func choiceOf(p pinned, bars []bar, versions func() ([]published, error)) (*choiceRule, error) {
	v, _ := versionOf(p.at())
	if !slices.ContainsFunc(bars, func(b bar) bool { return b.later(v) }) {
		return nil, nil
	}
	rule := &choiceRule{Description: "Versions of " + p.Name + " left out", Rule: deliveries.Rule{Names: []string{p.Name}},
		MatchCurrentVersion: exactly("", strings.TrimPrefix(p.at(), "v")), AllowedVersions: let(v, bars)}
	if !p.alertedOn() {
		// One version of a package is looked up once, for every file it is in.
		rule.Files = []string{p.File}
	}
	if m := aVersion.FindStringSubmatch(p.at()); p.Datasource != deliveries.TerraformProvider && (m[2] == "" || v.before != "") {
		return rule, nil
	}
	all, err := versions()
	if err != nil {
		return nil, err
	}
	var not []string
	for _, r := range all {
		if at, ok := versionOf(r.Tag); ok && at.compare(v) > 0 && barred(at, bars) {
			not = append(not, r.Tag)
		}
	}
	if len(not) == 0 {
		return nil, nil
	}
	rule.AllowedVersions = allBut(p.at(), not)
	return rule, nil
}

// leftOut says which versions are, and why: an update proposed before is
// withdrawn by the run that says so.
func leftOut(p pinned, rule *choiceRule, bars []bar) string {
	v, _ := versionOf(p.at())
	var why []string
	for _, b := range bars {
		if b.later(v) {
			why = append(why, b.why)
		}
	}
	return fmt.Sprintf("Left out for %s %s, so that only %s is proposed: %s", p.Name, p.at(), rule.AllowedVersions, strings.Join(why, ", "))
}

// published is one version of a thing, and when it came out.
type published struct {
	Tag  string    `json:"tag_name"`
	On   time.Time `json:"published_at"`
	Test bool      `json:"prerelease"`
}

// errNoList is that a thing's versions are listed nowhere this reads.
var errNoList = errors.New("its versions are listed nowhere that is read here")

// releasesAt is every version of a thing where it is published, or its
// project's newest hundred.
func releasesAt(ask asking, place suppliers.Place) ([]published, error) {
	switch {
	case place.Project != "":
		return releases(ask, place.Project)
	case place.Ecosystem == "PyPI":
		return onPyPI(ask, place.Names[0])
	}
	return nil, errNoList
}

func onPyPI(ask asking, name string) ([]published, error) {
	body, _, err := ask(pypiRegistry+name+"/json", "")
	if err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", name, err)
	}
	var said struct {
		Releases map[string][]struct {
			At     time.Time `json:"upload_time_iso_8601"`
			Yanked bool      `json:"yanked"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", name, err)
	}
	var out []published
	for tag, files := range said.Releases {
		if len(files) > 0 && !files[0].Yanked {
			out = append(out, published{Tag: tag, On: files[0].At})
		}
	}
	return out, nil
}

// clean is whether a version is known to have no serious flaw.
func clean(v version, serious []flaw) bool {
	return !slices.ContainsFunc(serious, func(f flaw) bool { in, sure := f.known(v); return in || !sure })
}

// safeAfter is the versions past a fix that are as good, the newest last: each
// a week old, no trial, as near to the fix as nearest, and one that fits.
// There is none when only the fix will do, which then waits for nothing. One
// nobody dated is not known to be old.
func safeAfter(fix version, all []published, nearest int, now time.Time, fits func(tag string, at version) bool) []string {
	var out []string
	for _, r := range all {
		at, ok := versionOf(r.Tag)
		if ok && !r.Test && at.before == "" && !r.On.IsZero() && now.Sub(r.On) >= theWeek && at.near(fix) >= nearest && at.compare(fix) > 0 && fits(r.Tag, at) {
			out = append(out, r.Tag)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		x, _ := versionOf(a)
		y, _ := versionOf(b)
		return x.compare(y)
	})
	return out
}

// wayBack is the newest older version to be on: free of every serious flaw,
// of the same major version, a week old, and not left out for anything else.
// There is none while a newer version is free of them too, however young.
func wayBack(v version, all []published, serious []flaw, bars []bar, now time.Time) (string, bool) {
	best, tag := version{}, ""
	for _, r := range all {
		at, ok := versionOf(r.Tag)
		if !ok || r.Test || at.before != "" || barred(at, bars) {
			continue
		}
		if at.compare(v) > 0 && !slices.ContainsFunc(serious, func(f flaw) bool { in, _ := f.known(at); return in }) {
			return "", false
		}
		if at.compare(v) < 0 && at.near(v) >= sameMajor && now.Sub(r.On) >= theWeek && clean(at, serious) && (tag == "" || at.compare(best) > 0) {
			best, tag = at, r.Tag
		}
	}
	return tag, tag != ""
}

// backTo is the rule that takes a tool back.
func backTo(p pinned, tag, group string, flaws []flaw) *choiceRule {
	on := true
	shown := "^v?(?<version>" + quoted(tag) + ")$"
	if strings.HasPrefix(p.Version, "v") {
		shown = "^(?<version>v" + quoted(tag) + ")$"
	}
	return &choiceRule{
		Description:         fmt.Sprintf("%s goes back to %s: nothing newer is free of a serious flaw", p.Name, tag),
		Rule:                deliveries.Rule{Files: []string{p.File}, Names: []string{p.Name}},
		MatchCurrentVersion: exactly("", strings.TrimPrefix(p.at(), "v")),
		Notes: []string{fmt.Sprintf("**This goes back to an older version.** No newer one is free of a flaw rated high or critical, and %s is the newest that is. The version left behind is not proposed again until a fix is announced.", plain(tag)),
			notesOn(fmt.Sprintf("%s %s has %d announced", p.Name, p.at(), len(flaws)), flaws)},
		Force: &forced{Rule: deliveries.Rule{On: &on, Slug: "back-" + group}, Back: true, Shown: shown,
			GroupName: group + " to an older version", Schedule: []string{"at any time"}},
	}
}

func onlyNamed(what, tag string) string {
	return fmt.Sprintf("::warning title=An older version is free of it::%s has a serious flaw that nothing newer is free of. %s is the newest older version that is. Going back can lose what this one saved, so no pull request does", what, tag)
}

// unratedIn names each flaw nobody has rated that a later version brings.
func unratedIn(p pinned, v version, flaws []flaw) []string {
	var names []string
	for _, f := range flaws {
		if in, _ := f.known(v); !in && f.rank() == 0 && barOf(f).later(v) {
			names = append(names, plain(f.Names[0])+" ("+f.Page+")")
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("Rated by nobody, so no version is left out for it. After %s %s: %s", p.Name, p.at(), strings.Join(names, ", "))}
}
