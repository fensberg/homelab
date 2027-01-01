package rules.closed_talos_api_test

import data.rules.closed_talos_api
import rego.v1

off := {"egress": false, "ingress": false}

refuses := [{"toEntities": ["all"], "toPorts": [{"ports": [{"port": "50000", "protocol": "TCP"}]}]}]

everybody_but(namespaces) := {"enableDefaultDeny": off, "endpointSelector": {"matchExpressions": [{"key": "k8s:io.kubernetes.pod.namespace", "operator": "NotIn", "values": namespaces}]}, "egressDeny": refuses}

the_systems_but(accounts) := {"enableDefaultDeny": off, "endpointSelector": {"matchExpressions": [{"key": "k8s:io.kubernetes.pod.namespace", "operator": "In", "values": ["kube-system"]}, {"key": "k8s:io.cilium.k8s.policy.serviceaccount", "operator": "NotIn", "values": accounts}]}, "egressDeny": refuses}

first := everybody_but(["arc-runners", "kube-system", "tuppr"])

second := the_systems_but(["approver"])

around := [
	{"path": "config/facts/runner-namespaces.json", "contents": {"runners": "arc-runners"}},
	{"path": "a.yaml", "contents": {"apiVersion": "v1", "kind": "ServiceAccount", "metadata": {"name": "approver", "namespace": "kube-system"}}},
]

given(specs) := array.concat(around, [{"path": "p.yaml", "contents": {"kind": "CiliumClusterwideNetworkPolicy", "metadata": {"name": "closed-talos-api"}, "specs": specs}}])

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_the_policy_as_it_should_be_passes if {
	count(closed_talos_api.deny) == 0 with input as given([first, second])
}

test_no_policy_is_refused if {
	denies(closed_talos_api.deny, "0 CiliumClusterwideNetworkPolicy named") with input as around
}

test_a_part_that_takes_everything_is_refused if {
	denies(closed_talos_api.deny, "loses all egress") with input as given([object.remove(first, ["enableDefaultDeny"]), second])
}

test_another_policy_that_takes_everything_is_refused if {
	other := {"path": "o.yaml", "contents": {"kind": "CiliumClusterwideNetworkPolicy", "metadata": {"name": "other"}, "spec": {"egressDeny": refuses}}}
	denies(closed_talos_api.deny, "a part of other does not say") with input as array.concat(given([first, second]), [other])
}

test_a_part_that_refuses_some_machines_is_refused if {
	some_only := [object.union(refuses[0], {"toEntities": ["host"]})]
	denies(closed_talos_api.deny, "does not refuse TCP 50000 to all") with input as given([first, object.union(second, {"egressDeny": some_only})])
}

test_another_namespace_let_through_is_refused if {
	denies(closed_talos_api.deny, "lets the namespaces arc-runners, kube-system, monitoring, tuppr past") with input as given([everybody_but(["arc-runners", "kube-system", "monitoring", "tuppr"]), second])
}

test_tuppr_locked_out_is_refused if {
	denies(closed_talos_api.deny, "lets the namespaces arc-runners, kube-system past") with input as given([everybody_but(["arc-runners", "kube-system"]), second])
}

test_an_account_that_is_nobodys_is_refused if {
	denies(closed_talos_api.deny, "the account renamed of kube-system") with input as given([first, the_systems_but(["renamed"])])
}

test_no_facts_is_refused if {
	denies(closed_talos_api.deny, "no facts file was read") with input as []
}
