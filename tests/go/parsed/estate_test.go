package parsed

import (
	"path"
	"testing"

	"homelab/details/applications"
	"homelab/tests/harness"
)

// A Flux object is found by what it declares, and only when one manifest
// declares it.
func TestAFluxObjectIsFoundByWhatItDeclaresAndOnlyWhenOneDoes(t *testing.T) {
	tree := Empty(t)
	first, second := path.Join(harness.FluxTree, "layer", "first.yaml"), path.Join(harness.FluxTree, "layer", "second.yml")
	tree.Write(t, first, "kind: ConfigMap\nmetadata:\n  name: once\n---\nkind: Secret\nmetadata:\n  name: twice\n")
	tree.Write(t, second, "kind: Secret\nmetadata:\n  name: twice\n")
	tree.Write(t, "elsewhere/c.yaml", "kind: ConfigMap\nmetadata:\n  name: outside\n")
	tree.Index(t)

	if path, docs := tree.FluxObject(t, "ConfigMap", "once"); path != first || len(docs) != 2 {
		t.Errorf("the object declared once was found in %s with %d documents", path, len(docs))
	}
	if _, err := tree.FluxObjectPath(t, "Secret", "twice"); err == nil {
		t.Error("an object two manifests declare was given one file")
	}
	if _, err := tree.FluxObjectPath(t, "ConfigMap", "outside"); err == nil {
		t.Error("an object outside the Flux tree was found in it")
	}
	if !refuses(t, func(tb testing.TB) { tree.FluxObject(tb, "ConfigMap", "missing") }) {
		t.Error("an object nothing declares did not fail the test asking for it")
	}
}

// An object declared in the file Flux reads and again in a copy the build
// hands elsewhere is found in the file a kustomization lists; both are
// reached through FluxObjectPaths. With neither or both listed, there is no
// one file.
func TestAFluxObjectDeclaredTwiceIsFoundWhereAKustomizationListsIt(t *testing.T) {
	tree := Empty(t)
	dir := path.Join(harness.FluxTree, "layer")
	read, copied := path.Join(dir, "read.yaml"), path.Join(dir, "copied.yaml")
	tree.Write(t, path.Join(dir, applications.Kustomization), "resources:\n  - read.yaml\n")
	tree.Write(t, read, "kind: Deployment\nmetadata:\n  name: engine\n")
	tree.Write(t, copied, "kind: Deployment\nmetadata:\n  name: engine\n")
	tree.Index(t)

	if got, err := tree.FluxObjectPath(t, "Deployment", "engine"); err != nil || got != read {
		t.Errorf("the object Flux reads was found in %q (%v), want %s", got, err, read)
	}
	if got := tree.FluxObjectPaths(t, "Deployment", "engine"); len(got) != 2 {
		t.Errorf("every manifest declaring the object should be reached, got %v", got)
	}

	both := Empty(t)
	both.Write(t, path.Join(dir, applications.Kustomization), "resources: [read.yaml, copied.yaml]\n")
	both.Write(t, read, "kind: Deployment\nmetadata:\n  name: engine\n")
	both.Write(t, copied, "kind: Deployment\nmetadata:\n  name: engine\n")
	both.Index(t)
	if _, err := both.FluxObjectPath(t, "Deployment", "engine"); err == nil {
		t.Error("an object two listed manifests declare was given one file")
	}
}

// The suppliers list and the deliveries lock are read as the estate's own
// readers read them, and one that does not read fails the test asking.
func TestTheSuppliersListAndTheLockAreReadAsTheirOwnReadersReadThem(t *testing.T) {
	tree := Empty(t)
	tree.Write(t, "scripts/approved-suppliers.yml", `pull_request_pools:
  names: []
tools:
  - source: example/tool
    version: TOOL_VERSION
egress: []
work: []
`)
	tree.Write(t, "scripts/deliveries.lock", "# [fetch: tool TOOL_VERSION=1.0.0]\n# [end]\n")
	tree.Index(t)

	if tools := tree.Tools(t); len(tools) != 1 {
		t.Errorf("read %d tools, and one is declared", len(tools))
	}
	if got := tree.Egress(t); len(got) != 0 {
		t.Errorf("read %d egress entries from an empty list", len(got))
	}
	if got := tree.Work(t); len(got) != 0 {
		t.Errorf("read %d work entries from an empty list", len(got))
	}
	_ = tree.Pools(t)
	if lock := tree.DeliveriesLock(t); len(lock) != 1 || lock["fetch:tool"].Version != "1.0.0" {
		t.Errorf("the lock was read as %v", lock)
	}

	broken := Empty(t)
	broken.Write(t, "scripts/approved-suppliers.yml", "tools:\n  - just a string\negress:\n  - 3\nwork:\n  - kind: nonsense\n    job: j\n")
	broken.Write(t, "scripts/deliveries.lock", "# [end]\n")
	broken.Index(t)
	for what, read := range map[string]func(testing.TB){
		"tools":  func(tb testing.TB) { broken.Tools(tb) },
		"egress": func(tb testing.TB) { broken.Egress(tb) },
		"work":   func(tb testing.TB) { broken.Work(tb) },
		"lock":   func(tb testing.TB) { broken.DeliveriesLock(tb) },
	} {
		if !refuses(t, read) {
			t.Errorf("a %s that does not read was read", what)
		}
	}
}
