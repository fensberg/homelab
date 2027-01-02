package repo

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// A site's mock-up is built with no way out, from what the site's release
// names and nothing else, and is taken down however it ends (#1409).
//
// An update is put over the version main has, by the site's Flux, and is not
// passed for having started: it has to be the version that runs, and to do
// what it is for. Then the same update that cannot start has to be refused, for
// that and for nothing else, or the green of a mock-up says nothing. Then it is
// taken back, as a revert would take it, and the site's version has to work.
//
// The network goes through the same steps, given as a converge gives it and not
// by Flux, and its agents started again each time. So does Talos, given as the
// roll gives it: one machine after another, the workers first. And so does
// Kubernetes, by the one command that moves it on every machine.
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
	variant, _ := repository(t).LocalIn(t, "modules/infrastructure/machine-image", "image_variant").Expr.Value(nil)
	platform, _, _ := strings.Cut(variant.AsString(), "-")
	talos := pinned(t, deliveries.TalosVersion)
	installer := deliveries.InstallerImage(platform, zone) + ":" + talos
	kubernetes := pinned(t, deliveries.KubernetesVersion)

	// What the cluster's list comes to, as kubectl hands it over. Before the
	// update cert-manager is at a version of this test's, so there is a move.
	const main = "v0.0.1"
	// An image an operator is told of, for pods it makes itself.
	operators := "quay.io/jetstack/told-of:v1@sha256:" + hash
	const helpers = "docker.io/jetstack/told-of-helpers:v1"
	theList := func(side, version string) string {
		var out strings.Builder
		for _, object := range [][2]string{
			{kindHelmRelease, "cert-manager"}, {kindHelmRelease, "kube-prometheus-stack"},
			{deliveries.DefinitionKind, "httproutes.gateway.networking.k8s.io"}, {capacity.KindPriorityClass, "critical"}, {deliveries.AdmissionPolicyKind, "uncounted-pods"}, {"MutatingAdmissionPolicy", "volume-helpers-are-counted"},
			{"Namespace", "openebs"},
		} {
			_, docs := fluxObject(t, object[0], object[1])
			for _, doc := range docs {
				spec, _ := doc.(map[string]any)["spec"].(map[string]any)
				if object[1] == "cert-manager" && spec["chart"] != nil && version != "" {
					spec["chart"].(map[string]any)["spec"].(map[string]any)["version"] = version
				}
				line, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				out.Write(append(line, '\n'))
			}
		}
		into := filepath.Join(t.TempDir(), side+".json")
		if err := os.WriteFile(into, []byte(out.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return into
	}
	before, after := theList("before", main), theList("after", "")
	var moved string
	_, docs := fluxObject(t, kindHelmRelease, "cert-manager")
	for _, doc := range docs {
		spec, _ := doc.(map[string]any)["spec"].(map[string]any)
		for _, version := range scalarsAt(spec["chart"], "version") {
			moved = version
		}
	}

	network := pinned(t, cniVersion)
	// The release's talosctl is fetched, and is the stand-in of the others here.
	const theRelease = "#!/bin/bash\nOF_THE_RELEASE=yes exec talosctl \"$@\""
	ofTalosctl := fmt.Sprintf("%x", sha256.Sum256([]byte(theRelease)))
	refusedOnce := filepath.Join(t.TempDir(), "refused")

	for name, c := range map[string]struct {
		downloaded string // what the image's address answers with
		instead    string // what kubectl and talosctl do in place of what they do below
		pulls      string // the images a machine can pull, as a pattern
		built      bool   // machines were made, so they have to go
		refused    string // what it says when it fails; empty, it passes
		updates    string // the charts it is told to try
	}{
		"it comes up":                           {image, "", "*/pause:3.1[0-9]*", true, "", "cert-manager"},
		"another image than was ordered":        {"another", "", "*", false, "did NOT match", "cert-manager"},
		"what it runs never gets ready":         {image, `case "$*" in "wait pods"*) echo "timed out waiting" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "timed out waiting", "cert-manager"},
		"its machines reach the internet":       {image, "", "*", true, "reached the internet", "cert-manager"},
		"its machines cannot pull anything":     {image, "", "none", true, "could not pull", "cert-manager"},
		"the update does not start":             {image, `case "$*" in *"wait helmrelease/"*) [ "$(cat "$runs")" = ` + main + ` ] || { echo "the update is not ready" >&2; exit 1; } ;; esac`, "*/pause:3.1[0-9]*", true, "the update is not ready", "cert-manager"},
		"the update never takes over":           {image, `case "$*" in *"get helmrelease/"*) echo ` + main + ` >"$runs" ;; esac`, "*/pause:3.1[0-9]*", true, "is what was asked for", "cert-manager"},
		"the update gives no certificate":       {image, `case "$*" in *"asked-after wait"*) echo "no certificate" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "no certificate", "cert-manager"},
		"the update cannot be taken back":       {image, `case "$*" in *"asked-back wait"*) echo "no certificate" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "and CANNOT BE TAKEN BACK", "cert-manager"},
		"a broken one is called ready":          {image, `case "$*" in *"condition=Ready=false"*) echo "timed out waiting" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "a version of cert-manager that cannot start was not refused", "cert-manager"},
		"a broken one fails for another reason": {image, `case "$*" in *"get pods -o"*) echo "CrashLoopBackOff"; exit ;; esac`, "*/pause:3.1[0-9]*", true, "so it was refused for something else", "cert-manager"},
		"the update renews no certificate":      {image, `case "$*" in *"asked-before wait secret"*) echo "not renewed" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "not renewed", "cert-manager"},
		"the network comes up":                  {image, "", "*/pause:3.1[0-9]*", true, "", "cilium"},
		"the network never takes over":          {image, `case "$*" in *"rollout status deployment.apps/cilium-operator"*) echo "still the old one" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "cilium as the site runs it does not work", "cilium"},
		"a broken network is called ready":      {image, `case "$*" in *"--timeout=2m") exit 0 ;; esac`, "*/pause:3.1[0-9]*", true, "a version of cilium that cannot start was not refused", "cilium"},
		"the network cannot be taken back":      {image, `case "$*" in "apply -f "*/cilium.before.told) [ ! -f "$runs.back" ] || { echo "not that one" >&2; exit 1; } ;; esac`, "*/pause:3.1[0-9]*", true, "cilium works at " + network + " and CANNOT BE TAKEN BACK", "cilium"},
		"Talos comes up":                        {image, "", "*/pause:3.1[0-9]*", true, "", "talos"},
		"a machine keeps the Talos it had":      {image, `case "$*" in "get nodes -o jsonpath"*) printf '%s\n' "Talos (` + talos + `)" "Talos (v0.0.1)"; exit ;; esac`, "*/pause:3.1[0-9]*", true, "not every machine runs Talos " + talos, "talos"},
		"Talos does not call itself well":       {image, `case "$*" in *" health "*) echo "etcd is not healthy" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "talos as the site runs it does not work", "talos"},
		"a broken Talos is taken":               {image, `case "$*" in *-that-is-not-there*) exit ;; esac`, "*/pause:3.1[0-9]*", true, "a version of talos that cannot start was not refused", "talos"},
		"a broken Talos fails otherwise":        {image, `case "$*" in *-that-is-not-there*) echo "no such machine"; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "so it was refused for something else", "talos"},
		"Talos cannot be taken back":            {image, `case "$*" in *-that-is-not-there*) touch "` + refusedOnce + `" ;; *" upgrade "*) [ ! -f "` + refusedOnce + `" ] || { echo "not that one" >&2; exit 1; } ;; esac`, "*/pause:3.1[0-9]*", true, "talos works at " + talos + " and CANNOT BE TAKEN BACK", "talos"},
		"Kubernetes comes up":                   {image, "", "*/pause:3.1[0-9]*", true, "", "kubernetes"},
		"a machine keeps its Kubernetes":        {image, `case "$*" in *kubeletVersion*) printf '%s\n' "kubelet:v` + kubernetes + `" "kubelet:v0.0.1"; exit ;; esac`, "*/pause:3.1[0-9]*", true, "not everything runs Kubernetes " + kubernetes, "kubernetes"},
		"a control plane keeps its":             {image, `case "$*" in *tier=control-plane*) echo registry.k8s.io/kube-scheduler:v0.0.1; exit ;; esac`, "*/pause:3.1[0-9]*", true, "not everything runs Kubernetes " + kubernetes, "kubernetes"},
		"Kubernetes replaces no pod":            {image, `case "$*" in *"rollout status deployment/coredns"*) echo "no new pod" >&2; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "kubernetes as the site runs it does not work", "kubernetes"},
		"a broken Kubernetes is taken":          {image, `case "$*" in *-that-is-not-there*) exit ;; esac`, "*/pause:3.1[0-9]*", true, "a version of kubernetes that cannot start was not refused", "kubernetes"},
		"a broken Kubernetes fails otherwise":   {image, `case "$*" in *-that-is-not-there*) echo "no such machine"; exit 1 ;; esac`, "*/pause:3.1[0-9]*", true, "so it was refused for something else", "kubernetes"},
		"Kubernetes cannot be taken back":       {image, `case "$*" in *-that-is-not-there*) touch "` + refusedOnce + `.kubernetes" ;; *" upgrade-k8s "*) [ ! -f "` + refusedOnce + `.kubernetes" ] || { echo "not that one" >&2; exit 1; } ;; esac`, "*/pause:3.1[0-9]*", true, "kubernetes works at " + kubernetes + " and CANNOT BE TAKEN BACK", "kubernetes"},
		"a download breaks off once":            {image, `case "$*" in "image cache-create"*) [ -f "` + refusedOnce + `.half" ] || arrives=half; touch "` + refusedOnce + `.half" ;; esac`, "*/pause:3.1[0-9]*", true, "", "cert-manager"},
		"a download breaks off every time":      {image, `arrives=half`, "*", false, "did not arrive whole, twice: sha256-" + hash, "cert-manager"},
		// The list this test hands over has no other chart, and says so.
		"every chart with a test is tried": {image, "", "*", false, "the cluster's list has no chart traefik", ""},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			logged := func(program string) string { return "echo \"" + program + " $*\" >>" + calls + "\n" }
			root := repository(t)
			path := fakeTools(t, map[string]string{
				"git": logged("git") + `[ "$1" != archive ] || exec tar -c "${@:3}"
file="$PWD/${2#*:}"
case "$file" in
*disk-images.json) sed -E 's/"[0-9a-f]{64}"/"` + hash + `"/' "$file" ;;
*deliveries.lock) sed -E '/^# .fetch: talosctl /,/^# .end/ s/sha256:.*/sha256:` + ofTalosctl + `/' "$file" ;;
*) cat "$file" ;;
esac`,
				"curl": logged("curl") + `case "$*" in *talosctl*) said='` + theRelease + `' ;; *) said='` + c.downloaded + `' ;; esac
while [ "$1" != -o ]; do shift; done; printf %s "$said" >"$2"`,
				"apt-get":  logged("apt-get"),
				"qemu-img": logged("qemu-img"),
				"sudo":     `exec "$@"`,
				"free":     "",
				"python3":  logged("python3") + "exec /bin/sleep 2",
				"sleep":    "",
				"cilium": logged("cilium") + `case "$*" in
*--print-image-artifacts) echo quay.io/cilium/of-its-check:v1 ;;
*"encryption status"*) echo '{"total-node-count": 3, "enc-wireguard-node-count": 3}' ;;
*) echo "All $(grep -oE -e "--test |--conn-disrupt-test-setup" <<<"$*" | wc -l) tests (1 actions) successful" ;;
esac`,
				"helm": logged("helm") + `case "$1" in
pull) while [ "$1" != --version ]; do shift; done; touch "$4/cert-manager-$2.tgz" ;;
template) echo "image: \"quay.io/jetstack/of-$(basename "$3" .tgz)\""
	echo "            - --reloader=` + operators + `"
	echo '          value: "` + helpers + `"'; echo '          value: "http://10.0.0.1:8080"' ;;
esac`,
				"kubectl": logged("kubectl") + `runs=` + calls + `.runs
` + ofTalos(talos, platform) + `
case "$*" in
*kubeletVersion*) printf 'kubelet:v` + kubernetes + `\n%.0s' 1 2 3 ;;
*tier=control-plane*) echo registry.k8s.io/kube-apiserver:v` + kubernetes + ` ;;
"get pods"*) echo "what its pods are doing" ;;
# A machine with no way out needs its time to say that an image is not there.
*"get pods -o"*) if [ -f "$runs.looked" ]; then said=ImagePullBackOff; else touch "$runs.looked"; said=ContainerCreating; fi ;;
"kustomize "*/network-gone) cat "$2/kustomization.yaml" ;;
"kustomize "*) echo 'at: ${ETCD_ENDPOINTS}, says: $labels' ;;
"apply -f -") cat >/dev/null ;;
"get mutatingadmissionpolicies"*) echo '{"items": [{"kind": "MutatingAdmissionPolicy", "metadata": {"name": "volume-helpers-are-counted"}},
	{"kind": "MutatingAdmissionPolicyBinding", "metadata": {"name": "volume-helpers-are-counted"}}]}' ;;
"get -f "*) printf '%s\n' namespace/cilium-secrets daemonset.apps/cilium daemonset.apps/cilium-envoy deployment.apps/cilium-operator ;;
*"rollout status daemonset/cilium --timeout="*) [ ! -f "$runs" ] || [ "$(cat "$runs")" != broken ] || refused=1 ;;
"apply -f "*/cilium.*.told) told="${3%.told}"; echo "${told##*.}" >"$runs"; echo "${told##*.}" >>` + calls + `.put
	[ "${told##*.}" != after ] || touch "$runs.back"
	[ "${told##*.}" != broken ] || cp "$3" ` + calls + `.broken ;;
*--local*/before.yaml*) cat ` + before + ` ;;
*--local*/after.yaml*) cat "$4" >>` + calls + `.filled; cat ` + after + ` ;;
"apply -f "*/admission.json | "apply -f "*/namespaces.json) cp "$3" ` + calls + `."$(basename "$3")" ;;
"apply -f "*.told) jq -r 'select(.kind == "HelmRelease").spec.chart.spec.version' "$3" >"$runs"
	jq -r 'select(.kind == "HelmRepository").spec.url' "$3" >>` + calls + `.from
	jq -c 'select(.kind == "HelmRelease").spec | [.chart.spec.version, [.postRenderers[]?.kustomize.images[] | "\(.name) \(.newName)"]]' "$3" >>` + calls + `.put ;;
esac
` + c.instead + `
[ -z "${refused:-}" ] || exit 1
[ -z "${said:-}" ] || echo "$said"
case "$*" in *"get helmrelease/"*) cat "$runs" ;; esac`,
				"talosctl": logged("talosctl") + `[ -z "${OF_THE_RELEASE:-}" ] || echo "$1 $2" >>` + calls + ".release\n" + c.instead + "\n" + ofTalos(talos, platform) + `case "$*" in
*" upgrade-k8s "*-that-is-not-there*) echo "failed pre-pulling images: not found" >&2; exit 1 ;;
*" upgrade-k8s "*) echo "$2 ${*:6}" >>` + calls + `.put ;;
*" upgrade "*-that-is-not-there*) echo "error pulling upgrade image: not found" >&2; exit 1 ;;
*" upgrade "*) echo "$2 $7" >>` + calls + `.put ;;
"image k8s-bundle"*) echo registry.k8s.io/pause:3.10.2; echo ghcr.io/siderolabs/kubelet:v1 ;;
"image cache-create"*) cat >` + calls + `.images
	kept="$(sed -E 's/.*--image-cache-path ([^ ]+).*/\1/' <<<"$*")"; blobs="$kept/blob"
	[ ! -e "$kept" ] || { echo "image cache path $kept already exists, use --force to remove and use the path" >&2; exit 1; }
	mkdir -p "$blobs"
	printf %s "${arrives:-` + image + `}" >"$blobs/sha256-` + hash + `" ;;
"cluster create"*) state="$(sed -E 's/.*--state ([^ ]+).*/\1/' <<<"$*")/mock-up"; mkdir -p "$state"; echo "what the machine said last" >"$state/mock-up-worker-1.log"; touch "$(sed -E 's/.*--talosconfig ([^ ]+).*/\1/' <<<"$*")" ;;
*" kubeconfig "*) touch "${!#}" ;;
*"image pull"*) case "${!#}" in ` + c.pulls + `) ;; *) echo "could not pull ${!#}" >&2; exit 1 ;; esac ;;
esac`,
			})
			stdout, stderr, err := root.Invoke(parsed.Run{Env: []string{"PATH=" + path, "SITE=site0", "UPDATES=" + c.updates}}, "bash", "scripts/tasks/mock-up.sh")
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
			for _, want := range []string{"qemu-system-x86", "qemu-utils", "ovmf", "gettext-base"} {
				if !slices.Contains(strings.Fields(asked[installed]), want) {
					t.Errorf("%s was not installed, and the machines need it: %s", want, asked[installed])
				}
			}
			// Another Talos's own makes other machines, and asks for other images.
			theirs, _ := os.ReadFile(calls + ".release")
			for _, want := range []string{"image k8s-bundle", "cluster create"} {
				if c.built && !strings.Contains(string(theirs), want+"\n") {
					t.Errorf("the release's own talosctl was not asked for %q, but for:\n%s", want, theirs)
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
			if classes, flux := applied("/priorities.json"), applied("/flux.yaml"); classes < 0 || flux < classes {
				t.Errorf("the priorities were applied at call %d and Flux at call %d, want the priorities first:\n%s", classes, flux, body)
			}
			// The overlay's image never finishes starting without the overlay's key.
			if fetched := at("curl "); fetched < 0 || !strings.Contains(asked[fetched], "/"+zone+"/") {
				t.Errorf("the machines are not made from the image without the overlay (%s):\n%s", zone, body)
			}
			for _, want := range []string{"--airgapped", "--extra-disks 1", "--image-cache-path", "--registry-mirror quay.io=", "--registry-mirror ghcr.io=", "--registry-mirror registry.k8s.io="} {
				if !strings.Contains(asked[create], want) {
					t.Errorf("the machines were made without %s:\n%s", want, asked[create])
				}
			}
			for i, line := range asked {
				if i > create && (strings.HasPrefix(line, "curl ") || strings.HasPrefix(line, "apt-get ") || strings.HasPrefix(line, "helm ") || strings.Contains(line, "cache-create")) {
					t.Errorf("something was fetched once the machines ran: %s", line)
				}
				if strings.HasPrefix(line, "git ") && !strings.HasPrefix(line, "git show v") && line != "git archive origin/main infrastructure "+deliveries.NetworkPath {
					t.Errorf("a file was read from somewhere other than what the site runs: %s", line)
				}
			}
			// What a site has before its charts is there before a chart that needs it.
			if site, update := applied("/site.yaml"), applied(".told"); update >= 0 && (site < 0 || update < site) {
				t.Errorf("what a site has was put on at call %d and the update at %d, want what a site has first:\n%s", site, update, body)
			}
			// The rules a site holds a pod to come with the one that fills in what
			// a pod made by a chart's own program cannot say.
			for file, kinds := range map[string][]string{"/admission.json": {"MutatingAdmissionPolicy", deliveries.AdmissionPolicyKind}, "/namespaces.json": {"Namespace"}} {
				given, _ := os.ReadFile(calls + strings.ReplaceAll(file, "/", "."))
				for _, kind := range kinds {
					if at := applied(file); at >= 0 && !strings.Contains(string(given), `"kind": "`+kind+`"`) {
						t.Errorf("no %s was put on with %s", kind, file)
					}
				}
				if at, update := applied(file), applied(".told"); update >= 0 && (at < 0 || update < at) {
					t.Errorf("%s was put on at call %d and the update at %d, want it first:\n%s", file, at, update, body)
				}
			}
			// What Flux fills in at a site is filled in here, and nothing else is.
			filled, _ := os.ReadFile(calls + ".filled")
			if got, want := string(filled), `at: ["192.0.2.10","192.0.2.11","192.0.2.12"], says: $labels`+"\n"; got != want {
				t.Errorf("the list was filled in as %q, want %q", got, want)
			}
			// The kinds the list brings for no chart, before the chart that needs them.
			if kinds, update := applied("/kinds.json"), applied(".told"); update >= 0 && (kinds < 0 || update < kinds) {
				t.Errorf("the kinds of the cluster's list were applied at call %d and the update at %d, want the kinds first:\n%s", kinds, update, body)
			}
			// Nothing new runs before the machines are seen to have no way out.
			moves := "was moved from " + main + " to v1"
			if c.updates == "cilium" {
				moves = "cilium " + network + " works. It is what the site runs, so NOTHING WAS MOVED"
			}
			if c.updates == "talos" {
				moves = "talos " + talos + " works. It is what the site runs, so NOTHING WAS MOVED"
			}
			if c.updates == "kubernetes" {
				moves = "kubernetes " + kubernetes + " works. It is what the site runs, so NOTHING WAS MOVED"
			}
			if c.refused == "" && !strings.Contains(said, moves) {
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
			// Each step over the one before it, and only the broken one is broken.
			if c.refused == "" {
				put, _ := os.ReadFile(calls + ".put")
				ours := `["` + main + `",[]]`
				theirs := `["` + moved + `",`
				steps := strings.Fields(strings.ReplaceAll(string(put), " ", "_"))
				want := []string{ours, theirs + "[]]",
					theirs + `["quay.io/jetstack/of-cert-manager-` + moved + `_quay.io/jetstack/of-cert-manager-` + moved + `-that-is-not-there"]]`, ours}
				if c.updates == "cilium" {
					want = []string{"before", "after", "broken", "before"}
					var again int
					for _, line := range asked {
						if line == "kubectl -n kube-system rollout restart daemonset/cilium" {
							again++
						}
					}
					if again != len(want) {
						t.Errorf("the network's agents were started again %d times, want it each of the %d times it was given:\n%s", again, len(want), body)
					}
					// Each image it would run is gone from it, and from nothing else.
					broken, _ := os.ReadFile(calls + ".broken")
					for _, image := range []string{"quay.io/cilium/cilium", "quay.io/cilium/cilium-envoy", "quay.io/cilium/operator-generic"} {
						if !strings.Contains(string(broken), `"newName": "`+image+`-that-is-not-there"`) {
							t.Errorf("the broken network has an image left that is there, %s:\n%s", image, broken)
						}
					}
				}
				if c.updates == "talos" {
					// The machines were made at the site's, and no other than the
					// first is given one that cannot start.
					want = nil
					for range []string{"after", "back"} {
						for _, machine := range []string{"10.5.0.3", "10.5.0.4", "10.5.0.2"} {
							want = append(want, machine+"_"+installer)
						}
					}
					steps = strings.Split(strings.TrimSpace(strings.ReplaceAll(string(put), " ", "_")), "\n")
				}
				if c.updates == "kubernetes" {
					// Made at the site's, moved, and taken back: all machines at once.
					want = []string{"10.5.0.2_--to=" + kubernetes, "10.5.0.2_--to=" + kubernetes}
				}
				if !slices.Equal(steps, want) {
					t.Errorf("put on, one after another:\n%s\nwant\n%s", strings.Join(steps, "\n"), strings.Join(want, "\n"))
				}
			}
			images, _ := os.ReadFile(calls + ".images")
			ofIt := []string{"quay.io/jetstack/of-cert-manager-" + main, "quay.io/jetstack/of-cert-manager-v1", operators, helpers}
			if c.updates == "cilium" {
				ofIt = []string{"quay.io/cilium/operator-generic:", "quay.io/cilium/of-its-check:v1"}
			}
			if c.updates == "talos" {
				ofIt = []string{installer, "quay.io/cilium/of-its-check:v1"}
			}
			if c.updates == "kubernetes" {
				ofIt = []string{"registry.k8s.io/pause:"}
			}
			for _, want := range append(ofIt, "quay.io/cilium/cilium:", "ghcr.io/fluxcd/source-controller@sha256:", "ghcr.io/siderolabs/kubelet:") {
				if !strings.Contains(string(images), want) {
					t.Errorf("%s was not fetched, and a machine with no way out cannot fetch it:\n%s", want, images)
				}
			}
		})
	}
}

// The cluster's list is the only list of charts. What is beside it is how to
// tell that one works, and one that is of no chart a site runs was left behind.
func TestEveryTestOfAChartIsOfOneASiteRuns(t *testing.T) {
	light(t)
	tests := 0
	for _, rel := range repository(t).Files(t) {
		if chart, is := strings.CutPrefix(rel, "scripts/tasks/mock-up/works/"); is {
			tests++
			if strings.TrimSuffix(chart, ".sh") == strings.TrimSuffix(path.Base(deliveries.NetworkPath), ".yaml") {
				continue // A converge gives a site this one, and Flux does not.
			}
			if chart == "talos.sh" || chart == "kubernetes.sh" {
				continue // No chart: it is what the machines run, and Tuppr moves it.
			}
			if _, err := fluxObjectPath(t, kindHelmRelease, strings.TrimSuffix(chart, ".sh")); err != nil {
				t.Errorf("%s says how to tell that a chart works, and no site runs one of that name: %v", rel, err)
			}
		}
	}
	if tests == 0 {
		t.Error("nothing says how to tell that any chart works, so no update can be tried")
	}
}

// What a mock-up tries is what the rule says a change moves, asked of every
// change that touches where the rule looks, and answered at once for the rest.
// A change to the mock-up has every chart tried that it can try, and one to a
// chart's own test has that chart tried. What cannot be told is no "nothing to
// try": that is what lets the merge gate pass a change with no mock-up built.
func TestAMockUpTriesWhatAChangeMoves(t *testing.T) {
	light(t)
	const none = "updates=[]\nsites=[]"
	says := func(updates string) string { return "updates=" + updates + "\nsites=" + `["site0","site1"]` }
	fixture := func() *parsed.Tree {
		root := repository(t).CopyOf(t, "scripts/tasks/gate/updates-to-try.sh")
		root.Write(t, config.TemplateRel, `{"sites": {"site1": {}, "site0": {}}}`)
		root.Write(t, "scripts/tasks/mock-up/works/one.sh", "true\n")
		root.Write(t, "scripts/tasks/mock-up/works/two.sh", "true\n")
		// The rule, asked of the change's two commits by their full names.
		root.Write(t, "scripts/tasks/gate/weakening.sh", `[ "$ASK" = updates ] && [ "$BASE" = "$(git rev-parse HEAD~1)" ] && [ "$HEAD" = "$(git rev-parse HEAD)" ] || exit 1
echo "asked of the rule" >&2
printf %s "$MOVED"
exit "${ENDED:-0}"
`)
		root.Commit(t, "base")
		return root
	}
	ask := func(root *parsed.Tree, env ...string) (string, string, error) {
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + os.Getenv("PATH"),
			"GITHUB_OUTPUT=/dev/stdout", "GIT_CONFIG_GLOBAL=/dev/null"}, env...)}, "bash", "scripts/tasks/gate/updates-to-try.sh")
		return strings.TrimSpace(string(out)), string(errs), err
	}
	changed := func(files ...string) *parsed.Tree {
		root := fixture()
		for _, file := range files {
			root.Write(t, file, "changed\n")
		}
		root.Commit(t, "the change")
		return root
	}

	const rule = "policy/conftest/rules/site_updates_are_run/site_updates_are_run.rego"
	out, errs, err := repository(t).Invoke(parsed.Run{}, opaProgram, "eval", "--v1-compatible", "--format", "raw", "--data", rule, "data.rules.site_updates_are_run.trees")
	var trees []string
	if jerr := json.Unmarshal(out, &trees); err != nil || jerr != nil || len(trees) == 0 {
		t.Fatalf("where the rule looks could not be read: %v %v\n%s%s", err, jerr, out, errs)
	}
	// And the pins, one of which can be all there is of an update.
	for _, looked := range append(trees, "scripts/versions.env") {
		changes := looked
		if strings.HasSuffix(looked, "/") {
			changes += "a/b.yaml"
		}
		for moved, want := range map[string]string{`["two"]`: says(`["two"]`), "[]": none} {
			if got, errs, err := ask(changed(changes), "MOVED="+moved); err != nil || got != want || !strings.Contains(errs, "asked of the rule") {
				t.Errorf("a change in %s that moves %s said %q (%v), and was to say %q\n%s", looked, moved, got, err, want, errs)
			}
		}
	}

	if got, errs, err := ask(changed("docs/clusters/x.md"), `MOVED=["two"]`); err != nil || got != none || strings.Contains(errs, "asked of the rule") {
		t.Errorf("a change to nothing a site is given said %q (%v), and was to be answered at once\n%s", got, err, errs)
	}
	const works = "scripts/tasks/mock-up/works/"
	for _, files := range [][]string{{"scripts/tasks/mock-up.sh"}, {"scripts/tasks/mock-up/machines.yaml"}, {"scripts/tasks/mock-up.sh", works + "one.sh"}} {
		if got, errs, err := ask(changed(files...)); err != nil || got != says(`["one","two"]`) {
			t.Errorf("a change to the mock-up, in %s, said %q (%v), and was to try all it can\n%s", files, got, err, errs)
		}
	}
	if got, errs, err := ask(changed(works + "two.sh")); err != nil || got != says(`["two"]`) {
		t.Errorf("a change to one chart's test said %q (%v), and was to try that chart alone\n%s", got, err, errs)
	}
	both := changed(fluxCore+"x.yaml", works+"new.sh")
	if got, errs, err := ask(both, `MOVED=["one"]`); err != nil || got != says(`["new","one"]`) {
		t.Errorf("a change that moves a chart and brings a test said %q (%v), and was to try each once\n%s", got, err, errs)
	}

	for name, moved := range map[string][]string{"fails": {"MOVED=[]", "ENDED=1"}, "says nothing": {"MOVED="}} {
		if got, _, err := ask(changed(fluxCore+"x.yaml"), moved...); err == nil {
			t.Errorf("a rule that %s was answered %q, and was to fail", name, got)
		}
	}
	if got, _, err := ask(fixture()); err == nil {
		t.Errorf("what was before cannot be read, and that was answered %q", got)
	}
	siteless := changed(fluxCore + "x.yaml")
	siteless.Write(t, config.TemplateRel, `{"sites": {}, "organization": {}}`)
	if got, errs, err := ask(siteless, `MOVED=["one"]`); err == nil || !strings.Contains(errs, "the config declares no site") {
		t.Errorf("with no site it answered %q (%v), and was to fail saying the config declares no site\n%s", got, err, errs)
	}
}

// cert-manager works when it gives a certificate, at every step a mock-up
// takes, and after the first when it renews what was given then. The old
// certificate is taken away first: left there, it is found and passed for a
// new one.
func TestCertManagerWorksWhenItGivesACertificateAndRenewsTheOldOne(t *testing.T) {
	light(t)
	for side, renews := range map[string]bool{"before": false, "after": true, "back": true} {
		calls := filepath.Join(t.TempDir(), "calls")
		path := fakeTools(t, map[string]string{"kubectl": `echo "$*" >>` + calls + "\ncat >/dev/null\n"})
		out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path}}, "bash", "scripts/tasks/mock-up/works/cert-manager.sh", side)
		if err != nil {
			t.Fatalf("%s: %v\n%s%s", side, err, out, errs)
		}
		body, _ := os.ReadFile(calls)
		asked := strings.Split(string(body), "\n")
		at := func(start string) int {
			return slices.IndexFunc(asked, func(line string) bool { return strings.HasPrefix(line, start) })
		}
		if at("-n asked-"+side+" wait certificate/") < 0 {
			t.Errorf("%s an update it is not asked for a certificate:\n%s", side, body)
		}
		gone, back := at("-n asked-before delete secret/"), at("-n asked-before wait secret/")
		if (gone >= 0) != renews || (back > gone) != renews {
			t.Errorf("%s an update the old certificate was taken away at call %d and awaited at %d, want both, in that order = %v:\n%s", side, gone, back, renews, body)
		}
	}
}

// Traefik works when it answers for a name with that name's certificate and
// what is behind it, at every step a mock-up takes, and after the first when
// it still answers for the name it was given then. The pod asked is the one of
// the version it is at now, which is not always the youngest: another may still
// answer while it goes, and would be passed for it.
func TestTraefikWorksWhenItAnswersForANameAndStillForTheOldOne(t *testing.T) {
	light(t)
	for name, c := range map[string]struct {
		step   string
		says   string   // what comes back for a name
		asked  []string // the names it is asked for
		passes bool
	}{
		"before an update":              {"before", "coredns_build_info 1", []string{"before"}, true},
		"after it":                      {"after", "coredns_build_info 1", []string{"after", "before"}, true},
		"taken back":                    {"back", "coredns_build_info 1", []string{"back", "before"}, true},
		"an answer from somewhere else": {"before", "404 page not found", []string{"before"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			path := fakeTools(t, map[string]string{
				"openssl": "",
				"kubectl": `echo "kubectl $*" >>` + calls + `
case "$*" in
*"get replicasets"*) echo '{"items": [
	{"metadata": {"annotations": {"deployment.kubernetes.io/revision": "10"}, "labels": {"pod-template-hash": "now"}}},
	{"metadata": {"annotations": {"deployment.kubernetes.io/revision": "9"}, "labels": {"pod-template-hash": "gone"}}}]}' ;;
*"get pods -l k8s-app=kube-dns"*) echo '{"items": [{"status": {"podIP": "192.0.2.1"}}]}' ;;
*"get pods -l pod-template-hash="*) echo "pod/of-$(sed 's/.*hash=\([a-z]*\).*/\1/' <<<"$*")" ;;
*"get secret"*) echo "$5 is the certificate" | base64 ;;
"apply "*) cat >/dev/null ;;
esac`,
				"curl": `while [ "$1" != --cacert ]; do shift; done
echo "curl ${!#} trusting $(cat "$2")" >>` + calls + `
while [ "$1" != -o ]; do shift; done
echo '` + c.says + `' >"$2"`,
			})
			out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path}}, "bash", "scripts/tasks/mock-up/works/traefik.sh", c.step)
			if (err == nil) != c.passes {
				t.Errorf("it passed = %v, want %v: %v\n%s%s", err == nil, c.passes, err, out, errs)
			}
			body, _ := os.ReadFile(calls)
			var asked, want []string
			for _, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(line, "curl ") {
					asked = append(asked, line)
				}
				if strings.Contains(line, "port-forward") && !strings.Contains(line, "pod/of-now") {
					t.Errorf("the pod asked is not of the version it is at now: %s", line)
				}
			}
			for _, step := range c.asked {
				want = append(want, "curl https://"+step+".example.com:8443/metrics trusting asked-"+step+" is the certificate")
			}
			if !slices.Equal(asked, want) {
				t.Errorf("it was asked\n%s\nwant\n%s", strings.Join(asked, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// The monitoring works when Grafana shows what a rule and a target written the
// way ours are come to, at every step a mock-up takes, and after the first when
// those of the first still do. Its operator replaces Prometheus after Helm has
// finished, so that is waited for, and only what was made since the step began
// counts: what the version before made is still on the disk.
func TestTheMonitoringWorksWhenGrafanaShowsWhatOurRulesComeTo(t *testing.T) {
	light(t)
	const shown = `{"data": {"result": [{"value": [1, "1"]}]}}`
	for name, c := range map[string]struct {
		step  string
		shows string
		asked []string // whose rule and target it is asked for
		says  string   // what it says when it fails
	}{
		"before an update":        {"before", shown, []string{"before"}, ""},
		"after it":                {"after", shown, []string{"after", "before"}, ""},
		"taken back":              {"back", shown, []string{"back", "before"}, ""},
		"nothing comes of them":   {"before", `{"data": {"result": []}}`, []string{"before"}, "Grafana does not show"},
		"Grafana does not answer": {"before", "", []string{"before"}, "Its last answer: none"},
		"its operator makes none": {"before", "why not", nil, "the operator makes no prometheus: why not"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			path := fakeTools(t, map[string]string{
				"date":  "echo 100",
				"sleep": "",
				"kubectl": `echo "$*" >>` + calls + `
case "$1 $3" in "apply "*) cat >/dev/null ;; "get "* | *" get") echo '` + c.shows + `' ;; *" wait") [ '` + c.shows + `' != "why not" ] ;; esac`,
			})
			out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path}}, "bash", "scripts/tasks/mock-up/works/kube-prometheus-stack.sh", c.step)
			if passes := c.says == ""; (err == nil) != passes || !strings.Contains(string(errs), c.says) {
				t.Errorf("it passed = %v, want %v, saying %q: %v\n%s%s", err == nil, passes, c.says, err, out, errs)
			}
			body, _ := os.ReadFile(calls)
			var asked, want, awaited []string
			for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
				_, query, isQuery := strings.Cut(line, "?query=")
				if !isQuery {
					if len(asked) == 0 && !strings.HasPrefix(line, "apply") {
						awaited = append(awaited, line)
					}
					continue
				}
				query, err := url.QueryUnescape(query)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Contains(asked, query) {
					asked = append(asked, query)
				}
			}
			for _, step := range c.asked {
				want = append(want, "asked:"+step+" == 1 and timestamp(asked:"+step+") > 100")
			}
			if !slices.Equal(asked, want) {
				t.Errorf("it was asked\n%s\nwant\n%s", strings.Join(asked, "\n"), strings.Join(want, "\n"))
			}
			if c.asked == nil {
				return
			}
			for _, one := range []string{"prometheus", "alertmanager"} {
				for _, wait := range []string{
					"-n monitoring wait " + one + "/kube-prometheus-stack-" + one + " --for=condition=Reconciled",
					"-n monitoring rollout status statefulset/" + one + "-kube-prometheus-stack-" + one,
				} {
					if !slices.ContainsFunc(awaited, func(line string) bool { return strings.HasPrefix(line, wait) }) {
						t.Errorf("it was asked before this was waited for: %s\n%s", wait, body)
					}
				}
			}
		})
	}
}

// OpenEBS works when it gives a disk where our settings put it, that a program
// which is not root can write on, and takes away the one the version before it
// gave.
func TestOpenEBSWorksWhenItGivesADiskAndTakesTheOldOneAway(t *testing.T) {
	light(t)
	for name, c := range map[string]struct {
		step    string
		at      string // where the disk is
		earlier string // the step whose disk is there still
		says    string // what it says when it fails
	}{
		"before an update":      {"before", "/var/mnt/storage/pvc-1", "", ""},
		"after it":              {"after", "/var/mnt/storage/pvc-1", "before", ""},
		"taken back":            {"back", "/var/mnt/storage/pvc-1", "after", ""},
		"a disk somewhere else": {"before", "/var/openebs/local/pvc-1", "", "our settings put it under"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			path := fakeTools(t, map[string]string{"kubectl": `echo "$*" >>` + calls + `
case "$*" in
*"apply -f -"*) cat >>` + calls + `.asked ;;
*"get deployment"*) echo the-image ;;
*"get persistentvolumeclaims -o name") printf 'persistentvolumeclaim/%s\n' ` + c.earlier + ` ` + c.step + ` ;;
*"get persistentvolumeclaims "*) echo "disk-of-$5" ;;
"get persistentvolume "*) echo ` + c.at + ` ;;
esac`})
			out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + path}}, "bash", "scripts/tasks/mock-up/works/openebs.sh", c.step)
			if passes := c.says == ""; (err == nil) != passes || !strings.Contains(string(errs), c.says) {
				t.Errorf("it passed = %v, want %v, saying %q: %v\n%s%s", err == nil, passes, c.says, err, out, errs)
			}
			body, _ := os.ReadFile(calls)
			has := func(start string) bool {
				return slices.ContainsFunc(strings.Split(string(body), "\n"), func(line string) bool { return strings.HasPrefix(line, start) })
			}
			if !has("-n asked-disks wait pod/" + c.step + " --for=jsonpath={.status.phase}=Succeeded") {
				t.Errorf("nothing was written on the disk it gave:\n%s", body)
			}
			taken := has("-n asked-disks delete pod/"+c.earlier+" persistentvolumeclaim/"+c.earlier) && has("wait persistentvolume/disk-of-"+c.earlier+" --for=delete")
			if taken != (c.earlier != "") {
				t.Errorf("the disk of the step before was taken away and seen gone = %v, want %v:\n%s", taken, c.earlier != "", body)
			}
			asked, _ := os.ReadFile(calls + ".asked")
			for _, want := range []string{"storageClassName: openebs-hostpath", "runAsNonRoot: true", "image: the-image"} {
				if !strings.Contains(string(asked), want) {
					t.Errorf("it was not asked with %s:\n%s", want, asked)
				}
			}
		})
	}
}

// Cilium works when its own check of a cluster says so, of what a site uses:
// at every step, and after an update with what was opened before it open still. The
// check leaves out what it does not know and passes, so how many it ran counts,
// and it only looks for the encryption that Cilium says there is.
func TestCiliumWorksWhenItsOwnCheckSaysSoOfWhatASiteUses(t *testing.T) {
	light(t)
	const all, encrypted = "All %d tests (9 actions) successful", `{"total-node-count": 3, "enc-wireguard-node-count": 3}`
	for name, c := range map[string]struct {
		step, passed, encrypts string
		opened, held           bool   // connections for the update, and those from before it
		says                   string // what it says when it fails
	}{
		"before an update":     {"before", all, encrypted, true, false, ""},
		"after it":             {"after", all, encrypted, false, true, ""},
		"taken back":           {"back", all, encrypted, false, false, ""},
		"it left one out":      {"after", "All 3 tests (9 actions) successful, %d", encrypted, false, true, "did not run the 5 tests"},
		"one failed":           {"before", "1/%d tests failed", encrypted, false, false, "did not run the 4 tests"},
		"nothing is encrypted": {"before", all, `{"total-node-count": 3, "enc-disabled-node-count": 3}`, false, false, "does not encrypt"},
		"one machine does not": {"before", all, `{"total-node-count": 3, "enc-disabled-node-count": 1, "enc-wireguard-node-count": 2}`, false, false, "does not encrypt"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			_, rule := fluxObject(t, "MutatingAdmissionPolicy", "volume-helpers-are-counted")
			list, err := json.Marshal(map[string]any{"items": rule})
			if err != nil {
				t.Fatal(err)
			}
			tools := fakeTools(t, map[string]string{
				"cilium": `echo "$*" >>` + calls + `
case "$*" in
"encryption status"*) echo '` + c.encrypts + `' ;;
*--conn-disrupt-test-setup) echo "All 1 tests (0 actions) successful" ;;
*) echo "[cilium-test-1] Skipping test [a-test-of-something-else] [1/99]"; printf '` + c.passed + `\n' "$(grep -o -e "--test " <<<"$*" | wc -l)" ;;
esac`,
				"kubectl": `case "$1" in get) echo '` + string(list) + `' ;; apply) cat >` + calls + `.applied ;; esac`,
			})
			out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + tools}}, "bash", "scripts/tasks/mock-up/works/cilium.sh", c.step)
			if passes := c.says == ""; (err == nil) != passes || !strings.Contains(string(errs), c.says) {
				t.Errorf("it passed = %v, want %v, saying %q: %v\n%s%s", err == nil, passes, c.says, err, out, errs)
			}
			if strings.Contains(string(errs), "Skipping test") {
				t.Errorf("each test nobody asked for is named as left out, and hides what was asked:\n%s", errs)
			}
			body, _ := os.ReadFile(calls)
			if opened := strings.Contains(string(body), "--conn-disrupt-test-setup"); opened != c.opened {
				t.Errorf("connections were opened for the update = %v, want %v:\n%s", opened, c.opened, body)
			}
			if held := strings.Contains(string(body), "^no-interrupted-connections/"); held != c.held {
				t.Errorf("it asked whether connections of before the update are open = %v, want %v:\n%s", held, c.held, body)
			}
			// What fills in for its pods is for them alone, and there before them.
			applied, _ := os.ReadFile(calls + ".applied")
			if filled := strings.Contains(string(applied), `request.namespace.startsWith(\"cilium-test\")`) && strings.Contains(string(applied), `"name": "batch"`) &&
				!strings.Contains(string(applied), "volume-helpers-are-counted"); !filled {
				t.Errorf("no rule of a site's for what a pod does not say is there for the check's pods, and theirs alone, at step %s:\n%s", c.step, applied)
			}
		})
	}
}

// ofTalos is what the stand-ins of kubectl and talosctl say of three machines
// that run Talos and are well.
func ofTalos(version, platform string) string {
	return `case "$*" in
"get nodes -o json") echo '{"items": [
	{"metadata": {"labels": {"node-role.kubernetes.io/control-plane": ""}}, "status": {"addresses": [{"type": "Hostname", "address": "one"}, {"type": "InternalIP", "address": "10.5.0.2"}]}},
	{"metadata": {"labels": {}}, "status": {"addresses": [{"type": "InternalIP", "address": "10.5.0.3"}]}},
	{"metadata": {"labels": {}}, "status": {"addresses": [{"type": "InternalIP", "address": "10.5.0.4"}]}}]}' ;;
"get nodes -o jsonpath"*osImage*) printf 'Talos (` + version + `)\n%.0s' 1 2 3 ;;
*"get volumestatus"*) for machine in 10.5.0.2 10.5.0.3 10.5.0.4; do
	echo '{"node": "'$machine'", "metadata": {"id": "EPHEMERAL"}, "spec": {"phase": "ready"}}'
	[ $machine = 10.5.0.2 ] || echo '{"node": "'$machine'", "metadata": {"id": "u-storage"}, "spec": {"phase": "ready"}}'
done ;;
*"read /proc/cmdline") echo "console=ttyS0 talos.platform=` + platform + ` slab_nomerge" ;;
esac
`
}

// Talos works when its own check of a cluster says so, of the machines there
// are, and every volume is there, a worker's of its data among them. Then it is
// still what it was built as, its pods run, and the network's own check passes.
func TestTalosWorksWhenItsOwnCheckSaysSoAndItsMachinesAreWhatTheyWere(t *testing.T) {
	light(t)
	for name, c := range map[string]struct {
		platform string
		instead  string // what talosctl does in place of what well machines say
		says     string // what it says when it fails
	}{
		"it works":                           {"nocloud", "", ""},
		"it does not call itself well":       {"nocloud", `case "$*" in *" health "*) echo "etcd is not healthy" >&2; exit 1 ;; esac`, "etcd is not healthy"},
		"a volume failed":                    {"nocloud", `case "$*" in *volumestatus*) echo '{"node": "10.5.0.2", "metadata": {"id": "STATE"}, "spec": {"phase": "failed"}}' ;; esac`, "10.5.0.2 STATE failed"},
		"a worker has no disk for its data":  {"nocloud", `case "$*" in *volumestatus*) for id in 3 4; do echo '{"node": "10.5.0.'$id'", "metadata": {"id": "u-storage"}, "spec": {"phase": "'$([ $id = 3 ] && echo ready || echo missing)'"}}'; done; exit ;; esac`, "a volume of a machine is not there"},
		"its installer was for another kind": {"metal", "", "was built as nocloud, and Talos started on it as something else"},
		"the network does not work on it":    {"nocloud", "", "did not run the 4 tests"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			_, rule := fluxObject(t, "MutatingAdmissionPolicy", "volume-helpers-are-counted")
			list, err := json.Marshal(map[string]any{"items": rule})
			if err != nil {
				t.Fatal(err)
			}
			ran := 4
			if strings.HasPrefix(name, "the network") {
				ran = 3
			}
			tools := fakeTools(t, map[string]string{
				"talosctl": `echo "talosctl $*" >>` + calls + "\n" + c.instead + "\n" + ofTalos("v1", c.platform),
				"kubectl": `echo "kubectl $*" >>` + calls + "\n" + ofTalos("v1", c.platform) + `
case "$1 $2" in "get mutating"*) echo '` + string(list) + `' ;; "apply -f") cat >/dev/null ;; esac`,
				"cilium": `echo "cilium $*" >>` + calls + `
case "$*" in
"encryption status"*) echo '{"total-node-count": 3, "enc-wireguard-node-count": 3}' ;;
*) echo "All ` + fmt.Sprint(ran) + ` tests (9 actions) successful" ;;
esac`,
			})
			out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + tools}}, "bash", "scripts/tasks/mock-up/works/talos.sh", "after")
			if passes := c.says == ""; (err == nil) != passes || !strings.Contains(string(errs), c.says) {
				t.Errorf("it passed = %v, want %v, saying %q: %v\n%s%s", err == nil, passes, c.says, err, out, errs)
			}
			if c.says != "" {
				return
			}
			body, _ := os.ReadFile(calls)
			for _, want := range []string{
				"talosctl --endpoints 10.5.0.2 --nodes 10.5.0.2 health --control-plane-nodes 10.5.0.2 --worker-nodes 10.5.0.3,10.5.0.4 ",
				"talosctl --endpoints 10.5.0.2 --nodes 10.5.0.3 read /proc/cmdline",
				"talosctl --endpoints 10.5.0.2 --nodes 10.5.0.4 read /proc/cmdline",
				"kubectl wait pods --all --all-namespaces --field-selector=status.phase!=Succeeded,metadata.namespace!=cilium-test-1,metadata.namespace!=cilium-test-ccnp1,metadata.namespace!=cilium-test-ccnp2 --for=condition=Ready",
				"cilium connectivity test ",
			} {
				if !strings.Contains(string(body), want) {
					t.Errorf("it was not asked %q:\n%s", want, body)
				}
			}
			if strings.Contains(string(body), "no-interrupted-connections") {
				t.Errorf("every machine has started again, and it was asked whether a connection is open still:\n%s", body)
			}
		})
	}
}

// Kubernetes works when Talos calls the cluster well, and when pods that are to
// be replaced are: those that ran before go on running without it.
func TestKubernetesWorksWhenItReplacesAPodAndTalosCallsItWell(t *testing.T) {
	light(t)
	for name, c := range map[string]struct{ instead, says string }{
		"it works":                    {"", ""},
		"it is not called well":       {`case "$*" in *" health "*) echo "etcd is not healthy" >&2; exit 1 ;; esac`, "etcd is not healthy"},
		"it replaces no pod":          {`case "$*" in *"rollout status deployment/coredns"*) echo "no new pod" >&2; exit 1 ;; esac`, "no new pod"},
		"a pod does not run any more": {`case "$*" in "wait pods"*) echo "timed out waiting" >&2; exit 1 ;; esac`, "timed out waiting"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			program := func(name string) string {
				return `echo "` + name + ` $*" >>` + calls + "\n" + c.instead + "\n" + ofTalos("v1", "nocloud")
			}
			tools := fakeTools(t, map[string]string{"talosctl": program("talosctl"), "kubectl": program("kubectl")})
			out, errs, err := repository(t).Invoke(parsed.Run{Env: []string{"PATH=" + tools}}, "bash", "scripts/tasks/mock-up/works/kubernetes.sh", "after")
			if passes := c.says == ""; (err == nil) != passes || !strings.Contains(string(errs), c.says) {
				t.Errorf("it passed = %v, want %v, saying %q: %v\n%s%s", err == nil, passes, c.says, err, out, errs)
			}
			if c.says != "" {
				return
			}
			body, _ := os.ReadFile(calls)
			for _, want := range []string{
				"talosctl --endpoints 10.5.0.2 --nodes 10.5.0.2 health --control-plane-nodes 10.5.0.2 --worker-nodes 10.5.0.3,10.5.0.4 ",
				"kubectl -n kube-system rollout restart deployment/coredns",
				"kubectl wait pods --all --all-namespaces ",
			} {
				if !strings.Contains(string(body), want) {
					t.Errorf("it was not asked %q:\n%s", want, body)
				}
			}
		})
	}
}
