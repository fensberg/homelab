package signature

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The script's answers are told apart: signed, not signed, and not known.
// It is handed no token.
func TestWhoSignedAReleaseIsAskedWithoutATokenAndNotGuessed(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_REPOSITORY", "example/homelab")
	t.Setenv("GH_TOKEN", "handed-over")
	t.Setenv("RUNS_TOKEN", "handed-over")
	digest := "sha256:" + strings.Repeat("b", 64)
	subject := "ghcr.io/example/homelab-thing-release@" + digest
	accepted := `[{"critical":{"image":{"docker-manifest-digest":"` + digest + `"}}}]`
	for name, c := range map[string]struct {
		cosign       string
		signed, fail bool
	}{
		"signed":       {"echo '" + accepted + "'", true, false},
		"not signed":   {"exit 10", false, false},
		"not known":    {"exit 1", false, true},
		"holds tokens": {`if env | grep -q handed-over; then echo '` + accepted + `'; else exit 10; fi`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(bin, "cosign"), []byte("#!/bin/sh\n"+c.cosign+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			signed, err := ByMain(subject)
			if signed != c.signed || (err != nil) != c.fail {
				t.Errorf("signed=%v err=%v, want signed=%v and an error=%v", signed, err, c.signed, c.fail)
			}
		})
	}
}
