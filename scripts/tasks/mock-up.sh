#!/usr/bin/env bash
#
# task mock-up SITE=<site> [UPDATES="<chart> ..."]: a small copy of the site,
# built to be tried on and torn down when the command ends (#1409).
#
# Real Talos machines, by Talos's own command and the way its own tests build
# them: the site's own disk image without the overlay, held to the hash we
# recorded, at the versions of the release the site runs, and by that release's
# own talosctl. Then the site's network, and Flux's install.
#
# THEN THE UPDATES, one chart after another. Each is put on it as main has it,
# which is what the site runs, and moved to what this checkout has, by the Flux
# that would move it on the site. Which charts there are, and all that is known
# of one, is read from the cluster's own list as Flux reads it, and nothing
# here names one. mock-up/works/<chart>.sh says how to tell that it works, and
# is asked at every step. Without UPDATES, every chart that has one is tried.
#
# The network is the one that Flux does not move: it has to be there before
# Flux is. A converge gives it to a site, from a file made of its chart
# (modules/infrastructure/cluster/cilium.tf), so here it is given the same way,
# and taken through the same steps.
#
# So is Talos, which the machines themselves run. Tuppr moves it, one machine
# after another (clusters/<site>/upgrades.yaml), and here that is done by the same command.
# And so is Kubernetes, which Tuppr moves with one command for all of them.
#
# FOUR STEPS. The version the site runs. The update. The same update with
# images that are not there, which has to be refused: were it called ready,
# "works" would mean nothing here. And the site's version once more, because an
# update that breaks a site is reverted. That revert is the hardest one there
# is: of an update that has run, and may have rewritten what the version before
# it reads, and that then failed.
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
host="$network.1" control="$network.2" workers=("$network.3" "$network.4")
port=5000 charts_port=5001
here="$PWD/scripts/tasks/mock-up"
network_file=modules/infrastructure/cluster/cni/cilium.yaml
the_network="$(basename "$network_file" .yaml)"
the_machines=talos
the_kubernetes=kubernetes
image_file=modules/infrastructure/machine-image/machine-image.tf

if [ -z "${UPDATES:-}" ]; then
	UPDATES="$(cd "$here/works" && printf '%s\n' *.sh | sed 's/\.sh$//')"
fi
read -ra updates <<<"${UPDATES//$'\n'/ }"
for update in "${updates[@]}"; do
	if [ ! -f "$here/works/$update.sh" ]; then
		echo "::error::nothing says how to tell that $update works: scripts/tasks/mock-up/works/$update.sh would" >&2
		exit 1
	fi
done

work="$(mktemp -d)"
serving=
# What it means when the step that is being taken fails.
failing=
cluster() {
	sudo env "HOME=$HOME" "$work/talosctl" cluster "$@" --name "$name" --state "$work/state"
}
finish() {
	local ended=$?
	[ -z "$serving" ] || kill "$serving" || true
	if [ -d "$work/state" ]; then
		if [ "$ended" != 0 ]; then
			[ -z "$failing" ] || echo "::error::$failing"
			if [ -f "$work/kubeconfig" ]; then
				echo "What its pods are doing, and what Kubernetes warned of:"
				kubectl get pods --all-namespaces --output wide || true
				kubectl get helmreleases --all-namespaces || true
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
schematic_in() { sed -nE 's/^  dmz_schematic_id = "([0-9a-f]{64})"$/\1/p' | grep .; }
schematic="$(of_release "$image_file" | schematic_in)"
of_release "$network_file" >"$work/network.yaml"
of_release infrastructure/flux-system/namespace.yaml >"$work/flux-namespace.yaml"
of_release infrastructure/flux-system/gotk-components.yaml >"$work/flux.yaml"
echo "$SITE runs $release: Talos $talos, Kubernetes $kubernetes"

# --- Fetch --------------------------------------------------------------------

# What runs the machines, on this host: QEMU, its disk tool, and the firmware
# they start from. Not the QEMU guest agent, which would go inside a machine:
# the site's have none, on purpose, so neither do these. And envsubst, below.
sudo apt-get update -qq
sudo apt-get install -y -qq --no-install-recommends qemu-system-x86 qemu-utils ovmf gettext-base >/dev/null

read -r url hash < <(of_release modules/infrastructure/machine-image/disk-images.json |
	jq -er --arg of "/$schematic/$talos/" '.sha256 | to_entries[] | select(.key | contains($of)) | "\(.key) \(.value)"')
# fetch FILE URL HASH: what is at URL, if it is what was ordered.
fetch() {
	curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$1" "$2"
	echo "$3  $1" | sha256sum --check --quiet
}
fetch "$work/machine.qcow2" "$url" "$hash"
qemu-img convert -O raw "$work/machine.qcow2" "$work/machine.raw"

# The talosctl of the release. Another one makes machines for the Talos it came
# with, and asks for images that this one's do not.
read -r url hash < <(of_release scripts/deliveries.lock | sed -nE '/^# \[fetch: talosctl /,/^# \[end\]/ s/^(https[^ ]+) --hash=sha256:([0-9a-f]{64})$/\1 \2/p')
fetch "$work/talosctl" "$url" "$hash"
chmod +x "$work/talosctl"

# What the cluster's list puts on a site, on both sides of the change: every
# object, as Flux builds it, with a stand-in for each value Flux fills in. Only
# those are filled in: a rule's own $ is not one of them.
clusters_list=infrastructure/controllers
mapfile -t stand_ins < <(grep -E '^[A-Z_]+=' tests/flux-substitutions.env)
their_names=("${stand_ins[@]%%=*}")
filled_in() { env "${stand_ins[@]}" envsubst "${their_names[*]/#/\$}"; }
mkdir -p "$work/main" "$work/charts"
git archive origin/main infrastructure "$network_file" | tar -x -C "$work/main"
kubectl kustomize "$work/main/$clusters_list" | filled_in >"$work/before.yaml"
kubectl kustomize "$clusters_list" | filled_in >"$work/after.yaml"
for side in before after; do
	kubectl patch --local -f "$work/$side.yaml" --type merge -p '{}' -o json >"$work/$side.json"
done
# The objects of one side that jq picks, for kubectl.
of_the_list() { jq -e "select($2)" "$work/$1.json"; }

# A chart on one side: its release and where that takes it from. Then its
# namespace, name, version and repository.
chart_of() {
	jq -ers --arg name "$2" 'map(select(.kind == "HelmRelease" and .metadata.name == $name))[0] as $release
		| map(select(.kind == "HelmRepository" and .metadata.name == $release.spec.chart.spec.sourceRef.name))[0] as $from
		| if $from then $from, $release else error("the cluster'"'"'s list has no chart \($name) from a repository") end' "$work/$1.json"
}
facts_of() {
	jq -ers '[.[1].metadata.namespace, .[1].spec.chart.spec.chart, .[1].spec.chart.spec.version, .[0].spec.url] | @tsv' "$1"
}

# Every image of what a file would run, under a name nobody has.
gone_from() {
	sed -nE 's/^ *(- )?image: *"?([^" ]+)"?$/\2/p' "$1" | sort -u |
		jq -R 'sub("@.*"; "") | sub(":[^/:]*$"; "") | {name: ., newName: "\(.)-that-is-not-there"}' |
		jq -s 'unique'
}

# The chart itself, what it would run, and what the mock-up's Flux is told:
# what the site's is, with the chart taken from here.
for update in "${updates[@]}"; do
	case "$update" in "$the_network" | "$the_machines" | "$the_kubernetes") continue ;; esac
	for side in before after; do
		it="$work/$update.$side"
		chart_of "$side" "$update" >"$it.json"
		facts_of "$it.json" >"$it.facts"
		IFS=$'\t' read -r namespace chart version from <"$it.facts"
		helm pull "$chart" --repo "$from" --version "$version" --destination "$work/charts"
		jq 'select(.kind == "HelmRelease").spec.values' "$it.json" >"$it.values"
		helm template "$update" "$work/charts/$chart-$version.tgz" --namespace "$namespace" \
			--values "$it.values" --api-versions monitoring.coreos.com/v1 >"$it.rendered"
		jq --arg here "http://$host:$charts_port" \
			'if .kind == "HelmRepository" then .spec.url = $here else . end' "$it.json" >"$it.told"
		echo "$update $side: $version"
	done
	# The update with every image under a name nobody has. It is given up on
	# soon. A machine can take longer than that to say why, and is_refused
	# waits for it.
	gone_from "$work/$update.after.rendered" >"$work/$update.gone"
	jq --slurpfile gone "$work/$update.gone" 'if .kind == "HelmRelease"
		then .spec.timeout = "2m" | .spec.postRenderers += [{kustomize: {images: $gone[0]}}] else . end' \
		"$work/$update.after.told" >"$work/$update.broken.told"
done
helm repo index "$work/charts"

# The network: the file a converge applies, and what its own check of a cluster
# runs.
if [[ " ${updates[*]} " == *" $the_network "* ]]; then
	cp "$work/main/$network_file" "$work/$the_network.before.told"
	cp "$network_file" "$work/$the_network.after.told"
	for side in before after; do
		it="$work/$the_network.$side"
		cp "$it.told" "$it.rendered"
		version="$(sed -nE 's/^# chart: [^ ]+ ([^ ]+) from .*/\1/p' "$it.told" | grep .)"
		printf 'kube-system\t%s\t%s\tits own file\n' "$the_network" "$version" >"$it.facts"
		echo "$the_network $side: $version"
	done
	mkdir "$work/network-gone"
	cp "$network_file" "$work/network-gone/network.yaml"
	gone_from "$network_file" |
		jq '{resources: ["network.yaml"], images: .}' >"$work/network-gone/kustomization.yaml"
	kubectl kustomize "$work/network-gone" >"$work/$the_network.broken.told"
fi

# Talos: the installer of each side, which is what an order names to Tuppr.
# It is the one of the platform the disk image is made for.
if [[ " ${updates[*]} " == *" $the_machines "* ]]; then
	platform="$(sed -nE 's/^  image_variant = "([a-z]+)-[a-z0-9]+"$/\1/p' "$image_file" | grep .)"
	told() {
		echo "factory.talos.dev/$platform-installer/$2:$3" >"$work/$the_machines.$1.told"
		echo "image: $(<"$work/$the_machines.$1.told")" >"$work/$the_machines.$1.rendered"
		printf 'kube-system\t%s\t%s\tits installer\n' "$the_machines" "$3" >"$work/$the_machines.$1.facts"
		echo "$the_machines $1: $3"
	}
	told before "$schematic" "$talos"
	told after "$(schematic_in <"$image_file")" "$(sed -n 's/^TALOS_VERSION=//p' scripts/versions.env | grep .)"
	echo "$(<"$work/$the_machines.after.told")-that-is-not-there" >"$work/$the_machines.broken.told"
fi

# Kubernetes: what the command that moves it is told, and every image of that
# version. The broken one is the same version, of images that are not there.
if [[ " ${updates[*]} " == *" $the_kubernetes "* ]]; then
	told() {
		echo "--to=$2" >"$work/$the_kubernetes.$1.told"
		"$work/talosctl" image k8s-bundle --k8s-version "v$2" | sed 's/^/image: /' >"$work/$the_kubernetes.$1.rendered"
		printf 'kube-system\t%s\t%s\tits own images\n' "$the_kubernetes" "$2" >"$work/$the_kubernetes.$1.facts"
		echo "$the_kubernetes $1: $2"
	}
	told before "$kubernetes"
	told after "$(sed -n 's/^KUBERNETES_VERSION=//p' scripts/versions.env | grep .)"
	{
		cat "$work/$the_kubernetes.after.told"
		for part in apiserver controller-manager scheduler; do
			echo "--$part-image=registry.k8s.io/kube-$part-that-is-not-there"
		done
		echo "--kubelet-image=ghcr.io/siderolabs/kubelet-that-is-not-there"
	} >"$work/$the_kubernetes.broken.told"
fi

# What the network's own check of a cluster runs. A new Talos is a new kernel
# under the network, so it is asked after that as well.
case " ${updates[*]} " in *" $the_network "* | *" $the_machines "*)
	cilium connectivity test --print-image-artifacts >"$work/network-check"
	;;
esac

# The kinds a chart makes and does not bring. A site has them from its
# monitoring.
chart_of before kube-prometheus-stack >"$work/monitoring.json"
facts_of "$work/monitoring.json" >"$work/monitoring.facts"
IFS=$'\t' read -r _ chart version from <"$work/monitoring.facts"
helm show crds "$chart" --repo "$from" --version "$version" >"$work/monitoring-kinds.yaml"
# And those the list brings for no chart of its own, as the Gateway API's are.
of_the_list before '.kind == "CustomResourceDefinition"' >"$work/kinds.json"

# What a site holds every pod to: its priorities, and that it says what it
# needs, which is filled in for the pods that cannot say it. And what it holds
# each namespace of the list to.
of_the_list before '.kind == "PriorityClass"' >"$work/priorities.json"
of_the_list before '.kind | test("^(Mutating|Validating)AdmissionPolicy")' >"$work/admission.json"
of_the_list before '.kind == "Namespace"' >"$work/namespaces.json"

{
	"$work/talosctl" image k8s-bundle --k8s-version "v$kubernetes"
	sed -nE 's/^ *(- )?image: *"?([^" ]+)"?$/\2/p' "$work/network.yaml" "$work/flux.yaml" \
		"$work"/*.rendered
	# One a program is told of, for the pods it makes itself: as an argument, or
	# in its environment.
	sed -nE 's/^ *- "?--[a-z-]+=([^" =]+@sha256:[0-9a-f]{64})"?$/\1/p' "$work"/*.rendered
	sed -nE 's/^ *value: "?([a-z0-9-]+(\.[a-z0-9-]+)+\/[^" ]+:[^" ]+)"?$/\1/p' "$work"/*.rendered
	[ ! -f "$work/network-check" ] || cat "$work/network-check"
} | sort -u >"$work/images"
keep_images() {
	talosctl image cache-create --layout flat --cosign-signatures=false \
		--image-cache-path "$1" --images=- <"$work/images"
}
# The files of those images that are not what their name says, which is their
# hash. When a download breaks off, talosctl tries again, finds the half it
# wrote, and takes it for the whole (seen 2026-12-30, in 1.15.0 as well). It
# writes to no directory that is there already, so the second fetch has its own.
broken_off() {
	(cd "$work/images-kept/blob" && printf '%s\n' sha256-* | sed 's/^sha256-\(.*\)$/\1  &/' |
		{ sha256sum --check --quiet 2>/dev/null || true; } | sed 's/: FAILED.*//')
}
keep_images "$work/images-kept"
broken_off >"$work/broken-off"
if [ -s "$work/broken-off" ]; then
	echo "fetched again, because the download broke off: $(paste -sd ' ' "$work/broken-off")"
	keep_images "$work/images-again"
	(cd "$work/images-again/blob" && xargs cp -t "$work/images-kept/blob" -- <"$work/broken-off")
	rm -r "$work/images-again"
	broken_off >"$work/broken-off"
	if [ -s "$work/broken-off" ]; then
		echo "::error::a part of an image did not arrive whole, twice: $(paste -sd ' ' "$work/broken-off")" >&2
		exit 1
	fi
fi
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
	--config-patch-worker "@$here/worker.yaml" --extra-disks 1 \
	--controlplanes 1 --memory 4GB --workers "${#workers[@]}" --memory-workers 4GB \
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
kubectl apply -f "$work/priorities.json"
kubectl apply -f "$work/flux-namespace.yaml"
kubectl apply --server-side -f "$work/flux.yaml"
kubectl -n flux-system wait deployments --all --for=condition=Available --timeout=5m
kubectl wait pods --all --all-namespaces --for=condition=Ready --timeout=5m

# What a site has before its charts. The Secret says where alerts go, and goes
# nowhere here: each field holds its own name.
kubectl apply -f "$here/site.yaml"
kubectl apply -f "$work/namespaces.json"
kubectl -n monitoring create secret generic alerting-webhook --from-literal=webhook_url=webhook_url \
	--from-literal=heartbeat_url=heartbeat_url --from-literal=heartbeat_secret=heartbeat_secret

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

# --- The updates --------------------------------------------------------------

python3 -m http.server --bind "$host" --directory "$work/charts" "$charts_port" &
serving=$!
kubectl apply --server-side -f "$work/monitoring-kinds.yaml"
kubectl apply --server-side -f "$work/kinds.json"
# A pod a site would refuse is refused here.
kubectl apply -f "$work/admission.json"

# upgrade MACHINE FILE: the machine moved to the Talos of the installer that
# FILE names, the way Tuppr moves one. It is drained, started again, waited
# for and given its work back.
upgrade() {
	talosctl --nodes "$1" --endpoints "$control" upgrade --image "$(<"$2")" --progress plain --timeout 10m
}

# upgrade_kubernetes FILE: every machine moved to the Kubernetes that FILE
# names, by the command Tuppr runs for it. It fetches each image on each machine
# before it changes any.
upgrade_kubernetes() {
	local told
	mapfile -t told <"$1"
	talosctl --nodes "$control" --endpoints "$control" upgrade-k8s "${told[@]}"
}

# give FILE: the update as FILE tells it, the way a site is given it. A converge
# restarts the network's agents as well, because one reads its settings only
# when it starts. On a site a worker goes first.
give() {
	local machine
	if [ "$update" = "$the_machines" ]; then
		for machine in "${workers[@]}" "$control"; do upgrade "$machine" "$1"; done
		return
	fi
	if [ "$update" = "$the_kubernetes" ]; then
		upgrade_kubernetes "$1"
		return
	fi
	kubectl apply -f "$1"
	[ "$update" != "$the_network" ] || kubectl -n "$namespace" rollout restart "daemonset/$update"
}

# takes_over FILE: what was given is what runs.
takes_over() {
	local runs part parts
	if [ "$update" = "$the_machines" ]; then
		runs="$(kubectl get nodes -o jsonpath='{range .items[*]}{.status.nodeInfo.osImage}{"\n"}{end}')"
		if [ -z "$runs" ] || grep -vF "($version)" <<<"$runs"; then
			echo "::error::not every machine runs Talos $version: ${runs:-none says what it runs}" >&2
			exit 1
		fi
		return
	fi
	if [ "$update" = "$the_kubernetes" ]; then
		# Each machine's own part, and the three that run on a control plane.
		runs="$(kubectl get nodes -o jsonpath='{range .items[*]}kubelet:{.status.nodeInfo.kubeletVersion}{"\n"}{end}')"
		parts="$(kubectl -n "$namespace" get pods -l tier=control-plane -o jsonpath='{range .items[*].spec.containers[*]}{.image}{"\n"}{end}')"
		if [ -z "$runs" ] || [ -z "$parts" ] || grep -vE ":v${version//./\\.}(@|$)" <<<"$runs"$'\n'"$parts"; then
			echo "::error::not everything runs Kubernetes $version: ${runs:-no machine says what it runs} ${parts:-and no control plane does}" >&2
			exit 1
		fi
		return
	fi
	if [ "$update" = "$the_network" ]; then
		parts="$(kubectl get -f "$1" -o name | grep -E '^(daemonset|deployment)\.apps/')"
		for part in $parts; do
			kubectl -n "$namespace" rollout status "$part" --timeout=5m
		done
		return
	fi
	kubectl -n "$namespace" wait "helmrelease/$update" --for=condition=Ready --timeout=10m
	runs="$(kubectl -n "$namespace" get "helmrelease/$update" -o jsonpath='{.status.history[0].chartVersion}')"
	if [ "$runs" != "$version" ]; then
		echo "::error::$update says it is ready at ${runs:-no version}, and $version is what was asked for" >&2
		exit 1
	fi
}

# is_refused FILE: what FILE tells is given and refused. Why goes in waits, once
# a machine has said that an image is not there, or has had three minutes more
# to say it. With no way out that takes it a minute as a rule, and took longer
# than two on 2026-12-30.
is_refused() {
	if [ "$update" = "$the_machines" ]; then
		# Before anything on the machine changes, so one is enough.
		if waits="$(upgrade "${workers[0]}" "$1" 2>&1)"; then return 1; fi
		return
	fi
	if [ "$update" = "$the_kubernetes" ]; then
		if waits="$(upgrade_kubernetes "$1" 2>&1)"; then return 1; fi
		return
	fi
	give "$1"
	if [ "$update" = "$the_network" ]; then
		if kubectl -n "$namespace" rollout status "daemonset/$update" --timeout=2m; then return 1; fi
	else
		kubectl -n "$namespace" wait "helmrelease/$update" --for=condition=Ready=false --timeout=5m || return 1
	fi
	for _ in {1..36}; do
		waits="$(kubectl -n "$namespace" get pods -o \
			jsonpath='{.items[*].status.initContainerStatuses[*].state.waiting.reason} {.items[*].status.containerStatuses[*].state.waiting.reason}')"
		[[ $waits != *ImagePull* ]] || return 0
		sleep 5
	done
}

# put STEP SIDE: the update's chart as that side has it, which has to work.
put() {
	local it="$work/$update.$2"
	IFS=$'\t' read -r namespace _ version _ <"$it.facts"
	[ "$1" != before ] || kubectl get namespace "$namespace" || kubectl create namespace "$namespace"
	# The machines were made at the version the site runs.
	case "$update $1" in "$the_machines before" | "$the_kubernetes before") ;; *) give "$it.told" ;; esac
	takes_over "$it.told"
	bash "$here/works/$update.sh" "$1"
}

for update in "${updates[@]}"; do
	failing="$update as the site runs it does not work in the mock-up, so nothing was learned of the update"
	put before before
	failing="$update does not work once it is updated"
	put after after

	failing="a version of $update that cannot start was not refused, so nothing this says of an update can be believed"
	is_refused "$work/$update.broken.told" || exit 1
	# For that, and not for something else that is wrong with how it was asked.
	case "$waits" in
	*ImagePull* | *"error pulling upgrade image"* | *"failed pre-pulling images"*) echo "$update with images that are not there was refused, as it should be" ;;
	*)
		failing="a version of $update that cannot start was refused, and not for an image that is not there (${waits:-nothing waits for one}), so it was refused for something else"
		exit 1
		;;
	esac

	failing="$update works at $version and CANNOT BE TAKEN BACK: what the site runs does not work after it, so a revert would not mend a site"
	put back before
	failing=

	IFS=$'\t' read -r _ _ version _ <"$work/$update.after.facts"
	if cmp -s "$work/$update.before.told" "$work/$update.after.told"; then
		echo "$update $version works. It is what the site runs, so NOTHING WAS MOVED."
	else
		echo "$update was moved from $(cut -f3 "$work/$update.before.facts") to $version, and works. It was taken back, and that works too."
	fi
done

echo "$SITE's mock-up is up and has no way out. This host's memory, with it running:"
free -m
