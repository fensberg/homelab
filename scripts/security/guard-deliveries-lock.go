// The lock half of guard-deliveries: is every delivery that has no lockfile of
// its own ecosystem installed from scripts/deliveries.lock, and does the lock
// say what the declarations say?
//
// SECURITY CHECKS; PROCUREMENT ORDERS. `procurement order` writes the lock from
// the versions in scripts/versions.env and the pypi:, library: and fetch:
// fields on the tools: entries in scripts/approved-suppliers.yml.
// This reads the same two files and refuses a lock that disagrees, and never writes one. Both programs
// read the declarations - separate modules, no shared code, by design - and
// `task order-deliveries` runs this straight after ordering, so a reading that
// drifts between them fails there rather than in CI.
//
// OFFLINE AND FAST, because it runs on every commit and before the Format lane
// installs anything. It cannot tell whether a hash is the right hash - only
// ordering again can - but it can tell that the lock covers every declared
// delivery at the pinned version, covers nothing else, and gives the installer
// a hash for every line, which is the difference between a lock and a list.
//
// APPROVED BEFORE IT IS ORDERED. A tools: entry the lock has no section for is
// approved and not yet ordered, whether or not scripts/versions.env sets its
// version: this says so on every run and does not refuse it. A new supplier is
// a weakening that must come alone (policy/conftest/rules/weakening). Refusing
// the entry until its version and hashes were beside it made that impossible
// (#1104), and refusing it for its hashes alone kept out every tool that was
// pinned before it was approved (#1321). Nothing can install it meanwhile:
// take-delivery.sh refuses a name the lock does not hold, and
// policy/semgrep/deliveries.yml refuses an install that goes around it. A lock
// section for an entry with no version is still refused: it was ordered for a
// version nothing pins.
package main

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	thelock "homelab/details/deliveries"
	"homelab/details/envfile"
	"homelab/details/suppliers"
)

const (
	lockPath     = thelock.Path
	versionsPath = "scripts/versions.env"
)

// lockedDelivery is one tools: entry that says how it is delivered.
type lockedDelivery struct {
	Kind   string
	Name   string
	Source string
	Spec   string
	// The file an archive gives up, when it is not named for the repository
	// it comes from - fluxcd/flux2 ships a binary called flux. Empty means
	// the last element of the source, which is right for every other tool.
	Binary     string
	VersionKey string
	Version    string
	// Unordered is an entry approved and not ordered yet: versions.env does not
	// set its version.
	Unordered bool
}

var pep503 = regexp.MustCompile(`[-_.]+`)

// deliveryKinds are the fields a tools: entry may declare, each with how the
// section's name is derived. The same derivation procurement writes with; a
// difference between the two is a lock this refuses the moment it is ordered.
var deliveryKinds = map[string]func(source, spec string) string{
	"pypi":    func(_, spec string) string { return strings.ToLower(pep503.ReplaceAllString(spec, "-")) },
	"fetch":   func(source, _ string) string { return source[strings.LastIndex(source, "/")+1:] },
	"library": func(_, spec string) string { return strings.ToLower(pep503.ReplaceAllString(spec, "-")) },
	"schema":  func(source, _ string) string { return strings.ToLower(source[strings.LastIndex(source, "/")+1:]) },
}

var (
	lockHash = regexp.MustCompile(` --hash=sha256:[0-9a-f]{64}(\s|$)`)
)

// declaredDeliveries reads every tools: entry that declares a kind, with its
// version from versions.env.
func declaredDeliveries(root string) ([]lockedDelivery, error) {
	suppliers, err := os.ReadFile(filepath.Join(root, suppliersPath))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", suppliersPath, err)
	}
	versions, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", versionsPath, err)
	}
	deliveries, err := deliveriesIn(string(suppliers), envfile.Parse(string(versions)))
	if err != nil {
		return nil, err
	}
	if len(deliveries) == 0 {
		// Not a pass. This estate installs tools that are delivered this way, so
		// finding none means the read has stopped matching the file - and a
		// guard reporting clean over a list it could not read is a blind spot.
		return nil, errors.New("no tools: entry in " + suppliersPath + " declares pypi:, library: or fetch:, " +
			"so every delivery would pass unchecked")
	}
	return deliveries, nil
}

// deliveriesIn reads the tools: entries that declare a kind.
func deliveriesIn(listed string, versions map[string]string) ([]lockedDelivery, error) {
	var out []lockedDelivery
	var cur *lockedDelivery
	flush := func() error {
		defer func() { cur = nil }()
		if cur == nil || cur.Kind == "" {
			return nil
		}
		if cur.VersionKey == "" {
			return fmt.Errorf("the tools: entry for %s declares %s: and no version:", cur.Source, cur.Kind)
		}
		v, ok := versions[cur.VersionKey]
		if ok && v == "" {
			return fmt.Errorf("the tools: entry for %s reads its version from %s, which %s sets to nothing", cur.Source, cur.VersionKey, versionsPath)
		}
		cur.Version, cur.Unordered = v, !ok
		cur.Name = deliveryKinds[cur.Kind](cur.Source, cur.Spec)
		if cur.Binary != "" {
			cur.Name = cur.Binary
		}
		out = append(out, *cur)
		return nil
	}
	tools, err := suppliers.Tools([]byte(listed))
	if err != nil {
		return nil, err
	}
	for _, tool := range tools {
		if err := flush(); err != nil {
			return nil, err
		}
		cur = &lockedDelivery{Source: tool.Source, VersionKey: tool.Fields["version"], Binary: tool.Fields["binary"]}
		// In the order of their names, so that which of two is called the
		// second does not change from one run to the next.
		kinds := make([]string, 0, len(deliveryKinds))
		for kind := range deliveryKinds {
			kinds = append(kinds, kind)
		}
		sort.Strings(kinds)
		for _, kind := range kinds {
			spec, declared := tool.Fields[kind]
			if !declared {
				continue
			}
			if cur.Kind != "" {
				return nil, fmt.Errorf("the tools: entry for %s declares both %s: and %s:", cur.Source, cur.Kind, kind)
			}
			cur.Kind, cur.Spec = kind, spec
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return out, nil
}

// checkDeliveriesLock compares the lock with what it must have been made from.
func checkDeliveriesLock(root string) ([]string, error) {
	deliveries, err := declaredDeliveries(root)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(filepath.Join(root, lockPath))
	if errors.Is(err, os.ErrNotExist) {
		return []string{lockPath + " does not exist, so nothing is installed by hash"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", lockPath, err)
	}
	sections, err := thelock.Parse(string(body))
	if err != nil {
		return []string{lockPath + " cannot be read: " + err.Error()}, nil
	}

	var findings []string
	declared := map[string]bool{}
	names := map[string]string{}
	for _, d := range deliveries {
		key := d.Kind + ":" + d.Name
		declared[key] = true
		// take-delivery.sh is asked for a name, not a kind, so one name must
		// mean one delivery.
		if other, dup := names[d.Name]; dup {
			findings = append(findings, fmt.Sprintf("%s is declared as both %s and %s, and take-delivery.sh could not tell which to install", d.Name, other, key))
		}
		names[d.Name] = key

		s, ok := sections[key]
		if d.Unordered {
			if ok {
				findings = append(findings, fmt.Sprintf("%s has a section in the lock, and %s does not set %s, so it was ordered for a version nothing pins", d.Name, versionsPath, d.VersionKey))
			}
			continue
		}
		if !ok {
			// Ordered as something else is a lock that disagrees; not in the
			// lock at all is approved and not ordered, which awaitingOrder says.
			if orderedAsAnother(sections, d) {
				findings = append(findings, fmt.Sprintf("%s is declared as a %s delivery and has no section in the lock", d.Name, d.Kind))
			}
			continue
		}
		if s.VersionKey != d.VersionKey || s.Version != d.Version {
			findings = append(findings, fmt.Sprintf("%s is pinned at %s=%s and the lock was made for %s=%s",
				d.Name, d.VersionKey, d.Version, s.VersionKey, s.Version))
		}
		for _, l := range s.Lines {
			if !lockHash.MatchString(l) {
				findings = append(findings, fmt.Sprintf("%s's section has a line with no SHA256, which installs whatever it finds: %s", d.Name, l))
			}
		}
		switch d.Kind {
		case "pypi", "library":
			found := false
			for _, l := range s.Lines {
				if strings.HasPrefix(l, d.Name+"=="+d.Version+" ") {
					found = true
				}
			}
			if !found {
				findings = append(findings, fmt.Sprintf("%s's section does not pin %s itself at %s", d.Name, d.Name, d.Version))
			}
		case "fetch", "schema":
			specs := []string{d.Spec}
			if d.Kind == "schema" {
				specs = strings.Fields(d.Spec)
			}
			var want []string
			for _, spec := range specs {
				u := strings.ReplaceAll(spec, "{version}", d.Version)
				if parsed, err := url.Parse(u); err != nil || parsed.Scheme != "https" || parsed.Host == "" {
					findings = append(findings, fmt.Sprintf("%s fetches %q, which is not an https URL", d.Name, u))
				}
				want = append(want, u)
			}
			agrees := len(s.Lines) == len(want)
			for i := 0; agrees && i < len(want); i++ {
				agrees = strings.HasPrefix(s.Lines[i], want[i]+" --hash=sha256:")
			}
			if !agrees {
				findings = append(findings, fmt.Sprintf("%s's section must be a line for each of %q, in that order, and is %q", d.Name, want, s.Lines))
			}
		}
	}
	findings = append(findings, disagreements(sections)...)
	apartFromUV, err := notUVs(root, deliveries, sections)
	if err != nil {
		return nil, err
	}
	findings = append(findings, apartFromUV...)
	pins, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return nil, err
	}
	// Approved is not delivered: until it is ordered, a pin's version stands
	// where it stood before the approval.
	delivered := map[string]bool{}
	for _, d := range deliveries {
		if _, ordered := sections[d.Kind+":"+d.Name]; ordered {
			delivered[d.VersionKey] = true
		}
	}
	apart := thelock.Elsewhere(envfile.Parse(string(pins)), delivered)
	for _, key := range slices.Sorted(maps.Keys(apart)) {
		want := apart[key]
		declared[key] = true
		if at := sections[key].Version; at != want.Version {
			findings = append(findings, fmt.Sprintf("%s is pinned at %s and was last ordered at %q, so the digests and checksums that go with it are of another version", want.VersionKey, want.Version, at))
		}
	}
	var stale []string
	for key := range sections {
		if !declared[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	for _, key := range stale {
		findings = append(findings, fmt.Sprintf("the lock has a section for %s, which no tools: entry declares", key))
	}
	return findings, nil
}

// awaitingOrder is every tools: entry approved and not ordered yet, as a
// sentence each: said on every run, so an approval nobody orders is not
// forgotten.
func awaitingOrder(root string) ([]string, error) {
	deliveries, err := declaredDeliveries(root)
	if err != nil {
		return nil, err
	}
	// A lock that is missing or cannot be read is checkDeliveriesLock's to
	// refuse, and says nothing of what is waiting.
	var sections map[string]thelock.Section
	if body, err := os.ReadFile(filepath.Join(root, lockPath)); err == nil {
		sections, _ = thelock.Parse(string(body))
	}
	var out []string
	for _, d := range deliveries {
		_, ordered := sections[d.Kind+":"+d.Name]
		switch {
		case d.Unordered:
			out = append(out, fmt.Sprintf("%s (%s) is approved and not ordered yet: set %s in %s and run task order-deliveries to take delivery of it", d.Name, d.Source, d.VersionKey, versionsPath))
		case sections != nil && !ordered && !orderedAsAnother(sections, d):
			out = append(out, fmt.Sprintf("%s (%s) is approved, pinned at %s=%s and not ordered yet: run task order-deliveries to take delivery of it", d.Name, d.Source, d.VersionKey, d.Version))
		}
	}
	return out, nil
}

// orderedAsAnother is whether the lock holds a delivery's name under another
// kind than the one it is declared as.
func orderedAsAnother(sections map[string]thelock.Section, d lockedDelivery) bool {
	for _, s := range sections {
		if s.Name == d.Name && s.Kind != d.Kind {
			return true
		}
	}
	return false
}

// notUVs is what the Python sections and the files uv reads do not agree on.
// uv chooses what the tools bring, so a line that is not from its lock is one
// nothing chose, and the next order would take it out again.
func notUVs(root string, declared []lockedDelivery, sections map[string]thelock.Section) ([]string, error) {
	var tools []lockedDelivery
	for _, d := range declared {
		if _, ordered := sections[d.Kind+":"+d.Name]; ordered && (d.Kind == "pypi" || d.Kind == "library") {
			tools = append(tools, d)
		}
	}
	if len(tools) == 0 {
		return nil, nil
	}
	project, missing := os.ReadFile(filepath.Join(root, thelock.PythonProjectPath))
	lock, err := os.ReadFile(filepath.Join(root, thelock.PythonLockPath))
	if err := errors.Join(missing, err); err != nil {
		return []string{"what uv chose the Python packages by cannot be read: " + err.Error()}, nil
	}
	held, err := thelock.PythonPackages(string(lock))
	if err != nil {
		return []string{thelock.PythonLockPath + " cannot be read: " + err.Error()}, nil
	}
	var findings []string
	for _, d := range tools {
		if !strings.Contains(string(project), "\n"+thelock.PythonTool(d.Name, d.Version)+"\n") {
			findings = append(findings, fmt.Sprintf("%s is pinned at %s, and %s does not ask uv for that", d.Name, d.Version, thelock.PythonProjectPath))
		}
		for _, l := range sections[d.Kind+":"+d.Name].Lines {
			pinned, hashes, _ := strings.Cut(l, " ")
			name, version, _ := strings.Cut(pinned, "==")
			var listed []string
			for hash := range strings.FieldsSeq(hashes) {
				listed = append(listed, strings.TrimPrefix(hash, "--hash=sha256:"))
			}
			p := held[name]
			known := slices.Compact(slices.Sorted(slices.Values(p.Hashes)))
			if p.Version != version || !slices.Equal(slices.Sorted(slices.Values(listed)), known) {
				findings = append(findings, fmt.Sprintf("%s brings %s, and %s has %s at %q or with other files", d.Name, pinned, thelock.PythonLockPath, name, p.Version))
			}
		}
	}
	return findings, nil
}

// disagreements is every package two Python sections lock differently.
//
// take-delivery.sh installs every Python tool it is asked for into one
// environment, with one pip run, so the sections it is given must be one
// resolution: a package two tools share is locked by the same line in both.
// Two orders made apart and merged together each pass on their own and
// cannot be installed together, and the image that takes both never builds.
// A library goes into the same environment by the same pip run, so it is one
// of those sections: only a fetch is installed apart.
func disagreements(sections map[string]thelock.Section) []string {
	lines := map[string]map[string][]string{}
	for _, s := range sections {
		if s.Kind == "fetch" || s.Kind == "schema" {
			continue
		}
		for _, l := range s.Lines {
			pkg, _, _ := strings.Cut(l, "==")
			if lines[pkg] == nil {
				lines[pkg] = map[string][]string{}
			}
			lines[pkg][l] = append(lines[pkg][l], s.Name)
		}
	}
	var findings []string
	for pkg, by := range lines {
		if len(by) < 2 {
			continue
		}
		var each []string
		for l, tools := range by {
			sort.Strings(tools)
			version, _, _ := strings.Cut(strings.TrimPrefix(l, pkg+"=="), " ")
			each = append(each, version+" for "+strings.Join(tools, ", "))
		}
		sort.Strings(each)
		findings = append(findings, fmt.Sprintf("%s is locked differently by tools installed together (%s), so they cannot be installed together: they were ordered apart", pkg, strings.Join(each, "; ")))
	}
	sort.Strings(findings)
	return findings
}

func explainDeliveriesLock(findings []string) string {
	var b strings.Builder
	b.WriteString("refusing: " + lockPath + " does not match what it must be ordered from.\n\n")
	for _, f := range findings {
		fmt.Fprintf(&b, "  - %s\n", f)
	}
	b.WriteString(`
Anything the lock covers is installed only from it, by hash, so a lock that
has drifted installs something nobody pinned - or refuses a version somebody
did.

Change a version in scripts/versions.env, or a pypi:, library: or fetch:
field on a tools: entry in scripts/approved-suppliers.yml, then order again
rather than editing the lock:

    task order-deliveries
`)
	return b.String()
}
