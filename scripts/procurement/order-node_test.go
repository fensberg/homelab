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

var (
	oldSum = strings.Repeat("1", 64)
	newSum = strings.Repeat("2", 64)
)

// nodeScript is the lines of the install script that hold Node's checksums.
func nodeScript(x64, arm64 string) string {
	return "amd64) NODE_ARCH=x64 NODE_SHA256=" + x64 + " ;;\narm64) NODE_ARCH=arm64 NODE_SHA256=" + arm64 + " ;;\nOTHER_SHA256=" + oldSum + "\n"
}

// Each machine's file is asked for by its own name, and nothing else in the
// script moves. One that cannot be had, or a script written so that none is
// found, is refused: the version alone would install nothing.
func TestNodesChecksumsMoveWithItsVersion(t *testing.T) {
	asked := ""
	serves := func(u string) (string, error) { asked += u + "\n"; return newSum, nil }
	got, err := withNode(nodeScript(oldSum, oldSum), "24.2.0", serves)
	if err != nil || got != nodeScript(newSum, newSum) {
		t.Errorf("wrote %q (%v)", got, err)
	}
	if want := "https://nodejs.org/dist/v24.2.0/node-v24.2.0-linux-x64.tar.xz\nhttps://nodejs.org/dist/v24.2.0/node-v24.2.0-linux-arm64.tar.xz\n"; asked != want {
		t.Errorf("asked for\n%s\nwant\n%s", asked, want)
	}
	refuses := func(string) (string, error) { return "", errors.New("the server answered 404") }
	for says, c := range map[string]struct {
		body, version string
		fetch         fetchFunc
	}{
		"linux-x64.tar.xz: the server answered 404": {nodeScript(oldSum, oldSum), "24.2.0", refuses},
		"none was moved":            {deliveries.NodeSum + oldSum, "24.2.0", serves},
		"does not set NODE_VERSION": {nodeScript(oldSum, oldSum), "", serves},
	} {
		if _, err := withNode(c.body, c.version, c.fetch); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want a refusal saying %q, got %v", says, err)
		}
	}
}

// They are written when the version has moved since the last commit and left
// alone when it has not, and the script stays one that can be run.
func TestNodesChecksumsAreWrittenOnlyWhenItMoves(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, deliveries.WorkstationPath)
	pins := filepath.Join(root, versionsPath)
	if err := errors.Join(os.MkdirAll(filepath.Dir(script), 0o755), os.WriteFile(script, []byte(nodeScript(oldSum, oldSum)), 0o755),
		os.WriteFile(pins, []byte("NODE_VERSION=24.1.0\n"), 0o644)); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=an order", "-c", "user.email=node@example.invalid", "commit", "-qm", "x"}} {
		if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	serves := func(string) (string, error) { return newSum, nil }
	for version, want := range map[string]string{"24.1.0": oldSum, "24.2.0": newSum} {
		if err := errors.Join(os.WriteFile(script, []byte(nodeScript(oldSum, oldSum)), 0o755), os.WriteFile(pins, []byte("NODE_VERSION="+version+"\n"), 0o644)); err != nil {
			t.Fatal(err)
		}
		if err := orderNode(root, serves); err != nil {
			t.Fatalf("%s: %v", version, err)
		}
		if got, _ := os.ReadFile(script); string(got) != nodeScript(want, want) {
			t.Errorf("at %s the script says %q", version, got)
		}
	}
	if info, err := os.Stat(script); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the script can no longer be run: %v %v", info.Mode(), err)
	}
}

// An order that failed left the version moved and committed, with the
// checksums of the one before (#1337). The next one writes them, because the
// lock and not the last commit says what was ordered.
func TestNodesChecksumsAreWrittenAfterAnOrderThatFailed(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, deliveries.WorkstationPath)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Dir(script), 0o755))
	must(os.WriteFile(script, []byte(nodeScript(oldSum, oldSum)), 0o755))
	must(os.WriteFile(filepath.Join(root, versionsPath), []byte("NODE_VERSION=24.2.0\n"), 0o644))
	must(os.WriteFile(filepath.Join(root, lockPath), []byte("# [elsewhere: node-version NODE_VERSION=24.1.0]\n# [end]\n"), 0o644))
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=an order", "-c", "user.email=node@example.invalid", "commit", "-qm", "moved, and not ordered"}} {
		if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	must(orderNode(root, func(string) (string, error) { return newSum, nil }))
	if got, _ := os.ReadFile(script); string(got) != nodeScript(newSum, newSum) {
		t.Errorf("the script says %q", got)
	}
}
