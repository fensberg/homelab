// What is rendered at a version and committed: the network, the cloud
// controllers and Flux's install, and the schemas of the definitions that
// come with two of them.
//
// Made in the pull request that moves the version, so that it arrives whole.
// Left to a person, every one of them arrived red (#1328, #1340).
//
// NOTHING OF THE BRANCH IS RUN. Renovate runs this beside a token that can
// write, inside the branch it is making. The scripts are the ones this program
// was built beside, which are main's, and the tools are the ones main's lock
// orders; the branch gives them its versions and its values, as text. Flux's
// is put together from what its release publishes, and not by its new program.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"homelab/details/deliveries"
	"homelab/details/repopath"
)

// renderer is how a branch's checkout is rendered in: what the cluster runs,
// by name, and the schemas of one source's definitions, from where they are.
type renderer struct {
	cluster func(checkout, what string) error
	schemas func(checkout, source, from string) error
}

// ownScripts renders with the scripts this program was built beside.
var ownScripts = renderer{
	cluster: func(checkout, what string) error {
		return runOurs(exec.Command("bash", "./scripts/tasks/render/cluster.sh", what, checkout))
	},
	schemas: func(checkout, source, from string) error {
		return runOurs(exec.Command("bash", "./scripts/tasks/render/crds.sh", "--again", source, from, checkout))
	},
}

// runOurs runs one of this program's own scripts from the checkout it is of, and
// says what it said.
func runOurs(script *exec.Cmd) error {
	repository, err := repopath.Root()
	if err != nil {
		return err
	}
	script.Dir = repository
	said, err := script.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w\n%s", strings.Join(script.Args[1:], " "), err, bytes.TrimSpace(said))
	}
	fmt.Printf("%s\n", bytes.TrimSpace(said))
	return nil
}

// orderRenders renders what has moved since the last order, and leaves the
// rest alone. lock is the one being written, which is not on disk yet.
func orderRenders(root, lock string, read readFunc, with renderer) error {
	before, now, err := versionsMoved(root)
	if err != nil {
		return err
	}
	moved := func(key string) bool { return before[key] != now[key] }
	if moved(deliveries.CiliumVersion) {
		if err := with.cluster(root, deliveries.RenderNetwork); err != nil {
			return err
		}
		if err := ciliumsSchemas(root, lock, read, with); err != nil {
			return err
		}
	}
	for _, key := range deliveries.Controllers {
		if moved(key) {
			if err := with.cluster(root, deliveries.RenderControllers); err != nil {
				return err
			}
			break
		}
	}
	if !moved(deliveries.FluxVersion) {
		return nil
	}
	if err := with.cluster(root, deliveries.RenderFlux); err != nil {
		return err
	}
	install, err := os.ReadFile(filepath.Join(root, deliveries.FluxInstallPath))
	if err != nil {
		return err
	}
	return with.schemas(root,
		"file "+deliveries.FluxInstallPath+" at SHA256 "+sumOf(string(install)), deliveries.FluxInstallPath)
}

// ciliumsSchemas draws the schemas of Cilium's definitions again, from the
// files the lock being written orders, each held to its hash there.
func ciliumsSchemas(root, lock string, read readFunc, with renderer) error {
	ordered, err := deliveries.Parse(lock)
	if err != nil {
		return err
	}
	section, found := ordered["schema:"+deliveries.Cilium]
	if !found || len(section.Lines) == 0 {
		return fmt.Errorf("the lock orders no definition of %s, and the schemas here are made from them", deliveries.Cilium)
	}
	dir, err := os.MkdirTemp("", "definitions-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, line := range section.Lines {
		from, sum, _ := strings.Cut(line, " --hash=sha256:")
		definition, err := read(from)
		if err != nil {
			return fmt.Errorf("%s: %w", from, err)
		}
		if got := sumOf(definition); got != sum {
			return fmt.Errorf("%s: it is %s, and was %s when it was ordered a moment ago", from, got, sum)
		}
		if err := os.WriteFile(filepath.Join(dir, path.Base(from)), []byte(definition), 0o600); err != nil {
			return err
		}
	}
	return with.schemas(root,
		fmt.Sprintf("delivery %s %s=%s", section.Name, section.VersionKey, section.Version), dir)
}

func sumOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
