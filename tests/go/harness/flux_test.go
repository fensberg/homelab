package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/platform"
)

// A manifest a module applies itself is found by what it declares, wherever
// among the modules it is, and only when exactly one declares it.
func TestAModulesManifestIsFoundByWhatItDeclares(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(platform.ModulesDir), filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("one/network.yaml", "kind: ConfigMap\nmetadata: {name: settings}\n---\nkind: DaemonSet\nmetadata: {name: agent}\n")
	write("one/values.yaml", "not: [a manifest\n")
	write("two/README.md", "kind: DaemonSet\n")

	got, err := moduleManifestIn(root, "DaemonSet", "agent")
	if err != nil || got != platform.ModulesDir+"/one/network.yaml" {
		t.Errorf("the agent was found in %q (%v)", got, err)
	}
	if _, err := moduleManifestIn(root, "DaemonSet", "nobody"); err == nil || !strings.Contains(err.Error(), "0 manifest(s)") {
		t.Errorf("an object nothing declares was found: %v", err)
	}
	write("two/again.yml", "kind: DaemonSet\nmetadata: {name: agent}\n")
	if _, err := moduleManifestIn(root, "DaemonSet", "agent"); err == nil || !strings.Contains(err.Error(), "2 manifest(s)") {
		t.Errorf("an object two manifests declare was found as one: %v", err)
	}
	if _, err := moduleManifestIn(filepath.Join(root, "nowhere"), "DaemonSet", "agent"); err == nil {
		t.Error("a repository with no modules gave a manifest")
	}
}
