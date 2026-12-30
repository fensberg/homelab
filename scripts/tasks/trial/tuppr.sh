#!/usr/bin/env bash
#
# task trial:tuppr SITE=<site>: whether Tuppr can upgrade machines like a
# site's (#1520). It builds three, has Tuppr move them, and removes them. It
# goes when Tuppr is chosen or refused: what is worth keeping of it moves to
# the mock-up (scripts/tasks/mock-up.sh).
#
# ONLY WHAT IS OURS is asked. Its publisher tries an upgrade on machines of its
# own at every change. Ours start from the site's disk image, on the site's
# network, and are nocloud, which the wrong installer turns into something else
# (#1508).
#
# THREE QUESTIONS, in this order:
#   1. A version that is not there: no machine is touched.
#   2. One worker goes first, and the rest wait until our tests have passed.
#   3. Then the rest move, and each is still what it was built as.
#
# IT REACHES THE INTERNET, which the mock-up does not. Tuppr asks the registry
# itself whether an installer is there, and waits until it is. So this is for a
# machine that is thrown away, and it holds nothing of the site: no key, no
# address, no way in.
set -euo pipefail
: "${SITE:?SITE names the site whose machines are copied}"
: "${TO:?TO is the Talos to move to, as v1.15.0}"

name=trial
network=10.6.0
control="$network.2" workers=("$network.3" "$network.4")
image_file=modules/infrastructure/machine-image/machine-image.tf
# Version 0.5.18: the chart and the image by hash, so what is tried is what was
# read.
chart=oci://ghcr.io/home-operations/charts/tuppr@sha256:c91e9e2db3631bb853aad2ec13b48c918b4c71203e7aa9e547510627d0f97b25
image_digest=sha256:0037c93ce51f72b6f91674ab58ff51cc04eb21802544acfc18b37d19d7969c83
namespace=tuppr

work="$(mktemp -d)"
cluster() {
	sudo env "HOME=$HOME" "$work/talosctl" cluster "$@" --name "$name" --state "$work/state"
}
finish() {
	local ended=$?
	if [ -d "$work/state" ]; then
		if [ "$ended" != 0 ] && [ -f "$work/kubeconfig" ]; then
			echo "What was asked of Tuppr, what it said, and what Kubernetes warned of:"
			kubectl get talosupgrades -o yaml || true
			kubectl -n "$namespace" logs deployment/tuppr --tail=200 || true
			kubectl get pods --all-namespaces --output wide || true
			kubectl get events --all-namespaces --field-selector type=Warning || true
			echo "What each machine said last:"
			sudo tail -n 40 "$work/state/$name/$name"-*.log || true
		fi
		cluster destroy --force || echo "the trial's machines were not removed" >&2
	fi
	sudo rm -rf "$work"
	exit "$ended"
}
trap finish EXIT
fail() {
	echo "::error::$1" >&2
	exit 1
}

# --- What the site runs -------------------------------------------------------

release="$(jq -er --arg site "$SITE" '.[$site].platform | split("@")[0]' management/versions.json)"
of_release() { git show "$release:$1"; }
pinned() { of_release scripts/versions.env | sed -n "s/^$1=//p" | grep .; }
from="$(pinned TALOS_VERSION)"
kubernetes="$(pinned KUBERNETES_VERSION)"
schematic="$(of_release "$image_file" | sed -nE 's/^  dmz_schematic_id = "([0-9a-f]{64})"$/\1/p' | grep .)"
platform="$(of_release "$image_file" | sed -nE 's/^  image_variant = "([a-z]+)-[a-z0-9]+"$/\1/p' | grep .)"
installer="factory.talos.dev/$platform-installer/$schematic"
echo "$SITE runs $release: Talos $from, Kubernetes $kubernetes. It is moved to $TO"
[ "$from" != "$TO" ] || fail "the site runs $TO already, so nothing would move"

# --- Build --------------------------------------------------------------------

sudo apt-get update -qq
sudo apt-get install -y -qq --no-install-recommends qemu-system-x86 qemu-utils ovmf >/dev/null

# fetch FILE URL HASH: what is at URL, if it is what was ordered.
fetch() {
	curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$1" "$2"
	echo "$3  $1" | sha256sum --check --quiet
}
read -r url hash < <(of_release modules/infrastructure/machine-image/disk-images.json |
	jq -er --arg of "/$schematic/$from/" '.sha256 | to_entries[] | select(.key | contains($of)) | "\(.key) \(.value)"')
fetch "$work/machine.qcow2" "$url" "$hash"
qemu-img convert -O raw "$work/machine.qcow2" "$work/machine.raw"
read -r url hash < <(of_release scripts/deliveries.lock | sed -nE '/^# \[fetch: talosctl /,/^# \[end\]/ s/^(https[^ ]+) --hash=sha256:([0-9a-f]{64})$/\1 \2/p')
fetch "$work/talosctl" "$url" "$hash"
chmod +x "$work/talosctl"

# The installer is named, or Tuppr works one out and may take another
# platform's (#1520). The machines are installed already, and do not install
# again for it.
cat >"$work/installer.yaml" <<NAMED
apiVersion: v1alpha1
kind: UnattendedInstallConfig
installer:
  image: $installer:$from
provisioning:
  diskSelector:
    match: system_disk
NAMED
# Tuppr's way to the Talos API.
cat >"$work/access.yaml" <<ACCESS
apiVersion: v1alpha1
kind: KubeTalosAPIAccessConfig
allowedRoles: ["os:admin"]
allowedKubernetesNamespaces: ["$namespace"]
ACCESS

cluster create dev \
	--talos-version "$from" --kubernetes-version "$kubernetes" \
	--disk-image-path "$work/machine.raw" --skip-unattended-install-config \
	--skip-injecting-config --with-apply-config --cidr "$network.0/24" \
	--config-patch "@scripts/tasks/mock-up/machines.yaml" --config-patch "@$work/installer.yaml" \
	--config-patch-control-plane "@scripts/tasks/mock-up/control-plane.yaml" \
	--config-patch-control-plane "@$work/access.yaml" \
	--controlplanes 1 --memory 4GB --workers "${#workers[@]}" --memory-workers 4GB \
	--disk 20480 --disk-preallocate=false \
	--with-cluster-discovery=false --skip-k8s-node-readiness-check --wait-timeout 10m \
	--talosconfig "$work/talosconfig" --skip-kubeconfig
sudo chown "$(id -u)" "$work/talosconfig"
export TALOSCONFIG="$work/talosconfig" KUBECONFIG="$work/kubeconfig"
ask() { "$work/talosctl" --endpoints "$control" --nodes "$@"; }
ask "$control" kubeconfig "$KUBECONFIG"

of_release modules/infrastructure/cluster/cni/cilium.yaml | kubectl apply -f -
kubectl -n kube-system rollout status daemonset/cilium --timeout=5m
kubectl wait nodes --all --for=condition=Ready --timeout=5m

# --- Tuppr --------------------------------------------------------------------

# It is given no right to read every kind there is, which is the chart's own
# default and takes in every Secret: only what the check below asks of.
cat >"$work/values.yaml" <<VALUES
image:
  digest: $image_digest
rbac:
  healthCheckRules:
    - apiGroups: [""]
      resources: [configmaps]
      verbs: [get, list, watch]
VALUES
# Its pods keep to the strictest rules Kubernetes has, or do not start.
kubectl create namespace "$namespace"
kubectl label namespace "$namespace" pod-security.kubernetes.io/enforce=restricted
helm install tuppr "$chart" --namespace "$namespace" \
	--values "$work/values.yaml" --wait --timeout 5m

# upgrade NAME VERSION [SPEC]: what Tuppr is asked, with more of its spec as
# YAML indented by two.
upgrade() {
	kubectl apply -f - <<ORDER
apiVersion: tuppr.home-operations.com/v1alpha1
kind: TalosUpgrade
metadata:
  name: $1
spec:
  talos:
    version: $2
${3:-}
ORDER
}
# What a machine is now: its version, when it last started, whether it takes
# work.
machines() {
	kubectl get nodes -o json | jq -r '.items[] | "\(.metadata.name) \(.status.nodeInfo.osImage) \(.status.nodeInfo.bootID) \(.spec.unschedulable // false)"' | sort
}
phase() { kubectl get talosupgrade "$1" -o jsonpath='{.status.phase}: {.status.message}'; }
# untouched WHAT WAS: no machine changed since WAS, looked at for two minutes.
untouched() {
	for _ in {1..12}; do
		sleep 10
		[ "$(machines)" = "$2" ] || fail "$1, and a machine was touched: $(machines | paste -sd ';')"
	done
}
# is_at VERSION ADDRESS...: these run it, as what they were built as.
is_at() {
	local version="$1" machine runs
	shift
	for machine in "$@"; do
		runs="$(ask "$machine" version --short)"
		grep -qwF "$version" <<<"$runs" || fail "$machine does not run $version: $runs"
		[[ " $(ask "$machine" read /proc/cmdline) " == *" talos.platform=$platform "* ]] ||
			fail "$machine was built as $platform, and started as something else"
	done
}

first="$(kubectl get nodes -o json | jq -er --arg at "${workers[0]}" '.items[] | select(any(.status.addresses[]; .address == $at)).metadata.name')"

echo "1. A version that is not there"
was="$(machines)"
# Of the same minor, so what refuses it is that it is not there.
missing="${from%.*}.99"
if upgrade not-there "$missing"; then
	untouched "$missing is not there" "$was"
	echo "nothing was touched, and it says: $(phase not-there)"
	[ "$(kubectl get talosupgrade not-there -o jsonpath='{.status.phase}')" != Completed ] ||
		fail "it says that it moved the machines to $missing, which is not there"
	kubectl delete talosupgrade not-there --wait --timeout=2m
else
	echo "the order itself was refused"
fi

echo "2. One worker first"
upgrade first "$TO" "  nodeSelector:
    matchLabels:
      kubernetes.io/hostname: $first"
# The rest are asked for at the same time, as main would, and wait for a word
# that the tests have passed.
upgrade rest "$TO" "  healthChecks:
    - apiVersion: v1
      kind: ConfigMap
      name: tests-passed
      namespace: default
      expr: object.data.on == '$TO'
      description: the integration tests passed with the first worker moved"
kubectl wait talosupgrade/first --for=jsonpath='{.status.phase}'=Completed --timeout=20m
is_at "$TO" "${workers[0]}"
is_at "$from" "$control" "${workers[1]}"
was="$(machines)"
untouched "our tests have not passed" "$was"
echo "$first moved and the rest wait: $(phase rest)"

echo "3. The rest, once the tests have passed"
kubectl create configmap tests-passed --namespace default --from-literal="on=$TO"
kubectl wait talosupgrade/rest --for=jsonpath='{.status.phase}'=Completed --timeout=40m
is_at "$TO" "$control" "${workers[@]}"
kubectl wait nodes --all --for=condition=Ready --timeout=5m
if grep -q ' true$' <<<"$(machines)"; then fail "a machine was left without work: $(machines | paste -sd ';')"; fi
for machine in "$control" "${workers[@]}"; do
	config="$(ask "$machine" get machineconfig v1alpha1 -o jsonpath='{.spec}')"
	grep -qF "$installer:$TO" <<<"$config" ||
		fail "$machine's configuration does not name $installer:$TO, so a converge and Tuppr would each undo the other"
done
echo "Tuppr moved every machine from $from to $TO, one worker first."
