package repo

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// A site's mock-up is built with no way out, from what the site's release
// names and nothing else, and is taken down however it ends (#1409).
//
// An update is put over the version main has, by the site's Flux, and is not
// passed for having started: it has to be the version that runs, and to do
// what it is for.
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

	// What each file a chart is in says, as kubectl hands it over. Before the
	// update cert-manager is at a version of this test's, so there is a move.
	const main = "v0.0.1"
	counted, _ := fluxObject(t, deliveries.AdmissionPolicyKind, "uncounted-pods")
	ofTheSite := []string{"git show origin/main:" + counted}
	asJSON := func(release, version string) string {
		file, docs := fluxObject(t, kindHelmRelease, release)
		ofTheSite = append(ofTheSite, "git show origin/main:"+file)
		var out strings.Builder
		for _, doc := range docs {
			if spec := doc.(map[string]any)["spec"].(map[string]any); spec["chart"] != nil && version != "" {
				spec["chart"].(map[string]any)["spec"].(map[string]any)["version"] = version
			}
			line, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			out.Write(append(line, '\n'))
		}
		into := filepath.Join(t.TempDir(), release+version+".json")
		if err := os.WriteFile(into, []byte(out.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return into
	}
	before, after, monitoring := asJSON("cert-manager", main), asJSON("cert-manager", ""), asJSON("kube-prometheus-stack", "")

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
		"the update does not start":         {image, `case "$*" in *"wait helmrelease/"*) [ "$(cat "$runs")" = ` + main + ` ] || { echo "the update is not ready" >&2; exit 1; } ;; esac`, "*/pause:3.1[0-9]*", true, "the update is not ready"},
		"the update never takes over":       {image, `case "$*" in *"get helmrelease/"*) echo ` + main + ` >"$runs" ;; esac`, "*/pause:3.1[0-9]*", true, "is what was asked for"},
		"the update gives no certificate":   {image, `case "$*" in *"asked-after wait"*) echo "no certificate" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "no certificate"},
		"the update renews no certificate":  {image, `case "$*" in *"asked-before wait secret"*) echo "not renewed" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "not renewed"},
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
				"python3":  logged("python3") + "exec sleep 2",
				"helm": logged("helm") + `case "$1" in
pull) while [ "$1" != --version ]; do shift; done; touch "$4/cert-manager-$2.tgz" ;;
template) echo "image: \"quay.io/jetstack/of-$(basename "$3" .tgz)\"" ;;
esac`,
				"kubectl": logged("kubectl") + `runs=` + calls + `.runs
case "$*" in
"get pods"*) echo "what its pods are doing" ;;
*--local*/before.yaml*) cat ` + before + ` ;;
*--local*/after.yaml*) cat ` + after + ` ;;
*--local*/monitoring.yaml*) cat ` + monitoring + ` ;;
"apply -f "*.told) jq -r 'select(.kind == "HelmRelease").spec.chart.spec.version' "$3" >"$runs"
	jq -r 'select(.kind == "HelmRepository").spec.url' "$3" >>` + calls + `.from ;;
esac
` + c.kubectl + `
case "$*" in *"get helmrelease/"*) cat "$runs" ;; esac`,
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
				if i > create && (strings.HasPrefix(line, "curl ") || strings.HasPrefix(line, "apt-get ") || strings.HasPrefix(line, "helm ") || strings.Contains(line, "cache-create")) {
					t.Errorf("something was fetched once the machines ran: %s", line)
				}
				if strings.HasPrefix(line, "git ") && !strings.HasPrefix(line, "git show v") && !slices.Contains(ofTheSite, line) {
					t.Errorf("a file was read from somewhere other than what the site runs: %s", line)
				}
			}
			// Nothing new runs before the machines are seen to have no way out.
			if c.refused == "" && !strings.Contains(said, "was moved from "+main+" to v1") {
				t.Errorf("it does not say what was moved:\n%s", said)
			}
			tried, told := at("talosctl --nodes 10.5.0.2 --endpoints 10.5.0.2 image pull registry.k8s.io/pause:3.1"), applied(".told")
			if told >= 0 && told < tried {
				t.Errorf("the update was put on at call %d, before the way out was tried at %d:\n%s", told, tried, body)
			}
			from, _ := os.ReadFile(calls + ".from")
			for _, repository := range strings.Fields(string(from)) {
				if repository != "http://10.5.0.1:5001" {
					t.Errorf("Flux is told to take the chart from %s, which the machines cannot reach", repository)
				}
			}
			images, _ := os.ReadFile(calls + ".images")
			for _, want := range []string{"quay.io/cilium/cilium:", "ghcr.io/fluxcd/source-controller@sha256:", "ghcr.io/siderolabs/kubelet:", "quay.io/jetstack/of-cert-manager-" + main, "quay.io/jetstack/of-cert-manager-v1"} {
				if !strings.Contains(string(images), want) {
					t.Errorf("%s was not fetched, and a machine with no way out cannot fetch it:\n%s", want, images)
				}
			}
		})
	}
}
