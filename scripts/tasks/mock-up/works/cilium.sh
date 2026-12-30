#!/usr/bin/env bash
#
# How to tell that Cilium works: its own check of a cluster says so, and what
# was connected before it moved is connected still. Asked by
# scripts/tasks/mock-up.sh at each step it takes: "before", of the version the
# site runs, "after", of the update, and "back" and "again", of the site's once
# more.
#
# Of all that Cilium's check can ask, only what a site uses is asked (the
# operator, 2026-12-30): pods and services answer across machines, what passes
# between machines is encrypted, and Kubernetes' own network rules let through
# and refuse. How good a version is, its publisher has tested.
set -euo pipefail
step="$1"

# The check's pods say neither what memory they need nor their priority, and
# have no setting for either, so a site would refuse them. What fills that in
# for OpenEBS's own pods (infrastructure/controllers/volume-helpers.yaml) fills
# it in for these too.
if [ "$step" = before ]; then
	kubectl get mutatingadmissionpolicies,mutatingadmissionpolicybindings -o json | jq -e '
		.items |= map(select(.metadata.name == "volume-helpers-are-counted")
			| .metadata = {name: "network-checks-are-counted"}
			| if .kind == "MutatingAdmissionPolicy"
				then .spec.matchConditions = [{name: "made-by-the-networks-check", expression: "request.namespace.startsWith(\"cilium-test\")"}]
				else .spec.policyName = "network-checks-are-counted" | .spec.paramRef.name = "batch" end)
		| if (.items | length) == 2 then . else error("nothing fills in what a pod does not say") end' |
		kubectl apply -f -
fi

# check COUNT ARGUMENT...: that many tests have to have run, and passed. Cilium
# leaves out one it does not know, or takes to be for another cluster, and says
# the rest are green.
check() {
	local count="$1" said
	shift
	said="$(cilium connectivity test --hubble=false \
		--namespace-labels pod-security.kubernetes.io/enforce=privileged "$@" | tee /dev/stderr)"
	if ! grep -qF "All $count tests (" <<<"$said"; then
		echo "::error::Cilium's check did not run the $count tests it was asked for" >&2
		exit 1
	fi
}

# The check below looks for what Cilium says it does: were encryption off,
# traffic that anybody can read would pass. So this is asked first.
encrypts="$(cilium encryption status --output json | tee /dev/stderr)"
if ! jq -e '."enc-wireguard-node-count" as $that_do | $that_do > 0 and $that_do == ."total-node-count"' <<<"$encrypts" >/dev/null; then
	echo "::error::Cilium does not encrypt what passes between all the machines, and our settings say it does" >&2
	exit 1
fi

asked=(
	--test '^no-policies/pod-to-(pod|service)$'
	--test '^pod-to-pod-encryption-v2/'
	--test '^client-egress-knp/pod-to-pod$'
	--test '^all-ingress-deny-knp/pod-to-pod$'
)
# What was opened at the step before is open still. Not asked after the version
# that could not start, which nobody expects that of.
case "$step" in
after | back) check 5 "${asked[@]}" --include-conn-disrupt-test --test '^no-interrupted-connections/' ;;
*) check 4 "${asked[@]}" ;;
esac

# And opened again, for the step after this one.
case "$step" in
before | after) check 1 --include-conn-disrupt-test --conn-disrupt-test-setup ;;
esac
