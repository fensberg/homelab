// The checksums of Node's files, which scripts/install-dependencies.sh holds
// what it downloads to: one for each kind of machine.
//
// Written when the version moves, and not read when Node is installed: a
// checksum fetched beside the file it is of says only that the download
// arrived whole.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"homelab/details/deliveries"
)

const nodePublisher = "https://nodejs.org/dist"

// nodeFile is a machine's kind, as Node names it, and the checksum of the
// file for it.
var nodeFile = regexp.MustCompile(`(NODE_ARCH=(\S+) ` + deliveries.NodeSum + `)([0-9a-f]{64})\b`)

// orderNode writes the checksums when Node's version has changed since the
// last commit, and leaves them alone otherwise.
func orderNode(root string, fetch fetchFunc) error {
	before, now, err := versionsMoved(root)
	if err != nil || before[deliveries.NodeVersion] == now[deliveries.NodeVersion] {
		return err
	}
	file := filepath.Join(root, deliveries.WorkstationPath)
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	written, err := withNode(string(body), now[deliveries.NodeVersion], fetch)
	if err != nil {
		return fmt.Errorf("%s: %w", deliveries.WorkstationPath, err)
	}
	if err := os.WriteFile(file, []byte(written), 0o755); err != nil {
		return err
	}
	fmt.Printf("%s: Node %s\n", deliveries.WorkstationPath, now[deliveries.NodeVersion])
	return nil
}

// withNode is the script with the checksum of each of its files at a version.
func withNode(body, version string, fetch fetchFunc) (string, error) {
	if version == "" {
		return "", fmt.Errorf("%s does not set %s", versionsPath, deliveries.NodeVersion)
	}
	if !nodeFile.MatchString(body) {
		return "", fmt.Errorf("no checksum of Node's is written as NODE_ARCH=<kind> %s<sha256>, so none was moved", deliveries.NodeSum)
	}
	var failed error
	written := nodeFile.ReplaceAllStringFunc(body, func(line string) string {
		m := nodeFile.FindStringSubmatch(line)
		if failed != nil {
			return line
		}
		url := fmt.Sprintf("%s/v%s/node-v%s-linux-%s.tar.xz", nodePublisher, version, version, m[2])
		sum, err := fetch(url)
		if err != nil {
			failed = fmt.Errorf("%s: %w", url, err)
			return line
		}
		return m[1] + sum
	})
	return written, failed
}
