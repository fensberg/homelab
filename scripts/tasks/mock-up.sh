#!/usr/bin/env bash
#
# task mock-up SITE=<site>: a small copy of the site, built to be tried on and
# torn down when the command ends (#1409).
#
# Real Talos machines, by Talos's own command and the way its own tests build
# them: the site's own disk image without the overlay, held to the hash we
# recorded, at the versions of the release the site runs. Then the site's
# network, and Flux's install.
#
# FETCH, THEN BUILD. Everything is downloaded first. The machines start with
# no way out (--airgapped) and read their images from a copy on this host, so
# nothing they run can reach anybody.
#
# IT HOLDS NOTHING of the site: no key, no address, no way in. What a site has
# and this has not is in mock-up/machines.yaml.
#
# It needs /dev/kvm, and root for the machines' network, which is Talos's own
# condition, and it installs QEMU. So it is for a machine that is thrown away.
set -euo pipefail
: "${SITE:?SITE names the site to copy}"

name=mock-up
network=10.5.0
host="$network.1" control="$network.2"
port=5000
here="$PWD/scripts/tasks/mock-up"

work="$(mktemp -d)"
cluster() {
	sudo env "HOME=$HOME" "$(command -v talosctl)" cluster "$@" --name "$name" --state "$work/state"
}
finish() {
	local ended=$?
	if [ -d "$work/state" ]; then
		if [ "$ended" != 0 ]; then
			if [ -f "$work/kubeconfig" ]; then
				echo "What its pods are doing, and what Kubernetes warned of:"
				kubectl get pods --all-namespaces --output wide || true
				kubectl get events --all-namespaces --field-selector type=Warning || true
			fi
			echo "What each machine said last:"
			sudo tail -n 60 "$work/state/$name/$name"-*.log || true
		fi
		cluster destroy --force || echo "the mock-up's machines were not removed" >&2
	fi
	sudo rm -rf "$work"
	exit "$ended"
}
trap finish EXIT

# --- What the site runs -------------------------------------------------------

release="$(jq -er --arg site "$SITE" '.[$site].platform | split("@")[0]' management/versions.json)"
of_release() { git show "$release:$1"; }
pinned() { of_release scripts/versions.env | sed -n "s/^$1=//p" | grep .; }
talos="$(pinned TALOS_VERSION)"
kubernetes="$(pinned KUBERNETES_VERSION)"
# The release's image without the overlay, which its untrusted zone is made
# from. A machine has started when all its services have, and the overlay's
# waits for a key that is not here.
schematic="$(of_release modules/infrastructure/machine-image/machine-image.tf |
	sed -nE 's/^  dmz_schematic_id = "([0-9a-f]{64})"$/\1/p' | grep .)"
of_release modules/infrastructure/cluster/cni/cilium.yaml >"$work/network.yaml"
of_release infrastructure/flux-system/namespace.yaml >"$work/flux-namespace.yaml"
of_release infrastructure/flux-system/gotk-components.yaml >"$work/flux.yaml"
of_release infrastructure/controllers/priority-classes.yaml >"$work/priority-classes.yaml"
echo "$SITE runs $release: Talos $talos, Kubernetes $kubernetes"

# --- Fetch --------------------------------------------------------------------

# What runs the machines, on this host: QEMU, its disk tool, and the firmware
# they start from. Not the QEMU guest agent, which would go inside a machine:
# the site's have none, on purpose, so neither do these.
sudo apt-get update -qq
sudo apt-get install -y -qq --no-install-recommends qemu-system-x86 qemu-utils ovmf >/dev/null

read -r url hash < <(of_release modules/infrastructure/machine-image/disk-images.json |
	jq -er --arg of "/$schematic/$talos/" '.sha256 | to_entries[] | select(.key | contains($of)) | "\(.key) \(.value)"')
curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$work/machine.qcow2" "$url"
echo "$hash  $work/machine.qcow2" | sha256sum --check --quiet
qemu-img convert -O raw "$work/machine.qcow2" "$work/machine.raw"

{
	talosctl image k8s-bundle --k8s-version "v$kubernetes"
	sed -nE 's/^ *(- )?image: *"?([^" ]+)"?$/\2/p' "$work/network.yaml" "$work/flux.yaml"
} | sort -u >"$work/images"
talosctl image cache-create --layout flat --cosign-signatures=false \
	--image-cache-path "$work/images-kept" --images=- <"$work/images"
(cd "$work" && talosctl image cache-cert-gen --advertised-address "$host")

# --- Build --------------------------------------------------------------------

mirrors=()
while read -r registry; do
	mirrors+=(--registry-mirror "$registry=https://$host:$port")
done < <(cut -d/ -f1 "$work/images" | sort -u)

cluster create dev \
	--talos-version "$talos" --kubernetes-version "$kubernetes" \
	--disk-image-path "$work/machine.raw" --skip-unattended-install-config \
	--skip-injecting-config --with-apply-config \
	--airgapped --cidr "$network.0/24" "${mirrors[@]}" \
	--image-cache-path "$work/images-kept" --image-cache-port "$port" \
	--image-cache-tls-cert-file "$work/tls.crt" --image-cache-tls-key-file "$work/tls.key" \
	--config-patch "@$work/image-cache-patch.yaml" --config-patch "@$here/machines.yaml" \
	--config-patch-control-plane "@$here/control-plane.yaml" \
	--controlplanes 1 --memory 4GB --workers 2 --memory-workers 4GB \
	--disk 20480 --disk-preallocate=false \
	--with-cluster-discovery=false --skip-k8s-node-readiness-check --wait-timeout 10m \
	--talosconfig "$work/talosconfig" --skip-kubeconfig
sudo chown "$(id -u)" "$work/talosconfig"
export TALOSCONFIG="$work/talosconfig" KUBECONFIG="$work/kubeconfig"
talosctl --nodes "$control" --endpoints "$control" kubeconfig "$KUBECONFIG"

kubectl apply -f "$work/network.yaml"
kubectl -n kube-system rollout status daemonset/cilium --timeout=5m
kubectl wait nodes --all --for=condition=Ready --timeout=5m

# A site's Flux brings these itself. One of its controllers has one of them,
# and gets no pod before it exists.
kubectl apply -f "$work/priority-classes.yaml"
kubectl apply -f "$work/flux-namespace.yaml"
kubectl apply --server-side -f "$work/flux.yaml"
kubectl -n flux-system wait deployments --all --for=condition=Available --timeout=5m
kubectl wait pods --all --all-namespaces --for=condition=Ready --timeout=5m

# --- Whether there is really no way out ---------------------------------------

pull() { timeout 60 talosctl --nodes "$control" --endpoints "$control" image pull "$1"; }
# One that was fetched comes, so the next refusal is the network's and not the
# question's. The other nobody fetched: were it to come, the machines have a
# network, and what they run could reach out too.
pull "$(grep -m1 '/pause:' "$work/images")"
if pull registry.k8s.io/pause:3.1; then
	echo "::error::the mock-up's machines reached the internet, so what they run could too" >&2
	exit 1
fi

echo "$SITE's mock-up is up and has no way out. This host's memory, with it running:"
free -m
