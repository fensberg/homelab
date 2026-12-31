package parsed

import (
	"fmt"
	"homelab/details/deliveries"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"homelab/contractor/config"
	"homelab/details/applications"
	"homelab/details/flux"
	"homelab/details/holds"
	"homelab/details/platform"
	"homelab/details/sizing"
	supplierslist "homelab/details/suppliers"
	"homelab/details/workorders"
	"homelab/tests/harness"
)

// The estate's own readers of what it declares. They are the programs' own
// code, handed the root by this package and by nothing else, so a guard asks
// the tree and never learns where it is.

// Applications is every application the tree declares.
func (r *Tree) Applications(t testing.TB) []applications.Application {
	t.Helper()
	apps, err := applications.Read(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return apps
}

// Environments is the environments an application keeps settings for.
func (r *Tree) Environments(t testing.TB, a applications.Application) []string {
	t.Helper()
	envs, err := a.Environments(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return envs
}

// Backups is every backup the tree's applications declare before a teardown.
func (r *Tree) Backups(t testing.TB) []applications.BeforeTeardown {
	t.Helper()
	b, err := applications.Backups(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// WorkOrders is every image the tree orders built.
func (r *Tree) WorkOrders(t testing.TB) []workorders.Order {
	t.Helper()
	orders, err := workorders.Read(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return orders
}

// CoreSizing is what the core declares it reserves.
func (r *Tree) CoreSizing(t testing.TB) sizing.Declared {
	t.Helper()
	c, err := applications.ReadCore(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return c.SizedFrom
}

// CoreRoutes is what of the core is reached from away, as the core declares
// it: each route's name and port.
func (r *Tree) CoreRoutes(t testing.TB) map[string]int {
	t.Helper()
	c, err := applications.ReadCore(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return c.Routes
}

// CoreHolds is what the core declares it holds that should outlive it.
func (r *Tree) CoreHolds(t testing.TB) []holds.Asset {
	t.Helper()
	c, err := applications.ReadCore(r.root)
	if err != nil {
		t.Fatal(err)
	}
	return c.Holds
}

// EstateRanges is the address plan's answer for sites: what each may use.
func (r *Tree) EstateRanges(t testing.TB, sites map[string]config.Site) map[string]config.Ranges {
	t.Helper()
	plan, err := config.EstateRanges(r.root, sites)
	if err != nil {
		t.Fatalf("asking the address plan: %v", err)
	}
	return plan
}

// fluxTrees is each tree's answer to what Flux applies from it, by site.
var fluxTrees sync.Map

// FluxSites is what Flux applies from the tree to each site it has an
// entry for, by the site's key, found the way Flux finds it: from the
// site's entry, through every kustomization and every Flux Kustomization
// this repository is the source of (homelab/details/flux.Applied, #962).
func (r *Tree) FluxSites(t testing.TB) map[string]flux.Tree {
	t.Helper()
	if v, ok := r.recall(&fluxTrees, r.root); ok {
		return v.(map[string]flux.Tree)
	}
	read := func(paths []string) (map[string][]map[string]any, error) {
		out := map[string][]map[string]any{}
		for _, rel := range paths {
			for _, d := range r.YAMLDocuments(t, rel) {
				if m, ok := d.(map[string]any); ok {
					out[rel] = append(out[rel], m)
				}
			}
		}
		return out, nil
	}
	out := map[string]flux.Tree{}
	for _, site := range r.Entries(t, harness.FluxTree) {
		entry := harness.FluxTree + "/" + site
		if !r.IsDir(entry) {
			continue
		}
		applied, err := flux.Applied(os.DirFS(r.root), entry, read)
		if err != nil {
			t.Fatalf("finding what Flux applies to %s: %v", entry, err)
		}
		out[site] = applied
	}
	r.remember(&fluxTrees, r.root, out)
	return out
}

// Flux is what Flux applies from the tree to any site. A file in the Flux
// tree is one of these, wherever it sits.
func (r *Tree) Flux(t testing.TB) flux.Tree {
	t.Helper()
	files, dirs := map[string]bool{}, map[string]bool{}
	for _, applied := range r.FluxSites(t) {
		for _, f := range applied.Files {
			files[f] = true
		}
		for _, d := range applied.Dirs {
			dirs[d] = true
		}
	}
	out := flux.Tree{Files: sortedSet(files), Dirs: sortedSet(dirs)}
	if len(out.Files) == 0 {
		t.Fatalf("Flux applies nothing from this tree: no site under %s has an entry it reaches anything from", harness.FluxTree)
	}
	return out
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// ModulesRead is what the modules read from outside their own directories,
// as the release manifest holds it: a pattern for each, which
// platform.Holds matches a file against. The manifest is held to exactly
// what the modules' own code reaches for (TestTheManifestHoldsExactlyWhatTheModulesReachFor).
func (r *Tree) ModulesRead(t testing.TB) []string {
	t.Helper()
	release, err := platform.Read(r.root)
	if err != nil {
		t.Fatalf("reading what a release of the platform holds: %v", err)
	}
	return release.Holds
}

// fluxIndexes is each tree's index of the objects Flux applies from it, by
// "<kind>/<name>", against the manifests declaring them.
var fluxIndexes sync.Map

// fluxIndex is every object Flux applies from the tree.
func (r *Tree) fluxIndex(t testing.TB) map[string][]string {
	t.Helper()
	if v, ok := r.recall(&fluxIndexes, r.root); ok {
		return v.(map[string][]string)
	}
	index := map[string][]string{}
	for _, rel := range r.Flux(t).Files {
		if !strings.HasSuffix(rel, ".yaml") && !strings.HasSuffix(rel, ".yml") {
			continue
		}
		for _, doc := range r.YAMLDocuments(t, rel) {
			m, _ := doc.(map[string]any)
			kind, _ := m["kind"].(string)
			meta, _ := m["metadata"].(map[string]any)
			name, _ := meta["name"].(string)
			if kind != "" && name != "" {
				index[kind+"/"+name] = append(index[kind+"/"+name], rel)
			}
		}
	}
	r.remember(&fluxIndexes, r.root, index)
	return index
}

// FluxObjectPaths is every manifest in the Flux tree declaring an object,
// found by what it declares: an object each site declares for itself, such
// as its own sync, is declared once per site.
func (r *Tree) FluxObjectPaths(t testing.TB, kind, name string) []string {
	t.Helper()
	return slices.Clone(r.fluxIndex(t)[kind+"/"+name])
}

// FluxObjectPath is the one manifest in the Flux tree declaring an object,
// found by what it declares, or why there is not one.
func (r *Tree) FluxObjectPath(t testing.TB, kind, name string) (string, error) {
	t.Helper()
	switch found := r.fluxIndex(t)[kind+"/"+name]; len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("no manifest Flux applies declares a %s named %q. If it was renamed or removed, the check that reads it has nothing to read", kind, name)
	default:
		return "", fmt.Errorf("%s %q is declared in %d manifests (%s), so there is no one file to read", kind, name, len(found), strings.Join(found, ", "))
	}
}

// FluxObject is that manifest, and every document it holds, decoded. The test
// fails if no manifest declares the object or several do.
func (r *Tree) FluxObject(t testing.TB, kind, name string) (string, []any) {
	t.Helper()
	path, err := r.FluxObjectPath(t, kind, name)
	if err != nil {
		t.Fatal(err)
	}
	return path, r.YAMLDocuments(t, path)
}

// suppliers is the suppliers list as the estate's own reader takes it.
func (r *Tree) suppliers(t testing.TB) []byte {
	t.Helper()
	return r.read(t, supplierslist.Path)
}

// Egress is what each job may reach, as the suppliers list declares it.
func (r *Tree) Egress(t testing.TB) []supplierslist.Egress {
	t.Helper()
	e, err := supplierslist.EgressOf(r.suppliers(t))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Tools is every tool the suppliers list approves.
func (r *Tree) Tools(t testing.TB) []supplierslist.Tool {
	t.Helper()
	tools, err := supplierslist.Tools(r.suppliers(t))
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

// Announcements is whose project speaks for each thing whose name does not
// say so, as the suppliers list declares it.
func (r *Tree) Announcements(t testing.TB) []supplierslist.Announced {
	t.Helper()
	a, err := supplierslist.Announcements(r.suppliers(t))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Work is what kind of work each job on the estate's runners says it is, as
// the suppliers list declares it.
func (r *Tree) Work(t testing.TB) []harness.Work {
	t.Helper()
	w, err := harness.WorkOf(r.suppliers(t))
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// DeliveriesLock is every section of the deliveries lock, keyed "kind:name",
// as the security guard that refuses a wrong lock reads it.
func (r *Tree) DeliveriesLock(t testing.TB) map[string]deliveries.Section {
	t.Helper()
	sections, err := deliveries.Parse(string(r.read(t, deliveries.Path)))
	if err != nil {
		t.Fatalf("%s cannot be read: %v", deliveries.Path, err)
	}
	return sections
}
