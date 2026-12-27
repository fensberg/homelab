package rules.pod_network_policy_test

import data.rules.pod_network_policy
import rego.v1

layer(docs) := {"path": "/tmp/layer-0.json", "contents": {"layer": {"name": "infra", "path": "infrastructure/configs"}, "documents": docs}}

web := {"kind": "Deployment", "metadata": {"name": "web", "namespace": "shop"}, "spec": {"template": {"metadata": {"labels": {"app": "web", "tier": "front"}}, "spec": {"containers": []}}}}

policy(namespace, selector) := {"kind": "NetworkPolicy", "metadata": {"name": "p", "namespace": namespace}, "spec": {"podSelector": selector}}

refusal := "infrastructure/configs: no NetworkPolicy selects the pods of Deployment web, so they may reach everything in the cluster and be reached by it. Write one in their namespace that selects their labels."

test_a_pod_a_policy_selects_is_accepted if {
	count(pod_network_policy.deny) == 0 with input as [layer([web, policy("shop", {"matchLabels": {"app": "web"}})])]
}

test_a_policy_for_every_pod_of_the_namespace_covers_it if {
	count(pod_network_policy.deny) == 0 with input as [layer([web, policy("shop", {})])]
}

test_a_policy_in_another_layer_covers_it if {
	count(pod_network_policy.deny) == 0 with input as [layer([web]), layer([policy("shop", {})])]
}

test_a_pod_with_no_policy_is_refused if {
	pod_network_policy.deny == {refusal} with input as [layer([web])]
}

test_a_policy_in_another_namespace_covers_nothing if {
	pod_network_policy.deny == {refusal} with input as [layer([web, policy("other", {})])]
}

test_a_policy_for_other_labels_covers_nothing if {
	pod_network_policy.deny == {refusal} with input as [layer([web, policy("shop", {"matchLabels": {"app": "web", "tier": "back"}})])]
}

test_a_policy_that_selects_by_an_expression_covers_nothing if {
	pod_network_policy.deny == {refusal} with input as [layer([web, policy("shop", {"matchExpressions": [{"key": "app", "operator": "Exists"}]})])]
}

test_a_pod_with_no_labels_is_refused_by_name if {
	bare := {"kind": "Pod", "metadata": {"name": "bare"}, "spec": {"containers": []}}
	some msg in pod_network_policy.deny with input as [layer([bare, policy("shop", {"matchLabels": {"app": "web"}})])]
	contains(msg, "the pods of Pod bare")
}

test_reading_nothing_is_refused if {
	pod_network_policy.deny == {"no pod was read from what Flux applies, so none was checked for a network policy"} with input as [layer([])]
	"nothing Flux applies was read, so no network policy was" in pod_network_policy.deny with input as []
}
