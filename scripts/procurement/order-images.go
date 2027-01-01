// The hash of each Talos disk image a site's machines are made from, and of
// what upgrades a machine that runs.
//
// Talos publishes no checksum of an image without a licence, so ours is taken
// here when a version is ordered: the hypervisor then refuses an image that is
// not the one that was (#741). It catches an image that is swapped later, and
// not one that was already bad now.
//
// By the image's address, which says the version, the schematic and the
// variant. A change to any of the three is another address with no hash, and
// the machine-image module refuses it until this has run.
//
// An upgrade runs two images of the same Talos: the installer, which it writes
// on a machine, and talosctl, which has it do so. Each is asked for by its
// digest when the version is ordered, so a Talos that lacks one of them stops
// the order, and no pull request proposes it (#1520). Tuppr would try one that
// is not there without end.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/envfile"
)

// machineImagePath says which extensions an image carries, and its variant.
const machineImagePath = "modules/infrastructure/machine-image/machine-image.tf"

var (
	aSchematic = regexp.MustCompile(`(?m)^\s*(?:dmz_)?schematic_id\s*=\s*"([0-9a-f]{64})"$`)
	aVariant   = regexp.MustCompile(`(?m)^\s*image_variant\s*=\s*"([a-z0-9-]+)"$`)
)

// orderImages writes the hash of each image the pinned Talos is used as. A disk
// image the file holds already is not downloaded again: it is a third of a
// gigabyte. Nor is a digest asked for again, so that one pushed again under the
// same version is not taken for the one that was ordered.
func orderImages(root string, fetch fetchFunc, digest digestFunc) error {
	pins, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return err
	}
	talos := envfile.Parse(string(pins))[deliveries.TalosVersion]
	module, err := os.ReadFile(filepath.Join(root, machineImagePath))
	if err != nil {
		return err
	}
	schematics, variants := aSchematic.FindAllSubmatch(module, -1), aVariant.FindAllSubmatch(module, -1)
	if talos == "" || len(schematics) != 2 || len(variants) != 1 {
		return fmt.Errorf("%s pins Talos %q, and %s names %d schematics and %d variants, where one version, the cluster's and the untrusted zone's schematics and one variant were expected",
			versionsPath, talos, machineImagePath, len(schematics), len(variants))
	}
	file := filepath.Join(root, deliveries.DiskImagesPath)
	var held deliveries.DiskImages
	body, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(body, &held)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", deliveries.DiskImagesPath, err)
	}
	ordered := deliveries.DiskImages{
		Comment:  "GENERATED - do not edit. The SHA-256 of each Talos disk image a site's machines are made from, and the digest of what upgrades one that runs, as each was when it was ordered. Written by task order-deliveries",
		SHA256:   map[string]string{},
		Upgrades: map[string]string{},
	}
	for _, schematic := range schematics {
		image := fmt.Sprintf("https://factory.talos.dev/image/%s/%s/%s.qcow2", schematic[1], talos, variants[0][1])
		sum := held.SHA256[image]
		if sum == "" {
			if sum, err = fetch(image); err != nil {
				return fmt.Errorf("the disk image at %s: %w", image, err)
			}
			fmt.Printf("%s: %s is %s\n", deliveries.DiskImagesPath, image, sum)
		}
		ordered.SHA256[image] = sum
	}
	platform, _, _ := strings.Cut(string(variants[0][1]), "-")
	runs := []string{deliveries.TalosctlImage}
	for _, schematic := range schematics {
		// The untrusted zone's machines are made again and not upgraded.
		if !bytes.Contains(schematic[0], []byte("dmz_")) {
			runs = append(runs, deliveries.InstallerImage(platform, string(schematic[1])))
		}
	}
	for _, name := range runs {
		image := name + ":" + talos
		sum := held.Upgrades[image]
		if sum == "" {
			if sum, err = digest(name, talos); err != nil {
				return fmt.Errorf("%s, which an upgrade runs: %w", image, err)
			}
			fmt.Printf("%s: %s is %s\n", deliveries.DiskImagesPath, image, sum)
		}
		ordered.Upgrades[image] = sum
	}
	said, err := json.MarshalIndent(ordered, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(said, '\n'), 0o644)
}

// diskImageHash downloads a qcow2 image and returns its SHA-256. Anything else
// is refused: a page saying where the image went has a hash as well.
func diskImageHash(url string) (string, error) {
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the server answered %s", resp.Status)
	}
	body := bufio.NewReader(resp.Body)
	if magic, err := body.Peek(4); err != nil || !bytes.Equal(magic, []byte("QFI\xfb")) {
		return "", errors.New("the server sent something that is not a qcow2 image")
	}
	h := sha256.New()
	if _, err := io.Copy(h, body); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
