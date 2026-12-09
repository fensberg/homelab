package repo

import (
	"bytes"
	"errors"
	"io"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"homelab/details/applications"
	"homelab/tests/parsed"
)

// Flux's install is rendered, and the render is what Flux reconciles and
// what Talos creates at a build (#963): Flux's own output, with this estate's
// patches and digests applied by the kustomization that renders it. The
// guards on Flux's controllers read the rendered objects, because those are
// what run. This holds the rendered file to what it is made from.
//
// REMADE, NOT READ. Flux's output for the pinned version is rendered again,
// offline, through the kustomization that renders it, with the digests that
// kustomization already holds; every object must equal the committed one. So
// a patch changed and not rendered, a hand edit to the rendered file, and a
// version moved without a render are each a difference, found where they are
// made rather than at the next upgrade.
func TestFluxsInstallIsWhatItsRenderMakes(t *testing.T) {
	heavy(t, "renders Flux's install with flux and kustomize")
	tree := repository(t)
	install, committed := fluxObject(t, fluxInstallKind, fluxInstallName)
	render := fluxRender(t, tree, install)

	want := installVersion(t, install, committed)
	out, errs, err := tree.Invoke(parsed.Run{}, "flux", "version", "--client")
	if err != nil {
		t.Fatalf("flux version: %v\n%s", err, errs)
	}
	if got := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "flux:")); got != want {
		t.Fatalf("the flux CLI here is %s and %s is Flux %s. Either the pin moved and the install was not rendered (Run: task render-flux-digests), or this CLI is not the pinned one (./scripts/install-dependencies.sh)", got, install, want)
	}

	exported, errs, err := tree.Invoke(parsed.Run{}, "flux", "install", "--export")
	if err != nil {
		t.Fatalf("flux install --export: %v\n%s", err, errs)
	}
	scratch := tree.CopyOf(t, render)
	scratch.Write(t, path.Join(path.Dir(render), path.Base(install)), string(exported))
	built, errs, err := scratch.Invoke(parsed.Run{}, "kustomize", "build", path.Dir(render))
	if err != nil {
		t.Fatalf("rendering %s: %v\n%s", path.Dir(render), err, errs)
	}
	remade := yamlStream(t, built)

	if len(remade) < 4 {
		t.Fatalf("the render made %d objects, and Flux's install is dozens: the render has stopped working, and this would pass on nothing", len(remade))
	}
	if !reflect.DeepEqual(remade, committed) {
		t.Errorf(`%s is not what %s renders from Flux %s's output.

It is Flux's install, read by Flux and by Talos, and it is written only by the
render: an edit to it by hand is reverted by the next one, and a change to
what renders it does not run until it is rendered. The difference: %s

Run: task render-flux-digests`, install, render, want, firstDifference(remade, committed))
	}
}

// installVersion is the one Flux version the install's objects say they are
// of, by the label Flux puts on each.
func installVersion(t *testing.T, install string, docs []any) string {
	t.Helper()
	versions := map[string]bool{}
	for _, d := range docs {
		m, _ := d.(map[string]any)
		meta, _ := m["metadata"].(map[string]any)
		labels, _ := meta["labels"].(map[string]any)
		if v, ok := labels["app.kubernetes.io/version"].(string); ok {
			versions[v] = true
		}
	}
	if len(versions) != 1 {
		t.Fatalf("%s's objects say they are of %d Flux versions (%v), and an install is of one", install, len(versions), versions)
	}
	for v := range versions {
		return v
	}
	return ""
}

// fluxRender is the kustomization that renders Flux's install: the one that
// lists the install's file as its resource, away from the install itself.
func fluxRender(t *testing.T, tree *parsed.Tree, install string) string {
	t.Helper()
	var found []string
	for _, rel := range tree.Files(t) {
		if path.Base(rel) != applications.Kustomization || path.Dir(rel) == path.Dir(install) {
			continue
		}
		if slices.Contains(resourcesOf(tree.YAMLDocuments(t, rel)), path.Base(install)) {
			found = append(found, rel)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d kustomizations render %s (%v), and it is rendered by exactly one: the one task render-flux-digests runs", len(found), path.Base(install), found)
	}
	return found[0]
}

// yamlStream is every document of a stream of YAML, decoded, empty ones left
// out.
func yamlStream(t *testing.T, b []byte) []any {
	t.Helper()
	var out []any
	dec := yaml.NewDecoder(bytes.NewReader(b))
	for {
		var doc any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("reading the render: %v", err)
		}
		if doc != nil {
			out = append(out, doc)
		}
	}
}

// firstDifference names the first object the two disagree on.
func firstDifference(remade, committed []any) string {
	name := func(d any) string {
		m, _ := d.(map[string]any)
		meta, _ := m["metadata"].(map[string]any)
		kind, _ := m["kind"].(string)
		n, _ := meta["name"].(string)
		return kind + " " + n
	}
	for i := range max(len(remade), len(committed)) {
		switch {
		case i >= len(remade):
			return "the committed file has " + name(committed[i]) + ", which the render does not make"
		case i >= len(committed):
			return "the render makes " + name(remade[i]) + ", which the committed file does not have"
		case !reflect.DeepEqual(remade[i], committed[i]):
			return name(remade[i]) + " differs"
		}
	}
	return "none found object by object"
}
