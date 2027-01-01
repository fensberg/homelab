// order writes scripts/deliveries.lock: every delivery this estate takes that
// has no lockfile of its own ecosystem, pinned by version AND by hash.
//
// PROCUREMENT DECIDES; SECURITY CHECKS. Choosing what may be delivered and
// recording it is procurement's work. `security guard-deliveries` then refuses
// a lock that disagrees with the declarations it was made from, and never
// writes one - a guard that rewrote the file it judged would be judging its
// own work. `task order-deliveries` runs both, so a lock this writes is one
// security has accepted before anybody commits it.
//
// NOT UNDER THE EXPEDITE CREDENTIAL. Expediting is the one duty in this
// program that holds a bypass, and ordering is not it. tests/go/repo refuses
// any workflow running this verb, and any expedite workflow running a verb
// that is not expedite-*. Renovate runs it after it moves a version
// (.github/renovate.json), in the pull request that moves it: it holds no
// bypass and merges nothing, so the lock is reviewed as one a person ordered.
//
// WHY A LOCK. A delivery pinned only by version fixes the thing named and lets
// everything it pulls in float. `semgrep==1.189.0` resolves to over sixty
// packages, each fetched fresh on every install within whatever ranges its
// maintainers declared - so a compromised release of any of them arrived
// without anything in this repository changing (#416). A binary pinned only by
// version is the same hope with fewer moving parts: a release asset replaced
// behind the same tag installs without complaint.
//
// ONE VERSION, ONE LOCKFILE. A delivery's version is decided in
// scripts/versions.env and nowhere else. What kind of delivery it is is one
// field on its tools: entry in scripts/approved-suppliers.yml - `pypi: semgrep`,
// or `fetch: <url>`. The lock is generated from both, nobody edits it, and
// scripts/take-delivery.sh is the only thing that installs from it.
//
// A KIND IS A RESOLVER. Each section of the lock names its kind -
// `# [pypi: semgrep SEMGREP_VERSION=1.189.0]` - and a kind turns a declared
// version into pinned, hashed lines. PyPI is order-python.go; a file fetched
// from a URL is order-fetch.go. A third is a new resolver, not a new mechanism.
//
// A library (`library: kubernetes`) shares PyPI's resolver and differs only
// in how it is installed: a package with no command, which a tool in the
// same environment imports, resolved in the one resolution with the tools,
// and given nothing on PATH by take-delivery.sh.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/envfile"
	"homelab/details/suppliers"
)

// Fixed paths rather than flags, for the reason security gives: a program that
// can be pointed at a different list can be pointed at an empty one.
const (
	lockPath      = "scripts/deliveries.lock"
	suppliersPath = "scripts/approved-suppliers.yml"
	versionsPath  = "scripts/versions.env"
)

// declaredDelivery is one tools: entry that says how it is delivered.
type declaredDelivery struct {
	Kind   string // "pypi", "library", "fetch" or "schema"
	Name   string // the section's name, and what take-delivery.sh is asked for
	Source string // the tools: entry's source, owner/repository
	Spec   string
	// The file an archive gives up, when it is not named for the repository
	// it comes from - fluxcd/flux2 ships a binary called flux. Empty means
	// the last element of the source, which is right for every other tool.
	Binary     string // the kind field's value: a package name, or a URL template
	VersionKey string
	Version    string
	// Unordered is a tools: entry approved before it is ordered: versions.env
	// does not set its version, so there is no release to order yet (#1104).
	// A new supplier comes alone, and its version and hashes follow it.
	Unordered bool
}

// lockSection is one delivery's section of the lock.
type lockSection struct {
	Kind       string
	Name       string
	VersionKey string
	Version    string
	Lines      []string
}

// deliveryKinds are the fields a tools: entry may declare, each with how the
// section's name is derived from the entry.
var deliveryKinds = map[string]func(source, spec string) string{
	// The PyPI package, normalised the way pip names it.
	"pypi": func(_, spec string) string { return normalizeName(spec) },
	// The last element of the source, because a URL names a file and a file
	// name carries a version and a platform: hadolint, not
	// hadolint-linux-x86_64.
	"fetch": func(source, _ string) string { return source[strings.LastIndex(source, "/")+1:] },
	// A library is a PyPI package, named as pip names it.
	"library": func(_, spec string) string { return normalizeName(spec) },
	// The schemas one source publishes, as one delivery named for it in
	// lower case: datreeio/CRDs-catalog is crds-catalog.
	"schema": func(source, _ string) string { return strings.ToLower(source[strings.LastIndex(source, "/")+1:]) },
}

func order(args []string) int {
	fs := flag.NewFlagSet(deliveries.OrderVerb, flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	root, err := repositoryRoot()
	if err != nil {
		return orderRefuses(err.Error())
	}
	if err := orderCarried(root, readText); err != nil {
		return orderRefuses(err.Error())
	}
	python := &pythonOrder{root: root, uv: runUV, now: time.Now()}
	body, err := renderDeliveriesLock(root, python.sections, fetchHash)
	if err != nil {
		return orderRefuses(err.Error())
	}
	if err := errors.Join(orderBases(root, registryDigest), orderManifests(root, registryDigest), orderTrust(root, trustPublisher),
		orderControllers(root, renderChart, registryDigest), orderFlux(root, readText, registryDigest),
		orderImages(root, diskImageHash, registryDigest)); err != nil {
		return orderRefuses(err.Error())
	}
	if err := orderRenders(root, body, readText, ownScripts); err != nil {
		return orderRefuses(err.Error())
	}
	if err := python.write(); err != nil {
		return orderRefuses(err.Error())
	}
	// Last, because it says what version everything above was ordered at: an
	// order that stopped halfway must not read as one that was finished.
	if err := os.WriteFile(filepath.Join(root, lockPath), []byte(body), 0o644); err != nil {
		return orderRefuses("writing " + lockPath + ": " + err.Error())
	}
	fmt.Printf("wrote %s - security guard-deliveries decides whether it stands\n", lockPath)
	deliveries, err := declaredDeliveries(root)
	if err != nil {
		return orderRefuses(err.Error())
	}
	for _, d := range deliveries {
		if d.Unordered {
			fmt.Printf("did not order %s: it is approved, and %s does not set %s yet\n", d.Name, versionsPath, d.VersionKey)
		}
	}
	return 0
}

func orderRefuses(msg string) int {
	fmt.Fprintln(os.Stderr, "procurement order: "+msg)
	return 1
}

// repositoryRoot walks up from the working directory to the checkout, so the
// verb works under `go run -C scripts/procurement .` as well as from the root.
func repositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("could not determine the working directory: %w", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("ran from %s, which is not inside a git checkout", dir)
		}
		dir = parent
	}
}

// renderDeliveriesLock reads the declarations and returns the lock's contents.
func renderDeliveriesLock(root string, python sectionsFunc, fetch fetchFunc) (string, error) {
	declared, err := declaredDeliveries(root)
	if err != nil {
		return "", err
	}
	held, err := lockHeld(root)
	if err != nil {
		return "", err
	}
	byKind := map[string][]declaredDelivery{}
	for _, d := range declared {
		if d.Unordered {
			continue
		}
		byKind[d.Kind] = append(byKind[d.Kind], d)
	}
	pypi, err := python(append(byKind["library"], byKind["pypi"]...))
	if err != nil {
		return "", err
	}
	fetched, err := fetchSections(append(byKind["fetch"], byKind["schema"]...), held, fetch)
	if err != nil {
		return "", err
	}
	pins, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return "", err
	}
	delivered := map[string]bool{}
	for _, d := range declared {
		delivered[d.VersionKey] = true
	}
	sections := append(pypi, fetched...)
	for _, s := range deliveries.Elsewhere(envfile.Parse(string(pins)), delivered) {
		sections = append(sections, lockSection{Kind: s.Kind, Name: s.Name, VersionKey: s.VersionKey, Version: s.Version})
	}
	return formatDeliveriesLock(sections), nil
}

// lockHeld is what the lock holds now, and nothing where there is none yet.
func lockHeld(root string) (map[string]deliveries.Section, error) {
	body, err := os.ReadFile(filepath.Join(root, lockPath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	held, err := deliveries.Parse(string(body))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", lockPath, err)
	}
	return held, nil
}

// declaredDeliveries reads every tools: entry that declares a kind, with its
// version from versions.env.
func declaredDeliveries(root string) ([]declaredDelivery, error) {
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
		return nil, errors.New("no tools: entry in " + suppliersPath + " declares how it is delivered, " +
			"so there is nothing to order - and this estate installs tools that are, so the read has stopped matching")
	}
	return deliveries, nil
}

// deliveriesIn reads the tools: entries that declare a kind.
func deliveriesIn(listed string, versions map[string]string) ([]declaredDelivery, error) {
	var out []declaredDelivery
	var cur *declaredDelivery
	flush := func() error {
		defer func() { cur = nil }()
		if cur == nil || cur.Kind == "" {
			return nil
		}
		if cur.VersionKey == "" {
			return fmt.Errorf("the tools: entry for %s declares %s: and no version:, so nothing says which release to order", cur.Source, cur.Kind)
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
		cur = &declaredDelivery{Source: tool.Source, VersionKey: tool.Fields["version"], Binary: tool.Fields["binary"]}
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
				return nil, fmt.Errorf("the tools: entry for %s declares both %s: and %s:, and a delivery arrives one way", cur.Source, cur.Kind, kind)
			}
			cur.Kind, cur.Spec = kind, spec
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// formatDeliveriesLock renders the lock.
//
// One requirement per line, hashes included, so a section is a valid input for
// its installer on its own, and two sections can be combined and de-duplicated
// with sort -u.
func formatDeliveriesLock(sections []lockSection) string {
	var b strings.Builder
	b.WriteString(`# Every delivery this estate takes that has no lockfile of its own ecosystem,
# pinned by version and by hash - and, for a Python tool, everything it pulls in.
#
# GENERATED - do not edit. Run ` + "`task order-deliveries`" + ` after changing a version in
# scripts/versions.env or a pypi:, library: or fetch: field on a tools: entry in
# scripts/approved-suppliers.yml. ` + "`security guard-deliveries`" + ` refuses a lock that
# disagrees with either, on every commit and before CI installs anything.
#
# An elsewhere: section holds nothing. It says at what version the digests and
# checksums in other files were ordered.
#
# Install from it with scripts/take-delivery.sh, which refuses any file whose
# hash is not listed here.
`)
	sort.Slice(sections, func(i, j int) bool {
		if sections[i].Kind != sections[j].Kind {
			return sections[i].Kind < sections[j].Kind
		}
		return sections[i].Name < sections[j].Name
	})
	for _, s := range sections {
		fmt.Fprintf(&b, "\n# [%s: %s %s=%s]\n", s.Kind, s.Name, s.VersionKey, s.Version)
		for _, l := range s.Lines {
			b.WriteString(l + "\n")
		}
		b.WriteString("# [end]\n")
	}
	return b.String()
}

var nonAlnum = regexp.MustCompile(`[-_.]+`)

// normalizeName is PEP 503's name normalisation.
func normalizeName(name string) string {
	return strings.ToLower(nonAlnum.ReplaceAllString(name, "-"))
}
