package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/gitenv"
)

func TestMain(m *testing.M) {
	gitenv.Isolate()
	os.Exit(m.Run())
}

const (
	oldBase = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	newBase = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
)

// An image a Dockerfile starts from is taken by its digest, so a version
// moved without it builds on the image before. One whose version stayed keeps
// its digest: a publisher may have pointed it at something else since.
func TestABaseMovesWithItsVersion(t *testing.T) {
	const body = "# FROM tool:${MOVES_VERSION}@" + oldBase + "\nFROM tool:${MOVES_VERSION}-slim@" + oldBase + " AS a\n" +
		"FROM r.test/other:${STAYS_VERSION}@" + oldBase + "\nFROM scratch\n"
	before := map[string]string{"MOVES_VERSION": "1", "STAYS_VERSION": "7"}
	asked := ""
	serves := func(name, tag string) (string, error) { asked += name + ":" + tag + " "; return newBase, nil }

	got, moved, err := withBases(body, before, map[string]string{"MOVES_VERSION": "2", "STAYS_VERSION": "7"}, serves)
	if want := strings.Replace(body, "-slim@"+oldBase, "-slim@"+newBase, 1); err != nil || got != want {
		t.Errorf("wrote %q (%v), want %q", got, err, want)
	}
	if asked != "tool:2-slim " || len(moved) != 1 {
		t.Errorf("asked for %q and moved %v, want tool:2-slim alone", asked, moved)
	}
	if got, moved, err := withBases(body, before, before, serves); got != body || moved != nil || err != nil {
		t.Errorf("with no version changed it moved %v (%v)", moved, err)
	}
	refuses := func(string, string) (string, error) { return "", errors.New("no such image") }
	if _, _, err := withBases(body, before, map[string]string{"MOVES_VERSION": "2", "STAYS_VERSION": "7"}, refuses); err == nil || !strings.Contains(err.Error(), "tool:2-slim: no such image") {
		t.Errorf("an image nobody has gives %v", err)
	}
	if _, _, err := withBases(body, before, map[string]string{"STAYS_VERSION": "7"}, serves); err == nil || !strings.Contains(err.Error(), "MOVES_VERSION") {
		t.Errorf("a version that is gone gives %v", err)
	}
}

// Which version changed is read from the last commit, and every Dockerfile
// git tracks is written.
func TestEveryDockerfileIsWritten(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		file := filepath.Join(root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(body), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	const from = "FROM tool:${MOVES_VERSION}@"
	write(versionsPath, "MOVES_VERSION=1\n")
	for _, rel := range []string{"Dockerfile", ".a/b/Dockerfile"} {
		write(rel, from+oldBase+"\n")
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=an order", "-c", "user.email=bases@example.invalid", "commit", "-qm", "x"}} {
		if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	write(versionsPath, "MOVES_VERSION=2\n")
	if err := orderBases(root, func(string, string) (string, error) { return newBase, nil }); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"Dockerfile", ".a/b/Dockerfile"} {
		if got, _ := os.ReadFile(filepath.Join(root, rel)); string(got) != from+newBase+"\n" {
			t.Errorf("%s says %q", rel, got)
		}
	}
}
