package rules.restricted_pods_test

import data.rules.restricted_pods
import rego.v1

layer(docs) := {"path": "/tmp/layer-0.json", "contents": {"layer": {"name": "infra", "path": "infrastructure/configs"}, "documents": docs}}

says(refusals, part) if {
	some msg in refusals
	contains(msg, part)
}

deployment(pod, container) := layer([{"kind": "Deployment", "metadata": {"name": "web"}, "spec": {"template": {"spec": {"securityContext": pod, "containers": [{"name": "app", "securityContext": container}]}}}}])

pod_settings := {"runAsNonRoot": true, "runAsUser": 65534, "seccompProfile": {"type": "RuntimeDefault"}}

own_settings := {"allowPrivilegeEscalation": false, "capabilities": {"drop": ["ALL"]}}

test_a_pod_that_closes_each_is_accepted if {
	count(restricted_pods.deny) == 0 with input as [deployment(pod_settings, own_settings)]
}

test_a_container_that_says_it_all_itself_is_accepted if {
	count(restricted_pods.deny) == 0 with input as [deployment({}, object.union(pod_settings, own_settings))]
}

test_a_pod_that_says_nothing_is_refused_for_each if {
	refused := restricted_pods.deny with input as [layer([{"kind": "Pod", "metadata": {"name": "bare"}, "spec": {"containers": [{"name": "app"}]}}])]
	count(refused) == 4
	says(refused, "infrastructure/configs: Pod bare, container app may run as root")
	says(refused, "may gain rights it was not started with")
	says(refused, "keeps capabilities it was never asked to need")
	says(refused, "may make any system call")
}

test_root_by_its_number_is_refused if {
	refused := restricted_pods.deny with input as [deployment(object.union(pod_settings, {"runAsUser": 0}), own_settings)]
	count(refused) == 1
	says(refused, "is told to run as user 0")
}

test_a_container_that_undoes_what_its_pod_says_is_refused if {
	refused := restricted_pods.deny with input as [deployment(pod_settings, object.union(own_settings, {"runAsNonRoot": false, "seccompProfile": {"type": "Unconfined"}}))]
	count(refused) == 2
	says(refused, "may run as root")
	says(refused, "may make any system call")
}

test_what_is_a_containers_to_say_is_not_taken_from_its_pod if {
	refused := restricted_pods.deny with input as [deployment(object.union(pod_settings, own_settings), {})]
	count(refused) == 2
	says(refused, "may gain rights")
	says(refused, "keeps capabilities")
}

test_an_added_capability_is_refused_by_its_name if {
	refused := restricted_pods.deny with input as [deployment(pod_settings, object.union(own_settings, {"capabilities": {"add": ["NET_ADMIN"]}}))]
	count(refused) == 1
	says(refused, "is given the capability NET_ADMIN")
}

test_dropping_one_capability_is_not_dropping_all if {
	refused := restricted_pods.deny with input as [deployment(pod_settings, {"allowPrivilegeEscalation": false, "capabilities": {"drop": ["NET_RAW"]}})]
	count(refused) == 1
	says(refused, "keeps capabilities")
}

test_a_container_a_pod_starts_with_is_held_to_it_too if {
	spec := {"securityContext": pod_settings, "initContainers": [{"name": "first"}], "containers": [{"name": "app", "securityContext": own_settings}]}
	refused := restricted_pods.deny with input as [layer([{"kind": "CronJob", "metadata": {"name": "nightly"}, "spec": {"jobTemplate": {"spec": {"template": {"spec": spec}}}}}])]
	count(refused) == 2
	every msg in refused {
		contains(msg, "CronJob nightly, container first")
	}
}

test_reading_no_pod_is_refused if {
	restricted_pods.deny == {"no pod was read from what Flux applies, so none was checked for what it may do"} with input as [layer([])]
}
