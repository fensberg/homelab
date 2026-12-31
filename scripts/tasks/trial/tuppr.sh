#!/usr/bin/env bash
#
# task trial:tuppr SITE=<site>: whether Tuppr can upgrade machines like a
# site's (#1520). It builds four, has Tuppr move them, and removes them. It
# goes when Tuppr is chosen or refused: what is worth keeping of it moves to
# the mock-up (scripts/tasks/mock-up.sh).
#
# ONLY WHAT IS OURS is asked. Its publisher tries an upgrade on machines of its
# own at every change. Ours start from the site's disk image, on the site's
# network, and are nocloud, which the wrong installer turns into something else
# (#1508).
#
# FIRST THE FENCE, with nothing behind it: the Talos API is closed, nobody is
# given a key, and nobody becomes Flux or starts anything beside Tuppr. Then
# FIVE QUESTIONS, in this order:
#   1. A version that is not there: no machine is touched.
#   2. One worker goes first, and the rest wait until our tests have passed.
#   3. Then the rest move, and each is still what it was built as.
#   4. Then Kubernetes moves, and no machine restarts for it.
#   5. Its key is there while an upgrade is due, and not before or after.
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
# By its version alone: the chart names its image by hash itself, and prints its
# own when it is fetched.
chart=oci://ghcr.io/home-operations/charts/tuppr chart_version=0.5.18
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
			kubectl get talosupgrades,kubernetesupgrades -o yaml || true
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

# --- The fence ----------------------------------------------------------------

echo "0. The fence, before there is anything behind it"
# reaches NAMESPACE ACCOUNT WHERE: open or refused, for a pod like that. A
# connection the network drops is never answered; anything else that goes wrong
# is no answer to what is asked here.
asks=0
reaches() {
	local pod="asks-$((asks += 1))" is="" said
	kubectl -n "$1" run "$pod" --restart=Never --image=registry.k8s.io/e2e-test-images/agnhost:2.61@sha256:101f3357d1ad890c3090e78ea6c6a47dc5137cbe19836796e13d5dcb2b84d2e6 \
		--overrides "{\"spec\": {\"serviceAccountName\": \"$2\"}}" -- connect "$3" --timeout=5s >/dev/null
	for _ in {1..60}; do
		is="$(kubectl -n "$1" get pod "$pod" -o jsonpath='{.status.phase}')"
		case "$is" in Succeeded | Failed) break ;; esac
		sleep 2
	done
	said="$(kubectl -n "$1" logs "$pod")"
	case "$is $said" in
	Succeeded*) answer=open ;;
	"Failed TIMEOUT") answer=refused ;;
	*) fail "a pod of $1 as $2 did not say whether it reaches $3: $is $said" ;;
	esac
}
# held OPEN|REFUSED NAMESPACE ACCOUNT WHERE
held() {
	reaches "$2" "$3" "$4"
	echo "a pod of $2 as $3 to $4: $answer"
	[ "$answer" = "$1" ] || fail "a pod of $2 as $3 finds $4 $answer, and it has to be $1"
}
approver=kubelet-certificate-approver
# Names are asked for below, so what answers them is up.
kubectl -n kube-system rollout status deployment/coredns --timeout=5m
kubectl create namespace arc-runners
kubectl create serviceaccount "$approver" --namespace kube-system
kubectl create serviceaccount "$approver" --namespace default
# Open first, or a refusal afterwards says nothing. By Talos's own Service too,
# which a rule on addresses alone would miss.
everywhere=("$control:50000" "${controls[1]}:50000" "${workers[0]}:50000" "talos.default.svc.cluster.local:50000")
for where in "${everywhere[@]}"; do held open default default "$where"; done

kubectl apply -f infrastructure/controllers/closed-talos-api.yaml
# It is in force on a machine a moment after it is made.
for _ in {1..12}; do
	reaches default default "$control:50000"
	[ "$answer" != refused ] || break
	sleep 5
done
for where in "${everywhere[@]}"; do
	held refused default default "$where"
	held refused kube-system default "$where"
	held open arc-runners default "$where"
	held open kube-system "$approver" "$where"
done
held refused default "$approver" "$control:50000"
# And nothing else is taken from anybody.
held open default default "$control:6443"
held open default default "kubernetes.default.svc.cluster.local:443"

kubectl create namespace asks-for-a-key
kubectl apply -f infrastructure/controllers/undeclared-talos-keys.yaml
key_asked() {
	kubectl create -f - <<KEY
apiVersion: talos.dev/v1alpha1
kind: ServiceAccount
metadata:
  name: anybodys
  namespace: asks-for-a-key
spec:
  roles: [os:admin]
KEY
}
# In force a moment after it is made: until then it lets one in.
for _ in {1..12}; do
	if said="$(key_asked 2>&1)"; then
		kubectl -n asks-for-a-key delete serviceaccounts.talos.dev anybodys
		sleep 5
	else
		break
	fi
done
grep -qF "main declares no such key" <<<"$said" || fail "a key that main does not declare was not refused: $said"
echo "a key that main does not declare is refused"

# Tuppr is not named in either yet, so both make way for what follows.
kubectl delete -f infrastructure/controllers/undeclared-talos-keys.yaml -f infrastructure/controllers/closed-talos-api.yaml

# --- Flux, and nobody else ----------------------------------------------------

echo "0b. Nobody becomes Flux, and all of it still starts"
# refused RULE WHO ASKS...: somebody who may do everything asks, and that rule
# says no.
refused() {
	local rule="$1" who="$2" said
	shift 2
	if said="$(kubectl --as="$who" --as-group=computers "$@" 2>&1)"; then fail "$who was let do this: $*"; fi
	grep -qF "'$rule'" <<<"$said" || fail "$who was refused, and not by $rule: $said"
	echo "$rule refuses $who: $*"
}
kubectl create clusterrolebinding computers --clusterrole=cluster-admin --group=computers
# Flux names one of these for its pods, and none is made without it.
kubectl apply -f infrastructure/controllers/priority-classes.yaml
kubectl apply --server-side -f infrastructure/flux-system/namespace.yaml -f infrastructure/flux-system/gotk-components.yaml
kubectl -n flux-system rollout status deployment --timeout=5m

kubectl apply -f scripts/tasks/trial/closed-system.yaml -f scripts/tasks/trial/closed-tuppr.yaml -f scripts/tasks/trial/closed-runners.yaml \
	-f scripts/tasks/trial/tuppr-placement.yaml
stranger=system:serviceaccount:default:default
as_flux='{"spec": {"serviceAccountName": "kustomize-controller"}}'
image=registry.k8s.io/pause:3.10
# In force a moment after they are made, each by itself.
for _ in {1..12}; do
	if kubectl --as="$stranger" --as-group=computers -n flux-system run becomes-flux --dry-run=server --image="$image" >/dev/null 2>&1 ||
		kubectl --as="$stranger" --as-group=computers -n arc-runners run beside-a-converge --dry-run=server --image="$image" >/dev/null 2>&1 ||
		kubectl --as="$stranger" --as-group=computers -n tuppr run beside-the-key --dry-run=server --image="$image" >/dev/null 2>&1; then
		sleep 5
	else
		break
	fi
done
refused closed-system "$stranger" -n flux-system run becomes-flux --image="$image" --overrides="$as_flux"
refused closed-system "$stranger" -n kube-system run becomes-a-controller --image="$image"
refused closed-system "$stranger" -n flux-system create deployment becomes-flux --image="$image"
refused closed-system "$stranger" -n flux-system exec deployment/kustomize-controller -- true
refused closed-system "$stranger" -n flux-system create token kustomize-controller
cloud=system:serviceaccount:kube-system:cloud-controller
refused closed-system "$cloud" -n kube-system create token replicaset-controller
kubectl --as="$cloud" --as-group=computers -n kube-system create token node-controller >/dev/null ||
	fail "a cloud controller is refused the token of its own worker, and cannot do its work"
refused closed-system "$stranger" -n kube-system patch configmap cilium-config --type=merge --patch='{"data": {"enable-policy": "never"}}'
refused closed-system "$stranger" -n flux-system create secret generic cluster-vars
refused closed-runners "$stranger" -n arc-runners run beside-a-converge --image="$image"
refused closed-runners "$stranger" -n arc-runners create deployment beside-a-converge --image="$image"
refused closed-runners "$stranger" -n arc-runners create token default
refused closed-tuppr "$stranger" -n "$namespace" create deployment beside-the-key --image="$image"

# What the site stands on is stopped, and comes back by itself.
kubectl -n flux-system delete pods --all --wait --timeout=3m
kubectl -n kube-system delete pods --selector k8s-app=cilium --wait --timeout=3m
kubectl -n kube-system rollout restart deployment
for of in flux-system kube-system; do kubectl -n "$of" rollout status deployment --timeout=5m; done
kubectl -n kube-system rollout status daemonset --timeout=5m
kubectl wait nodes --all --for=condition=Ready --timeout=5m

# Flux keeps itself, from this public repository, as it does on a site. One
# setting is changed by hand, and Flux puts it back.
grace() { kubectl -n flux-system get deployment notification-controller -o jsonpath='{.spec.template.spec.terminationGracePeriodSeconds}'; }
declared="$(grace)"
kubectl -n flux-system patch deployment notification-controller --type=merge \
	--patch "{\"spec\": {\"template\": {\"spec\": {\"terminationGracePeriodSeconds\": $((declared + 7))}}}}"
kubectl apply -f - <<SOURCE
apiVersion: source.toolkit.fluxcd.io/v1
kind: GitRepository
metadata:
  name: trial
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
  name: trial
  namespace: flux-system
spec:
  interval: 1m
  path: ./infrastructure/flux-system
  prune: false
  sourceRef:
    kind: GitRepository
    name: trial
SOURCE
for _ in {1..30}; do
	[ "$(grace)" != "$declared" ] || break
	sleep 10
done
[ "$(grace)" = "$declared" ] ||
	fail "Flux did not put back what was changed by hand: $(kubectl -n flux-system get kustomization.kustomize.toolkit.fluxcd.io trial -o jsonpath='{.status.conditions}')"
kubectl -n flux-system rollout status deployment --timeout=5m
echo "Flux and the network came back, and Flux keeps itself, with both rules in force. They stay for all that follows."

# --- Tuppr --------------------------------------------------------------------

# It is given no right to read every kind there is, which is the chart's own
# default and takes in every Secret: only what the check below asks of.
cat >"$work/values.yaml" <<VALUES
rbac:
  healthCheckRules:
    - apiGroups: [""]
      resources: [configmaps]
      verbs: [get, list, watch]
# With a ceiling, because its namespace sends it to the control planes, which
# are small and hold the cluster's own database.
resources:
  requests:
    cpu: 10m
    memory: 64Mi
  limits:
    memory: 128Mi
VALUES
# tuppr_is PODS KEY: how many of it run, and whether Talos makes it a key.
tuppr_is() {
	helm upgrade --install tuppr "$chart" --version "$chart_version" --namespace "$namespace" \
		--values "$work/values.yaml" --set "replicaCount=$1" --set "talosServiceAccount.create=$2" \
		--wait --timeout 5m
}
# Its key can do anything to a machine, and nothing less may upgrade one. So
# with nothing due there is no key, and nothing runs that could use one.
key=tuppr-talosconfig
put_away() {
	tuppr_is 0 false
	kubectl -n "$namespace" wait "secret/$key" --for=delete --timeout=2m ||
		fail "Tuppr has its key with nothing to do"
}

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
# asked: how long the first control plane's API server waited for etcd so far,
# in seconds, and how often it asked.
asked() {
	kubectl --server "https://$control:6443" get --raw /metrics |
		awk '/^etcd_request_duration_seconds_sum/ {sum += $NF} /^etcd_request_duration_seconds_count/ {count += $NF} END {print sum + 0, count + 0}'
}
# etcd_took WAS NOW: the mean between two of those.
etcd_took() { awk '{asked = $4 - $2; if (asked > 0) printf "%.1f ms over %d requests", ($3 - $1) * 1000 / asked, asked; else print "nothing was asked"}' <<<"$1 $2"; }

# By its hash, or closed-tuppr refuses its pod: Tuppr names it by its tag.
talosctl="$from@sha256:e7059c6a91efeaa29613dc45ce1a0fa48573e74c2fecd4dbfb74606d2af289d9"
# upgrade NAME VERSION [SPEC [HOW]]: what Tuppr is asked, with more of its spec
# as YAML indented by two, and more for kubectl.
upgrade() {
	kubectl apply ${4:+"$4"} -f - <<ORDER
apiVersion: tuppr.home-operations.com/v1alpha1
kind: TalosUpgrade
metadata:
  name: $1
spec:
  talos:
    version: $2
  talosctl:
    image:
      repository: ghcr.io/siderolabs/talosctl
      tag: $talosctl
${3:-}
ORDER
}
# What a machine is now: its version, when it last started, whether it takes
# work.
machines() {
	kubectl get nodes -o json | jq -r '.items[] | "\(.metadata.name) \(.status.nodeInfo.osImage) \(.status.nodeInfo.bootID) \(.spec.unschedulable // false)"' | sort
}
kind=talosupgrade
phase() { kubectl get "$kind" "$1" -o jsonpath='{.status.phase}: {.status.message}'; }
# completed NAME MINUTES: it is done within them. What it says is printed as it
# changes, and once a minute when it does not, so whoever watches sees that it
# is at work.
completed() {
	local now="" before="" looked
	for ((looked = 0; looked < $2 * 6; looked++)); do
		# It does not answer while the control plane that is asked restarts.
		now="$(phase "$1" 2>/dev/null)" || now="Kubernetes does not answer"
		look
		if [ "$now" != "$before" ] || ((looked % 6 == 0)); then echo "$(date -u +%T) $1: $now"; fi
		before="$now"
		case "$now" in
		Completed:*) return ;;
		Failed:*) fail "Tuppr gave up on $1: $now" ;;
		esac
		sleep 10
	done
	fail "$1 was not done in $2 minutes: $now"
}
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

put_away
before="$(asked)"
sleep 60
echo "without Tuppr, etcd answers in $(etcd_took "$before" "$(asked)")"
tuppr_is 1 true
look
on="$(cut -d' ' -f1 "$work/seen" | sort -u)"
grep -qxF "node/$on" <<<"$(kubectl get nodes -l node-role.kubernetes.io/control-plane -o name)" ||
	fail "Tuppr is not on a control plane: $on"
kubectl -n "$namespace" get secret "$key" -o name || fail "Tuppr is due and was given no key"

# Its pod is ready a moment before an order reaches it, and an order that did
# not reach it is not one that it refused.
for _ in {1..24}; do
	if answer="$(upgrade answers "$TO" "" --dry-run=server 2>&1)"; then
		answer=""
		break
	fi
	sleep 5
done
[ -z "$answer" ] || fail "Tuppr takes no order: $answer"

echo "1. A version that is not there"
was="$(machines)"
# Of the same minor, so what refuses it is that it is not there.
missing="${from%.*}.99"
if answer="$(upgrade not-there "$missing" 2>&1)"; then
	before="$(asked)"
	untouched "$missing is not there" "$was"
	echo "with Tuppr trying again and again, etcd answers in $(etcd_took "$before" "$(asked)")"
	# One that cannot begin touches nothing either, and that is not an answer.
	[ -n "$(kubectl get talosupgrade not-there -o jsonpath='{.status.phase}')" ] ||
		fail "Tuppr never took up the order for $missing, so nothing was tried"
	echo "nothing was touched, and it says: $(phase not-there)"
	[ "$(kubectl get talosupgrade not-there -o jsonpath='{.status.phase}')" != Completed ] ||
		fail "it says that it moved the machines to $missing, which is not there"
	kubectl delete talosupgrade not-there --wait --timeout=2m
else
	grep -qF "denied the request" <<<"$answer" || fail "the order for $missing did not reach Tuppr: $answer"
	echo "the order itself was refused: $answer"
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
completed first 20
is_at "$TO" "${workers[0]}"
is_at "$from" "${controls[@]}"
was="$(machines)"
# Tuppr rests of itself for two minutes after another order, and then fetches.
# Neither is our tests holding it, so it is seen to wait for them first.
for _ in {1..30}; do
	waits="$(phase rest)"
	[[ $waits != "HealthChecking: Waiting for health checks: "* ]] || break
	sleep 10
done
[[ $waits == "HealthChecking: Waiting for health checks: "* ]] ||
	fail "the rest never came to wait for our tests: $waits"
untouched "our tests have not passed" "$was"
echo "$first moved and the rest wait: $(phase rest)"

echo "3. The rest, once the tests have passed"
kubectl create configmap tests-passed --namespace default --from-literal="on=$TO"
# An upgrade that takes too long loses its key and whoever would use it. That
# may come at the worst moment, so it is done at that one: with a machine being
# changed. The site has to stand then, whatever version each machine is at.
for _ in {1..90}; do
	at="$(phase rest 2>/dev/null)" || at=""
	case "$at" in Draining:* | Upgrading:* | Rebooting:* | Completed:* | Failed:*) break ;; esac
	sleep 5
done
case "$at" in
Draining:* | Upgrading:* | Rebooting:*) echo "cut off while it says: $at" ;;
*) fail "no machine was being changed, so nothing was cut off: $at" ;;
esac
put_away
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
echo "cut off, every machine is there and works: $(paste -sd ';' <<<"$before")"
tuppr_is 1 true
completed rest 40
is_at "$TO" "${controls[@]}" "${workers[@]}"
kubectl wait nodes --all --for=condition=Ready --timeout=5m
if grep -q ' true$' <<<"$(machines)"; then fail "a machine was left without work: $(machines | paste -sd ';')"; fi
for machine in "${controls[@]}" "${workers[@]}"; do
	config="$(ask "$machine" get machineconfig v1alpha1 -o jsonpath='{.spec}')"
	grep -qF "$installer:$TO" <<<"$config" ||
		fail "$machine's configuration does not name $installer:$TO, so a converge and Tuppr would each undo the other"
done

echo "4. Kubernetes, $kubernetes to $kubernetes_to"
# With the talosctl of what the machines run now: an older one refuses a Talos
# that it does not know, before it changes anything.
talosctl="$TO@sha256:b11cfd5c80686481e074072dfa07c4588336285be0de42dde7e67f047f857533"
was="$(machines)"
kubectl apply -f - <<ORDER
apiVersion: tuppr.home-operations.com/v1alpha1
kind: KubernetesUpgrade
metadata:
  name: kubernetes
spec:
  kubernetes:
    version: v$kubernetes_to
  talosctl:
    image:
      repository: ghcr.io/siderolabs/talosctl
      tag: $talosctl
ORDER
kind=kubernetesupgrade
completed kubernetes 20
kubectl wait nodes --all --for=condition=Ready --timeout=5m
runs="$(kubectl get nodes -o json | jq -r '.items[].status.nodeInfo.kubeletVersion' | sort -u)"
[ "$runs" = "v$kubernetes_to" ] || fail "a machine's Kubernetes is not v$kubernetes_to: $(paste -sd ' ' <<<"$runs")"
for machine in "${controls[@]}"; do
	runs="$(kubectl --server "https://$machine:6443" version -o json | jq -r .serverVersion.gitVersion)"
	[ "$runs" = "v$kubernetes_to" ] || fail "the API server of $machine is not v$kubernetes_to: $runs"
done
# It moves programs and not machines: none of them starts again for it.
[ "$(machines)" = "$was" ] || fail "a machine started again, or was left without work: $(machines | paste -sd ';')"
echo "Kubernetes is at v$kubernetes_to on every machine, and none of them restarted"

if grep ' true$' "$work/seen"; then fail "Tuppr or a job of its was stopped for using too much memory"; fi
echo "where they ran, and the most each used:"
awk '{key = $2 " on " $1; if ($4 + 0 > most[key] + 0) most[key] = $4; else most[key] += 0} END {for (key in most) printf "%s: %d MiB\n", key, most[key] / 1048576}' "$work/seen" | sort
allowed="$(kubectl get nodes -l node-role.kubernetes.io/control-plane -o name | cut -d/ -f2)"
if grep -vwFf <(printf '%s\n' "$allowed") "$work/seen"; then fail "Tuppr's key was on a machine that is no control plane"; fi

# A thief takes it while it is there, and has a longer one made with it.
umask 077
kubectl -n "$namespace" get secret "$key" -o jsonpath='{.data.config}' | base64 -d >"$work/stolen"
thief() { "$work/talosctl" --talosconfig "$work/$1" --endpoints "$control" --nodes "$control" "${@:2}"; }
thief stolen version --short >/dev/null || fail "the stolen key opens nothing, so nothing is shown by it"
thief stolen config new "$work/made" --roles os:admin --crt-ttl 8760h
cp "$KUBECONFIG" "$work/old-kubeconfig"

echo "5. Its key, once it is done"
put_away
# Whoever could still ask it for an upgrade gets no answer.
for _ in {1..24}; do
	answer="$(upgrade later "$TO" "" --dry-run=server 2>&1)" || break
	answer=""
	sleep 5
done
grep -qF "failed calling webhook" <<<"$answer" ||
	fail "Tuppr takes an order while it is put away, or it was refused for something else: $answer"
echo "its key is gone, and an order is refused: $answer"

echo "6. Its key was stolen"
thief made version --short >/dev/null || fail "the key made with the stolen one opens nothing"
echo "putting Tuppr away takes nothing from a thief: the key made with the stolen one is good for a year"
began=$SECONDS
# It says the new authorities' private keys, and everybody reads this log.
ask "$control" rotate-ca --dry-run=false --with-docs=false --with-examples=false \
	--control-plane-nodes "$(paste -sd , < <(printf '%s\n' "${controls[@]}"))" --worker-nodes "$(paste -sd , < <(printf '%s\n' "${workers[@]}"))" \
	--output "$work/talosconfig.new" >"$work/rotated" 2>&1 ||
	fail "the authorities were not replaced: $(grep -vE '(ca|crt|key):' "$work/rotated")"
export TALOSCONFIG="$work/talosconfig.new"
ask "$control" kubeconfig --force "$KUBECONFIG"
echo "both signing authorities were replaced in $((SECONDS - began)) seconds"
for one in stolen made; do
	if said="$(thief "$one" version --short 2>&1)"; then fail "the $one key still opens a machine"; fi
	grep -qiE 'x509|certificate|tls:' <<<"$said" || fail "the $one key was refused for something else: $said"
done
if said="$(kubectl --kubeconfig "$work/old-kubeconfig" get nodes 2>&1)"; then fail "the old admin credential still opens the cluster"; fi
grep -qiE 'x509|certificate|tls:|logged in|Unauthorized' <<<"$said" || fail "the old admin credential was refused for something else: $said"
echo "the stolen key, the one made with it and the old admin credential are all refused"
# What runs trusts the new one too, or the site is not there any more.
kubectl wait nodes --all --for=condition=Ready --timeout=5m
for of in flux-system kube-system; do
	kubectl -n "$of" rollout restart deployment
	kubectl -n "$of" rollout status deployment --timeout=5m
done
kubectl -n kube-system rollout restart daemonset
kubectl -n kube-system rollout status daemonset --timeout=5m
tuppr_is 1 true
kubectl -n "$namespace" wait "secret/$key" --for=create --timeout=2m
put_away
echo "the cluster works on the new ones, $((SECONDS - began)) seconds after it began, and Tuppr is given a new key"
echo "Tuppr moved every machine from $from to $TO, one worker first."
