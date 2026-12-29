// The image a manifest of ours runs at a version of scripts/versions.env.
//
// The version is written once, there, and the manifest is made to follow it:
// a second copy moves apart from the first (#1446). Flux applies the manifest
// as it is committed, so what is written here is what a site runs.
//
// AN IMAGE AT ITS VERSION ALREADY KEEPS ITS DIGEST, for the reason
// image-digests.go gives.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"homelab/details/deliveries"
	"homelab/details/envfile"
	"homelab/details/flux"
)

// orderManifests writes the tag and the digest of each of those images, in
// every manifest that names it.
func orderManifests(root string, digest digestFunc) error {
	pins, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return err
	}
	tracked, err := exec.Command("git", "-C", root, "ls-files", "-z", "--", flux.Core+"*.yaml").Output()
	if err != nil {
		return fmt.Errorf("listing the manifests: %w", err)
	}
	now := envfile.Parse(string(pins))
	for image, key := range deliveries.Images {
		if now[key] == "" {
			return fmt.Errorf("%s runs at %s, which %s does not set", image, key, versionsPath)
		}
		named := 0
		for _, rel := range strings.FieldsFunc(string(tracked), func(r rune) bool { return r == 0 }) {
			file := filepath.Join(root, rel)
			body, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			named += len(deliveries.ImageAt(image).FindAllString(string(body), -1))
			written, moved, err := withImage(string(body), image, now[key], digest)
			if err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
			if moved == 0 {
				continue
			}
			if err := os.WriteFile(file, []byte(written), 0o644); err != nil {
				return err
			}
			fmt.Printf("%s: %s:%s\n", rel, image, now[key])
		}
		if named == 0 {
			return fmt.Errorf("no manifest under %s runs %s with its digest beside it, so %s would move alone", flux.Core, image, key)
		}
	}
	return nil
}

// withImage is a manifest with an image at a version, and how many moved.
func withImage(body, image, version string, digest digestFunc) (string, int, error) {
	moved := 0
	var failed error
	line := deliveries.ImageAt(image)
	written := line.ReplaceAllStringFunc(body, func(at string) string {
		m := line.FindStringSubmatch(at)
		if m[2] == version || failed != nil {
			return at
		}
		found, err := digest(image, version)
		if err != nil {
			failed = fmt.Errorf("%s:%s: %w", image, version, err)
			return at
		}
		moved++
		return m[1] + version + "@" + found
	})
	return written, moved, failed
}
