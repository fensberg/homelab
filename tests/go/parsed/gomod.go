package parsed

import (
	"path"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

// BuiltFrom is every directory of the tree a Go module at dir is built
// from: its own, and each one a replace directive points at by a path in
// this tree, as Go reads the go.mod. A module replaced by a version is
// fetched rather than read from here, and is not one.
func (r *Tree) BuiltFrom(t testing.TB, dir string) []string {
	t.Helper()
	rel := path.Join(dir, "go.mod")
	out, err := BuiltFromGoMod(dir, r.read(t, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return out
}

// BuiltFromGoMod is BuiltFrom for a go.mod's contents, the module being at dir.
func BuiltFromGoMod(dir string, body []byte) ([]string, error) {
	f, err := modfile.Parse(path.Join(dir, "go.mod"), body, nil)
	if err != nil {
		return nil, err
	}
	out := []string{path.Clean(dir)}
	for _, r := range f.Replace {
		if r.New.Version != "" || !(strings.HasPrefix(r.New.Path, "./") || strings.HasPrefix(r.New.Path, "../")) {
			continue
		}
		out = append(out, path.Join(dir, r.New.Path))
	}
	return out, nil
}

// Requires is every module a go.mod asks for itself: what it takes in only
// through another, which Go marks, is left out, and so is one that is there
// for a program the module runs as a tool.
func (r *Tree) Requires(t testing.TB, dir string) []string {
	t.Helper()
	rel := path.Join(dir, "go.mod")
	out, err := RequiresOfGoMod(r.read(t, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return out
}

// RequiresOfGoMod is Requires for a go.mod's contents.
func RequiresOfGoMod(body []byte) ([]string, error) {
	f, err := modfile.Parse("go.mod", body, nil)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range f.Require {
		tool := slices.ContainsFunc(f.Tool, func(t *modfile.Tool) bool { return isOfModule(t.Path, r.Mod.Path) })
		if !r.Indirect && !tool {
			out = append(out, r.Mod.Path)
		}
	}
	return out, nil
}

// isOfModule is whether a package's path is in the module at mod, by its
// path alone: a module nested in it, or its next major version, has a longer
// one that fits too.
func isOfModule(pkg, mod string) bool {
	return pkg == mod || strings.HasPrefix(pkg, mod+"/")
}

// NotImported is every module asked for that no import is of. An import is
// of the longest path that fits it: a v2 is not its v1.
func NotImported(requires, imports []string) []string {
	used := map[string]bool{}
	for _, i := range imports {
		of := ""
		for _, mod := range requires {
			if isOfModule(i, mod) && len(mod) > len(of) {
				of = mod
			}
		}
		used[of] = true
	}
	return slices.DeleteFunc(slices.Clone(requires), func(mod string) bool { return used[mod] })
}
