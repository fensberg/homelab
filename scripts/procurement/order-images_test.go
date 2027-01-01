package main

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
)

const aTalosPinned = deliveries.TalosVersion + "=" + aTalos + "\n"

var (
	ofTheCluster = strings.Repeat("a", 64)
	ofTheZone    = strings.Repeat("b", 64)
)

// aModule is what the machine-image module says of the images.
func aModule(schematics, variant string) string {
	return "locals {\n" + schematics + "  image_variant = \"" + variant + "\"\n}\noutput \"schematic_id\" {\n  value = local.schematic_id\n}\n"
}

func bothSchematics() string {
	return "  schematic_id = \"" + ofTheCluster + "\"\n  dmz_schematic_id = \"" + ofTheZone + "\"\n"
}

func imageOf(schematic, version string) string {
	return "https://factory.talos.dev/image/" + schematic + "/" + version + "/metal-arm64.qcow2"
}

func modulesAt(t *testing.T, versions, module string) string {
	t.Helper()
	root := pinsAt(t, versions)
	if err := errors.Join(os.MkdirAll(filepath.Join(root, filepath.Dir(machineImagePath)), 0o755),
		os.WriteFile(filepath.Join(root, machineImagePath), []byte(module), 0o644)); err != nil {
		t.Fatal(err)
	}
	return root
}

func hashesIn(t *testing.T, root string) deliveries.DiskImages {
	t.Helper()
	var file deliveries.DiskImages
	body, err := os.ReadFile(filepath.Join(root, deliveries.DiskImagesPath))
	if err == nil {
		err = json.Unmarshal(body, &file)
	}
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// Both images are ordered by their address, one that is held is not downloaded
// again, and a version that moved leaves nothing of the one before.
func TestEachDiskImageIsOrderedByItsAddress(t *testing.T) {
	root := modulesAt(t, aTalosPinned, aModule(bothSchematics(), "metal-arm64"))
	var asked []string
	fetch := func(url string) (string, error) { asked = append(asked, url); return "hash of " + url, nil }
	digest := func(name, tag string) (string, error) {
		asked = append(asked, name+":"+tag)
		return "digest of " + name + " " + tag, nil
	}
	for _, version := range []string{"v1.9.7", "v1.9.7", "v1.9.8"} {
		if err := os.WriteFile(filepath.Join(root, versionsPath), []byte(deliveries.TalosVersion+"="+version+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := orderImages(root, fetch, digest); err != nil {
			t.Fatal(err)
		}
		// The cluster's installer and no other: the zone's machines are made
		// again and not upgraded.
		upgrades := hashesIn(t, root).Upgrades
		want := map[string]string{}
		for _, name := range []string{deliveries.TalosctlImage, "factory.talos.dev/metal-installer/" + ofTheCluster} {
			want[name+":"+version] = "digest of " + name + " " + version
		}
		if !maps.Equal(upgrades, want) {
			t.Errorf("at %s an upgrade runs %v, want %v", version, upgrades, want)
		}
		held := hashesIn(t, root).SHA256
		if len(held) != 2 {
			t.Errorf("at %s the file holds %v, want the two images of that version", version, held)
		}
		for _, image := range []string{imageOf(ofTheCluster, version), imageOf(ofTheZone, version)} {
			if held[image] != "hash of "+image {
				t.Errorf("at %s, %s has the hash %q", version, image, held[image])
			}
		}
	}
	if len(asked) != 8 {
		t.Errorf("asked for %d things, want two disk images and what upgrades them for each of two versions: %v", len(asked), asked)
	}
}

// What cannot be told is refused, and what was ordered before stays as it was.
func TestADiskImageThatCannotBeOrderedStopsTheOrder(t *testing.T) {
	fine := func(string) (string, error) { return "a hash", nil }
	there := func(string, string) (string, error) { return "a digest", nil }
	lacks := func(what string) digestFunc {
		return func(name, _ string) (string, error) {
			if strings.Contains(name, what) {
				return "", errors.New("the registry answered 404")
			}
			return "a digest", nil
		}
	}
	for name, c := range map[string]struct {
		versions, module, held string
		fetch                  fetchFunc
		says                   string
		digest                 digestFunc
	}{
		"no Talos is pinned":     {"OTHER=1\n", aModule(bothSchematics(), "metal-arm64"), "{}", fine, `pins Talos ""`, there},
		"a schematic is missing": {aTalosPinned, aModule("  schematic_id = \""+ofTheCluster+"\"\n", "metal-arm64"), "{}", fine, "names 1 schematics", there},
		"the file is not one":    {aTalosPinned, aModule(bothSchematics(), "metal-arm64"), "not json", fine, deliveries.DiskImagesPath, there},
		"the download fails": {aTalosPinned, aModule(bothSchematics(), "metal-arm64"), "{}",
			func(string) (string, error) { return "", errors.New("no route") }, "no route", there},
		"this Talos has no installer": {aTalosPinned, aModule(bothSchematics(), "metal-arm64"), "{}", fine, "metal-installer/" + ofTheCluster + ":" + aTalos + ", which an upgrade runs: the registry answered 404", lacks("installer")},
		"this Talos has no talosctl":  {aTalosPinned, aModule(bothSchematics(), "metal-arm64"), "{}", fine, deliveries.TalosctlImage + ":" + aTalos + ", which an upgrade runs", lacks("talosctl")},
	} {
		root := modulesAt(t, c.versions, c.module)
		file := filepath.Join(root, deliveries.DiskImagesPath)
		if err := os.WriteFile(file, []byte(c.held), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := orderImages(root, c.fetch, c.digest); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.says)
		}
		if body, _ := os.ReadFile(file); string(body) != c.held {
			t.Errorf("%s: the file was written over: %s", name, body)
		}
	}
	bare := pinsAt(t, aTalosPinned)
	if err := orderImages(bare, fine, there); err == nil {
		t.Error("ordered images for a module that is not there")
	}
	if err := orderImages(t.TempDir(), fine, there); err == nil {
		t.Error("ordered images with no versions to order")
	}
}

// The hash is of the image and never of a page about it: the address answers
// with a redirect, and the first hash taken by hand was the redirect's.
func TestOnlyADiskImageIsHashed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/image", http.StatusFound)
		case "/image":
			_, _ = w.Write([]byte("QFI\xfband the rest"))
		case "/page":
			_, _ = w.Write([]byte("<a href=\"/image\">Found</a>"))
		case "/empty":
		default:
			http.Error(w, "QFI\xfb", http.StatusPaymentRequired)
		}
	}))
	defer server.Close()
	const want = "f8d8e3c1884e920ecfd8e5361c5d4a37f4e7ff4c557ba5b4dc19fc63e5c9ca91"
	if sum, err := diskImageHash(server.URL + "/moved"); err != nil || sum != want {
		t.Errorf("the image behind a redirect: %q (%v)", sum, err)
	}
	for path, says := range map[string]string{"/page": "not a qcow2", "/empty": "not a qcow2", "/paid": "402"} {
		if _, err := diskImageHash(server.URL + path); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it to say %q", path, err, says)
		}
	}
	if _, err := diskImageHash("http://127.0.0.1:0/"); err == nil {
		t.Error("a server that is not there gave a hash")
	}
}
