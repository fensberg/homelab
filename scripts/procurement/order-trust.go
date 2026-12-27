// The authorities whose signatures count: Sigstore's trusted_root.json, which
// every check of a signature here reads (scripts/tasks/signature/verify.sh).
//
// Kept in the repository, so that what main signed can be checked while
// Sigstore is not there to ask (#286). Sigstore gives the file no version. It
// is known by the day it last changed in the repository Sigstore publishes it
// from, which is what SIGSTORE_ROOT_VERSION in versions.env says and Renovate
// moves (.github/renovate.json), and the order writes the file as it was at
// the end of that day.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/envfile"
)

const (
	trustKey       = "SIGSTORE_ROOT_VERSION"
	trustPublisher = "https://github.com/sigstore/root-signing"
	trustPublished = "targets/trusted_root.json"
	trustDay       = "2006.1.2"
)

// orderTrust writes the file when its version has changed since the last
// order, and leaves it alone otherwise.
func orderTrust(root, publisher string) error {
	before, now, err := versionsMoved(root)
	if err != nil || before[trustKey] == now[trustKey] {
		return err
	}
	body, err := trustOf(publisher, now[trustKey])
	if err != nil {
		return fmt.Errorf("%s: %w", deliveries.TrustFile, err)
	}
	if err := os.WriteFile(filepath.Join(root, deliveries.TrustFile), body, 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: as Sigstore had it on %s\n", deliveries.TrustFile, now[trustKey])
	return nil
}

// trustOf is the file as it was at the end of the day the version names, a
// day it changed on. By UTC, as Renovate reads the day.
func trustOf(publisher, version string) ([]byte, error) {
	day, err := time.Parse(trustDay, version)
	if err != nil {
		return nil, fmt.Errorf("%s is %q, and is to be a day, as 2025.9.22", trustKey, version)
	}
	into, err := os.MkdirTemp("", "trust")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(into)
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", args...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
		}
		return string(out), err
	}
	if _, err := git("clone", "--quiet", "--bare", "--filter=blob:none", "--single-branch", publisher, into); err != nil {
		return nil, err
	}
	last := fmt.Sprintf("--before=%d", day.AddDate(0, 0, 1).Unix()-1)
	said, err := git("-C", into, "log", "-1", "--format=%H %ct", last, "HEAD", "--", trustPublished)
	if err != nil {
		return nil, err
	}
	var commit string
	var at int64
	if _, err := fmt.Sscan(said, &commit, &at); err != nil || time.Unix(at, 0).UTC().Format(trustDay) != version {
		return nil, fmt.Errorf("%s did not change on %s in %s", trustPublished, version, publisher)
	}
	body, err := git("-C", into, "show", commit+":"+trustPublished)
	if err != nil {
		return nil, err
	}
	var says struct {
		MediaType string `json:"mediaType"`
	}
	if err := json.Unmarshal([]byte(body), &says); err != nil || !strings.HasPrefix(says.MediaType, "application/vnd.dev.sigstore.trustedroot") {
		return nil, fmt.Errorf("%s of %s is no list of authorities", trustPublished, version)
	}
	return []byte(body), nil
}

// versionsMoved is each version as it was last ordered and as it is now. The
// lock says what was ordered, so an order that failed is made up for by the
// next one, committed or not. For a pin the lock does not name yet it is what
// the last commit says.
func versionsMoved(root string) (before, now map[string]string, err error) {
	committed, err := exec.Command("git", "-C", root, "show", "HEAD:"+versionsPath).Output()
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s as last committed: %w", versionsPath, err)
	}
	written, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return nil, nil, err
	}
	before = envfile.Parse(string(committed))
	held, err := lockHeld(root)
	if err != nil {
		return nil, nil, err
	}
	for _, s := range held {
		before[s.VersionKey] = s.Version
	}
	return before, envfile.Parse(string(written)), nil
}
