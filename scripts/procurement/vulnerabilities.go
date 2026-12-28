// Every vulnerability announced in a version this estate pins, and the fix
// Renovate is told to propose for it (#1098).
//
// Nothing newer than a week is proposed here, which is what protects against
// a release somebody poisoned. A fix for what has been announced does not wait,
// and Renovate knows that for the packages GitHub raises alerts on alone. For
// the rest it is told here, as rules of the same form it makes for those: the
// version to move to, no wait, and a pull request marked as security.
//
// A fix that does not fit what else is here is proposed all the same, and its
// pull request says what it waits for. What has no fix, and what was announced
// not clear about the version here, is said by name.
//
// Every other version is held to the same question before it is proposed:
// version-choice.go.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab/details/deliveries"
	"homelab/details/envfile"
	"homelab/details/suppliers"
)

const (
	// How near a fix has to be (cures): a tool keeps to its major version, and
	// a part of the platform to its minor one.
	sameMajor = 1
	sameMinor = 2

	talosProject      = "siderolabs/talos"
	kubernetesProject = "kubernetes/kubernetes"
)

// pinned is one version, as Renovate read it.
type pinned deliveries.Dependency

// at is the version that runs: what a lock holds, where a range is written.
func (p pinned) at() string {
	if p.Locked != "" {
		return p.Locked
	}
	return p.Version
}

// lookedInto is whether a version is looked up by itself. What a chart ships
// is, by the chart, and a Python tool by its pin in versions.env. Which Go or
// Node a package needs is no version that runs.
func (p pinned) lookedInto() bool {
	if _, ok := versionOf(p.at()); !ok {
		return false
	}
	switch p.Manager {
	case "flux", deliveries.ReadsRenovate, deliveries.ReadsPython:
		return false
	case "gomod", "npm":
		return p.Datasource != deliveries.GoVersions && p.Datasource != deliveries.NodeVersions
	}
	return !slices.Contains([]string{"helm", "deb", deliveries.KubernetesKinds, deliveries.GitHubRunners}, p.Datasource)
}

// alertedOn is whether GitHub raises an alert for a fix of it, which Renovate
// acts on by itself.
func (p pinned) alertedOn() bool { return p.Manager == "gomod" || p.Manager == "npm" }

// fixRule tells Renovate of one fix. All of it that decides anything is in
// Force, which wins over .github/renovate.json.
type fixRule struct {
	Description string `json:"description"`
	deliveries.Rule
	MatchCurrentVersion string   `json:"matchCurrentVersion"`
	Alert               bool     `json:"isVulnerabilityAlert"`
	Severity            string   `json:"vulnerabilitySeverity"`
	Notes               []string `json:"prBodyNotes"`
	Force               fixForce `json:"force"`
}

type fixForce struct {
	deliveries.Rule
	AllowedVersions     string   `json:"allowedVersions"`
	MinimumReleaseAge   *string  `json:"minimumReleaseAge"`
	Strategy            string   `json:"vulnerabilityFixStrategy"`
	GroupName           string   `json:"groupName"`
	Schedule            []string `json:"schedule"`
	CommitMessageSuffix string   `json:"commitMessageSuffix"`
	// Labels is for a critical flaw and nothing less: a label on every pull
	// request would make none of them stand out.
	Labels []string `json:"addLabels,omitempty"`
}

// exactly is a pattern for a version however it is written: with a v or
// without, and ending as the one it takes the place of.
func exactly(now string, to ...string) string {
	ending := ""
	if m := aVersion.FindStringSubmatch(now); m != nil && m[2] != "" && !leadsUp.MatchString(m[2]) {
		ending = "-" + regexp.QuoteMeta(m[2])
	}
	var names []string
	for _, v := range to {
		names = append(names, quoted(v))
	}
	return "/^v?(?:" + strings.Join(names, "|") + ")" + ending + "$/"
}

func quoted(v string) string { return regexp.QuoteMeta(strings.TrimPrefix(v, "v")) }

func ruleFor(p pinned, to []string, flaws []flaw, group string, waits []string) fixRule {
	on := true
	var labels []string
	if worst(flaws) == "critical" {
		labels = []string{"severity:critical"}
	}
	return fixRule{
		Description:         fmt.Sprintf("%s %s has %d vulnerabilities announced in it", p.Name, p.at(), len(flaws)),
		Rule:                deliveries.Rule{Files: []string{p.File}, Names: []string{p.Name}},
		MatchCurrentVersion: exactly("", strings.TrimPrefix(p.at(), "v")),
		Alert:               true,
		Severity:            strings.ToUpper(worst(flaws)),
		Notes:               append(waits, notesOn(fmt.Sprintf("%s %s has %d announced", p.Name, p.at(), len(flaws)), flaws)),
		Force: fixForce{
			Rule: deliveries.Rule{On: &on, Slug: "security-" + group}, AllowedVersions: exactly(p.at(), to...), Strategy: "highest",
			GroupName: group + " security", Schedule: []string{"at any time"}, CommitMessageSuffix: "[SECURITY]",
			Labels: labels,
		},
	}
}

var severities = []string{"unknown", "low", "medium", "high", "critical"}

func (f flaw) rank() int {
	if f.malicious() {
		return len(severities) - 1
	}
	severity := f.Severity
	if severity == "moderate" {
		severity = "medium"
	}
	return max(0, slices.Index(severities, severity))
}

func worst(flaws []flaw) string {
	most := 0
	for _, f := range flaws {
		most = max(most, f.rank())
	}
	return severities[most]
}

// notPlain is what a line of a pull request must not carry on from somebody
// else's words: markup, a mention of a person, a template of Renovate's.
var notPlain = regexp.MustCompile("[^\\w .,:;/()'+=-]+")

func plain(text string) string {
	text = strings.TrimSpace(notPlain.ReplaceAllString(text, " "))
	if len(text) > 160 {
		text = text[:160] + "..."
	}
	return text
}

// notesOn says of each flaw what it is, who announced it and when.
func notesOn(heading string, flaws []flaw) string {
	flaws = slices.Clone(flaws)
	slices.SortStableFunc(flaws, func(a, b flaw) int { return b.rank() - a.rank() })
	lines := []string{"**" + heading + ":**", ""}
	for _, f := range flaws {
		lines = append(lines, fmt.Sprintf("- [%s](%s), %s: %s. Announced by %s%s.", plain(f.Names[0]), f.Page, severities[f.rank()], plain(f.Summary), f.By, on(f.On)))
	}
	return strings.Join(lines, "\n")
}

func on(day string) string {
	if day == "" {
		return ""
	}
	return " on " + day
}

// groupOf is which pull request a fix comes in, and how near it has to be.
// Everything has one of its own, so that a fix our checks refuse holds up no
// other: a platform part and a chart under the name of their routine one, and
// a tool under its own, wherever it is pinned.
func groupOf(p pinned, settings []deliveries.Rule) (group string, closest int) {
	for _, r := range slices.Backward(settings) {
		if r.Slug == "" || !slices.Contains(r.Names, p.Name) || r.Files != nil && !slices.Contains(r.Files, p.File) {
			continue
		}
		if !strings.Contains(r.Slug, "{{") {
			return r.Slug, sameMinor
		}
	}
	switch p.Manager {
	case "terraform":
		return p.Name + "-provider", sameMinor
	case "flux", "kubernetes":
		return path.Base(p.Name), sameMinor
	}
	return path.Base(p.Name), sameMajor
}

// errNowhere is that nobody says what is wrong with a thing.
var errNowhere = errors.New("nowhere its vulnerabilities are announced")

// library is what was announced, asked for once of each place.
type library struct {
	ask     asking
	entries []suppliers.Announced
	now     time.Time
	runs    runs
	mu      sync.Mutex
	held    map[string]func() ([]flaw, error)
	ratings map[string]func() (string, error)
	known   func() (map[string]string, error)
}

// kept is what was asked for under a name, asked for once.
func kept[T any](mu *sync.Mutex, held *map[string]func() (T, error), name string, ask func() (T, error)) (T, error) {
	mu.Lock()
	if *held == nil {
		*held = map[string]func() (T, error){}
	}
	if (*held)[name] == nil {
		(*held)[name] = sync.OnceValues(ask)
	}
	asked := (*held)[name]
	mu.Unlock()
	return asked()
}

// rated is flaws with each nobody rated, of those that matter here, looked up
// under its other names.
func (l *library) rated(flaws []flaw, matters func(flaw) bool) ([]flaw, error) {
	flaws = slices.Clone(flaws)
	for i, f := range flaws {
		for _, name := range f.Names {
			if flaws[i].rank() > 0 || !strings.HasPrefix(name, "GHSA-") || !matters(f) {
				continue
			}
			severity, err := kept(&l.mu, &l.ratings, name, func() (string, error) { return ratedAs(l.ask, name) })
			if err != nil {
				return nil, err
			}
			flaws[i].Severity = severity
		}
	}
	return flaws, nil
}

// linesFor is the release lines of a thing, and none for what is not known.
func (l *library) linesFor(p pinned, place suppliers.Place) ([]line, error) {
	l.mu.Lock()
	if l.known == nil {
		l.known = sync.OnceValues(func() (map[string]string, error) { return products(l.ask) })
	}
	known := l.known
	l.mu.Unlock()
	all, err := known()
	if err != nil {
		return nil, err
	}
	product := all[identifier(p, place)]
	if product == "" {
		return nil, nil
	}
	return linesOf(l.ask, product)
}

// of is what was announced against a thing. It fails when there is nowhere to
// look, or a place cannot be read.
func (l *library) of(datasource, name string) ([]flaw, error) {
	place, ok := suppliers.PlaceOf(datasource, name, l.entries)
	if !ok {
		return nil, fmt.Errorf("%s has %w. Replace it, or name its project under advisories: in %s", name, errNowhere, suppliers.Path)
	}
	flaws, err := kept(&l.mu, &l.held, fmt.Sprint(place), func() ([]flaw, error) { return announced(l.ask, place) })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return flaws, nil
}

// bearing is the flaws a version has, and those that do not say.
func bearing(v version, flaws []flaw) (in, unsure []flaw) {
	for _, f := range flaws {
		switch has, sure := f.known(v); {
		case !sure:
			unsure = append(unsure, f)
		case has:
			in = append(in, f)
		}
	}
	return in, unsure
}

// finding is what one version came to.
type finding struct {
	rule   *fixRule
	choice *choiceRule
	// waits leaves a Go package's newest commit out until Go has moved.
	waits *choiceRule
	// latest is the one version of a package GitHub raises an alert for that
	// its fix may be.
	latest *choiceRule
	held   []heldBack
	notes  []string
}

// told is what Renovate is told: which versions to choose from, then the
// fixes, which come last because the last rule wins.
type told struct {
	// Held is what everything is held to, before the rest.
	Held    *heldTo
	Choices []choiceRule
	Fixes   []fixRule
	// HeldBack is what waits for something of ours, which is in Ours. Renovate
	// is told of neither.
	HeldBack []heldBack
	Ours     map[string]string
}

func (t told) MarshalJSON() ([]byte, error) {
	rules := []any{}
	if t.Held != nil {
		rules = append(rules, t.Held)
	}
	for _, r := range t.Choices {
		rules = append(rules, r)
	}
	for _, r := range t.Fixes {
		rules = append(rules, r)
	}
	return json.Marshal(rules)
}

// unmended says what is left when no fix is proposed, or none could be told.
func unmended(what string, none, unsure []flaw) []string {
	var out []string
	list := func(flaws []flaw) string {
		var names []string
		for _, f := range flaws {
			names = append(names, plain(f.Names[0])+" ("+f.Page+")")
		}
		return strings.Join(names, ", ")
	}
	if len(none) > 0 {
		out = append(out, fmt.Sprintf("::warning title=A vulnerability with no fix announced::%s: %s", what, list(none)))
	}
	if len(unsure) > 0 {
		out = append(out, fmt.Sprintf("::notice title=Announced, and not clear about this version::%s may be in these: %s", what, list(unsure)))
	}
	return out
}

func withoutFix(v version, flaws []flaw) (fixed, none []flaw) {
	for _, f := range flaws {
		if _, ok := f.fixFrom(v, 0); ok {
			fixed = append(fixed, f)
		} else {
			none = append(none, f)
		}
	}
	return fixed, none
}

// habits is what the settings here make of one pin: which pull request it
// comes in, how near its fix has to be, and whether it is a tool, which alone
// goes back.
type habits struct {
	group   string
	closest int
	tool    bool
	// limits is what else a version of it is held to.
	limits []bar
	// byLines is whether it goes one release line at a time.
	byLines bool
}

// lookUp is one version by itself.
func lookUp(p pinned, l *library, h habits, waits func(p pinned, to []version) ([]string, error)) (finding, error) {
	name := p.Package
	if name == "" {
		name = p.Name
	}
	flaws, err := l.of(p.Datasource, name)
	if err != nil {
		return finding{}, err
	}
	v, _ := versionOf(p.at())
	flaws, err = l.rated(flaws, func(f flaw) bool { in, _ := f.known(v); return in || barOf(f).later(v) })
	if err != nil {
		return finding{}, fmt.Errorf("%s: %w", p.Name, err)
	}
	place, _ := suppliers.PlaceOf(p.Datasource, name, l.entries)
	var lines []line
	if !p.alertedOn() {
		if lines, err = l.linesFor(p, place); err != nil {
			return finding{}, fmt.Errorf("the release lines of %s: %w", p.Name, err)
		}
	}
	in, unsure := bearing(v, flaws)
	fixed, none := withoutFix(v, in)
	what := p.Name + " " + p.at()
	out := finding{notes: slices.Concat(unmended(what, none, unsure), ending(what, v, lines, l.now), unratedIn(p, v, flaws)), held: unfixed(p.Name, p.at(), none)}

	listed := sync.OnceValues(func() ([]published, error) { return l.versionsFor(p, place) })
	over, serious := ended(v, lines), seriousOf(flaws)
	bars := slices.Clone(over)
	for _, f := range serious {
		if has, sure := f.known(v); !has && sure {
			bars = append(bars, barOf(f))
		}
	}
	elsewhere := func(version) bool { return false }
	if h.byLines {
		all, err := releases(l.ask, name)
		if err != nil {
			return finding{}, fmt.Errorf("%s: %w", p.Name, err)
		}
		ours := slices.ContainsFunc(lines, func(l line) bool { return l.Over && l.holds(v) })
		out.held = append(out.held, pastLimits(p, v, all, h.limits, bars, l.now)...)
		if line := lineToTake(v, all, slices.Concat(bars, h.limits), serious, ours); line != nil {
			bars, elsewhere = append(bars, *line), line.holds
		}
	}
	if out.choice, err = choiceOf(p, bars, listed); err != nil {
		return finding{}, fmt.Errorf("%s: %w", p.Name, err)
	}
	if out.choice != nil {
		if len(h.limits) > 0 {
			// Of two rules the later stands, so this one says both.
			if out.choice, err = choiceOf(p, append(bars, h.limits...), listed); err != nil {
				return finding{}, fmt.Errorf("%s: %w", p.Name, err)
			}
		}
		out.notes = append(out.notes, leftOut(p, out.choice, bars))
	}
	held := slices.Concat(bars, h.limits)
	after := func(fix version) ([]string, error) {
		all, err := listed()
		if err != nil && !errors.Is(err, errNoList) {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		return safeAfter(fix, all, h.closest, l.now, func(_ string, at version) bool {
			return !barred(at, held) && !slices.ContainsFunc(serious, func(f flaw) bool {
				return clean(fix, []flaw{f}) && !clean(at, []flaw{f})
			})
		}), nil
	}
	if p.alertedOn() {
		// Renovate mends these from GitHub's alert, with the smallest version
		// it is let take. So it is let take the latest safe one alone.
		fix := mend(v, flaws, sameMajor)
		if fix == v {
			return out, nil
		}
		safe, err := after(fix)
		if err != nil || len(safe) == 0 {
			return out, err
		}
		out.latest = &choiceRule{Description: "The latest safe version of " + p.Name + ", which has a fix", Rule: deliveries.Rule{Managers: []string{p.Manager}, Names: []string{p.Name}},
			MatchCurrentVersion: exactly("", strings.TrimPrefix(p.at(), "v")), Force: &forced{Only: exactly("", safe[len(safe)-1])}}
		return out, nil
	}
	// Of every flaw announced, and not only those in v: the version that mends
	// them may have one of its own.
	var to []version
	if len(fixed) > 0 {
		to = slices.DeleteFunc(cures(v, flaws, h.closest), func(at version) bool {
			return elsewhere(at) || slices.ContainsFunc(flaws, func(f flaw) bool { in, _ := f.known(at); return in && f.malicious() })
		})
	}
	if len(seriousOf(in)) > 0 && !slices.ContainsFunc(to, func(at version) bool { return clean(at, serious) }) {
		all, err := listed()
		if err != nil && !errors.Is(err, errNoList) {
			return finding{}, fmt.Errorf("%s: %w", p.Name, err)
		}
		if tag, ok := wayBack(v, all, serious, over, l.now); ok && h.tool {
			out.choice, out.held = backTo(p, tag, h.group, seriousOf(in)), nil
			return out, nil
		} else if ok {
			out.notes = append(out.notes, onlyNamed(what, tag))
		}
	}
	if len(to) == 0 {
		return out, nil
	}
	// A fix is where to start, and the latest safe version is where to be. Each
	// between them is let as well, and Renovate takes the newest that needs no
	// more than we run.
	var texts []string
	for i, fix := range to {
		safe, err := after(fix)
		if err != nil {
			return finding{}, err
		}
		texts = append(texts, fix.String())
		for _, tag := range safe {
			to[i], _ = versionOf(tag)
			texts = append(texts, to[i].String())
		}
	}
	say, err := waits(p, to)
	if err != nil {
		return finding{}, err
	}
	for _, t := range to {
		if left, _ := bearing(t, flaws); len(left) > 0 {
			say = append(say, notesOn(fmt.Sprintf("%s %s still has %d", p.Name, t, len(left)), left))
		}
	}
	rule := ruleFor(p, texts, fixed, h.group, say)
	out.rule = &rule
	return out, nil
}

// inside is the flaws of what one version of a carrier runs.
type inside struct{ fixed, left, unsure []flaw }

func (i inside) serious() []flaw { return seriousOf(slices.Concat(i.fixed, i.left)) }

// brings is the flaws of one that are not in another.
func brings(flaws, had []flaw) []flaw {
	return slices.DeleteFunc(slices.Clone(flaws), func(f flaw) bool {
		return slices.ContainsFunc(had, func(h flaw) bool {
			return slices.ContainsFunc(h.Names, func(name string) bool { return slices.Contains(f.Names, name) })
		})
	})
}

// errUnread is that what a version of a carrier runs could not be told.
var errUnread = errors.New("what it runs could not be read")

// lookInto is what runs inside a carrier. An image this estate builds is moved
// by what builds it.
func lookInto(c carrier, l *library, group string, built string) (finding, error) {
	var mu sync.Mutex
	read := map[string]func() (inside, error){}
	c.later = sync.OnceValues(c.later)
	look := func(at string) (inside, error) {
		images, err := c.holds(at)
		if err != nil {
			return inside{}, fmt.Errorf("%s %s: %w: %w", c.Name, at, errUnread, err)
		}
		var all inside
		for _, image := range images {
			v, ok := versionOf(image.Tag)
			if !ok || built != "" && strings.HasPrefix(image.Name, built) {
				continue
			}
			flaws, err := l.of("docker", image.Name)
			if errors.Is(err, errNowhere) && at != c.At {
				// New in a later one, which is not what runs. It is refused
				// once it is.
				continue
			}
			if err != nil {
				return inside{}, fmt.Errorf("%s %s runs %w", c.Name, at, err)
			}
			in, open := bearing(v, flaws)
			if in, err = l.rated(in, func(flaw) bool { return true }); err != nil {
				return inside{}, fmt.Errorf("%s %s: %w", c.Name, at, err)
			}
			fixed, left := withoutFix(v, in)
			all.fixed, all.left, all.unsure = append(all.fixed, fixed...), append(all.left, left...), append(all.unsure, open...)
		}
		return all, nil
	}
	flawed := func(at string) (inside, error) {
		return kept(&mu, &read, at, func() (inside, error) { return look(at) })
	}
	now, err := flawed(c.At)
	if err != nil {
		return finding{}, err
	}
	what := c.Name + " " + c.At
	p := pinned{Name: c.Name, Version: c.At, File: c.File}
	out := finding{notes: unmended(what, now.left, now.unsure), held: unfixed(c.Name, c.At, now.left)}
	if out.choice, err = chosen(c, p, now, flawed, &out); err != nil {
		return finding{}, err
	}
	if len(now.fixed) == 0 {
		return out, nil
	}
	to, ok, err := firstMended(runsHere(c, flawed), func(at string) (int, error) { f, err := flawed(at); return len(f.fixed), err })
	if err != nil {
		return finding{}, err
	}
	if !ok {
		out.held = unfixed(c.Name, c.At, slices.Concat(now.left, now.fixed))
		out.notes = append(out.notes, unmended(what+", and no later version of it carries a fix", now.fixed, nil)...)
		return out, nil
	}
	mended, err := flawed(to)
	if err != nil {
		return finding{}, err
	}
	all, err := c.later()
	if err != nil {
		return finding{}, err
	}
	fix, _ := versionOf(to)
	if safe := safeAfter(fix, all, sameMajor, l.now, func(tag string, _ version) bool {
		has, err := flawed(tag)
		return err == nil && len(brings(has.serious(), mended.serious())) == 0
	}); len(safe) > 0 {
		to = safe[len(safe)-1]
		if mended, err = flawed(to); err != nil {
			return finding{}, err
		}
	}
	var say []string
	if left := slices.Concat(mended.fixed, mended.left); len(left) > 0 {
		say = []string{notesOn(fmt.Sprintf("%s %s still has %d", c.Name, to, len(left)), left)}
	}
	rule := ruleFor(p, []string{to}, now.fixed, group, say)
	out.rule = &rule
	return out, nil
}

// howFarBack is how many older versions of a carrier are looked into. Each is
// rendered to see what it runs, and one far behind is none to go back to.
const howFarBack = 5

// chosen is which later versions of a carrier are left out: each that brings a
// serious flaw the one we have is free of, and each that needs another
// Kubernetes than ours. One that cannot be read is said by
// name, and refused by the checks on its own pull request if it breaks there.
func chosen(c carrier, p pinned, now inside, flawed func(string) (inside, error), out *finding) (*choiceRule, error) {
	v, ok := versionOf(c.At)
	if !ok {
		return nil, fmt.Errorf("%s is at %q, which is no version", c.Name, c.At)
	}
	versions, err := c.later()
	if err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", c.Name, err)
	}
	all := tagsOf(versions)
	of := func(text string) version { at, _ := versionOf(text); return at }
	all = slices.DeleteFunc(all, func(text string) bool { at, ok := versionOf(text); return !ok || at.before != "" || at.compare(v) == 0 })
	slices.SortFunc(all, func(a, b string) int { return of(b).compare(of(a)) })
	// Together, because a chart can have a hundred. The helm that renders them
	// was taken for the one we have, so none of these takes it.
	together(len(all), func(i int) {
		if of(all[i]).compare(v) > 0 {
			_, _ = flawed(all[i])
		}
	})
	var not, why []string
	others := map[string][]string{}
	free := false
	older := 0
	for _, text := range all {
		if of(text).compare(v) < 0 {
			if older++; len(now.serious()) == 0 || free || older > howFarBack {
				break
			}
		}
		has, err := flawed(text)
		var needs needsOther
		if errors.As(err, &needs) {
			if older == 0 {
				others[needs.Error()] = append(others[needs.Error()], text)
			}
			continue
		}
		if errors.Is(err, errUnread) {
			out.notes = append(out.notes, "Not looked into: "+plain(err.Error()))
			continue
		}
		if err != nil {
			return nil, err
		}
		if older > 0 {
			if len(has.serious()) == 0 {
				out.notes = append(out.notes, onlyNamed(c.Name+" "+c.At, text))
				break
			}
			continue
		}
		free = free || len(has.serious()) == 0
		if more := brings(has.serious(), now.serious()); len(more) > 0 {
			not = append(not, text)
			for _, f := range more {
				why = append(why, barOf(f).why)
			}
		}
	}
	if len(not) > 0 {
		slices.Sort(why)
		out.notes = append(out.notes, fmt.Sprintf("Left out for %s %s: %s. They run what has %s", c.Name, c.At, strings.Join(not, ", "), strings.Join(slices.Compact(why), ", ")))
	}
	for needs, those := range others {
		out.held = append(out.held, heldBack{By: "Kubernetes", What: path.Base(c.Name) + " chart " + those[0]})
		not = append(not, those...)
		out.notes = append(out.notes, fmt.Sprintf("Left out for %s %s: %s. Each %s", c.Name, c.At, strings.Join(those, ", "), needs))
	}
	if len(not) == 0 {
		return nil, nil
	}
	slices.SortFunc(not, func(a, b string) int { return of(b).compare(of(a)) })
	return &choiceRule{Description: "Versions of " + c.Name + " left out", Rule: deliveries.Rule{Files: []string{c.File}, Names: []string{c.Name}},
		MatchCurrentVersion: exactly("", strings.TrimPrefix(c.At, "v")), AllowedVersions: allBut(c.At, not)}, nil
}

// blocked says what stands in the way of a fix: a Kubernetes our Talos does
// not run, or a version that comes with another.
func blocked(root string, ask asking, read readFunc) (func(p pinned, to []version) ([]string, error), error) {
	record, err := carriedIn(root)
	if err != nil {
		return nil, err
	}
	versions, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return nil, err
	}
	names := namesOf(string(versions))
	talos, pins := record.Versions[deliveries.TalosVersion], envfile.Parse(string(versions))
	return func(p pinned, to []version) ([]string, error) {
		if p.File != versionsPath {
			return nil, nil
		}
		for key, with := range deliveries.Follows {
			if names[key] == p.Name {
				return []string{fmt.Sprintf("**This waits for %s.** %s comes with it, and is pinned by it.", names[with], p.Name)}, nil
			}
		}
		if p.Name != kubernetesProject || p.at() != pins[deliveries.KubernetesVersion] {
			return nil, nil
		}
		runs := talos.Runs[deliveries.KubernetesVersion]
		for _, v := range to {
			if within(v, runs) {
				continue
			}
			from, err := talosThatRuns(v, talos.At, ask, read)
			if err != nil {
				return nil, err
			}
			return []string{fmt.Sprintf("**%s waits for Talos.** Talos %s runs Kubernetes %s to %s. %s", v, talos.At, runs.Oldest, runs.Newest, from)}, nil
		}
		return nil, nil
	}, nil
}

// namesOf is what Renovate calls each version pinned in versions.env.
func namesOf(versions string) map[string]string {
	names := map[string]string{}
	for _, m := range annotated.FindAllStringSubmatch(versions, -1) {
		names[m[2]] = m[1]
	}
	return names
}

// isATool is whether something goes back by itself: pinned in versions.env,
// no part of the platform, and not brought by another version.
func isATool(p pinned, closest int, names map[string]string) bool {
	for key := range deliveries.Follows {
		if names[key] == p.Name {
			return false
		}
	}
	return p.File == versionsPath && closest == sameMajor
}

// runBy is what our Talos holds a version to, where it does: no Kubernetes
// newer than the last it runs.
func runBy(p pinned, names map[string]string, talos deliveries.Carried) []bar {
	for key, runs := range talos.Runs {
		newest, ok := versionOf(runs.Newest)
		if ok && p.File == versionsPath && names[key] == p.Name {
			next := version{numbers: [4]int{newest.numbers[0], newest.numbers[1] + 1}}
			return []bar{{why: "Talos " + talos.At + " runs none newer", at: []version{next}, holds: func(v version) bool { return v.compare(next) >= 0 }}}
		}
	}
	return nil
}

func within(v version, r deliveries.Range) bool {
	oldest, ok := versionOf(r.Oldest)
	newest, ok2 := versionOf(r.Newest)
	return ok && ok2 && v.compare(oldest) >= 0 && (v.compare(newest) < 0 || v.near(newest) == 2)
}

// talosThatRuns names the earliest later Talos that runs a Kubernetes.
func talosThatRuns(v version, now string, ask asking, read readFunc) (string, error) {
	all, err := releasesOf(ask, talosProject)
	if err != nil {
		return "", err
	}
	have, _ := versionOf(now)
	newest := map[int]version{}
	for _, text := range all {
		if t, ok := versionOf(text); ok && t.before == "" && t.compare(have) > 0 {
			line := t.numbers[0]*1000 + t.numbers[1]
			if t.compare(newest[line]) > 0 {
				newest[line] = t
			}
		}
	}
	var lines []int
	for line := range newest {
		lines = append(lines, line)
	}
	slices.Sort(lines)
	for _, line := range lines {
		carried, err := talosCarries("v"+newest[line].String(), read)
		if err != nil {
			return "", err
		}
		if within(v, carried.Runs[deliveries.KubernetesVersion]) {
			return "Talos " + newest[line].String() + " runs it.", nil
		}
	}
	return "No Talos released so far runs it.", nil
}

func vulnerabilitiesVerb(args []string) int {
	fs := flag.NewFlagSet("vulnerabilities", flag.ContinueOnError)
	versions := fs.String("versions", "", "Renovate's report of every version here")
	built := fs.String("built", "", "where this estate publishes the images it builds")
	heldTo := fs.String("held", "", "the file to write what is held back to, and by what")
	reads := fs.String("reads", "", "the kinds Renovate reads a need of, separated by spaces")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rules, notes, err := vulnerabilities(*versions, *built, strings.Fields(*reads), overTheWeb(os.Getenv("GITHUB_TOKEN")), readText, renderChart, chartVersions, time.Now())
	say(notes)
	if rules == nil {
		return refuses("vulnerabilities", err)
	}
	// What was found is given even so: one place that is down holds up no fix
	// that another announced.
	body, failed := json.Marshal(rules)
	fmt.Println(string(body))
	if err := errors.Join(err, failed, rules.writeHeld(*heldTo), helmRefuses(renderChart)); err != nil {
		return refuses("vulnerabilities", err)
	}
	return 0
}

// atOnce is how many places are asked at a time.
const atOnce = 8

// together does a number of things, so many at a time.
func together(n int, do func(i int)) {
	slots := make(chan struct{}, atOnce)
	var done sync.WaitGroup
	for i := range n {
		done.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			do(i)
		})
	}
	done.Wait()
}

func vulnerabilities(report, built string, reads []string, ask asking, read readFunc, render renderFunc, lists listsFunc, now time.Time) (*told, []string, error) {
	root, err := repositoryRoot()
	if err != nil {
		return nil, nil, err
	}
	all, err := deliveries.Reading(report)
	if err != nil {
		return nil, nil, err
	}
	body, err := os.ReadFile(filepath.Join(root, suppliers.Path))
	if err != nil {
		return nil, nil, err
	}
	entries, err := suppliers.Announcements(body)
	if err != nil {
		return nil, nil, err
	}
	settings, err := os.ReadFile(filepath.Join(root, deliveries.UpdatesPath))
	if err != nil {
		return nil, nil, err
	}
	written, err := deliveries.RulesIn(settings)
	if err != nil {
		return nil, nil, err
	}
	groups := make([]deliveries.Rule, len(written))
	for i, body := range written {
		if err := json.Unmarshal(body, &groups[i]); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", deliveries.UpdatesPath, err)
		}
	}
	carriers, err := carriersIn(root, render, lists, read, ask)
	if err != nil {
		return nil, nil, err
	}
	waits, err := blocked(root, ask, read)
	if err != nil {
		return nil, nil, err
	}
	record, err := carriedIn(root)
	if err != nil {
		return nil, nil, err
	}
	versions, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return nil, nil, err
	}
	names := namesOf(string(versions))
	l := &library{ask: ask, entries: entries, now: now}
	held, holds, unheld := heldToWhatWeRun(string(versions), settings)
	pins := envfile.Parse(string(versions))
	ours, known := versionOf(pins[deliveries.GoVersion])
	l.runs.Go = ours
	l.runs.Node, _ = versionOf(pins[deliveries.NodeVersion])

	type job func() (finding, error)
	var jobs []job
	seen := map[string]bool{}
	charts := map[string]bool{}
	for _, c := range carriers {
		charts[c.Name] = c.Name != fluxProject
	}
	for _, d := range all {
		p := pinned(d)
		key := p.File + " " + p.Name + " " + p.at()
		if p.alertedOn() || p.Manager == deliveries.ReadsActions {
			key = p.Name + " " + p.at()
		}
		if !p.lookedInto() || charts[p.Name] || seen[key] || built != "" && strings.HasPrefix(p.Name, built) || strings.HasPrefix(p.Name, "homelab/") {
			continue
		}
		seen[key] = true
		if p.Manager == deliveries.ReadsActions {
			// One version of an action is used in many files.
			p.File = ".github/**"
		}
		group, closest := groupOf(p, groups)
		h := habits{group: group, closest: closest, tool: isATool(p, closest, names), limits: runBy(p, names, record.Versions[deliveries.TalosVersion]), byLines: movesByLines(p, names)}
		jobs = append(jobs, func() (finding, error) {
			f, err := lookUp(p, l, h, waits)
			if p.Manager != "gomod" || !aCommit.MatchString(p.Version) || !known {
				return f, err
			}
			rule, said, unasked := waitsForGo(p, ours, ask)
			f.waits, f.notes = rule, append(f.notes, said...)
			if rule != nil {
				f.held = append(f.held, heldBack{By: "Go", What: "the newest commit of " + p.Name})
			}
			return f, errors.Join(err, unasked)
		})
	}
	if len(jobs) == 0 {
		return nil, nil, errors.New("no version was looked up")
	}
	looked := len(jobs)
	found, errs := make([]finding, len(jobs)+len(carriers)), make([]error, len(jobs)+len(carriers))
	together(len(jobs), func(i int) { found[i], errs[i] = jobs[i]() })
	// One at a time: each asks for all its versions together.
	for i, c := range carriers {
		p := pinned{Name: c.Name, File: c.File, Manager: "flux"}
		group, _ := groupOf(p, groups)
		found[looked+i], errs[looked+i] = lookInto(c, l, group, built)
	}
	rules, notes := &told{Held: held, Ours: held.ours}, []string{holds}
	rules.Ours["Talos"] = strings.TrimPrefix(pins[deliveries.TalosVersion], "v")
	if left := unread(all, reads, charts); left != "" {
		notes = append(notes, left)
	}
	for _, f := range found {
		notes = append(notes, f.notes...)
		rules.HeldBack = append(rules.HeldBack, f.held...)
		if f.rule != nil {
			rules.Fixes = append(rules.Fixes, *f.rule)
		}
		if f.choice != nil {
			rules.Choices = append(rules.Choices, *f.choice)
		}
		if f.latest != nil {
			rules.Choices = append(rules.Choices, *f.latest)
		}
		if f.waits != nil {
			rules.Choices = append(rules.Choices, *f.waits)
		}
	}
	by := func(a, b deliveries.Rule, atA, atB string) int {
		return strings.Compare(a.Names[0]+atA+strings.Join(a.Files, ""), b.Names[0]+atB+strings.Join(b.Files, ""))
	}
	slices.SortFunc(rules.Fixes, func(a, b fixRule) int { return by(a.Rule, b.Rule, a.MatchCurrentVersion, b.MatchCurrentVersion) })
	slices.SortFunc(rules.Choices, func(a, b choiceRule) int { return by(a.Rule, b.Rule, a.MatchCurrentVersion, b.MatchCurrentVersion) })
	slices.Sort(notes)
	notes = append(slices.Compact(notes), "Looked up "+strconv.Itoa(looked)+" versions and what "+strconv.Itoa(len(carriers))+" charts and installs run: "+strconv.Itoa(len(rules.Fixes))+" have a fix to propose, and of "+strconv.Itoa(len(rules.Choices))+" some versions are left out.")
	return rules, notes, errors.Join(append(errs, unheld)...)
}
