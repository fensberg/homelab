#!/usr/bin/env bash
#
# task trial:tuppr SITE=<site>: whether a site's upgrades go as they are
# written (#1520): the steps of clusters/<site>/upgrades.yaml, applied by Flux,
# with Tuppr as it is installed there and switched on only while one is due. It
# builds four machines like a site's, has them moved, and removes them. It goes
# when the switch is built: what is worth keeping of it moves to the mock-up
# (scripts/tasks/mock-up.sh).
#
# WHAT IS THE SITE'S OWN is read from its files: the steps, the orders, Tuppr's
# settings and the rules around it. The trial gives what a site has besides:
# the values of its release, a database, and the word that our tests passed.
#
# FIVE QUESTIONS, in this order:
#   1. An order given while Tuppr is off moves nothing, and is taken up when it
#      is switched on. One for what the machines run already moves nothing.
#   2. A database with a copy short holds an upgrade back.
#   3. One worker goes first. The rest wait for our tests, and Tuppr does not
#      take the first one back, however often it starts.
#   4. Then the rest move, also when it is cut off halfway, and each is still
#      what it was built as.
#   5. Then Kubernetes moves, not before, and no machine restarts for it.
#
# Earlier trials asked about the fence around Tuppr and about a stolen key. What
# they found is on #1520.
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
# As many control planes as a site has: Tuppr runs on them, so it has somewhere
# to go while its own is upgraded.
controls=("$network.2" "$network.3" "$network.4") workers=("$network.5")
control="${controls[0]}"
image_file=modules/infrastructure/machine-image/machine-image.tf
namespace=tuppr
# In full: Kubernetes' own kustomize has a kind of the same short name.
layers=kustomizations.kustomize.toolkit.fluxcd.io

work="$(mktemp -d)"
cluster() {
	sudo env "HOME=$HOME" "$work/talosctl" cluster "$@" --name "$name" --state "$work/state"
}
finish() {
	local ended=$?
	if [ -d "$work/state" ]; then
		if [ "$ended" != 0 ] && [ -f "$work/kubeconfig" ]; then
			echo "What was asked of Tuppr, what it said, and what Kubernetes warned of:"
			kubectl get talosupgrades,kubernetesupgrades -o yaml || true
			kubectl get "$layers,helmreleases" --all-namespaces || true
			kubectl -n "$namespace" logs deployment/tuppr --tail=200 || true
			echo "What its jobs said last, the newest first:"
			find "$work" -name 'said-*' -printf '%T@ %p\n' | sort -rn | head -n 3 | cut -d' ' -f2 | xargs -r tail -n 60 || true
			kubectl get pods --all-namespaces --output wide || true
			kubectl get events --all-namespaces --field-selector type=Warning || true
			echo "What each container that keeps stopping said before it did:"
			kubectl get pods --all-namespaces -o json |
				jq -r '.items[] | .metadata as $pod | .status.containerStatuses[]? | select(.restartCount > 0 and (.ready | not)) | "\($pod.namespace) \($pod.name) \(.name)"' |
				while read -r of pod container; do
					kubectl -n "$of" logs "$pod" --container "$container" --previous --tail=40 </dev/null || true
				done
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
kubernetes="$(pinned KUBERNETES_VERSION)" kubernetes_to=1.37.4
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
	--controlplanes "${#controls[@]}" --memory 4GB --workers "${#workers[@]}" --memory-workers 3GB \
	--disk 20480 --disk-preallocate=false \
	--with-cluster-discovery=false --skip-k8s-node-readiness-check --wait-timeout 10m \
	--talosconfig "$work/talosconfig" --skip-kubeconfig
sudo chown "$(id -u)" "$work/talosconfig"
export TALOSCONFIG="$work/talosconfig" KUBECONFIG="$work/kubeconfig"
ask() { "$work/talosctl" --endpoints "$control" --nodes "$@"; }
ask "$control" kubeconfig "$KUBECONFIG"

# This checkout's and not the release's: Talos 1.15's kernel does not run the
# Cilium of v2026.12.57, so a site has the newer one before it moves (#1520).
kubectl apply -f modules/infrastructure/cluster/cni/cilium.yaml
kubectl -n kube-system rollout status daemonset/cilium --timeout=5m
kubectl wait nodes --all --for=condition=Ready --timeout=5m

# --- What a site has ----------------------------------------------------------

controllers=infrastructure/controllers
kubectl apply -f "$controllers/priority-classes.yaml" -f "$controllers/uncounted-pods.yaml"
kubectl apply --server-side -f infrastructure/flux-system/namespace.yaml -f infrastructure/flux-system/gotk-components.yaml
kubectl -n flux-system rollout status deployment --timeout=5m
kubectl apply -f "$controllers/closed-system.yaml" -f "$controllers/closed-tuppr.yaml" -f "$controllers/tuppr-placement.yaml"

# The site's source, and the layer that its first step waits for.
kubectl apply -f - <<SOURCE
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata:
  name: flux-system
  namespace: flux-system
spec:
  interval: 1m
  url: https://github.com/fensberg/homelab
  ref:
    branch: main
---
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: infra-configs
  namespace: flux-system
spec:
  interval: 1m
  path: ./infrastructure/flux-system
  prune: false
  sourceRef:
    kind: GitRepository
    name: flux-system
SOURCE
kubectl -n flux-system wait "$layers/infra-configs" --for=condition=Ready --timeout=5m

# The kind a database is, with nothing behind it: what is asked is whether Tuppr
# looks, and it reads two numbers.
kubectl apply -f - <<KIND
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: clusters.postgresql.cnpg.io
spec:
  group: postgresql.cnpg.io
  names:
    kind: Cluster
    listKind: ClusterList
    plural: clusters
    singular: cluster
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          x-kubernetes-preserve-unknown-fields: true
KIND
kubectl wait crd/clusters.postgresql.cnpg.io --for=condition=Established --timeout=1m
# database READY: how many of its two copies are.
database() {
	kubectl apply -f - <<DATABASE
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: state
  namespace: default
spec:
  instances: 2
status:
  readyInstances: $1
DATABASE
}
database 2

# --- Tuppr --------------------------------------------------------------------

kubectl apply -f "$controllers/tuppr.yaml"
kubectl -n "$namespace" wait helmrelease/tuppr --for=condition=Ready --timeout=5m
key=tuppr-talosconfig
[ "$(kubectl -n "$namespace" get deployment tuppr -o jsonpath='{.spec.replicas}')" = 0 ] || fail "Tuppr is installed switched on"

# Its key can do anything to a machine, so it is there while an upgrade is under
# way: it comes when Tuppr does, and goes before it.
switch_on() {
	kubectl -n "$namespace" scale deployment/tuppr --replicas=1
	kubectl apply -f - <<KEY
apiVersion: talos.dev/v1alpha1
kind: ServiceAccount
metadata:
  name: $key
  namespace: $namespace
spec:
  roles: [os:admin]
KEY
	kubectl -n "$namespace" rollout status deployment/tuppr --timeout=5m
}
switch_off() {
	kubectl -n "$namespace" delete serviceaccounts.talos.dev "$key" --wait --timeout=2m
	kubectl -n "$namespace" wait "secret/$key" --for=delete --timeout=2m ||
		fail "Tuppr has its key with nothing to do"
	kubectl -n "$namespace" scale deployment/tuppr --replicas=0
}

# released TALOS TALOSCTL KUBERNETES: the site's release says so. The trial takes
# the place of the layer that applies the steps: it fills in the values, and lets
# them go.
released() {
	sed -e '/^  suspend: true$/d' -e "s|\${TALOS_VERSION}|$1|" -e "s|\${TALOSCTL_TAG}|$2|" \
		-e "s|\${KUBERNETES_VERSION}|$3|" -e "s|\${UPGRADED_FIRST}|$first|;s|\${UNTRUSTED_ZONE}|trial/untrusted|" \
		"clusters/$SITE/upgrades.yaml" | kubectl apply -f -
}
# passed TALOS: our tests did, with the first machine at that version.
passed() { kubectl -n "$namespace" create configmap "tests-passed-$1"; }

# look: where Tuppr and its jobs are now, what each uses, and whether one was
# stopped for using too much. Kept in $work/seen, as
# "MACHINE Deployment|Job POD BYTES STOPPED".
look() {
	local machine kind pod stopped bytes
	while read -r machine kind pod stopped; do
		bytes="$(kubectl get --raw "/api/v1/nodes/$machine/proxy/stats/summary" 2>/dev/null </dev/null |
			jq -r --arg pod "$pod" '.pods[] | select(.podRef.name == $pod) | .memory.workingSetBytes // 0')" || bytes=""
		echo "$machine $kind $pod ${bytes:-0} $stopped" >>"$work/seen"
		# Tuppr takes a job away with what it said, so that is kept.
		if [ "$kind" = Job ] && kubectl -n "$namespace" logs "$pod" --tail=60 >"$work/now" 2>/dev/null </dev/null && [ -s "$work/now" ]; then
			mv "$work/now" "$work/said-$pod"
		fi
	done < <(kubectl -n "$namespace" get pods -o json 2>/dev/null | jq -r '.items[] | select(.spec.nodeName) |
		"\(.spec.nodeName) \(if any(.metadata.ownerReferences[]?; .kind == "Job") then "Job" else "Deployment" end) \(.metadata.name) \(any(.status.containerStatuses[]?; .lastState.terminated.reason == "OOMKilled" or .state.terminated.reason == "OOMKilled"))"')
}

# What a machine is now: its version, when it last started, whether it takes
# work.
machines() {
	kubectl get nodes -o json | jq -r '.items[] | "\(.metadata.name) \(.status.nodeInfo.osImage) \(.status.nodeInfo.bootID) \(.spec.unschedulable // false)"' | sort
}
# kubernetes_is VERSION WHY: every machine's is. The first trial that passed had
# Kubernetes moved before the machines, and said that it came last (#1520).
kubernetes_is() {
	local runs
	runs="$(kubectl get nodes -o json | jq -r '.items[].status.nodeInfo.kubeletVersion' | sort -u)"
	[ "$runs" = "v$1" ] || fail "$2: $(paste -sd ' ' <<<"$runs")"
}
early="Kubernetes moved before its turn"
# untouched WHY WAS: no machine changed since WAS, looked at for two minutes.
untouched() {
	for _ in {1..12}; do
		sleep 10
		[ "$(machines)" = "$2" ] || fail "$1, and a machine was touched: $(machines | paste -sd ';')"
		kubernetes_is "$kubernetes" "$early"
	done
}
is_at() {
	local at="$1" machine runs
	shift
	for machine in "$@"; do
		runs="$(ask "$machine" version --short)"
		grep -qwF -- "$at" <<<"$runs" || fail "$machine does not run $at: $runs"
		[[ " $(ask "$machine" read /proc/cmdline) " == *" talos.platform=$platform "* ]] ||
			fail "$machine was built as $platform, and started as something else"
	done
}

# says ORDER: the version it is for, whether Tuppr has seen it as it is, and what
# Tuppr says of it. ORDER is KIND/NAME.
says() {
	kubectl get "$1" -o json | jq -r '"\(.spec.talos.version // .spec.kubernetes.version) \(if .status.observedGeneration == .metadata.generation then "seen" else "unseen" end) \(.status.phase): \(.status.message)"'
}
# ordered ORDER VERSION: Flux has given it.
ordered() {
	local now=""
	for _ in {1..60}; do
		now="$(says "$1" 2>/dev/null)" || now="there is no such order"
		if [[ $now == "$2 "* ]]; then return; fi
		sleep 5
	done
	fail "Flux did not order $1 to $2: $now"
}
# completed ORDER VERSION MINUTES: it is done within them. What it says is printed
# as it changes, and once a minute when it does not, so whoever watches sees that
# it is at work.
completed() {
	local now="" before="" looked
	for ((looked = 0; looked < $3 * 6; looked++)); do
		# It does not answer while the control plane that is asked restarts.
		now="$(says "$1" 2>/dev/null)" || now="Kubernetes does not answer"
		look
		if [ "$now" != "$before" ] || ((looked % 6 == 0)); then echo "$(date -u +%T) $1: $now"; fi
		before="$now"
		case "$now" in
		"$2 seen Completed:"*) return ;;
		"$2 seen Failed:"*) fail "Tuppr gave up on $1: $now" ;;
		esac
		sleep 10
	done
	fail "$1 was not done in $3 minutes: $now"
}
# done_with STEP: Flux says that it is.
done_with() {
	kubectl -n flux-system wait "$layers/$1" --for=condition=Ready --timeout=12m ||
		fail "Flux does not say that $1 is done"
}

# The name of the one worker, which is what a site's release hands its orders.
first="$(kubectl get nodes -o json | jq -er --arg at "${workers[0]}" '.items[] | select(any(.status.addresses[]; .address == $at)) | .metadata.name')"
one=talosupgrades/first-machine rest=talosupgrades/other-machines then=kubernetesupgrades/kubernetes
# By its hash, or closed-tuppr refuses its pod.
talosctl_from="$from@sha256:e7059c6a91efeaa29613dc45ce1a0fa48573e74c2fecd4dbfb74606d2af289d9"
talosctl_to="$TO@sha256:b11cfd5c80686481e074072dfa07c4588336285be0de42dde7e67f047f857533"

echo "1. An order given while Tuppr is off"
was="$(machines)"
released "$from" "$talosctl_from" "$kubernetes"
ordered "$one" "$from"
untouched "Tuppr is off" "$was"
if kubectl get "$rest" >/dev/null 2>&1; then fail "the rest are ordered before the first is done"; fi
echo "the order is there, nothing was touched, and the steps after it are not given"
switch_on
completed "$one" "$from" 10
if kubectl get "$rest" >/dev/null 2>&1; then fail "the rest are ordered before our tests passed"; fi
passed "$from"
completed "$rest" "$from" 15
completed "$then" "v$kubernetes" 15
for step in upgrade-first-machine upgrade-other-machines upgrade-kubernetes; do done_with "$step"; done
[ "$(machines)" = "$was" ] || fail "every machine runs what was ordered, and one was touched: $(machines | paste -sd ';')"
# Flux puts back what is changed by hand, and the switch is a change by hand.
kubectl -n "$namespace" annotate --overwrite helmrelease/tuppr "reconcile.fluxcd.io/requestedAt=$(date +%s%N)"
sleep 60
[ "$(kubectl -n "$namespace" get deployment tuppr -o jsonpath='{.spec.replicas}')" = 1 ] || fail "Flux switched Tuppr off while it was on"
switch_off
echo "switched on, it says of each step that it is done, and moved nothing"

echo "2. A database with a copy short"
database 1
released "$TO" "$talosctl_to" "$kubernetes_to"
ordered "$one" "$TO"
untouched "Tuppr is off" "$was"
switch_on
for _ in {1..30}; do
	waits="$(says "$one" 2>/dev/null)" || waits=""
	[[ $waits != "$TO seen HealthChecking: "* ]] || break
	sleep 10
done
[[ $waits == "$TO seen HealthChecking: "* ]] || fail "the first machine never came to wait for the database: $waits"
untouched "a database has a copy short" "$was"
echo "nothing was touched, and it says: $waits"
database 2

echo "3. One worker first"
completed "$one" "$TO" 20
is_at "$TO" "${workers[0]}"
is_at "$from" "${controls[@]}"
was="$(machines)"
# It looks at every order again when it starts, and the one for the rest still
# names the version the first has left.
switch_off
switch_on
untouched "our tests have not passed" "$was"
[[ "$(says "$rest")" == "$from "* ]] || fail "the rest are ordered before our tests passed: $(says "$rest")"
echo "$first moved and stays where it is, and the rest wait: $(says "$rest")"

echo "4. The rest, once the tests have passed"
passed "$TO"
ordered "$rest" "$TO"
# An upgrade that takes too long loses its key and whoever would use it. That
# may come at the worst moment, so it is done at that one: with a machine being
# changed. The site has to stand then, whatever version each machine is at.
for _ in {1..120}; do
	at="$(says "$rest" 2>/dev/null)" || at=""
	case "$at" in *" seen Draining:"* | *" seen Upgrading:"* | *" seen Rebooting:"* | "$TO seen Completed:"* | *" seen Failed:"*) break ;; esac
	sleep 5
done
case "$at" in
*" seen Draining:"* | *" seen Upgrading:"* | *" seen Rebooting:"*) echo "cut off while it says: $at" ;;
*) fail "no machine was being changed, so nothing was cut off: $at" ;;
esac
switch_off
same=0 before=""
for _ in {1..60}; do
	now="$(machines 2>/dev/null)" || now=""
	ready="$(kubectl get nodes -o json 2>/dev/null | jq '[.items[].status.conditions[] | select(.type == "Ready") | .status == "True"] | all')" || ready=false
	if [ "$ready" = true ] && [ -n "$now" ] && [ "$now" = "$before" ]; then same=$((same + 1)); else same=0; fi
	before="$now"
	[ "$same" -lt 12 ] || break
	sleep 10
done
[ "$same" -ge 12 ] || fail "cut off halfway, the machines did not come to rest: $(paste -sd ';' <<<"$before")"
for machine in "${controls[@]}" "${workers[@]}"; do
	runs="$(ask "$machine" version --short)"
	grep -qwF -e "$from" -e "$TO" <<<"$runs" || fail "cut off halfway, $machine runs neither $from nor $TO: $runs"
done
kubernetes_is "$kubernetes" "$early"
echo "cut off, every machine is there and works: $(paste -sd ';' <<<"$before")"
switch_on
completed "$rest" "$TO" 40
kubernetes_is "$kubernetes" "$early"
is_at "$TO" "${controls[@]}" "${workers[@]}"
kubectl wait nodes --all --for=condition=Ready --timeout=5m
was="$(machines)"
if grep -q ' true$' <<<"$was"; then fail "a machine was left without work: $(paste -sd ';' <<<"$was")"; fi
for machine in "${controls[@]}" "${workers[@]}"; do
	config="$(ask "$machine" get machineconfig v1alpha1 -o jsonpath='{.spec}')"
	grep -qF "$installer:$TO" <<<"$config" ||
		fail "$machine's configuration does not name $installer:$TO, so a converge and Tuppr would each undo the other"
done

echo "5. Kubernetes, $kubernetes to $kubernetes_to"
completed "$then" "v$kubernetes_to" 25
kubectl wait nodes --all --for=condition=Ready --timeout=5m
kubernetes_is "$kubernetes_to" "a machine's Kubernetes is not v$kubernetes_to"
for machine in "${controls[@]}"; do
	runs="$(kubectl --server "https://$machine:6443" version -o json | jq -r .serverVersion.gitVersion)"
	[ "$runs" = "v$kubernetes_to" ] || fail "the API server of $machine is not v$kubernetes_to: $runs"
done
# It moves programs and not machines: none of them starts again for it.
[ "$(machines)" = "$was" ] || fail "a machine started again, or was left without work: $(machines | paste -sd ';')"
for step in upgrade-first-machine upgrade-other-machines upgrade-kubernetes; do done_with "$step"; done
switch_off
echo "Kubernetes is at v$kubernetes_to on every machine, none of them restarted, and Flux says that every step is done"

if grep ' true$' "$work/seen"; then fail "Tuppr or a job of its was stopped for using too much memory"; fi
echo "where they ran, and the most each used:"
awk '{key = $2 " on " $1; if ($4 + 0 > most[key] + 0) most[key] = $4; else most[key] += 0} END {for (key in most) printf "%s: %d MiB\n", key, most[key] / 1048576}' "$work/seen" | sort
allowed="$(kubectl get nodes -l node-role.kubernetes.io/control-plane -o name | cut -d/ -f2)"
if grep -vwFf <(printf '%s\n' "$allowed") "$work/seen"; then fail "Tuppr's key was on a machine that is no control plane"; fi
echo "Every step went as it is written, from $from to $TO and from $kubernetes to $kubernetes_to."
