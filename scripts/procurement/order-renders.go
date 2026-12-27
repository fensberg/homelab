// What is rendered at a version and committed: the network, the cloud
// controllers and Flux's install, the Gateway API's definitions, and the
// schemas of the definitions among them.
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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"homelab/details/deliveries"
	"homelab/details/drafter"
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
	if moved(deliveries.GatewayVersion) {
		if err := gatewaysDefinitions(root, lock, read, with); err != nil {
			return err
		}
	}
	if !moved(deliveries.FluxVersion) {
		return nil
	}
	if err := with.cluster(root, deliveries.RenderFlux); err != nil {
		return err
	}
	return schemasOfFile(root, deliveries.FluxInstallPath, with)
}

// schemasOfFile draws the schemas of the definitions in a file kept here.
func schemasOfFile(root, rel string, with renderer) error {
	body, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return err
	}
	return with.schemas(root, "file "+rel+" at SHA256 "+sumOf(string(body)), rel)
}

// ciliumsSchemas draws the schemas of Cilium's definitions again, from the
// files the lock being written orders, each held to its hash there.
func ciliumsSchemas(root, lock string, read readFunc, with renderer) error {
	section, files, err := orderedDefinitions(lock, deliveries.Cilium, read)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "definitions-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for from, definition := range files {
		if err := os.WriteFile(filepath.Join(dir, path.Base(from)), []byte(definition), 0o600); err != nil {
			return err
		}
	}
	return with.schemas(root,
		fmt.Sprintf("delivery %s %s=%s", section.Name, section.VersionKey, section.Version), dir)
}

// orderedDefinitions is each file of definitions the lock being written orders
// of a delivery, by its address, held to its hash there.
func orderedDefinitions(lock, name string, read readFunc) (deliveries.Section, map[string]string, error) {
	var none deliveries.Section
	ordered, err := deliveries.Parse(lock)
	if err != nil {
		return none, nil, err
	}
	section, found := ordered["schema:"+name]
	if !found || len(section.Lines) == 0 {
		return none, nil, fmt.Errorf("the lock orders no definition of %s, and what is kept here is made from them", name)
	}
	files := map[string]string{}
	for _, line := range section.Lines {
		from, sum, _ := strings.Cut(line, " --hash=sha256:")
		definition, err := read(from)
		if err != nil {
			return none, nil, fmt.Errorf("%s: %w", from, err)
		}
		if got := sumOf(definition); got != sum {
			return none, nil, fmt.Errorf("%s: it is %s, and was %s when it was ordered a moment ago", from, got, sum)
		}
		files[from] = definition
	}
	return section, files, nil
}

// gatewaysDefinitions writes the Gateway API's definitions as Flux applies
// them, from the project's own file as the lock being written orders it, and
// draws their schemas.
func gatewaysDefinitions(root, lock string, read readFunc, with renderer) error {
	section, files, err := orderedDefinitions(lock, deliveries.Gateway, read)
	if err != nil {
		return err
	}
	if len(files) != 1 {
		return fmt.Errorf("the lock orders %d files of %s, and one is what its project installs with", len(files), deliveries.Gateway)
	}
	body, err := definitionsOf(files[strings.Fields(section.Lines[0])[0]])
	if err != nil {
		return fmt.Errorf("%s: %w", section.Lines[0], err)
	}
	if err := os.WriteFile(filepath.Join(root, deliveries.GatewayPath), []byte(gatewayHeader+"# "+section.Lines[0]+"\n"+body), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s at %s=%s\n", deliveries.GatewayPath, section.VersionKey, section.Version)
	return schemasOfFile(root, deliveries.GatewayPath, with)
}

const gatewayHeader = `# Generated by ` + "`task order-deliveries`" + `. Do not edit this file.
#
# The Gateway API's definitions, the standard channel, as its project
# publishes them and scripts/deliveries.lock orders them. Its admission policy
# is left out: it refuses older definitions and the experimental ones, which a
# pull request here does already.
#
`

// notDefinitions is what the project's file holds beside definitions.
var notDefinitions = []string{deliveries.AdmissionPolicyKind, deliveries.AdmissionPolicyKind + "Binding"}

// definitionsOf is the definitions in the project's file, each as it wrote it.
// Something in it of a kind nobody has looked at stops the order: left out in
// silence, it could be what the definitions need.
func definitionsOf(body string) (string, error) {
	docs, err := drafter.Documents([]byte(body))
	if err != nil {
		return "", err
	}
	docs = slices.DeleteFunc(docs, func(doc map[string]any) bool { return len(doc) == 0 })
	parts := slices.DeleteFunc(strings.Split("\n"+body, "\n---\n"), func(part string) bool { return !saysMore.MatchString(part) })
	if len(parts) != len(docs) {
		return "", fmt.Errorf("it reads as %d documents and is written as %d, so none can be told from the next", len(docs), len(parts))
	}
	var kept strings.Builder
	for i, doc := range docs {
		switch kind, _ := doc["kind"].(string); {
		case kind == deliveries.DefinitionKind:
			kept.WriteString("---\n" + strings.Trim(endOfLine.ReplaceAllString(parts[i], ""), "\n") + "\n")
		case !slices.Contains(notDefinitions, kind):
			return "", fmt.Errorf("it holds a %q, which is no definition and nothing this knows to leave out", kind)
		}
	}
	if kept.Len() == 0 {
		return "", errors.New("it holds no definition")
	}
	return kept.String(), nil
}

// saysMore is a line that is no comment.
var saysMore = regexp.MustCompile(`(?m)^[^#\s]`)

// endOfLine is the spaces a line ends in, which no file here keeps.
var endOfLine = regexp.MustCompile(`(?m)[ \t]+$`)

func sumOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
