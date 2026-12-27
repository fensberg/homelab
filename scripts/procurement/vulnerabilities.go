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
// is, by the chart. Which Go or Node a package needs is no version that runs.
func (p pinned) lookedInto() bool {
	if _, ok := versionOf(p.at()); !ok {
		return false
	}
	switch p.Manager {
	case "flux", deliveries.ReadsRenovate:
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
	for i, v := range to {
		to[i] = regexp.QuoteMeta(strings.TrimPrefix(v, "v"))
	}
	return "/^v?(?:" + strings.Join(to, "|") + ")" + ending + "$/"
}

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
		Notes:               append(waits, notesOn(p, flaws)),
		Force: fixForce{
			Rule: deliveries.Rule{On: &on, Slug: "security-" + group}, AllowedVersions: exactly(p.at(), to...), Strategy: "highest",
			GroupName: group + " security", Schedule: []string{"at any time"}, CommitMessageSuffix: "[SECURITY]",
			Labels: labels,
		},
	}
}

var severities = []string{"unknown", "low", "medium", "high", "critical"}

func (f flaw) rank() int {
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
func notesOn(p pinned, flaws []flaw) string {
	flaws = slices.Clone(flaws)
	slices.SortStableFunc(flaws, func(a, b flaw) int { return b.rank() - a.rank() })
	lines := []string{fmt.Sprintf("**%s %s has %d announced:**", p.Name, p.at(), len(flaws)), ""}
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
	mu      sync.Mutex
	held    map[string]func() ([]flaw, error)
}

// of is what was announced against a thing. It fails when there is nowhere to
// look, or a place cannot be read.
func (l *library) of(datasource, name string) ([]flaw, error) {
	place, ok := suppliers.PlaceOf(datasource, name, l.entries)
	if !ok {
		return nil, fmt.Errorf("%s has %w. Replace it, or name its project under advisories: in %s", name, errNowhere, suppliers.Path)
	}
	key := fmt.Sprint(place)
	l.mu.Lock()
	if l.held == nil {
		l.held = map[string]func() ([]flaw, error){}
	}
	if l.held[key] == nil {
		l.held[key] = sync.OnceValues(func() ([]flaw, error) { return announced(l.ask, place) })
	}
	asked := l.held[key]
	l.mu.Unlock()
	flaws, err := asked()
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
	rule  *fixRule
	notes []string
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

// broughtFlawed is what is said of a flaw in a package a Python tool brings.
func broughtFlawed(p pinned, flaws []flaw, to []string) string {
	var names []string
	for _, f := range flaws {
		names = append(names, plain(f.Names[0])+" ("+f.Page+")")
	}
	return fmt.Sprintf("::warning title=A vulnerability in what a Python tool brings::%s %s: %s. Mended in %s, which the Python packages' pull request takes once every tool can do with it",
		p.Name, p.at(), strings.Join(names, ", "), strings.Join(to, " or "))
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

// lookUp is one version by itself.
func lookUp(p pinned, l *library, group string, closest int, waits func(p pinned, to []version) ([]string, error)) (finding, error) {
	name := p.Package
	if name == "" {
		name = p.Name
	}
	flaws, err := l.of(p.Datasource, name)
	if err != nil {
		return finding{}, err
	}
	v, _ := versionOf(p.at())
	in, unsure := bearing(v, flaws)
	fixed, none := withoutFix(v, in)
	out := finding{notes: unmended(p.Name+" "+p.at(), none, unsure)}
	if len(fixed) == 0 || p.alertedOn() {
		return out, nil
	}
	// Of every flaw announced, and not only those in v: the version that mends
	// them may have one of its own.
	to := cures(v, flaws, closest)
	var texts []string
	for _, t := range to {
		texts = append(texts, t.String())
	}
	if p.File == lockPath {
		// What a Python tool brings moves when every tool can do with it, which
		// python-packages works out: a rule here would open a pull request whose
		// order cannot be written.
		out.notes = append(out.notes, broughtFlawed(p, fixed, texts))
		return out, nil
	}
	say, err := waits(p, to)
	if err != nil {
		return finding{}, err
	}
	rule := ruleFor(p, texts, fixed, group, say)
	out.rule = &rule
	return out, nil
}

// lookInto is what runs inside a carrier. An image this estate builds is moved
// by what builds it.
func lookInto(c carrier, l *library, group string, built string) (finding, error) {
	read := map[string][]flaw{}
	var none, unsure []flaw
	flawed := func(at string) ([]flaw, error) {
		if had, ok := read[at]; ok {
			return had, nil
		}
		images, err := c.holds(at)
		if err != nil {
			return nil, fmt.Errorf("what %s %s runs: %w", c.Name, at, err)
		}
		var all []flaw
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
				return nil, fmt.Errorf("%s %s runs %w", c.Name, at, err)
			}
			in, open := bearing(v, flaws)
			fixed, left := withoutFix(v, in)
			all = append(all, fixed...)
			if at == c.At {
				none, unsure = append(none, left...), append(unsure, open...)
			}
		}
		read[at] = all
		return all, nil
	}
	now, err := flawed(c.At)
	if err != nil {
		return finding{}, err
	}
	what := c.Name + " " + c.At
	out := finding{notes: unmended(what, none, unsure)}
	if len(now) == 0 {
		return out, nil
	}
	to, ok, err := firstMended(c, func(at string) (int, error) { f, err := flawed(at); return len(f), err })
	if err != nil {
		return finding{}, err
	}
	if !ok {
		out.notes = append(out.notes, unmended(what+", and no later version of it carries a fix", now, nil)...)
		return out, nil
	}
	rule := ruleFor(pinned{Name: c.Name, Version: c.At, File: c.File}, []string{to}, now, group, nil)
	out.rule = &rule
	return out, nil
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
	names := map[string]string{}
	for _, m := range annotated.FindAllStringSubmatch(string(versions), -1) {
		names[m[2]] = m[1]
	}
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
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rules, notes, err := vulnerabilities(*versions, *built, overTheWeb(os.Getenv("GITHUB_TOKEN")), readText, renderChart, chartVersions)
	say(notes)
	if rules == nil {
		return refuses("vulnerabilities", err)
	}
	// What was found is given even so: one place that is down holds up no fix
	// that another announced.
	body, failed := json.Marshal(rules)
	fmt.Println(string(body))
	if err := errors.Join(err, failed); err != nil {
		return refuses("vulnerabilities", err)
	}
	return 0
}

// atOnce is how many places are asked at a time.
const atOnce = 8

func vulnerabilities(report, built string, ask asking, read readFunc, render renderFunc, lists listsFunc) ([]fixRule, []string, error) {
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
	l := &library{ask: ask, entries: entries}

	type job func() (finding, error)
	var jobs []job
	seen := map[string]bool{}
	charts := map[string]bool{}
	for _, c := range carriers {
		charts[c.Name] = c.Name != fluxProject
	}
	// A Python tool is in the lock too, at the version versions.env has.
	tools := map[string]bool{}
	for _, d := range all {
		tools[d.Name] = tools[d.Name] || d.File == versionsPath && d.Datasource == "pypi"
	}
	for _, d := range all {
		p := pinned(d)
		key := p.File + " " + p.Name + " " + p.at()
		if p.alertedOn() || p.Manager == deliveries.ReadsActions {
			key = p.Name + " " + p.at()
		}
		if !p.lookedInto() || charts[p.Name] || p.File == lockPath && tools[p.Name] || seen[key] || built != "" && strings.HasPrefix(p.Name, built) || strings.HasPrefix(p.Name, "homelab/") {
			continue
		}
		seen[key] = true
		if p.Manager == deliveries.ReadsActions {
			// One version of an action is used in many files.
			p.File = ".github/**"
		}
		group, closest := groupOf(p, groups)
		jobs = append(jobs, func() (finding, error) { return lookUp(p, l, group, closest, waits) })
	}
	if len(jobs) == 0 {
		return nil, nil, errors.New("no version was looked up")
	}
	looked := len(jobs)
	found, errs := make([]finding, len(jobs)+len(carriers)), make([]error, len(jobs)+len(carriers))
	slots := make(chan struct{}, atOnce)
	var done sync.WaitGroup
	for i, do := range jobs {
		done.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			found[i], errs[i] = do()
		})
	}
	done.Wait()
	// One at a time: each renders with the one helm there is.
	for i, c := range carriers {
		p := pinned{Name: c.Name, File: c.File, Manager: "flux"}
		group, _ := groupOf(p, groups)
		found[looked+i], errs[looked+i] = lookInto(c, l, group, built)
	}
	rules, notes := []fixRule{}, []string{}
	for _, f := range found {
		notes = append(notes, f.notes...)
		if f.rule != nil {
			rules = append(rules, *f.rule)
		}
	}
	slices.SortFunc(rules, func(a, b fixRule) int {
		return strings.Compare(a.Names[0]+a.MatchCurrentVersion+a.Files[0], b.Names[0]+b.MatchCurrentVersion+b.Files[0])
	})
	slices.Sort(notes)
	notes = append(slices.Compact(notes), "Looked up "+strconv.Itoa(looked)+" versions and what "+strconv.Itoa(len(carriers))+" charts and installs run: "+strconv.Itoa(len(rules))+" have a fix to propose.")
	return rules, notes, errors.Join(errs...)
}
