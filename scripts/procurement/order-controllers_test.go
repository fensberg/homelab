package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
)

const controllerVersions = "# renovate: datasource=docker depName=ghcr.io/somebody/charts/thing\nTHING_VERSION=2.0.0\n"

func controllerAt(tag, digest string) string {
	return "# why it is here\nimage:\n  # by digest\n  repository: ghcr.io/somebody/thing\n  tag: " + tag + "@" + digest + "\nkept: ${ADDRESS}\n"
}

// controllerShipping renders the chart of a controller that ships a version.
func controllerShipping(version string, asked *string) renderFunc {
	return func(r helmRelease) (string, error) {
		*asked = fmt.Sprintf("%s %s from %s", r.Chart, r.Version, r.Repository)
		tag, _ := r.Values["image"].(map[string]any)["tag"].(string)
		if tag == "" {
			tag = version
		}
		return "image: ghcr.io/somebody/thing:" + tag + "\n", nil
	}
}

// The digest is of the version the chart ships, the chart is had from where
// its key says, and nothing else in the values moves.
func TestAControllersImageMovesWithItsChart(t *testing.T) {
	var asked string
	serves := func(name, tag string) (string, error) {
		if name+":"+tag != "ghcr.io/somebody/thing:v2" {
			t.Errorf("asked for %s:%s", name, tag)
		}
		return newDigest, nil
	}
	got, moved, err := withController(controllerAt("v1", oldDigest), controllerVersions, "THING_VERSION", "2.0.0", controllerShipping("v2", &asked), serves)
	if err != nil || got != controllerAt("v2", newDigest) || len(moved) != 1 {
		t.Errorf("wrote %q, moved %v (%v)", got, moved, err)
	}
	if want := "thing 2.0.0 from oci://ghcr.io/somebody/charts"; asked != want {
		t.Errorf("rendered %q, want %q", asked, want)
	}
	refuses := func(string, string) (string, error) { return "", errors.New("no such image") }
	for says, c := range map[string]struct {
		body, key, version string
		digest             digestFunc
	}{
		"no such image":                      {controllerAt("v1", oldDigest), "THING_VERSION", "2.0.0", refuses},
		"does not say where NOWHERE_VERSION": {controllerAt("v1", oldDigest), "NOWHERE_VERSION", "2.0.0", serves},
		"does not say where THING_VERSION":   {controllerAt("v1", oldDigest), "THING_VERSION", "", serves},
		"none was moved":                     {"image: {repository: ghcr.io/somebody/thing}\n", "THING_VERSION", "2.0.0", serves},
	} {
		if _, _, err := withController(c.body, controllerVersions, c.key, c.version, controllerShipping("v2", &asked), c.digest); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want a refusal saying %q, got %v", says, err)
		}
	}
}

// Only the controller whose chart moved since the last commit is written.
func TestOnlyTheControllerWhoseChartMovedIsOrdered(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		file := filepath.Join(root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(body), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	versions, moves := "", ""
	for rel, key := range deliveries.Controllers {
		versions += "# renovate: datasource=docker depName=ghcr.io/somebody/charts/thing\n" + key + "=1.0.0\n"
		moves = key
		write(rel, controllerAt("v1", oldDigest))
	}
	write(versionsPath, versions)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=an order", "-c", "user.email=controllers@example.invalid", "commit", "-qm", "x"}} {
		if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	write(versionsPath, strings.Replace(versions, moves+"=1.0.0", moves+"=2.0.0", 1))
	var asked string
	if err := orderControllers(root, controllerShipping("v2", &asked), func(string, string) (string, error) { return newDigest, nil }); err != nil {
		t.Fatal(err)
	}
	for rel, key := range deliveries.Controllers {
		want := controllerAt("v1", oldDigest)
		if key == moves {
			want = controllerAt("v2", newDigest)
		}
		if got, _ := os.ReadFile(filepath.Join(root, rel)); string(got) != want {
			t.Errorf("%s says %q, want %q", rel, got, want)
		}
	}
}
