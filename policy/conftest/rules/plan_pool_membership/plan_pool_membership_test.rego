package rules.plan_pool_membership_test

import data.rules.plan_pool_membership
import rego.v1

plan(resources) := {"path": "site-cluster.plan.json", "contents": {"planned_values": {"root_module": {"child_modules": [{"resources": resources}]}}}}

vm(address, values) := {"address": address, "type": "proxmox_virtual_environment_vm", "values": values}

placed(address) := vm(address, {"vm_id": 1, "pool_id": "a-pool"})

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_every_machine_made_in_a_pool_passes if {
	count(plan_pool_membership.deny) == 0 with input as [plan([placed("vm.a[\"1\"]"), placed("vm.b[\"2\"]")])]
}

test_a_machine_left_out_is_refused if {
	denies(plan_pool_membership.deny, "vm.b[\"2\"] is made in no pool") with input as [plan([placed("vm.a[\"1\"]"), vm("vm.b[\"2\"]", {"vm_id": 2})])]
}

test_only_the_machine_left_out_is_named if {
	msgs := plan_pool_membership.deny with input as [plan([placed("vm.a[\"1\"]"), vm("vm.b[\"2\"]", {"vm_id": 2})])]
	count(msgs) == 1
}

test_a_machine_added_afterwards_is_refused if {
	msgs := plan_pool_membership.deny with input as [plan([vm("vm.a[\"1\"]", {"vm_id": 1}), {"address": "m.a[\"1\"]", "type": "proxmox_pool_membership", "values": {"vm_id": 1, "pool_id": "a-pool"}}])]
	denies(msgs, "m.a[\"1\"] adds a machine to a pool after it is made")
	denies(msgs, "vm.a[\"1\"] is made in no pool")
}

test_no_machine_at_all_is_refused if {
	denies(plan_pool_membership.deny, "checked nothing") with input as [plan([])]
}

test_a_machine_with_no_number_yet_passes if {
	count(plan_pool_membership.deny) == 0 with input as [plan([vm("vm.t[\"n\"]", {"pool_id": "a-pool"})])]
}

test_a_machine_that_says_no_pool_is_refused if {
	every values in [{}, {"pool_id": null}, {"pool_id": ""}] {
		denies(plan_pool_membership.deny, "vm.t[\"n\"] is made in no pool") with input as [plan([vm("vm.t[\"n\"]", values)])]
	}
}
