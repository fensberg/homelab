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
	"homelab/details/platform"
	"homelab/tests/parsed"
)

// The Flux tree holds what Flux applies, and only that; each site has an
// entry of its own; and the shared core every site runs is written once.
//
// WHY THIS EXISTS. Flux's layout gives each cluster a directory of its own
// and keeps the shared infrastructure apart from the clusters, and nothing
// else in its tree (#962). Here other parts of the estate read files inside
// it - the applications module, the safety officer, the build applying the
// network - so the tree carried weight for things that were not Flux, the
// shape of #956, where a folder of work turned out to be the front door.
//
// The tree is found the way Flux finds it, from each site's entry
// (parsed.Tree.FluxSites), never by where it sits. What is held of it, of
// whatever is there rather than of a list:
//
//   - every entry under the sites' directory is a site the config declares,
//     and every declared site has one, for as long as it exists: it is the
//     path the site's Flux reconciles (#956);
//   - a site's entry has its kustomization and exactly one sync, its own,
//     and applies Flux's own install, so Flux never prunes itself;
//   - what every site shares names no site and assigns no work;
//   - every file in a directory Flux applies from is one Flux applies: a
//     file read by anything else lives beside its reader;
//   - what the modules read from the tree is Flux's own install, the one
//     thing the build creates once and Flux owns after (#963).
func TestOnlyFluxReadsTheFluxTreeAndEachSiteHasItsOwnEntry(t *testing.T) {
	light(t)
	tree := repository(t)
	install, _ := fluxObject(t, fluxInstallKind, fluxInstallName)
	facts := fluxFacts{
		sites:   declaredSites(t),
		entries: tree.Entries(t, fluxTree),
		applied: tree.FluxSites(t),
		tracked: tree.Files(t),
		install: install,
		reaches: tree.ModulesRead(t),
		docs:    map[string][]any{},
	}
	for _, rel := range facts.tracked {
		if strings.HasPrefix(rel, fluxTree+"/") || slices.Contains(tree.Flux(t).Files, rel) {
			if ext := filepath.Ext(rel); ext == ".yaml" || ext == ".yml" {
				facts.docs[rel] = tree.YAMLDocuments(t, rel)
			}
		}
	}
	if len(facts.docs) == 0 {
		t.Fatal("no manifest Flux applies was found, so this test proves nothing")
	}
	for _, p := range facts.problems() {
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

// fluxFacts is what the judgement is made of.
type fluxFacts struct {
	// sites are the sites the config declares; entries the names under the
	// sites' directory.
	sites, entries []string
	// applied is what Flux applies to each site with an entry.
	applied map[string]flux.Tree
	// tracked is every tracked file; docs the documents of each YAML file
	// in the tree or under the sites' directory.
	tracked []string
	docs    map[string][]any
	// install is the manifest declaring Flux's own controllers.
	install string
	// reaches are what the modules read from outside their own directories,
	// as a release of the platform holds them (platform.Holds).
	reaches []string
}

// problems is what is wrong with the tree, each said once.
func (f fluxFacts) problems() []string {
	var out []string
	declared := map[string]bool{}
	for _, s := range f.sites {
		declared[s] = true
	}
	hasEntry := map[string]bool{}
	for _, e := range f.entries {
		hasEntry[e] = true
		if !declared[e] {
			out = append(out, fmt.Sprintf("%s/%s is not the entry of a site the config declares (%s). Nothing reconciles it, or a site that does not exist has been given work; the sites' directory holds their entries and nothing else (#962).", fluxTree, e, strings.Join(f.sites, ", ")))
		}
	}
	applied := map[string]bool{}
	tops := map[string]bool{}
	for _, s := range f.sites {
		if !hasEntry[s] {
			out = append(out, fmt.Sprintf("the config declares %s and %s/%s/ does not exist. It is the path %s's Flux reconciles, kept for as long as the site exists; a site with no work keeps it, with its own Flux and its infrastructure as its only resources. Removing it left a site taking no change (#956).", s, fluxTree, s, s))
			continue
		}
		entry := fluxTree + "/" + s
		if !slices.Contains(f.tracked, entry+"/"+applications.Kustomization) {
			out = append(out, fmt.Sprintf("%s has no %s. Flux would generate one that flattens in everything beneath it, and the site's Flux reconciles this directory.", entry, applications.Kustomization))
		}
		if syncs := siteSyncs(f.docs, entry); syncs != 1 {
			out = append(out, fmt.Sprintf("%s holds %d Flux Kustomizations whose path is ./%s, and a site holds exactly one: its own sync, which Talos creates at a build and Flux reconciles after (#963). Without it the site's Flux has nothing pointing it here.", entry, syncs, entry))
		}
		site := f.applied[s]
		if !slices.Contains(site.Files, f.install) {
			out = append(out, fmt.Sprintf("%s does not apply Flux's own install (%s). The site's Flux reconciles its entry with pruning on, so an entry that leaves the install out has Flux delete itself.", entry, f.install))
		}
		for _, file := range site.Files {
			applied[file] = true
		}
		for _, dir := range site.Dirs {
			tops[strings.SplitN(dir, "/", 2)[0]] = true
		}
	}

	vendored := path.Dir(f.install) + "/"
	for _, rel := range sortedKeys(applied) {
		if strings.HasPrefix(rel, fluxTree+"/") || strings.HasPrefix(rel, vendored) && path.Base(rel) != applications.Kustomization {
			continue
		}
		values := parsed.Scalars(f.docs[rel])
		for _, site := range f.sites {
			names := regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(site) + `($|[^A-Za-z0-9_])`).MatchString
			// A value naming the site, or a key on the way to one.
			if slices.ContainsFunc(values, func(v parsed.Scalar) bool { return names(v.Value) || slices.ContainsFunc(v.Path, names) }) {
				out = append(out, fmt.Sprintf("%s names %s. What every site shares is written once: what differs by site is a variable Flux fills in from the site's own cluster-vars (${SITE}), or belongs in %s/%s/.", rel, site, fluxTree, site))
			}
		}
		assignsWork := func(p string) bool {
			return strings.HasPrefix(strings.TrimPrefix(strings.TrimPrefix(p, "."), "/"), applications.Dir+"/")
		}
		if slices.ContainsFunc(scalarsAt(f.docs[rel], "path"), assignsWork) {
			out = append(out, fmt.Sprintf("%s points Flux at a workload. What every site shares is what a site needs to be a site; work is assigned in a site's own entry.", rel))
		}
	}

	for _, rel := range f.tracked {
		top := strings.SplitN(rel, "/", 2)[0]
		if tops[top] && strings.Contains(rel, "/") && !applied[rel] {
			out = append(out, fmt.Sprintf("%s is in the Flux tree and Flux does not apply it. Only Flux reads the Flux tree: a file anything else reads lives beside its reader (#962).", rel))
		}
	}

	for _, rel := range sortedKeys(applied) {
		if !platform.Holds(f.reaches, rel) {
			continue
		}
		for _, d := range f.docs[rel] {
			if m, _ := d.(map[string]any); !fluxsOwnInstall(m) {
				meta, _ := m["metadata"].(map[string]any)
				out = append(out, fmt.Sprintf("the modules read %s, which Flux applies, and it declares %v %v, which is not Flux's own install. Only Flux reads the Flux tree; the build creates Flux's install once and nothing else of it (#962, #963). What a module needs lives beside the module.", rel, m["kind"], meta["name"]))
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// fluxsOwnInstall reports whether a document is part of what the build
// creates once for Flux to own: its components, labelled as Flux labels
// them, or the site's sync and the namespace it lives in.
func fluxsOwnInstall(doc map[string]any) bool {
	meta, _ := doc["metadata"].(map[string]any)
	labels, _ := meta["labels"].(map[string]any)
	if labels["app.kubernetes.io/part-of"] == "flux" {
		return true
	}
	switch doc["kind"] {
	case flux.GitRepository, flux.Kustomization, "Namespace":
		return meta["name"] == "flux-system"
	}
	return false
}

// siteSyncs counts the Flux Kustomizations under a site's entry that point
// Flux at that entry: the site's own sync.
func siteSyncs(docs map[string][]any, dir string) int {
	n := 0
	for rel, list := range docs {
		if !strings.HasPrefix(rel, dir+"/") {
			continue
		}
		for _, d := range list {
			m, _ := d.(map[string]any)
			api, _ := m["apiVersion"].(string)
			spec, _ := m["spec"].(map[string]any)
			p, _ := spec["path"].(string)
			if m["kind"] == flux.Kustomization && strings.HasPrefix(api, flux.KustomizeAPI) && p != "" && path.Clean(p) == dir {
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

// syncFixture is a site's sync, pointing Flux at dir.
func syncFixture(dir string) string {
	return "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: flux-system\nspec:\n  path: ./" + dir + "\n"
}

func TestTheFluxTreeJudgementRefusesEachWayItCanGoWrong(t *testing.T) {
	light(t)
	install := "shared/engine/components.yaml"
	good := func() fluxFacts {
		return fluxFacts{
			sites:   []string{"alpha", "beta"},
			entries: []string{"alpha", "beta"},
			applied: map[string]flux.Tree{
				"alpha": {Files: []string{fluxTree + "/alpha/kustomization.yaml", fluxTree + "/alpha/sync.yaml", install, "shared/parts/thing.yaml"}, Dirs: []string{fluxTree + "/alpha", "shared/engine", "shared/parts"}},
				"beta":  {Files: []string{fluxTree + "/beta/kustomization.yaml", fluxTree + "/beta/sync.yaml", install}, Dirs: []string{fluxTree + "/beta", "shared/engine"}},
			},
			tracked: []string{fluxTree + "/alpha/kustomization.yaml", fluxTree + "/alpha/sync.yaml", fluxTree + "/beta/kustomization.yaml", fluxTree + "/beta/sync.yaml", install, "shared/parts/thing.yaml", "modules/x/main.tf"},
			docs: map[string][]any{
				fluxTree + "/alpha/sync.yaml": fixtureDocuments(t, syncFixture(fluxTree+"/alpha")),
				fluxTree + "/beta/sync.yaml":  fixtureDocuments(t, syncFixture(fluxTree+"/beta")),
				install:                       fixtureDocuments(t, "kind: Deployment\nmetadata:\n  name: engine\n  labels:\n    app.kubernetes.io/part-of: flux\n"),
				"shared/parts/thing.yaml":     fixtureDocuments(t, "kind: ConfigMap\nmetadata:\n  name: runners-${SITE}\n"),
			},
			install: install,
			reaches: []string{fluxTree + "/*/sync.yaml", install},
		}
	}
	if got := good().problems(); len(got) != 0 {
		t.Fatalf("a sound tree was refused: %v", got)
	}
	for name, tc := range map[string]struct {
		change func(*fluxFacts)
		want   string
	}{
		"an entry of no site": {func(f *fluxFacts) { f.entries = append(f.entries, "gamma") }, "gamma is not the entry of a site"},
		"a site with no entry": {func(f *fluxFacts) {
			f.entries = f.entries[:1]
			delete(f.applied, "beta")
			f.tracked = slices.DeleteFunc(f.tracked, func(s string) bool { return strings.HasPrefix(s, fluxTree+"/beta/") })
		}, "beta/ does not exist"},
		"an entry with no kustomization": {func(f *fluxFacts) {
			f.tracked = slices.DeleteFunc(f.tracked, func(s string) bool { return s == fluxTree+"/beta/kustomization.yaml" })
		}, "beta has no kustomization.yaml"},
		"a site with no sync of its own": {func(f *fluxFacts) { delete(f.docs, fluxTree+"/beta/sync.yaml") }, "beta holds 0 Flux Kustomizations"},
		"a sync pointing elsewhere": {func(f *fluxFacts) {
			f.docs[fluxTree+"/beta/sync.yaml"] = fixtureDocuments(t, syncFixture(fluxTree+"/alpha"))
		}, "beta holds 0 Flux Kustomizations"},
		"an entry without Flux's install": {func(f *fluxFacts) {
			b := f.applied["beta"]
			b.Files = b.Files[:2]
			f.applied["beta"] = b
		}, "does not apply Flux's own install"},
		"the shared core naming a site": {func(f *fluxFacts) {
			f.docs["shared/parts/thing.yaml"] = fixtureDocuments(t, "kind: ConfigMap\nmetadata:\n  name: runners-alpha\n")
		}, "thing.yaml names alpha"},
		"the shared core assigning work": {func(f *fluxFacts) {
			f.docs["shared/parts/thing.yaml"] = fixtureDocuments(t, "spec:\n  path: ./"+applications.Dir+"/x/production\n")
		}, "points Flux at a workload"},
		"a file in the tree Flux does not apply": {func(f *fluxFacts) {
			f.tracked = append(f.tracked, "shared/parts/declaration.json")
		}, "shared/parts/declaration.json is in the Flux tree and Flux does not apply it"},
		"a module reading something of the tree's": {func(f *fluxFacts) {
			f.reaches = append(f.reaches, "shared/parts/thing.yaml")
		}, "the modules read shared/parts/thing.yaml"},
	} {
		f := good()
		tc.change(&f)
		got := f.problems()
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%s: got %v, want one problem saying %q", name, got, tc.want)
		}
	}
}
