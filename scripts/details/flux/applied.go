package flux

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Kustomize is the file kustomize builds a directory from, and the names it
// also answers to.
var Kustomize = []string{"kustomization.yaml", "kustomization.yml", "Kustomization"}

// Tree is what Flux applies to one site from this repository: every file
// it reads, and every directory it builds. Both are paths from the top of
// the repository, sorted.
type Tree struct {
	Files []string
	Dirs  []string
}

// Documents reads YAML files, each as its documents. It is handed in by the
// caller, because this module has no YAML reader of its own.
type Documents func(paths []string) (map[string][]map[string]any, error)

// Applied is what Flux applies to a site whose entry is the directory
// entry, found the way Flux finds it (#962).
//
// A directory with a kustomization is what it lists: its resources and
// components, the files its patches and generators read, and the
// kustomization itself. A directory with none is what Flux generates for
// it: every manifest beneath it, and each directory beneath it that has a
// kustomization of its own. A Flux Kustomization reached that way, whose
// source is a GitRepository, adds the directory it names; one whose source
// is anything else reconciles an artifact, not this repository.
//
// A path a kustomization or a Kustomization names that is not there is an
// error: Flux would fail on it too.
func Applied(tree fs.FS, entry string, read Documents) (Tree, error) {
	files := map[string]bool{}
	built := map[string]bool{}
	var dirs, pending []string
	dirs = append(dirs, path.Clean(entry))

	addFile := func(rel string) {
		if !files[rel] {
			files[rel] = true
			if isYAML(rel) {
				pending = append(pending, rel)
			}
		}
	}
	for len(dirs) > 0 || len(pending) > 0 {
		for len(dirs) > 0 {
			dir := dirs[0]
			dirs = dirs[1:]
			if built[dir] {
				continue
			}
			if info, err := fs.Stat(tree, dir); err != nil || !info.IsDir() {
				return Tree{}, fmt.Errorf("Flux is pointed at %s, which is not a directory in the repository", dir)
			}
			built[dir] = true
			if k := kustomizationIn(tree, dir); k != "" {
				addFile(k)
				continue
			}
			nested, manifests, err := generated(tree, dir)
			if err != nil {
				return Tree{}, err
			}
			dirs = append(dirs, nested...)
			for _, m := range manifests {
				addFile(m)
			}
		}
		if len(pending) == 0 {
			continue
		}
		reading := pending
		pending = nil
		docs, err := read(reading)
		if err != nil {
			return Tree{}, err
		}
		for _, rel := range reading {
			for _, doc := range docs[rel] {
				if isKustomizeFile(rel) {
					refs, err := listed(rel, doc)
					if err != nil {
						return Tree{}, err
					}
					for _, ref := range refs {
						info, err := fs.Stat(tree, ref)
						switch {
						case err != nil:
							return Tree{}, fmt.Errorf("%s lists %s, which is not in the repository", rel, ref)
						case info.IsDir():
							dirs = append(dirs, ref)
						default:
							addFile(ref)
						}
					}
					continue
				}
				if dir, ok := reconciles(doc); ok {
					dirs = append(dirs, dir)
				}
			}
		}
	}
	out := Tree{}
	for f := range files {
		out.Files = append(out.Files, f)
	}
	for d := range built {
		out.Dirs = append(out.Dirs, d)
	}
	sort.Strings(out.Files)
	sort.Strings(out.Dirs)
	return out, nil
}

// kustomizationIn is the kustomization a directory is built from, or "".
func kustomizationIn(tree fs.FS, dir string) string {
	for _, name := range Kustomize {
		if info, err := fs.Stat(tree, path.Join(dir, name)); err == nil && !info.IsDir() {
			return path.Join(dir, name)
		}
	}
	return ""
}

// generated is what Flux generates a kustomization of for a directory that
// has none: the directories beneath it with one of their own, and every
// manifest beneath it otherwise.
func generated(tree fs.FS, dir string) (nested, manifests []string, err error) {
	err = fs.WalkDir(tree, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && kustomizationIn(tree, p) != "" {
				nested = append(nested, p)
				return fs.SkipDir
			}
			return nil
		}
		if isYAML(p) {
			manifests = append(manifests, p)
		}
		return nil
	})
	return nested, manifests, err
}

// listed is every local path a kustomization reads, from the top of the
// repository. A remote one is left out: it is not this repository's.
func listed(rel string, doc map[string]any) ([]string, error) {
	dir := path.Dir(rel)
	var out []string
	add := func(field string, v any) error {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s has a %s entry that is not a path", rel, field)
		}
		// A generator's file may be given a key of its own: key=path.
		if i := strings.Index(s, "="); i >= 0 && (field == "files" || field == "envs") {
			s = s[i+1:]
		}
		if strings.Contains(s, "://") || strings.Contains(s, "\n") || strings.HasPrefix(s, "github.com/") {
			return nil
		}
		out = append(out, path.Clean(path.Join(dir, s)))
		return nil
	}
	for _, field := range []string{"resources", "components", "patchesStrategicMerge", "crds"} {
		for _, v := range list(doc[field]) {
			if err := add(field, v); err != nil {
				return nil, err
			}
		}
	}
	for _, field := range []string{"patches", "patchesJson6902"} {
		for _, v := range list(doc[field]) {
			if p, ok := v.(map[string]any); ok && p["path"] != nil {
				if err := add(field, p["path"]); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, field := range []string{"configMapGenerator", "secretGenerator"} {
		for _, v := range list(doc[field]) {
			g, _ := v.(map[string]any)
			for _, inner := range []string{"files", "envs"} {
				for _, f := range list(g[inner]) {
					if err := add(inner, f); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	return out, nil
}

// reconciles is the directory a Flux Kustomization reconciles from this
// repository, if it is one that does.
func reconciles(doc map[string]any) (string, bool) {
	api, _ := doc["apiVersion"].(string)
	if doc["kind"] != Kustomization || !strings.HasPrefix(api, KustomizeAPI) {
		return "", false
	}
	spec, _ := doc["spec"].(map[string]any)
	source, _ := spec["sourceRef"].(map[string]any)
	if source["kind"] != GitRepository {
		return "", false
	}
	p, _ := spec["path"].(string)
	return path.Clean(strings.TrimPrefix(p, "./")), true
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func isYAML(p string) bool {
	return strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml") || isKustomizeFile(p)
}

func isKustomizeFile(p string) bool {
	for _, name := range Kustomize {
		if path.Base(p) == name {
			return true
		}
	}
	return false
}
