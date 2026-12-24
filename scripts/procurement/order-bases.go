// The fingerprint of an image a Dockerfile starts from at a version of
// scripts/versions.env: FROM golang:${GO_VERSION}-bookworm@sha256:<...>.
//
// Docker takes the image by its digest and reads the version as a word, so a
// version moved alone builds on the image of the one before, under the new
// name. So the digest moves in the same order as the version.
//
// A VERSION THAT DID NOT CHANGE KEEPS ITS DIGEST, for the reason
// image-digests.go gives. Which one did is asked of git: what the last commit
// says against what the file says now.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"homelab/details/envfile"
)

// baseImage is an image, the key its version is read from, what follows the
// version in its tag, and its digest.
var baseImage = regexp.MustCompile(`(?m)^(FROM (\S+):\$\{([A-Z0-9_]+)\}([^\s@]*)@)(sha256:[0-9a-f]{64})`)

// orderBases writes the digest of every image whose version has changed since
// the last commit, in each Dockerfile git tracks.
func orderBases(root string, digest digestFunc) error {
	before, err := exec.Command("git", "-C", root, "show", "HEAD:"+versionsPath).Output()
	if err != nil {
		return fmt.Errorf("reading %s as last committed: %w", versionsPath, err)
	}
	now, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return err
	}
	tracked, err := exec.Command("git", "-C", root, "ls-files", "-z", "--", "Dockerfile", "*/Dockerfile").Output()
	if err != nil {
		return fmt.Errorf("listing the Dockerfiles: %w", err)
	}
	for _, rel := range strings.Split(strings.Trim(string(tracked), "\x00"), "\x00") {
		if rel == "" {
			continue
		}
		file := filepath.Join(root, rel)
		body, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		written, moved, err := withBases(string(body), envfile.Parse(string(before)), envfile.Parse(string(now)), digest)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if len(moved) == 0 {
			continue
		}
		if err := os.WriteFile(file, []byte(written), 0o644); err != nil {
			return err
		}
		fmt.Printf("%s: %s\n", rel, strings.Join(moved, ", "))
	}
	return nil
}

// withBases is a Dockerfile with the digest of each image whose version
// changed, and what moved.
func withBases(body string, before, now map[string]string, digest digestFunc) (string, []string, error) {
	var moved []string
	var failed error
	written := baseImage.ReplaceAllStringFunc(body, func(line string) string {
		m := baseImage.FindStringSubmatch(line)
		key := m[3]
		if now[key] == before[key] || failed != nil {
			return line
		}
		if now[key] == "" {
			failed = fmt.Errorf("%s starts from %s, which %s does not set", m[2], key, versionsPath)
			return line
		}
		tag := now[key] + m[4]
		found, err := digest(m[2], tag)
		if err != nil {
			failed = fmt.Errorf("%s:%s: %w", m[2], tag, err)
			return line
		}
		moved = append(moved, m[2]+":"+tag)
		return m[1] + found
	})
	return written, moved, failed
}
