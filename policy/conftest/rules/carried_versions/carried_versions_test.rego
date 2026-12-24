package rules.carried_versions_test

import data.rules.carried_versions
import rego.v1

env(over) := {"path": "scripts/versions.env", "contents": object.union({"TALOS_VERSION": "v1.9.7", "KUBERNETES_VERSION": "1.10.1", "ETCD_VERSION": "3.7.4"}, over)}

# A range over 1.9 and 1.10, which as text come the other way round.
carried := {"path": "scripts/carried-versions.json", "contents": {"versions": {"TALOS_VERSION": {
	"at": "v1.9.7",
	"carries": {"ETCD_VERSION": "3.7.4"},
	"runs": {"KUBERNETES_VERSION": {"oldest": "1.9", "newest": "1.10"}},
}}}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_what_goes_together_passes if {
	count(carried_versions.deny) == 0 with input as [env({}), carried]
	count(carried_versions.deny) == 0 with input as [env({"KUBERNETES_VERSION": "1.9.0"}), carried]
}

test_a_kubernetes_our_talos_does_not_run_is_refused if {
	denies(carried_versions.deny, "KUBERNETES_VERSION is 1.11.0, and TALOS_VERSION=v1.9.7 runs 1.9 to 1.10") with input as [env({"KUBERNETES_VERSION": "1.11.0"}), carried]
	denies(carried_versions.deny, "KUBERNETES_VERSION is 1.8.3") with input as [env({"KUBERNETES_VERSION": "1.8.3"}), carried]
	denies(carried_versions.deny, "KUBERNETES_VERSION is latest") with input as [env({"KUBERNETES_VERSION": "latest"}), carried]
}

test_a_version_moved_without_what_carries_it_is_refused if {
	denies(carried_versions.deny, "ETCD_VERSION is 3.8.0, and TALOS_VERSION=v1.9.7 comes with 3.7.4") with input as [env({"ETCD_VERSION": "3.8.0"}), carried]
}

test_a_version_moved_without_the_order_is_refused if {
	denies(carried_versions.deny, "TALOS_VERSION is v1.9.8, and scripts/carried-versions.json says what v1.9.7 comes with") with input as [env({"TALOS_VERSION": "v1.9.8"}), carried]
}

test_no_range_is_refused if {
	denies(carried_versions.deny, "does not say which Kubernetes") with input as [env({})]
}

test_reading_nothing_through_at_scripts_versions_env_is_refused if {
	some msg in carried_versions.deny with input as [carried]
	msg == "scripts/versions.env was not read, so nothing was held to what it comes with"
}
