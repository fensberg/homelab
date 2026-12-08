package repo

import (
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"homelab/details/applications"
	"homelab/tests/parsed"
)

// The build hands Talos a copy of Flux's install to create once (#963):
// the overlay Flux reconciles, rendered, without the Namespace, because
// OpenTofu creates the namespace. Talos runs no kustomize, so the copy is
// committed, and a copy that is not the overlay as it renders today would
// create objects Flux does not hold: old images at a build, or a patch
// missing until Flux's first reconcile puts it back.
//
// The copy is found by what it is: the one other manifest declaring Flux's
// controllers, the one no kustomization lists. It is rendered here the way
// `task render-flux-digests` renders it, and the two must be the same objects.
func TestTheBuildsCopyOfFluxsInstallIsTheOverlayAsItRenders(t *testing.T) {
	heavy(t, "renders Flux's overlay with kustomize, a few seconds")
	tree := repository(t)
	install, err := fluxObjectPath(t, fluxInstallKind, fluxInstallName)
	if err != nil {
		t.Fatal(err)
	}
	copies := slices.DeleteFunc(slices.Clone(tree.FluxObjectPaths(t, fluxInstallKind, fluxInstallName)),
		func(rel string) bool { return rel == install })
	if len(copies) != 1 {
		t.Fatalf("Flux's install is %s, and %d other manifests declare its %s %q (%s). The build hands Talos exactly one copy to create once (#963); render it with `task render-flux-digests`.",
			install, len(copies), fluxInstallKind, fluxInstallName, strings.Join(copies, ", "))
	}
	overlay := path.Dir(install)
	for _, p := range buildCopyProblems(copies[0], tree.YAMLDocuments(t, copies[0]), renderWithoutNamespace(t, tree, overlay)) {
		t.Error(p)
	}
}

// renderWithoutNamespace renders the overlay as the build's copy is rendered:
// in a scratch copy of the overlay, through a kustomization that deletes the
// Namespace.
func renderWithoutNamespace(t *testing.T, tree *parsed.Tree, overlay string) []any {
	t.Helper()
	var files []string
	for _, rel := range tree.Files(t) {
		if strings.HasPrefix(rel, overlay+"/") {
			files = append(files, rel)
		}
	}
	scratch := tree.CopyOf(t, files...)
	render := "render-" + path.Base(overlay)
	scratch.Write(t, render+"/"+applications.Kustomization, fmt.Sprintf(`apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../%s
patches:
  - patch: |
      $patch: delete
      apiVersion: v1
      kind: Namespace
      metadata:
        name: %s
`, overlay, namespaceOf(t, tree, overlay)))
	out, errs, err := scratch.Invoke(parsed.Run{}, "kustomize", "build", render)
	if err != nil {
		t.Fatalf("%s does not render: %v\n%s", overlay, err, errs)
	}
	return fixtureDocuments(t, string(out))
}

// namespaceOf is the Namespace Flux's install declares: the one object the
// build's copy leaves out.
func namespaceOf(t *testing.T, tree *parsed.Tree, overlay string) string {
	t.Helper()
	var names []string
	for _, rel := range tree.Files(t) {
		if !strings.HasPrefix(rel, overlay+"/") || path.Ext(rel) != ".yaml" {
			continue
		}
		for _, doc := range tree.YAMLDocuments(t, rel) {
			m, _ := doc.(map[string]any)
			meta, _ := m["metadata"].(map[string]any)
			if name, _ := meta["name"].(string); m["kind"] == "Namespace" && m["apiVersion"] == "v1" && name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(names) != 1 {
		t.Fatalf("Flux's install in %s declares %d namespaces (%v), so which one the build's copy leaves out is not known", overlay, len(names), names)
	}
	return names[0]
}

// buildCopyProblems compares the build's copy with the overlay as it renders,
// object by object, so a failure names what differs.
func buildCopyProblems(copyPath string, got, want []any) []string {
	key := func(doc any) string {
		m, _ := doc.(map[string]any)
		meta, _ := m["metadata"].(map[string]any)
		return fmt.Sprintf("%v %v/%v", m["kind"], meta["namespace"], meta["name"])
	}
	index := func(docs []any) map[string]any {
		out := map[string]any{}
		for _, d := range docs {
			out[key(d)] = d
		}
		return out
	}
	g, w := index(got), index(want)
	var out []string
	for k, d := range w {
		switch have, ok := g[k]; {
		case !ok:
			out = append(out, fmt.Sprintf("%s has no %s, which Flux's overlay renders. Re-render it with `task render-flux-digests`.", copyPath, k))
		case !reflect.DeepEqual(have, d):
			out = append(out, fmt.Sprintf("%s's %s is not what Flux's overlay renders, so a build would create it differently from what Flux holds. Re-render it with `task render-flux-digests`.", copyPath, k))
		}
	}
	for k := range g {
		if _, ok := w[k]; !ok {
			out = append(out, fmt.Sprintf("%s has %s, which Flux's overlay does not render: a build would create an object Flux does not hold. Re-render it with `task render-flux-digests`.", copyPath, k))
		}
	}
	slices.Sort(out)
	return out
}

func TestTheBuildsCopyOfFluxsInstallIsRefusedWhenItIsNotTheOverlay(t *testing.T) {
	light(t)
	deployment := func(image string) any {
		return map[string]any{"kind": "Deployment", "metadata": map[string]any{"name": "engine", "namespace": "ns"},
			"spec": map[string]any{"image": image}}
	}
	crd := map[string]any{"kind": "CustomResourceDefinition", "metadata": map[string]any{"name": "things"}}
	ns := map[string]any{"kind": "Namespace", "metadata": map[string]any{"name": "ns"}}
	want := []any{crd, deployment("new")}

	if got := buildCopyProblems("copy.yaml", []any{crd, deployment("new")}, want); len(got) != 0 {
		t.Fatalf("a copy that is the overlay was refused: %v", got)
	}
	for name, tc := range map[string]struct {
		got  []any
		says string
	}{
		"a stale image":         {[]any{crd, deployment("old")}, "is not what Flux's overlay renders"},
		"an object left out":    {[]any{deployment("new")}, "has no CustomResourceDefinition"},
		"the namespace kept in": {[]any{ns, crd, deployment("new")}, "has Namespace"},
	} {
		got := buildCopyProblems("copy.yaml", tc.got, want)
		if len(got) != 1 || !strings.Contains(got[0], tc.says) {
			t.Errorf("%s: got %v, want one problem saying %q", name, got, tc.says)
		}
	}
}
