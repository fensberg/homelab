package repo

import (
	"go/build"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/applications"
	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/tests/parsed"
)

// The renders this repository commits, run for real with helm, kustomize
// and the schema converter stood in for: what each is asked, and what is
// written from what they answer.
//
// covers: shell:scripts/tasks/render/chart.sh
// covers: shell:scripts/tasks/render/cluster.sh
// covers: shell:scripts/tasks/render/crds.sh
// covers: shell:scripts/tasks/validate/manifests.sh

// What Flux applies is written one file per thing it reads, each opening
// with what it was made from: every layer of the core and every
// environment of an application built, every file of a site's entry, an
// application's base only through what uses it, and every placeholder
// filled. Each is a file of its own: written from the end of a pipeline,
// a count kept there was lost and every one was written over the first.
func TestEveryManifestIsWrittenAsFluxAppliesIt(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/validate/manifests.sh")
	root.WriteExecutable(t, ".github/scripts/application-standins.sh", "echo STANDIN=from-the-applications\n")
	root.Write(t, flux.StandInsPath, "SUBSTITUTED=from-flux\n")
	for _, rel := range []string{fluxCore + "core/kustomization.yaml", fluxTree + "/site0/kustomization.yaml",
		"modules/applications/app/base/kustomization.yaml", "modules/applications/app/staging/kustomization.yaml"} {
		root.Write(t, rel, "resources: []\n")
	}
	root.Write(t, fluxTree+"/site0/sync.yaml", "kind: Sync\n")
	root.Commit(t, "fixture")
	path := fakeTools(t, map[string]string{
		"kustomize": `echo "$*" >> "` + logs + `/kustomize"; echo "built: $2"`,
		"envsubst":  `cat; echo "subst: $SUBSTITUTED $STANDIN"`,
	})
	if out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "HOME=" + t.TempDir()}},
		"bash", "scripts/tasks/validate/manifests.sh", "out"); err != nil {
		t.Fatalf("writing the manifests failed: %v\n%s%s", err, out, errs)
	}
	// In order, and a file missing is reported rather than stopping: which
	// files are there, and what the first holds, is the finding.
	for _, file := range []struct{ rel, want string }{
		{"out/001.yaml", "# " + fluxCore + "core/\nbuilt: " + fluxCore + "core/\nsubst: from-flux from-the-applications\n"},
		{"out/002.yaml", "# " + fluxTree + "/site0/sync.yaml (Flux entrypoint)\nkind: Sync\nsubst: from-flux from-the-applications\n"},
		{"out/003.yaml", "# modules/applications/app/staging/\nbuilt: modules/applications/app/staging/\nsubst: from-flux from-the-applications\n"},
	} {
		if !root.Exists(file.rel) {
			t.Errorf("%s was not written", file.rel)
		} else if got := root.OwnText(t, file.rel); got != file.want {
			t.Errorf("%s is\n%s\nwant\n%s", file.rel, got, file.want)
		}
	}
	if root.Exists("out/004.yaml") || strings.Contains(read("kustomize"), "/base/") {
		t.Errorf("an application's base was written on its own, or more was written than Flux applies:\n%s", read("kustomize"))
	}
	if !strings.Contains(read("kustomize"), "build "+fluxTree+"/site0/") {
		t.Error("a site's entry was not built, so one that does not build would pass")
	}
}

// A chart is rendered one way for every task that commits one: with the
// helm the lock orders, named in the header by chart, version and where it
// is from, followed by the task's own note, and written whole or not at
// all, with no space left at the end of a line, which the format check
// refuses. A chart in a registry is asked for by its address, one in a Helm
// repository by name; and the chart itself can be taken, unpacked, or as its
// publisher packed it, to be kept.
func TestEveryChartIsRenderedOneWay(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/render/chart.sh")
	root.WriteExecutable(t, "scripts/take-delivery.sh", `echo "$*" >> "`+logs+`/take"`+"\n")
	root.Write(t, "out.yaml", "as it was\n")
	root.Commit(t, "fixture")
	path := fakeTools(t, map[string]string{
		"helm": `echo "$*" >> "` + logs + `/helm"; [ -z "${REFUSE:-}" ] || exit 1; [ "$1" != template ] || printf 'kind: Rendered \t\n  \nspec: {}\n'
case "$*" in *--destination*) echo packed > "${@: -1}/$2-1.2.3.tgz" ;; esac`,
	})
	run := func(stdin string, env []string, args ...string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Stdin: stdin, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir()}, env...)},
			"bash", append([]string{"scripts/tasks/render/chart.sh"}, args...)...)
		return string(out) + string(errs), err
	}

	if out, err := run("refused\n", []string{"REFUSE=1"}, "a-task", "out.yaml", "release", "chart", "1.2.3", "https://charts.example"); err == nil {
		t.Fatalf("a render helm refused succeeded:\n%s", out)
	}
	if got := root.OwnText(t, "out.yaml"); got != "as it was\n" {
		t.Fatalf("a refused render changed the file it renders into:\n%s", got)
	}

	if out, err := run("why it is committed\n\nand more\n", nil, "a-task", "out.yaml", "release", "chart", "1.2.3", "https://charts.example", "--set", "a=b"); err != nil {
		t.Fatalf("rendering failed: %v\n%s", err, out)
	}
	want := "# Generated by `task a-task`. Do not edit this file.\n#\n# chart: chart 1.2.3 from https://charts.example\n" +
		"# why it is committed\n#\n# and more\nkind: Rendered\n\nspec: {}\n"
	if got := root.OwnText(t, "out.yaml"); got != want {
		t.Errorf("the rendered file is\n%s\nwant\n%s", got, want)
	}
	if out, err := run("", nil, "a-task", "out.yaml", "release", "chart", "1.2.3", "oci://registry.example/charts"); err != nil {
		t.Fatalf("rendering from a registry failed: %v\n%s", err, out)
	}
	if out, err := run("", nil, "--pull", "unpacked", "chart", "1.2.3", "https://charts.example"); err != nil {
		t.Fatalf("taking the chart failed: %v\n%s", err, out)
	}
	if out, err := run("", nil, "--package", "kept.tgz", "chart", "1.2.3", "https://charts.example"); err != nil {
		t.Fatalf("taking the chart to keep failed: %v\n%s", err, out)
	}
	if got := root.OwnText(t, "kept.tgz"); got != "packed\n" {
		t.Errorf("the chart kept is %q", got)
	}
	helm := read("helm")
	for _, asked := range []string{
		"pull chart --repo https://charts.example --version 1.2.3 --destination ",
		"template release chart --repo https://charts.example --version 1.2.3 --set a=b\n",
		"template release oci://registry.example/charts/chart --version 1.2.3\n",
		"pull chart --repo https://charts.example --version 1.2.3 --untar --untardir unpacked\n",
	} {
		if !strings.Contains(helm, asked) {
			t.Errorf("helm was not asked %q:\n%s", asked, helm)
		}
	}
	if take := read("take"); strings.Count(take, "helm\n") != 5 {
		t.Errorf("helm was not taken from the lock before every render:\n%s", take)
	}
}

// What the cluster runs before Flux, and Flux, are rendered on a branch by a
// program of main's, beside a token that can write (scripts/procurement). So
// what is beside the script is run, and nothing of the checkout it renders in
// is: not a script there, and not a version written to be run.
func TestTheClustersRendersRunNothingOfTheCheckoutTheyRenderIn(t *testing.T) {
	heavy(t, "builds an install with kustomize, a second or two")
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/render/cluster.sh", "scripts/tasks/render/chart.sh")
	root.WriteExecutable(t, "scripts/take-delivery.sh", `echo "$*" >> "`+logs+`/take"`+"\n")
	const (
		network     = "branch/modules/infrastructure/cluster/cni/"
		controllers = "branch/modules/infrastructure/cluster/cloud-controllers/"
		overlay     = "branch/modules/infrastructure/cluster/flux/"
		install     = "branch/infrastructure/flux-system/gotk-components.yaml"
	)
	for _, script := range []string{"scripts/take-delivery.sh", "scripts/tasks/render/chart.sh", "scripts/tasks/render/cluster.sh"} {
		root.WriteExecutable(t, "branch/"+script, `echo "$0" >> "`+logs+`/branch"`+"\n")
	}
	const versions = "CILIUM_VERSION=1.2.3\nPROXMOX_CLOUD_CONTROLLER_CHART_VERSION=0.1.0\nTALOS_CLOUD_CONTROLLER_CHART_VERSION=0.2.0\nFLUX_VERSION=9.8.7\n"
	root.Write(t, "branch/scripts/versions.env", versions)
	root.Write(t, network+"cilium-values.yaml", "{}\n")
	root.Write(t, controllers+"machines-values.yaml", "{}\n")
	root.Write(t, controllers+"certificates-values.yaml", "{}\n")
	root.Write(t, overlay+applications.Kustomization, "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [gotk-components.yaml]\n"+
		"images: [{name: ghcr.io/fluxcd/source-controller, digest: \"sha256:"+strings.Repeat("a", 64)+"\"}]\n")
	root.Write(t, install, "as it was\n")
	for _, name := range []string{"source", "kustomize", "helm", "notification"} {
		args := "[--events-addr=http://x, --watch-all-namespaces, --kept]"
		if name == "notification" {
			args = "[--watch-all-namespaces, --kept]"
		}
		root.Write(t, "published/"+name+"-controller.yaml", "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: "+name+"-controller}\n"+
			"spec: {template: {metadata: {labels: {app: "+name+"-controller}}, spec: {containers: [{name: manager, image: \"fluxcd/"+name+"-controller:v1.0.0\", args: "+args+"}]}}}\n")
	}
	root.Write(t, "published/policies.yaml", "apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata: {name: allow-egress}\nspec: {podSelector: {}}\n")
	root.Write(t, "published/rbac.yaml", "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: crd-controller}\nrules: []\n")
	root.Commit(t, "fixture")
	path := fakeTools(t, map[string]string{
		"helm": `echo "$*" >> "` + logs + `/helm"; echo "kind: Rendered"`,
		"curl": `echo "${@: -1}" >> "` + logs + `/curl"
while [ "$1" != -o ]; do shift; done
out="$2"; cd ../published && tar -czf "$out" *.yaml`,
		"flux": `echo "$*" >> "` + logs + `/branch"`,
	})
	run := func(what string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + path, "HOME=" + t.TempDir()}},
			"bash", "scripts/tasks/render/cluster.sh", what, "branch")
		return string(out) + string(errs), err
	}

	for _, what := range []string{deliveries.RenderNetwork, deliveries.RenderControllers, deliveries.RenderFlux} {
		if out, err := run(what); err != nil {
			t.Fatalf("rendering %s failed: %v\n%s", what, err, out)
		}
	}
	for file, chart := range map[string]string{
		network + "cilium.yaml":           "cilium 1.2.3 from https://helm.cilium.io",
		controllers + "machines.yaml":     "proxmox-cloud-controller-manager 0.1.0 from oci://ghcr.io/sergelogvinov/charts",
		controllers + "certificates.yaml": "talos-cloud-controller-manager 0.2.0 from oci://ghcr.io/siderolabs/charts",
	} {
		if got := root.OwnText(t, file); !strings.Contains(got, "# chart: "+chart+"\n") || !strings.HasSuffix(got, "kind: Rendered\n") {
			t.Errorf("%s is not %s rendered:\n%s", file, chart, got)
		}
	}
	if want := "https://github.com/fluxcd/flux2/releases/download/v9.8.7/manifests.tar.gz\n"; read("curl") != want {
		t.Errorf("Flux was fetched from %q, want %q", read("curl"), want)
	}
	flux := root.OwnText(t, install)
	for _, want := range []string{
		"from Flux v9.8.7's own",
		"app.kubernetes.io/version: v9.8.7",
		"name: crd-controller-flux-system",
		"kubernetes.io/os: linux",
		"image: ghcr.io/fluxcd/source-controller@sha256:" + strings.Repeat("a", 64),
		"image: ghcr.io/fluxcd/helm-controller:v1.0.0",
		"--events-addr=http://notification-controller.$(RUNTIME_NAMESPACE).svc.cluster.local./",
	} {
		if !strings.Contains(flux, want) {
			t.Errorf("Flux's install does not hold %q:\n%s", want, flux)
		}
	}
	if got := strings.Count(flux, "- --watch-all-namespaces=true\n"); got != 4 || strings.Count(flux, "- --kept\n") != 4 {
		t.Errorf("%d of four controllers watch every namespace, or one lost an argument:\n%s", got, flux)
	}

	// A version is text: one written to be run is refused, and nothing changes.
	root.Write(t, "branch/scripts/versions.env", strings.Replace(versions, "9.8.7", `9.8.7$(echo ran >> "`+logs+`/branch")`, 1))
	if out, err := run(deliveries.RenderFlux); err == nil || !strings.Contains(out, "does not pin FLUX_VERSION at one version") {
		t.Errorf("a version that is a command was taken (%v):\n%s", err, out)
	}
	if got := root.OwnText(t, install); got != flux {
		t.Errorf("a refused render changed the install:\n%s", got)
	}
	if out, err := run("something-else"); err == nil || !strings.Contains(out, "usage:") {
		t.Errorf("something nobody renders was not refused (%v):\n%s", err, out)
	}
	if got := read("branch"); got != "" {
		t.Errorf("something of the branch was run beside the token:\n%s", got)
	}
}

// The schema of each custom resource a manifest uses is made from the
// definition the estate installs, and names where it came from: a chart,
// rendered at its version with its release's values and its crds/ only
// where Flux installs them; a file this repository applies, by its hash;
// or a delivery, at its pin. A chart that carries no definition is not
// rendered, a definition no manifest uses is not kept, and a schema of a
// kind no longer used is gone.
func TestEveryCustomResourceSchemaIsMadeFromWhatTheEstateInstalls(t *testing.T) {
	heavy(t, "builds the drafter, which reads the manifests, a few seconds")
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/render/crds.sh", "scripts/tasks/render/chart.sh",
		"scripts/tasks/validate/manifests.sh", "scripts/drafter/go.mod", "scripts/drafter/go.sum", "scripts/drafter/main.go")
	root.WriteExecutable(t, "scripts/take-delivery.sh", `echo "$*" >> "`+logs+`/take"`+"\n")
	root.WriteExecutable(t, ".github/scripts/application-standins.sh", "true\n")
	root.Write(t, flux.StandInsPath, "")
	root.Write(t, "scripts/deliveries.lock", "# [schema: cilium CILIUM_VERSION=9.9.9]\nhttps://example.com/cnp.yaml --hash=sha256:"+strings.Repeat("a", 64)+"\n# [end]\n")
	definitions := fluxCore + "core/definitions.yaml"
	root.Write(t, fluxCore+"core/kustomization.yaml", "resources: []\n")
	root.Write(t, definitions, definition("example.io", "Widget", "v1"))
	root.Write(t, "scripts/tasks/validate/crds/example.com-gone-v1.json", "{}\n")
	root.Write(t, "built.yaml", `apiVersion: source.toolkit.fluxcd.io/v1
kind: HelmRepository
metadata: {name: charts, namespace: flux-system}
spec: {url: "https://charts.example"}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: with-definitions, namespace: flux-system}
spec:
  chart: {spec: {chart: definitions, version: 1.0.0, sourceRef: {kind: HelmRepository, name: charts}}}
  values: {answer: 42}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: without, namespace: flux-system}
spec:
  chart: {spec: {chart: plain, version: 2.0.0, sourceRef: {kind: HelmRepository, name: charts}}}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: skipping, namespace: flux-system}
spec:
  install: {crds: Skip}
  chart: {spec: {chart: skipped, version: 3.0.0, sourceRef: {kind: HelmRepository, name: charts}}}
---
apiVersion: source.toolkit.fluxcd.io/v1
kind: OCIRepository
metadata: {name: taken, namespace: flux-system}
spec: {url: "oci://registry.example/charts/taken", ref: {tag: 4.0.0}}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: from-its-own-source, namespace: things}
spec:
  chartRef: {kind: OCIRepository, name: taken, namespace: flux-system}
---
apiVersion: example.com/v1
kind: Gadget
metadata: {name: one}
---
apiVersion: example.io/v1
kind: Widget
metadata: {name: two}
---
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata: {name: three}
`)
	root.Commit(t, "fixture")
	// Where take-delivery.sh files Cilium's definition, which it is stood in
	// for here.
	home := t.TempDir()
	cilium := filepath.Join(home, ".local", "share", "deliveries", "schemas", "cilium", "v2")
	if err := os.MkdirAll(cilium, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cilium, "cnp.yaml"), []byte(definition("cilium.io", "CiliumNetworkPolicy", "v2")), 0o644); err != nil {
		t.Fatal(err)
	}
	path := fakeTools(t, map[string]string{
		"kustomize": "cat built.yaml",
		"envsubst":  "cat",
		"helm": `echo "$*" >> "` + logs + `/helm"
case "$1" in
pull)
	dir="${@: -1}/$2"; mkdir -p "$dir/crds"
	[ "$2" = plain ] || echo "kind: CustomResourceDefinition" > "$dir/crds/one.yaml" ;;
template)
	for a in "$@"; do [ "$prev" = --values ] && cat "$a" >> "` + logs + `/values"; prev="$a"; done
	[ "$3" != definitions ] || printf '%s---\n%s' '` + definition("example.com", "Gadget", "v1") + `' '` + definition("example.com", "Unused", "v1") + `' ;;
esac`,
		"openapi2jsonschema": "exit 1",
		// The converter, as far as this needs it: each version's schema, in
		// the file FILENAME_FORMAT names.
		"delivered-python": `sed '/^---$/d' "$2" | jq -c '. as $d | $d.spec.versions[] | [(($d.spec.group + "-" + $d.spec.names.kind + "-" + .name) | ascii_downcase), .schema.openAPIV3Schema]' |
	while read -r line; do jq '.[1]' <<<"$line" > "$(jq -r '.[0]' <<<"$line").json"; done`,
	})
	// The drafter is built from the module cache this test runs with, and
	// never fetched: HOME is the test's, and the cache Go would find there
	// is empty.
	modules := os.Getenv("GOMODCACHE")
	if modules == "" {
		modules = filepath.Join(build.Default.GOPATH, "pkg", "mod")
	}
	builds := os.Getenv("GOCACHE")
	if builds == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			t.Fatal(err)
		}
		builds = filepath.Join(cache, "go-build")
	}
	env := []string{"PATH=" + path, "HOME=" + home, "GOMODCACHE=" + modules, "GOCACHE=" + builds,
		"GOPROXY=off", "GOFLAGS=-mod=readonly", "GOTOOLCHAIN=local"}
	if out, errs, err := root.Invoke(parsed.Run{Env: env}, "bash", "scripts/tasks/render/crds.sh"); err != nil {
		t.Fatalf("rendering the schemas failed: %v\n%s%s", err, out, errs)
	}

	const dir = "scripts/tasks/validate/crds/"
	for name, source := range map[string]string{
		"example.com-gadget-v1.json":            "chart definitions 1.0.0 from https://charts.example",
		"example.io-widget-v1.json":             "file " + definitions + " at SHA256 " + root.Digest(t, definitions),
		"cilium.io-ciliumnetworkpolicy-v2.json": "delivery cilium CILIUM_VERSION=9.9.9",
	} {
		if !root.Exists(dir + name) {
			t.Errorf("no schema %s was made", name)
			continue
		}
		var schema map[string]any
		root.JSONInto(t, dir+name, &schema)
		if want := "Generated by `task render-crds` from " + source + ". Do not edit this file."; schema["$comment"] != want {
			t.Errorf("%s says it came from %q, want %q", name, schema["$comment"], want)
		}
	}
	if root.Exists(dir+"example.com-unused-v1.json") || root.Exists(dir+"example.com-gone-v1.json") {
		t.Error("a schema of a kind no manifest uses was kept")
	}
	helm := read("helm")
	if strings.Contains(helm, "template without") {
		t.Errorf("a chart that carries no definition was rendered:\n%s", helm)
	}
	if !strings.Contains(helm, "template with-definitions definitions --repo https://charts.example --version 1.0.0 --namespace flux-system --include-crds --values") ||
		!strings.Contains(helm, "template skipping skipped --repo https://charts.example --version 3.0.0 --namespace flux-system --values") {
		t.Errorf("a release was not rendered as Flux installs it:\n%s", helm)
	}
	if !strings.Contains(read("values"), `"answer": 42`) {
		t.Errorf("a release was rendered without its values:\n%s", read("values"))
	}

	// One source moved: its schemas are drawn again and named for where it is
	// now, and no other is touched, by a run that renders no chart and reads
	// no manifest.
	root.Write(t, "moved/cnp.yaml", definition("cilium.io", "CiliumNetworkPolicy", "v2")+"---\n"+definition("cilium.io", "CiliumNode", "v2"))
	gadget := root.OwnText(t, dir+"example.com-gadget-v1.json")
	again := func(source, from string) (string, error) {
		out, errs, err := root.Invoke(parsed.Run{Env: env}, "bash", "scripts/tasks/render/crds.sh", "--again", source, from)
		return string(out) + string(errs), err
	}
	if out, err := again("delivery cilium CILIUM_VERSION=10.0.0", "moved"); err != nil {
		t.Fatalf("drawing one source's schemas again failed: %v\n%s", err, out)
	}
	if got := root.OwnText(t, dir+"cilium.io-ciliumnetworkpolicy-v2.json"); !strings.Contains(got, "from delivery cilium CILIUM_VERSION=10.0.0. Do not") {
		t.Errorf("a schema drawn again does not name where it came from now:\n%s", got)
	}
	if root.Exists(dir + "cilium.io-ciliumnode-v2.json") {
		t.Error("a schema of a kind no manifest uses was drawn with the one that is")
	}
	if got := root.OwnText(t, dir+"example.com-gadget-v1.json"); got != gadget {
		t.Errorf("a schema of another source was changed:\n%s", got)
	}
	if read("helm") != helm {
		t.Errorf("a chart was asked for, for a source that is none:\n%s", read("helm"))
	}
	// Nothing uses what a source defines, and it moves all the same: failing
	// there would leave the whole order, and its lock, unwritten.
	if out, err := again("delivery nothing NOTHING_VERSION=1.0.0", "moved"); err != nil || !strings.Contains(out, "no schema") {
		t.Errorf("a source no schema here is from stopped the order (%v):\n%s", err, out)
	}
}

// definition is a CustomResourceDefinition of one kind and version, with a
// schema that says so.
func definition(group, kind, version string) string {
	return `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: ` + strings.ToLower(kind) + `s.` + group + `}
spec:
  group: ` + group + `
  names: {kind: ` + kind + `}
  versions: [{name: ` + version + `, schema: {openAPIV3Schema: {type: object, description: ` + kind + `}}}]
`
}
