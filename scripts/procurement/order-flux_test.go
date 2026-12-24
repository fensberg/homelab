package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
)

const (
	oneController     = "ghcr.io/fluxcd/one-controller"
	anotherController = "ghcr.io/fluxcd/another-controller"
	aFluxInstall      = "      - image: " + oneController + ":v1.7.0\n      - image: " + anotherController + ":v1.8.0\n        image: ghcr.io/fluxcd/one-controller-more:v3.0.0\n"
)

func fluxPinnedAt(one, another string) string {
	return "# why it is here\nimages:\n  - name: " + oneController + "\n    digest: " + one +
		"\n  - name: " + anotherController + "\n    digest: " + another + "\npatches: []\n"
}

// Each controller gets the digest of the version Flux's release runs it at,
// and nothing else in the file moves.
func TestFluxsControllersMoveWithFlux(t *testing.T) {
	another := "sha256:" + strings.Repeat("c", 64)
	serves := func(name, tag string) (string, error) {
		switch name + ":" + tag {
		case oneController + ":v1.7.0":
			return newDigest, nil
		case anotherController + ":v1.8.0":
			return another, nil
		}
		return "", errors.New("no such image " + name + ":" + tag)
	}
	got, moved, err := withControllers(fluxPinnedAt(oldDigest, oldDigest), aFluxInstall, serves)
	if err != nil || moved != 2 || got != fluxPinnedAt(newDigest, another) {
		t.Errorf("wrote %q, moved %d (%v)", got, moved, err)
	}
	for says, c := range map[string]struct {
		body, install string
	}{
		"another-controller at 0 versions": {fluxPinnedAt(oldDigest, oldDigest), "image: " + oneController + ":v1.7.0\n"},
		"one-controller at 2 versions":     {fluxPinnedAt(oldDigest, oldDigest), aFluxInstall + "image: " + oneController + ":v1.7.1\n"},
		"no such image":                    {fluxPinnedAt(oldDigest, oldDigest), strings.ReplaceAll(aFluxInstall, "v1.8.0", "v1.8.1")},
		"names no controller":              {"images: []\n", aFluxInstall},
	} {
		if _, _, err := withControllers(c.body, c.install, serves); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want a refusal saying %q, got %v", says, err)
		}
	}
}

// Nothing is asked for or written while Flux stays where it is, and an
// install that cannot be read leaves the file as it was.
func TestFluxsControllersAreOrderedOnlyWhenFluxMoves(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		file := filepath.Join(root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(body), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	write(versionsPath, deliveries.FluxVersion+"=1.0.0\n")
	write(deliveries.FluxRenderPath, fluxPinnedAt(oldDigest, oldDigest))
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=an order", "-c", "user.email=flux@example.invalid", "commit", "-qm", "x"}} {
		if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	files := map[string]string{fluxPublisher + "1.1.0/install.yaml": aFluxInstall}
	digest := func(string, string) (string, error) { return newDigest, nil }
	for _, c := range []struct {
		version, want string
		fails         bool
	}{
		{"1.0.0", fluxPinnedAt(oldDigest, oldDigest), false},
		{"1.2.0", fluxPinnedAt(oldDigest, oldDigest), true},
		{"1.1.0", fluxPinnedAt(newDigest, newDigest), false},
	} {
		var asked []string
		write(versionsPath, deliveries.FluxVersion+"="+c.version+"\n")
		if err := orderFlux(root, publishes(files, &asked), digest); (err != nil) != c.fails {
			t.Errorf("%s: %v", c.version, err)
		}
		if got, _ := os.ReadFile(filepath.Join(root, deliveries.FluxRenderPath)); string(got) != c.want {
			t.Errorf("%s: the file says %q, want %q", c.version, got, c.want)
		}
		if moved := c.version != "1.0.0"; (len(asked) > 0) != moved {
			t.Errorf("%s: asked for %v", c.version, asked)
		}
	}
}
