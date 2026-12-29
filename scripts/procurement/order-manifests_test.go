package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/flux"
)

// anImageOfOurs is an image the order writes, and its version's key.
func anImageOfOurs(t *testing.T) (name, key string) {
	t.Helper()
	for name, key = range deliveries.Images {
		return name, key
	}
	t.Fatal("the order writes the image of no manifest")
	return "", ""
}

// The tag and the digest move together: a machine takes the image by its
// digest and reads the tag as a word. One that is at its version already is
// not asked for, because its publisher may have pointed the tag elsewhere.
func TestAManifestsImageIsWrittenAtItsVersion(t *testing.T) {
	const image, other = "r.test/a/tool", "r.test/a/tool-more"
	manifest := func(tag, digest string) string {
		return "# image: " + image + ":1@" + oldBase + "\n- image: " + image + ":" + tag + "@" + digest + " # why\n" +
			"  image: " + other + ":1@" + oldBase + "\n"
	}
	asked := ""
	serves := func(name, tag string) (string, error) { asked += name + ":" + tag + " "; return newBase, nil }

	got, moved, err := withImage(manifest("1", oldBase), image, "2", serves)
	if err != nil || got != manifest("2", newBase) || moved != 1 || asked != image+":2 " {
		t.Errorf("wrote %q, moved %d, asked for %q (%v)", got, moved, asked, err)
	}
	asked = ""
	if got, moved, err := withImage(manifest("2", oldBase), image, "2", serves); err != nil || got != manifest("2", oldBase) || moved != 0 || asked != "" {
		t.Errorf("at its version already it wrote %q, moved %d, asked for %q (%v)", got, moved, asked, err)
	}
	refuses := func(string, string) (string, error) { return "", errors.New("no such image") }
	if got, _, err := withImage(manifest("1", oldBase), image, "2", refuses); err == nil || !strings.Contains(err.Error(), image+":2: no such image") || got != manifest("1", oldBase) {
		t.Errorf("an image nobody has gives %q (%v)", got, err)
	}
}

// Every manifest git tracks is looked in, and one that is gone, or written
// in a way the order does not read, is said: the version would move alone.
func TestTheOrderWritesEveryManifestThatNamesTheImage(t *testing.T) {
	image, key := anImageOfOurs(t)
	inAManifest := func(rel string) string { return flux.Core + rel }
	for name, c := range map[string]struct {
		pins   string
		files  map[string]string
		writes []string
		says   string
	}{
		"in two of them": {key + "=2\n", map[string]string{inAManifest("a.yaml"): "image: " + image + ":1@" + oldBase, inAManifest("b/c.yaml"): "image: " + image + ":1@" + oldBase, inAManifest("d.yaml"): "kind: x\n"},
			[]string{inAManifest("a.yaml"), inAManifest("b/c.yaml")}, ""},
		"in none of them":          {key + "=2\n", map[string]string{inAManifest("d.yaml"): "kind: x\n"}, nil, "no manifest"},
		"with no digest":           {key + "=2\n", map[string]string{inAManifest("a.yaml"): "image: " + image + ":1\n"}, nil, "no manifest"},
		"at a version nobody sets": {"OTHER=2\n", map[string]string{inAManifest("a.yaml"): "image: " + image + ":1@" + oldBase}, nil, key},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			c.files[versionsPath] = c.pins
			for rel, body := range c.files {
				file := filepath.Join(root, rel)
				if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(body), 0o644)); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
				if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, said)
				}
			}
			err := orderManifests(root, func(string, string) (string, error) { return newBase, nil })
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("want a refusal saying %q, got %v", c.says, err)
			}
			for _, rel := range c.writes {
				if got, _ := os.ReadFile(filepath.Join(root, rel)); string(got) != "image: "+image+":2@"+newBase {
					t.Errorf("%s says %q", rel, got)
				}
			}
		})
	}
}
