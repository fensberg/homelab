package repo

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/details/applications"
	"homelab/details/flux"
	"homelab/tests/parsed"
)

// The Flux tree is a core every site runs, and a directory for each site
// that has been given work.
//
// WHY THIS EXISTS. Every site reconciled one directory, so anything in it that
// was one site's - the runners' name, the workloads it runs - was every
// site's the day a second existed. The tree is now split by who it is for:
// clusters/core is what makes a cluster a site of this estate, and
// clusters/<site>/ is what that site runs on top, built on the core.
//
// Three things keep that true, and each is checked of whatever is there
// rather than of a list:
//
//   - every directory in the tree is the core, a declared site's, or the
//     CNI's bootstrap, so a directory nobody can place is refused;
//   - every declared site has its directory, for as long as it exists: it is
//     the path the site's Flux reconciles, and a site with no work keeps it
//     with the core as its only resource (#956);
//   - a site's directory builds on the core, so a site never runs its work
//     without the core beneath it;
//   - the core names no site and assigns no work, so bringing a site online
//     needs nothing written for it, and giving it work is a commit to its
//     own directory.
func TestTheFluxCoreIsSharedAndASiteDirectoryIsItsWork(t *testing.T) {
	light(t)
	tree := repository(t)
	files := map[string][]any{}
	for _, rel := range tracked(t, func(rel string) bool { return strings.HasPrefix(rel, fluxTree+"/") }) {
		files[rel] = nil
		if ext := filepath.Ext(rel); ext == ".yaml" || ext == ".json" {
			files[rel] = tree.YAMLDocuments(t, rel)
		}
	}
	sites := declaredSites(t)

	// Found by what they hold, not named: the core is where Flux's own
	// install is, and the bootstrap is where the CNI's manifest is.
	install, err := fluxObjectPath(t, fluxInstallKind, fluxInstallName)
	if err != nil {
		t.Fatal(err)
	}
	cni, err := fluxObjectPath(t, cniKind, cniName)
	if err != nil {
		t.Fatal(err)
	}
	layout := fluxLayout{
		core:      topOf(install),
		bootstrap: topOf(cni),
		vendored:  filepath.ToSlash(filepath.Dir(install)) + "/",
		sites:     sites,
	}
	for _, p := range layout.problems(files) {
		t.Error(p)
	}
}

// declaredSites is the key of every site the config template declares,
// decoded with the config's own types.
func declaredSites(t *testing.T) []string {
	t.Helper()
	var tpl config.Config
	repository(t).JSONInto(t, config.TemplateRel, &tpl)
	sites := make([]string, 0, len(tpl.Sites))
	for site := range tpl.Sites {
		sites = append(sites, site)
	}
	sort.Strings(sites)
	if len(sites) == 0 {
		t.Fatal("the config template declares no site, so nothing here could be held to one")
	}
	return sites
}

// topOf is the directory directly under the Flux tree that a path is in.
func topOf(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// fluxLayout is who each part of the Flux tree is for.
type fluxLayout struct {
	core, bootstrap string
	// vendored is the directory holding Flux's own install, which is
	// generated and held to none of this.
	vendored string
	sites    []string
}

// problems is what is wrong with the tree, given each file's documents: none
// for a file that is not YAML or JSON, which is placed but not read.
func (l fluxLayout) problems(files map[string][]any) []string {
	var out []string
	isSite := map[string]bool{}
	for _, s := range l.sites {
		isSite[s] = true
	}
	dirs := map[string]bool{}
	for rel := range files {
		dirs[topOf(rel)] = true
	}
	for _, s := range l.sites {
		if !dirs[s] {
			out = append(out, fmt.Sprintf("the config declares %s and %s/%s/ does not exist. It is the path %s's Flux reconciles, kept for as long as the site exists; a site with no work keeps it, with ../%s and its own sync as its only resources. Removing it left a site taking no change (#956).", s, fluxTree, s, s, l.core))
		}
	}
	for dir := range dirs {
		switch {
		case dir == l.core, dir == l.bootstrap:
		case isSite[dir]:
			entry, ok := files[fluxTree+"/"+dir+"/kustomization.yaml"]
			if !ok {
				out = append(out, fmt.Sprintf("%s/%s has no kustomization.yaml. Flux would generate one that flattens in everything beneath it, and the site's Flux reconciles this directory.", fluxTree, dir))
				continue
			}
			builds := false
			for _, r := range resourcesOf(entry) {
				if filepath.ToSlash(filepath.Clean(r)) == "../"+l.core {
					builds = true
				}
			}
			if !builds {
				out = append(out, fmt.Sprintf("%s/%s/kustomization.yaml does not build on ../%s. A site's Flux is pointed at its own directory, so a site whose directory leaves the core out runs its work with nothing beneath it - no storage, no database, no runners.", fluxTree, dir, l.core))
			}
			if syncs := siteSyncs(files, fluxTree+"/"+dir); syncs != 1 {
				out = append(out, fmt.Sprintf("%s/%s holds %d Flux Kustomizations whose path is ./%s/%s, and a site holds exactly one: its own sync, which Talos creates at a build and Flux reconciles after (#963). Without it the site's Flux has nothing pointing it here.", fluxTree, dir, syncs, fluxTree, dir))
			}
		default:
			out = append(out, fmt.Sprintf("%s/%s is not the core, the CNI's bootstrap, or the directory of a site the config declares (%s). Nothing reconciles it, or a site that does not exist has been given work.", fluxTree, dir, strings.Join(l.sites, ", ")))
		}
	}

	for rel, body := range files {
		if topOf(rel) != l.core || strings.HasPrefix(rel, l.vendored) && filepath.Base(rel) != applications.Kustomization && filepath.Base(rel) != "gotk-sync.yaml" {
			continue
		}
		values := parsed.Scalars(body)
		for _, site := range l.sites {
			names := regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(site) + `($|[^A-Za-z0-9_])`).MatchString
			// A value naming the site, or a key on the way to one.
			if slices.ContainsFunc(values, func(v parsed.Scalar) bool { return names(v.Value) || slices.ContainsFunc(v.Path, names) }) {
				out = append(out, fmt.Sprintf("%s names %s. The core is what every site runs, written once: what differs by site is a variable Flux fills in from the site's own cluster-vars (${SITE}), or belongs in %s/%s/.", rel, site, fluxTree, site))
			}
		}
		assignsWork := func(path string) bool {
			return strings.HasPrefix(strings.TrimPrefix(strings.TrimPrefix(path, "."), "/"), applications.Dir+"/")
		}
		if slices.ContainsFunc(scalarsAt(body, "path"), assignsWork) {
			out = append(out, fmt.Sprintf("%s points Flux at a workload. The core is what a site needs to be a site, and a build waits on nothing else; work is assigned in a site's own directory.", rel))
		}
	}
	sort.Strings(out)
	return out
}

// siteSyncs counts the Flux Kustomizations under a site's directory that
// point Flux at that directory: the site's own sync.
func siteSyncs(files map[string][]any, dir string) int {
	n := 0
	for rel, docs := range files {
		if !strings.HasPrefix(rel, dir+"/") {
			continue
		}
		for _, d := range docs {
			m, _ := d.(map[string]any)
			api, _ := m["apiVersion"].(string)
			spec, _ := m["spec"].(map[string]any)
			p, _ := spec["path"].(string)
			if m["kind"] == flux.Kustomization && strings.HasPrefix(api, "kustomize.toolkit.fluxcd.io/") && p != "" && path.Clean(p) == dir {
				n++
			}
		}
	}
	return n
}

// resourcesOf is what a kustomization's documents list under resources.
func resourcesOf(docs []any) []string {
	var out []string
	for _, d := range docs {
		m, _ := d.(map[string]any)
		list, _ := m["resources"].([]any)
		for _, r := range list {
			if s, ok := r.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func TestFluxLayoutRefusesWhatIsNotCoreOrASitesOwn(t *testing.T) {
	light(t)
	l := fluxLayout{core: "shared", bootstrap: "first", vendored: fluxTree + "/shared/engine/", sites: []string{"alpha", "beta"}}
	good := map[string]string{
		fluxTree + "/shared/kustomization.yaml":    "resources: [engine, parts.yaml]\n",
		fluxTree + "/shared/parts.yaml":            "# alpha was the first site\nname: runners-${SITE}\npath: ./" + fluxTree + "/shared/parts\n",
		fluxTree + "/shared/engine/generated.yaml": "name: alpha-is-a-word-upstream-uses\n",
		fluxTree + "/first/rendered.yaml":          "kind: DaemonSet\n",
		fluxTree + "/alpha/kustomization.yaml":     "resources:\n  - ../shared\n  - work.yaml\n",
		fluxTree + "/alpha/work.yaml":              "path: ./" + applications.Dir + "/x/production\n",
		fluxTree + "/beta/kustomization.yaml":      "resources: [../shared, flux-system]\n",
		fluxTree + "/alpha/flux-system/sync.yaml":  syncFixture(fluxTree + "/alpha"),
		fluxTree + "/beta/flux-system/sync.yaml":   syncFixture(fluxTree + "/beta"),
	}
	documents := func(files map[string]string) map[string][]any {
		out := map[string][]any{}
		for rel, text := range files {
			out[rel] = fixtureDocuments(t, text)
		}
		return out
	}
	if got := l.problems(documents(good)); len(got) != 0 {
		t.Fatalf("a core and one site's work were refused: %v", got)
	}
	for name, tc := range map[string]struct{ file, body, want, drop string }{
		"a directory nobody can place":     {fluxTree + "/gamma/kustomization.yaml", "resources: [../shared]\n", "is not the core", ""},
		"a site's directory with no entry": {fluxTree + "/beta/work.yaml", "path: ./x\n", "has no kustomization.yaml", fluxTree + "/beta/kustomization.yaml"},
		"a site with no directory":         {"", "", "beta/ does not exist", fluxTree + "/beta"},
		"a site that leaves the core out":  {fluxTree + "/beta/kustomization.yaml", "resources: [work.yaml]\n", "does not build on ../shared", ""},
		"the core naming a site":           {fluxTree + "/shared/extra.yaml", "name: runners-alpha\n", "names alpha", ""},
		"the core's sync naming a site":    {fluxTree + "/shared/engine/gotk-sync.yaml", "path: ./" + fluxTree + "/beta\n", "names beta", ""},
		"a site with no sync of its own":   {"", "", "holds 0 Flux Kustomizations", fluxTree + "/beta/flux-system/sync.yaml"},
		"a site's sync pointing elsewhere": {fluxTree + "/beta/flux-system/sync.yaml", syncFixture(fluxTree + "/alpha"), "holds 0 Flux Kustomizations", ""},
		"the core assigning work":          {fluxTree + "/shared/extra.yaml", "  path: ./" + applications.Dir + "/x/production\n", "points Flux at a workload", ""},
	} {
		bad := map[string]string{}
		if tc.file != "" {
			bad[tc.file] = tc.body
		}
		for k, v := range good {
			if _, replaced := bad[k]; !replaced && k != tc.drop && !strings.HasPrefix(k, tc.drop+"/") {
				bad[k] = v
			}
		}
		got := l.problems(documents(bad))
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%s: got %v, want one problem saying %q", name, got, tc.want)
		}
	}
}

// syncFixture is a site's sync, pointing Flux at dir.
func syncFixture(dir string) string {
	return "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: flux-system\nspec:\n  path: ./" + dir + "\n"
}
