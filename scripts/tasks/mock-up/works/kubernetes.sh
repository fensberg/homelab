#!/usr/bin/env bash
#
# How to tell that Kubernetes works: Talos's own check of a cluster says so, as
# an upgrade asks it (management/roll/tasks/health.yml). Then it does what it is
# for: told to replace the pods of a deployment it makes new ones, places them
# and starts them, which asks every part of it. And every pod runs.
# Asked by scripts/tasks/mock-up.sh at each step it takes: "before", of the
# version the site runs, "after", of the update, and "back", of the site's once
# more. The same is asked at each, so it is not told which.
#
# Whether Kubernetes is Kubernetes is asked by its publisher.
set -euo pipefail

nodes="$(kubectl get nodes -o json)"
# addresses JQ: those of the nodes it picks, with a comma between.
addresses() {
	jq -er "[.items[] | select($1) | .status.addresses[] | select(.type == \"InternalIP\").address] | join(\",\") | select(. != \"\")" <<<"$nodes"
}
controls='.metadata.labels | has("node-role.kubernetes.io/control-plane")'
control="$(addresses "$controls")"
workers="$(addresses "$controls | not")"

talosctl --endpoints "${control%%,*}" --nodes "${control%%,*}" health \
	--control-plane-nodes "$control" --worker-nodes "$workers" --wait-timeout 10m

# The cluster's name server: every site has it, and its image is there.
kubectl -n kube-system rollout restart deployment/coredns
kubectl -n kube-system rollout status deployment/coredns --timeout=5m
kubectl wait pods --all --all-namespaces --field-selector=status.phase!=Succeeded --for=condition=Ready --timeout=10m
