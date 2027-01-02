#!/usr/bin/env bash
#
# How to tell that Talos works: its own check of a cluster says so, as an upgrade
# asks it (management/roll/tasks/health.yml), every volume of a machine is
# there, and the machine is what it was built as. Then every pod runs, and the
# network's own check passes, because a new Talos is a new kernel under it.
# Asked by scripts/tasks/mock-up.sh at each step it takes: "before", of the
# version the site runs, "after", of the update, and "back", of the site's once
# more. The same is asked at each, so it is not told which.
#
# Whether Kubernetes is Kubernetes, which Talos can ask as well, is asked by
# its publisher.
set -euo pipefail

nodes="$(kubectl get nodes -o json)"
# addresses JQ: those of the nodes it picks, with a comma between.
addresses() {
	jq -er "[.items[] | select($1) | .status.addresses[] | select(.type == \"InternalIP\").address] | join(\",\") | select(. != \"\")" <<<"$nodes"
}
controls='.metadata.labels | has("node-role.kubernetes.io/control-plane")'
control="$(addresses "$controls")"
workers="$(addresses "$controls | not")"
ask() { talosctl --endpoints "${control%%,*}" --nodes "$@"; }

ask "${control%%,*}" health --control-plane-nodes "$control" --worker-nodes "$workers" --wait-timeout 10m

# Talos says to look at these around an update. The one a site's workers keep
# their data on is there by name, or there would be nothing to keep.
volumes="$(ask "$control,$workers" get volumestatus -o json)"
if ! jq -es --arg workers "$workers" '
	all(.[]; .spec.phase | IN("ready", "missing", "closed"))
	and ([.[] | select(.metadata.id == "u-storage" and .spec.phase == "ready").node] | sort) == ($workers | split(",") | sort)' <<<"$volumes" >/dev/null; then
	echo "::error::a volume of a machine is not there: $(jq -r '"\(.node) \(.metadata.id) \(.spec.phase)"' <<<"$volumes" | paste -sd ';')" >&2
	exit 1
fi

# An installer brings its platform with it. What a machine was built as is
# what modules/infrastructure/machine-image says.
platform="$(sed -nE 's/^  image_variant = "([a-z]+)-[a-z0-9]+"$/\1/p' modules/infrastructure/machine-image/machine-image.tf | grep .)"
for machine in ${control//,/ } ${workers//,/ }; do
	started="$(ask "$machine" read /proc/cmdline)"
	if [[ " $started " != *" talos.platform=$platform "* ]]; then
		echo "::error::$machine was built as $platform, and Talos started on it as something else: $started" >&2
		exit 1
	fi
done

# But for those of the network's own check, which asks after them itself. One
# never starts: its image is not in the list Cilium gives of what to fetch.
theirs=metadata.namespace!=cilium-test-1,metadata.namespace!=cilium-test-ccnp1,metadata.namespace!=cilium-test-ccnp2
kubectl wait pods --all --all-namespaces --field-selector="status.phase!=Succeeded,$theirs" --for=condition=Ready --timeout=10m
# As on the way back: nothing that was open is asked for, because every machine
# has started again.
bash "$(dirname "$0")/cilium.sh" back
