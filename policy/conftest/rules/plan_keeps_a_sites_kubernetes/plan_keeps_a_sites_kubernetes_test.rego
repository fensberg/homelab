package rules.plan_keeps_a_sites_kubernetes_test

import data.rules.plan_keeps_a_sites_kubernetes as rule
import rego.v1

plan(changes) := {"path": "site.plan.json", "contents": {"resource_changes": changes}}

told(before, after) := {
	"type": "kubernetes_config_map", "name": "machine_image", "mode": "managed",
	"change": {"actions": ["update"], "before": before, "after": after},
}

runs(version) := {"data": {"kubernetes_version": version}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_another_kubernetes_on_a_site_that_stands_is_refused if {
	denies(rule.deny, "from Kubernetes 1.37.1 to 1.37.4") with input as [plan([told(runs("1.37.1"), runs("1.37.4"))])]
}

test_the_same_kubernetes_passes if {
	count(rule.deny) == 0 with input as [plan([told(runs("1.37.1"), runs("1.37.1"))])]
}

test_a_site_not_built_yet_takes_any if {
	count(rule.deny) == 0 with input as [plan([told(null, runs("1.37.4"))])]
}

test_a_site_taken_down_passes if {
	count(rule.deny) == 0 with input as [plan([told(runs("1.37.1"), null)])]
}

test_a_plan_that_says_no_kubernetes_is_refused if {
	denies(rule.deny, "no plan says which Kubernetes") with input as [plan([])]
	denies(rule.deny, "no plan says which Kubernetes") with input as [plan([told({"data": {}}, {"data": {}})])]
	denies(rule.deny, "no plan says which Kubernetes") with input as []
}
