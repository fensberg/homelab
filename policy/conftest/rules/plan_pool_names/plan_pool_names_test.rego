package rules.plan_pool_names_test

import data.rules.plan_pool_names
import rego.v1

configured(resources) := {"path": "site-cluster.plan.json", "contents": {"configuration": {"root_module": {"module_calls": {"cluster": {"module": {"resources": resources}}}}}}}

pool(name) := {"address": $"proxmox_virtual_environment_pool.{name}", "name": name, "mode": "managed", "type": "proxmox_virtual_environment_pool", "expressions": {}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_pool_per_function_passes if {
	count(plan_pool_names.deny) == 0 with input as [configured([pool("workers"), pool("control_plane")])]
}

test_one_pool_over_every_function_is_refused if {
	denies(plan_pool_names.deny, "there are 1 proxmox_virtual_environment_pool resources") with input as [configured([pool("workers")])]
}

test_a_pool_named_for_the_grouping_is_refused if {
	denies(plan_pool_names.deny, "module.cluster.proxmox_virtual_environment_pool.by_function is named for the grouping") with input as [configured([pool("workers"), pool("by_function")])]
}
