package repo

import (
	"regexp"
	"testing"

	"gopkg.in/yaml.v3"

	"homelab/details/deliveries"
)

// A serious flaw that is accepted is one we still have.
//
// GitHub's dependency review refuses a package with a flaw rated high or
// critical. One it is told to accept (.github/dependency-review.yml) is a
// decision about one version of one package, and nothing takes it out again
// when that version goes: it would go on excusing a flaw nobody looked at the
// day the package comes back. So each says which version it is about and which
// issue ends it, and fails once the lock holds another.
func TestAnAcceptedFlawIsOneWeStillHave(t *testing.T) {
	light(t)
	const file = ".github/dependency-review.yml"
	tree := repository(t)
	var review struct {
		Bar      string      `yaml:"fail-on-severity"`
		Accepted []yaml.Node `yaml:"allow-ghsas"`
	}
	if err := tree.YAMLNode(t, file).Decode(&review); err != nil {
		t.Fatalf("%s is not the shape this reads: %v", file, err)
	}
	if review.Bar != "high" {
		t.Errorf("%s refuses flaws from %q up. The bar for the whole repository is high, which takes in critical (docs/epochs/18-renovate.md).", file, review.Bar)
	}
	lock, _ := tree.Conftest(t, deliveries.PythonLockPath, "toml").(map[string]any)
	packages, _ := lock["package"].([]any)
	if len(packages) == 0 {
		t.Fatalf("%s is not the shape this reads: it holds no package", deliveries.PythonLockPath)
	}
	held := map[string]any{}
	for _, one := range packages {
		if p, ok := one.(map[string]any); ok {
			held[p["name"].(string)] = p["version"]
		}
	}
	about := regexp.MustCompile(`^# ([a-z0-9-]+) ([0-9][0-9A-Za-z.]*), #[0-9]+\.`)
	for _, flaw := range review.Accepted {
		said := about.FindStringSubmatch(flaw.HeadComment)
		if said == nil {
			t.Errorf("%s:%d accepts %s, and the comment above it does not open with the package, its version and the issue that ends it: `# mcp 1.29.0, #1371.`", file, flaw.Line, flaw.Value)
			continue
		}
		if now := held[said[1]]; now != any(said[2]) {
			t.Errorf("%s:%d accepts %s for %s %s, and %s holds %v.\n\nIt was accepted for that version alone. Take the entry out, and its rule in policy/semgrep/accepted-flaws.yml with it. If the review then refuses the version we have, that is a new decision.",
				file, flaw.Line, flaw.Value, said[1], said[2], deliveries.PythonLockPath, now)
		}
	}
}
