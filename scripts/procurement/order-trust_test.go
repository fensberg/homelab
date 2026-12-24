package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab/details/deliveries"
)

// repositoryWith is a git repository whose commits each write one file, at
// the time given.
func repositoryWith(t *testing.T, commits ...[3]string) string {
	t.Helper()
	root := t.TempDir()
	var stream strings.Builder
	for _, c := range commits {
		at, err := time.Parse(time.RFC3339, c[0])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&stream, "commit refs/heads/main\ncommitter an order <trust@example.invalid> %d %s\ndata 1\nx\nM 644 inline %s\ndata %d\n%s\n",
			at.Unix(), at.Format("-0700"), c[1], len(c[2]), c[2])
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"fast-import", "--quiet"}, {"reset", "-q", "--hard"}} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Stdin = strings.NewReader(stream.String())
		if said, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	return root
}

// The authorities are written as they were at the end of the day the version
// names, by UTC, and by nothing that changed since. A day on which they did
// not change is no version of them.
func TestTheAuthoritiesAreThoseOfTheDayNamed(t *testing.T) {
	list := func(says string) string {
		return `{"mediaType": "application/vnd.dev.sigstore.trustedroot+json;version=0.1", "says": "` + says + `"}` + "\n"
	}
	publisher := repositoryWith(t,
		[3]string{"2025-01-05T10:00:00Z", trustPublished, list("first")},
		[3]string{"2025-03-09T01:00:00Z", trustPublished, list("morning")},
		// Still the 9th where it was written, and by UTC.
		[3]string{"2025-03-09T16:30:00-07:00", trustPublished, list("evening")},
		[3]string{"2025-03-10T00:00:00Z", "beside", "x"},
		[3]string{"2025-04-01T00:00:00Z", trustPublished, "{}"},
		[3]string{"2025-05-01T00:00:00Z", trustPublished, list("newest")},
	)
	for version, want := range map[string]string{"2025.1.5": list("first"), "2025.3.9": list("evening"), "2025.5.1": list("newest")} {
		if got, err := trustOf(publisher, version); err != nil || string(got) != want {
			t.Errorf("%s is %q (%v), want %q", version, got, err, want)
		}
	}
	for version, says := range map[string]string{
		"2025.3.10": "did not change on 2025.3.10",
		"2024.1.1":  "did not change on 2024.1.1",
		"2025.4.1":  "is no list of authorities",
		"v1":        "is to be a day",
	} {
		if got, err := trustOf(publisher, version); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s is %q (%v), and was to be refused because it %s", version, got, err, says)
		}
	}
	if _, err := trustOf(filepath.Join(publisher, "gone"), "2025.1.5"); err == nil || !strings.Contains(err.Error(), "git clone") {
		t.Errorf("a publisher that is not there gives %v", err)
	}
}

// Only a version that moved writes the file: every other order leaves it.
func TestTheAuthoritiesMoveWithTheirVersion(t *testing.T) {
	const list = `{"mediaType": "application/vnd.dev.sigstore.trustedroot.v0.2+json"}`
	publisher := repositoryWith(t, [3]string{"2025-05-01T00:00:00Z", trustPublished, list})
	root := repositoryWith(t, [3]string{"2025-06-01T00:00:00Z", deliveries.TrustFile, "as committed"}, [3]string{"2025-06-01T00:00:00Z", versionsPath, trustKey + "=2025.1.5\n"})
	says := func() string {
		body, err := os.ReadFile(filepath.Join(root, deliveries.TrustFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	if err := orderTrust(root, "nobody is asked"); err != nil || says() != "as committed" {
		t.Errorf("with its version where it was, the file says %q (%v)", says(), err)
	}
	if err := os.WriteFile(filepath.Join(root, versionsPath), []byte(trustKey+"=2025.5.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := orderTrust(root, publisher); err != nil || says() != list {
		t.Errorf("with its version moved, the file says %q (%v)", says(), err)
	}
	if err := orderTrust(root, "nowhere"); err == nil || !strings.Contains(err.Error(), deliveries.TrustFile) {
		t.Errorf("a file that could not be had gives %v, which names no file", err)
	}
}
