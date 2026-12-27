#!/usr/bin/env bash
#
# What a cluster runs before, or as, Flux: the network, the cloud controllers
# and Flux's own install, each rendered at the version scripts/versions.env
# pins and committed.
#
#   scripts/tasks/render/cluster.sh cni | cloud-controllers | flux [CHECKOUT]
#
# in the checkout named, or the one it is started in.
#
# One home for two callers: the task a person runs, and the order Renovate
# runs when it moves one of these versions (scripts/procurement), so that its
# pull request holds what the version renders to.
#
# IT RUNS NOTHING OF THE CHECKOUT IT RENDERS IN. Renovate runs main's copy of
# it, on the branch it is making and beside a token that can write. So
# every program and script here is taken from beside this file, a version is
# read as text and never sourced, and Flux is put together from what its
# release publishes rather than by the new version's own program.
set -euo pipefail

beside="$(cd "$(dirname "$0")" && pwd)"

# pinned KEY: its version, as text.
pinned() {
	local version
	version="$(sed -n "s/^$1=//p" scripts/versions.env)"
	if ! [[ $version =~ ^v?[0-9][0-9A-Za-z.+-]*$ ]]; then
		echo "scripts/versions.env does not pin $1 at one version: '$version'" >&2
		exit 1
	fi
	printf '%s' "$version"
}

cni() {
	local version values=modules/infrastructure/cluster/cni/cilium-values.yaml
	version="$(pinned CILIUM_VERSION)"
	bash "$beside/chart.sh" render-cni modules/infrastructure/cluster/cni/cilium.yaml \
		cilium cilium "$version" https://helm.cilium.io \
		--namespace kube-system --values "$values" <<NOTE
values: ${values}

Committed rather than fetched at apply time so the image digests are
reviewable here and the supplier guard can read them. Re-render with
\`task render-cni\` after changing the values or the pinned version.
NOTE
}

# cloud_controller FILE RELEASE CHART VERSION REPOSITORY
cloud_controller() {
	local dir=modules/infrastructure/cluster/cloud-controllers
	bash "$beside/chart.sh" render-cloud-controllers "$dir/$1.yaml" "$2" "$3" "$4" "$5" \
		--namespace kube-system --values "$dir/$1-values.yaml" <<NOTE
values: ${dir}/$1-values.yaml

Committed rather than fetched at apply time so its image is reviewable
here. Re-render with \`task render-cloud-controllers\` after changing the
values or the pinned version.
NOTE
}

cloud_controllers() {
	local machines certificates
	machines="$(pinned PROXMOX_CLOUD_CONTROLLER_CHART_VERSION)"
	certificates="$(pinned TALOS_CLOUD_CONTROLLER_CHART_VERSION)"
	cloud_controller machines cloud-controller proxmox-cloud-controller-manager \
		"$machines" oci://ghcr.io/sergelogvinov/charts
	cloud_controller certificates kubelet-certificate-approver talos-cloud-controller-manager \
		"$certificates" oci://ghcr.io/siderolabs/charts
}

# Flux's release publishes the parts its program puts together
# (manifests.tar.gz), and this puts them together as it does:
# pkg/manifestgen/install in fluxcd/flux2, at its defaults. install.yaml,
# which the release publishes too, is not the same: it has every controller
# and none of the labels and network policies.
#
# What is made here is held to what the program itself makes, on every pull
# request and with no token near it, by TestFluxsInstallIsWhatItsRenderMakes.
# A release that puts its parts together another way fails there.
flux() {
	local version render=modules/infrastructure/cluster/flux out=infrastructure/flux-system/gotk-components.yaml
	local controllers=(source-controller kustomize-controller helm-controller notification-controller)
	version="$(pinned FLUX_VERSION)"
	bash "$beside/../../take-delivery.sh" kustomize >/dev/null
	export PATH="${HOME}/.local/bin:${PATH}"

	work="$(mktemp -d)"
	trap 'rm -rf "$work"' EXIT
	mkdir -p "$work/parts/roles" "$work/overlay"
	curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$work/manifests.tar.gz" \
		"https://github.com/fluxcd/flux2/releases/download/v${version}/manifests.tar.gz"
	tar -xzf "$work/manifests.tar.gz" -C "$work/parts" policies.yaml rbac.yaml "${controllers[@]/%/.yaml}"
	mv "$work/parts/rbac.yaml" "$work/parts/roles/"

	cat >"$work/parts/roles/kustomization.yaml" <<'PART'
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources: [rbac.yaml]
nameSuffix: -flux-system
PART
	cat >"$work/parts/namespace.yaml" <<'PART'
apiVersion: v1
kind: Namespace
metadata:
  name: flux-system
PART
	cat >"$work/parts/labels.yaml" <<PART
apiVersion: builtin
kind: LabelTransformer
metadata:
  name: labels
labels:
  app.kubernetes.io/instance: flux-system
  app.kubernetes.io/version: "v${version}"
  app.kubernetes.io/part-of: flux
fieldSpecs:
  - path: metadata/labels
    create: true
  - kind: Deployment
    path: spec/template/metadata/labels
    create: true
PART
	{
		cat <<'PART'
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: flux-system
transformers: [labels.yaml]
resources:
  - namespace.yaml
  - policies.yaml
  - roles
PART
		printf '  - %s.yaml\n' "${controllers[@]}"
		echo "images:"
		printf '%s\n' "${controllers[@]}" | sed 's|.*|  - {name: fluxcd/&, newName: ghcr.io/fluxcd/&}|'
		cat <<'PART'
patches:
  - target: {kind: Deployment}
    patch: |
      apiVersion: apps/v1
      kind: Deployment
      metadata: {name: all}
      spec: {template: {spec: {nodeSelector: {kubernetes.io/os: linux}}}}
  - target: {kind: Deployment, name: (source|kustomize|helm)-controller}
    patch: |
      - op: replace
        path: /spec/template/spec/containers/0/args/0
        value: --events-addr=http://notification-controller.$(RUNTIME_NAMESPACE).svc.cluster.local./
      - op: replace
        path: /spec/template/spec/containers/0/args/1
        value: --watch-all-namespaces=true
  - target: {kind: Deployment, name: notification-controller}
    patch: |
      - op: replace
        path: /spec/template/spec/containers/0/args/0
        value: --watch-all-namespaces=true
PART
	} >"$work/parts/kustomization.yaml"

	kustomize build "$work/parts" >"$work/overlay/gotk-components.yaml"
	cp "$render/kustomization.yaml" "$work/overlay/"
	{
		echo "# Rendered by \`task render-flux-digests\` from Flux v${version}'s own"
		echo "# output and ${render}/. Do not edit this file."
		kustomize build "$work/overlay"
	} >"$work/rendered.yaml"
	cp "$work/rendered.yaml" "$out"
	echo "rendered Flux v${version} -> ${out}"
}

usage() {
	echo "usage: $0 cni | cloud-controllers | flux [CHECKOUT]" >&2
	exit 2
}
[ "$#" -eq 1 ] || [ "$#" -eq 2 ] || usage
cd "${2:-.}"
case "$1" in
cni) cni ;;
cloud-controllers) cloud_controllers ;;
flux) flux ;;
*) usage ;;
esac
