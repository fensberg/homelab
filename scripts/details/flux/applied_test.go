package flux

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

// reader answers for files whose documents the test wrote down, and fails
// for any other, so a file Applied reads that the test did not expect is
// seen.
func reader(docs map[string][]map[string]any) Documents {
	return func(paths []string) (map[string][]map[string]any, error) {
		out := map[string][]map[string]any{}
		for _, p := range paths {
			d, ok := docs[p]
			if !ok {
				return nil, fmt.Errorf("read %s, which the test gave no documents for", p)
			}
			out[p] = d
		}
		return out, nil
	}
}

func kustomization(fields map[string]any) []map[string]any {
	doc := map[string]any{"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization"}
	for k, v := range fields {
		doc[k] = v
	}
	return []map[string]any{doc}
}

func layer(source, dir string) map[string]any {
	return map[string]any{
		"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": Kustomization,
		"metadata": map[string]any{"name": "layer"},
		"spec":     map[string]any{"path": "./" + dir, "sourceRef": map[string]any{"kind": source, "name": "x"}},
	}
}

func manifest() []map[string]any {
	return []map[string]any{{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": "x"}}}
}

func TestFluxAppliesWhatItsEntryReachesAndNothingElse(t *testing.T) {
	tree := fstest.MapFS{
		"sites/a/kustomization.yaml":               {},
		"sites/a/layers.yaml":                      {},
		"sites/a/install/kustomization.yaml":       {},
		"sites/a/install/sync.yaml":                {},
		"sites/a/unlisted.yaml":                    {},
		"shared/install/kustomization.yaml":        {},
		"shared/install/components.yaml":           {},
		"shared/install/render/kustomization.yaml": {},
		"shared/one/thing.yaml":                    {},
		"shared/one/deeper/more.yaml":              {},
		"shared/one/listed/kustomization.yaml":     {},
		"shared/one/listed/kept.yaml":              {},
		"shared/one/listed/dropped.yaml":           {},
		"shared/two/kustomization.yaml":            {},
		"shared/two/patch.yaml":                    {},
		"shared/two/board.json":                    {},
		"shared/two/README.md":                     {},
		"artifact/thing.yaml":                      {},
	}
	docs := map[string][]map[string]any{
		"sites/a/kustomization.yaml":           kustomization(map[string]any{"resources": []any{"install", "layers.yaml"}}),
		"sites/a/layers.yaml":                  {layer("GitRepository", "shared/one"), layer("GitRepository", "shared/two"), layer("OCIRepository", "artifact")},
		"sites/a/install/kustomization.yaml":   kustomization(map[string]any{"resources": []any{"../../../shared/install", "sync.yaml"}}),
		"sites/a/install/sync.yaml":            manifest(),
		"shared/install/kustomization.yaml":    kustomization(map[string]any{"resources": []any{"components.yaml", "https://example.com/remote.yaml"}}),
		"shared/install/components.yaml":       manifest(),
		"shared/one/thing.yaml":                manifest(),
		"shared/one/deeper/more.yaml":          manifest(),
		"shared/one/listed/kustomization.yaml": kustomization(map[string]any{"resources": []any{"kept.yaml"}}),
		"shared/one/listed/kept.yaml":          manifest(),
		"shared/two/kustomization.yaml": kustomization(map[string]any{
			"patches":            []any{map[string]any{"path": "patch.yaml"}},
			"configMapGenerator": []any{map[string]any{"files": []any{"key=board.json"}}},
		}),
		"shared/two/patch.yaml": manifest(),
	}
	got, err := Applied(tree, "sites/a", reader(docs))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"shared/install/components.yaml", "shared/install/kustomization.yaml",
		"shared/one/deeper/more.yaml", "shared/one/listed/kept.yaml", "shared/one/listed/kustomization.yaml", "shared/one/thing.yaml",
		"shared/two/board.json", "shared/two/kustomization.yaml", "shared/two/patch.yaml",
		"sites/a/install/kustomization.yaml", "sites/a/install/sync.yaml", "sites/a/kustomization.yaml", "sites/a/layers.yaml",
	}
	if strings.Join(got.Files, "\n") != strings.Join(want, "\n") {
		t.Errorf("Flux applies\n  %s\nand was found to apply\n  %s", strings.Join(want, "\n  "), strings.Join(got.Files, "\n  "))
	}
	wantDirs := []string{"shared/install", "shared/one", "shared/one/listed", "shared/two", "sites/a", "sites/a/install"}
	if strings.Join(got.Dirs, "\n") != strings.Join(wantDirs, "\n") {
		t.Errorf("Flux builds %v, and was found to build %v", wantDirs, got.Dirs)
	}
}

func TestAPathFluxCannotFindIsAnError(t *testing.T) {
	for name, c := range map[string]struct {
		docs map[string][]map[string]any
		want string
	}{
		"a resource that is not there": {
			map[string][]map[string]any{"sites/a/kustomization.yaml": kustomization(map[string]any{"resources": []any{"gone.yaml"}})},
			"lists sites/a/gone.yaml, which is not in the repository",
		},
		"a layer pointed at nothing": {
			map[string][]map[string]any{
				"sites/a/kustomization.yaml": kustomization(map[string]any{"resources": []any{"layers.yaml"}}),
				"sites/a/layers.yaml":        {layer("GitRepository", "nowhere")},
			},
			"pointed at nowhere, which is not a directory",
		},
		"an entry that is not a path": {
			map[string][]map[string]any{"sites/a/kustomization.yaml": kustomization(map[string]any{"resources": []any{7}})},
			"has a resources entry that is not a path",
		},
	} {
		tree := fstest.MapFS{"sites/a/kustomization.yaml": {}, "sites/a/layers.yaml": {}}
		if _, err := Applied(tree, "sites/a", reader(c.docs)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: wanted an error saying %q, got %v", name, c.want, err)
		}
	}
	if _, err := Applied(fstest.MapFS{}, "sites/a", reader(nil)); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("an entry that is not there was taken as applying nothing: %v", err)
	}
}
