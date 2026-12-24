// The digest of each of Flux's controllers, where Flux's install is rendered
// from.
//
// Flux's release says which version of each controller it is made of. What is
// rendered is made again on the pull request that moves Flux
// (task render-flux-digests): that takes a program run from its branch.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"homelab/details/deliveries"
)

// fluxPublisher is where Flux publishes each version's install.
const fluxPublisher = "https://github.com/fluxcd/flux2/releases/download/v"

// fluxPin is a controller of Flux's with its digest under its name.
var fluxPin = regexp.MustCompile(`(?m)^(\s*- name: (ghcr\.io/fluxcd/\S+)\n\s*digest: )sha256:[0-9a-f]{64}$`)

// orderFlux writes the digest of each controller when Flux has moved since
// the last commit, and leaves them alone otherwise.
func orderFlux(root string, read readFunc, digest digestFunc) error {
	before, now, err := versionsMoved(root)
	if err != nil || before[deliveries.FluxVersion] == now[deliveries.FluxVersion] {
		return err
	}
	file := filepath.Join(root, deliveries.FluxRenderPath)
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	from := fluxPublisher + now[deliveries.FluxVersion] + "/install.yaml"
	install, err := read(from)
	if err != nil {
		return fmt.Errorf("%s: %w", from, err)
	}
	written, moved, err := withControllers(string(body), install, digest)
	if err != nil {
		return fmt.Errorf("%s, from %s: %w", deliveries.FluxRenderPath, from, err)
	}
	if err := os.WriteFile(file, []byte(written), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: %d controller(s) moved with Flux\n", deliveries.FluxRenderPath, moved)
	return nil
}

// withControllers is what Flux's install is rendered from, with the digest of
// each controller it names at the one version the install runs it at.
func withControllers(body, install string, digest digestFunc) (string, int, error) {
	var failed error
	moved := 0
	written := fluxPin.ReplaceAllStringFunc(body, func(pin string) string {
		m := fluxPin.FindStringSubmatch(pin)
		tags := map[string]bool{}
		tag := ""
		for _, at := range regexp.MustCompile(`(?m)\bimage: `+regexp.QuoteMeta(m[2])+`:(\S+)$`).FindAllStringSubmatch(install, -1) {
			tag = at[1]
			tags[tag] = true
		}
		if len(tags) != 1 {
			failed = errors.Join(failed, fmt.Errorf("the install runs %s at %d versions, and it is pinned at one", m[2], len(tags)))
			return pin
		}
		sum, err := digest(m[2], tag)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s:%s: %w", m[2], tag, err))
			return pin
		}
		moved++
		return m[1] + sum
	})
	if failed == nil && moved == 0 {
		failed = errors.New("it names no controller with a digest under it, so none was moved")
	}
	return written, moved, failed
}
