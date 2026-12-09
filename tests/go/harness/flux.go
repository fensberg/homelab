package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"homelab/details/flux"
	"homelab/details/platform"
	"homelab/details/repopath"
)

// FluxTree is the directory holding each site's entry: the directory a
// site's Flux reconciles. What Flux applies is found from those entries
// (homelab/details/flux.Applied), and reaches beyond this directory: the
// shared infrastructure every site runs is not under it (#962).
const FluxTree = "clusters"

var (
	fluxOnce    sync.Once
	fluxObjects map[string][]string
	fluxErr     error
)

// FluxManifest is the one tracked manifest in the Flux tree that declares an
// object of this kind and name, wherever in the tree it is, as a path from
// the top of the repository.
//
// By what it declares rather than by path, for the reason every tier's tests
// find OpenTofu that way: a test that opens a path checks that path, and goes
// on checking it after what it guards has moved.
func FluxManifest(kind, name string) (string, error) {
	fluxOnce.Do(func() { fluxObjects, fluxErr = readFluxObjects() })
	if fluxErr != nil {
		return "", fluxErr
	}
	switch found := fluxObjects[kind+"/"+name]; len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("no manifest Flux applies declares a %s named %q. If it was renamed or removed, the check that reads it has nothing to read", kind, name)
	default:
		return "", fmt.Errorf("%s %q is declared in %d manifests (%s), so there is no one file to read", kind, name, len(found), strings.Join(found, ", "))
	}
}

// ModuleManifest is the one manifest among the modules' own that declares an
// object of this kind and name, as a path from the top of the repository:
// what a module applies itself, as the cluster module applies the CNI,
// because every machine needs it before Flux can run.
func ModuleManifest(kind, name string) (string, error) {
	root, err := repopath.Root()
	if err != nil {
		return "", err
	}
	return moduleManifestIn(root, kind, name)
}

// moduleManifestIn is ModuleManifest in the repository at root.
func moduleManifestIn(root, kind, name string) (string, error) {
	var found []string
	var err error
	err = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(platform.ModulesDir)), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml") {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		dec := yaml.NewDecoder(f)
		for {
			var doc struct {
				Kind     string `yaml:"kind"`
				Metadata struct {
					Name string `yaml:"name"`
				} `yaml:"metadata"`
			}
			// The end of the file, or a document that is not YAML: either
			// way there is nothing more this file can be found by.
			if dec.Decode(&doc) != nil {
				return nil
			}
			if doc.Kind == kind && doc.Metadata.Name == name {
				rel, _ := filepath.Rel(root, path)
				found = append(found, filepath.ToSlash(rel))
				return nil
			}
		}
	})
	if err != nil {
		return "", err
	}
	if len(found) != 1 {
		return "", fmt.Errorf("%d manifest(s) of the modules declare a %s named %q (%s), and there must be exactly one to read", len(found), kind, name, strings.Join(found, ", "))
	}
	return found[0], nil
}

// Beside is a file in the same directory as a manifest found by what it
// declares: the kustomization that patches it, the values it was rendered
// from.
func Beside(manifest, name string) string {
	return filepath.ToSlash(filepath.Join(filepath.Dir(manifest), name))
}

// readFluxObjects is every object each manifest Flux applies declares, as
// "<kind>/<name>" against the manifests declaring it.
func readFluxObjects() (map[string][]string, error) {
	root, err := repopath.Root()
	if err != nil {
		return nil, err
	}
	decode := func(body []byte) []map[string]any {
		var docs []map[string]any
		dec := yaml.NewDecoder(strings.NewReader(string(body)))
		for {
			var doc map[string]any
			// The end of the file, or a document that is not YAML: either
			// way there is nothing more this file can be found by.
			if dec.Decode(&doc) != nil {
				return docs
			}
			if doc != nil {
				docs = append(docs, doc)
			}
		}
	}
	read := func(paths []string) (map[string][]map[string]any, error) {
		out := map[string][]map[string]any{}
		for _, rel := range paths {
			body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				return nil, err
			}
			out[rel] = decode(body)
		}
		return out, nil
	}
	entries, err := os.ReadDir(filepath.Join(root, FluxTree))
	if err != nil {
		return nil, err
	}
	objects := map[string][]string{}
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		applied, err := flux.Applied(os.DirFS(root), FluxTree+"/"+e.Name(), read)
		if err != nil {
			return nil, err
		}
		for _, rel := range applied.Files {
			if !strings.HasSuffix(rel, ".yaml") && !strings.HasSuffix(rel, ".yml") || seen[rel] {
				continue
			}
			seen[rel] = true
			body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				return nil, err
			}
			declared := map[string]bool{}
			for _, doc := range decode(body) {
				meta, _ := doc["metadata"].(map[string]any)
				kind, _ := doc["kind"].(string)
				name, _ := meta["name"].(string)
				id := kind + "/" + name
				if kind != "" && !declared[id] {
					declared[id] = true
					objects[id] = append(objects[id], rel)
				}
			}
		}
	}
	if len(objects) == 0 {
		return nil, fmt.Errorf("Flux applies nothing that declares anything from the sites under %s, so nothing there can be found", FluxTree)
	}
	return objects, nil
}
