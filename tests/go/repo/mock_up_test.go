package repo

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// A site's mock-up is built with no way out, from what the site's release
// names and nothing else, and is taken down however it ends (#1409).
//
// The programs are stand-ins and the files are this repository's own, read as
// the release's: a file whose shape the script no longer reads fails here and
// not on the machine that builds one.
func TestAMockUpHasNoWayOutAndIsAlwaysTakenDown(t *testing.T) {
	light(t)
	const image = "the image that was ordered"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(image)))
	withoutOverlay, _ := repository(t).LocalIn(t, "modules/infrastructure/machine-image", "dmz_schematic_id").Expr.Value(nil)
	zone := withoutOverlay.AsString()
	for name, c := range map[string]struct {
		downloaded string // what the image's address answers with
		kubectl    string // what kubectl does
		pulls      string // the images a machine can pull, as a pattern
		built      bool   // machines were made, so they have to go
		refused    string // what it says when it fails; empty, it passes
	}{
		"it comes up":                       {image, "", "*/pause:3.1[0-9]*", true, ""},
		"another image than was ordered":    {"another", "", "*", false, "did NOT match"},
		"what it runs never gets ready":     {image, `case "$*" in "wait pods"*) echo "timed out waiting" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "timed out waiting"},
		"its machines reach the internet":   {image, "", "*", true, "reached the internet"},
		"its machines cannot pull anything": {image, "", "none", true, "could not pull"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			logged := func(program string) string { return "echo \"" + program + " $*\" >>" + calls + "\n" }
			root := repository(t)
			path := fakeTools(t, map[string]string{
				"git": logged("git") + `file="$PWD/${2#*:}"
case "$file" in
*disk-images.json) sed -E 's/"[0-9a-f]{64}"/"` + hash + `"/' "$file" ;;
*) cat "$file" ;;
esac`,
				"curl":     logged("curl") + `while [ "$1" != -o ]; do shift; done; printf %s '` + c.downloaded + `' >"$2"`,
				"apt-get":  logged("apt-get"),
				"qemu-img": logged("qemu-img"),
				"sudo":     `exec "$@"`,
				"free":     "",
				"kubectl":  logged("kubectl") + `case "$*" in "get pods"*) echo "what its pods are doing" ;; esac` + "\n" + c.kubectl,
				"talosctl": logged("talosctl") + `case "$*" in
"image k8s-bundle"*) echo registry.k8s.io/pause:3.10.2; echo ghcr.io/siderolabs/kubelet:v1 ;;
"image cache-create"*) cat >` + calls + `.images ;;
"cluster create"*) state="$(sed -E 's/.*--state ([^ ]+).*/\1/' <<<"$*")/mock-up"; mkdir -p "$state"; echo "what the machine said last" >"$state/mock-up-worker-1.log"; touch "$(sed -E 's/.*--talosconfig ([^ ]+).*/\1/' <<<"$*")" ;;
*" kubeconfig "*) touch "${!#}" ;;
*"image pull"*) case "${!#}" in ` + c.pulls + `) ;; *) echo "could not pull ${!#}" >&2; exit 1 ;; esac ;;
esac`,
			})
			stdout, stderr, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "SITE=site0"}}, "bash", "scripts/tasks/mock-up.sh")
			said := string(stdout) + string(stderr)
			if c.refused == "" && err != nil {
				t.Fatalf("it failed: %v\n%s", err, said)
			}
			if c.refused != "" && (err == nil || !strings.Contains(said, c.refused)) {
				t.Errorf("it did not fail saying %q: %v\n%s", c.refused, err, said)
			}

			body, _ := os.ReadFile(calls)
			asked := strings.Split(strings.TrimSpace(string(body)), "\n")
			at := func(start string) int {
				return slices.IndexFunc(asked, func(line string) bool { return strings.HasPrefix(line, start) })
			}
			// The job's machine comes without what runs virtual machines.
			installed, used := at("apt-get install"), at("qemu-img")
			if installed < 0 || (used >= 0 && used < installed) {
				t.Fatalf("QEMU was installed at call %d and first used at call %d:\n%s", installed, used, body)
			}
			for _, want := range []string{"qemu-system-x86", "qemu-utils", "ovmf"} {
				if !slices.Contains(strings.Fields(asked[installed]), want) {
					t.Errorf("%s was not installed, and the machines need it: %s", want, asked[installed])
				}
			}
			create, destroy := at("talosctl cluster create"), at("talosctl cluster destroy")
			if (create >= 0) != c.built || (destroy > create) != c.built {
				t.Fatalf("machines made at call %d and removed at call %d, want made and removed = %v:\n%s", create, destroy, c.built, body)
			}
			if !c.built {
				return
			}
			// The machines are gone once it ends, and why with them.
			for _, reason := range []string{"what the machine said last", "what its pods are doing"} {
				if told := strings.Contains(said, reason); told != (c.refused != "") {
					t.Errorf("it printed %q = %v, want it when it fails and only then:\n%s", reason, told, said)
				}
			}
			// One of Flux's controllers has a priority of ours, and no pod without it.
			applied := func(file string) int {
				return slices.IndexFunc(asked, func(line string) bool {
					return strings.HasPrefix(line, "kubectl apply") && strings.HasSuffix(line, file)
				})
			}
			if classes, flux := applied("/priority-classes.yaml"), applied("/flux.yaml"); classes < 0 || flux < classes {
				t.Errorf("the priorities were applied at call %d and Flux at call %d, want the priorities first:\n%s", classes, flux, body)
			}
			// The overlay's image never finishes starting without the overlay's key.
			if fetched := at("curl "); fetched < 0 || !strings.Contains(asked[fetched], "/"+zone+"/") {
				t.Errorf("the machines are not made from the image without the overlay (%s):\n%s", zone, body)
			}
			for _, want := range []string{"--airgapped", "--image-cache-path", "--registry-mirror quay.io=", "--registry-mirror ghcr.io=", "--registry-mirror registry.k8s.io="} {
				if !strings.Contains(asked[create], want) {
					t.Errorf("the machines were made without %s:\n%s", want, asked[create])
				}
			}
			for i, line := range asked {
				if i > create && (strings.HasPrefix(line, "curl ") || strings.HasPrefix(line, "apt-get ") || strings.Contains(line, "cache-create")) {
					t.Errorf("something was fetched once the machines ran: %s", line)
				}
				if strings.HasPrefix(line, "git ") && !strings.HasPrefix(line, "git show v") {
					t.Errorf("a file was read from somewhere other than the site's release: %s", line)
				}
			}
			images, _ := os.ReadFile(calls + ".images")
			for _, want := range []string{"quay.io/cilium/cilium:", "ghcr.io/fluxcd/source-controller@sha256:", "ghcr.io/siderolabs/kubelet:"} {
				if !strings.Contains(string(images), want) {
					t.Errorf("%s was not fetched, and a machine with no way out cannot fetch it:\n%s", want, images)
				}
			}
		})
	}
}
