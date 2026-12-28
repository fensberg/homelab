package rules.plan_pool_destroy_order_test

import data.rules.plan_pool_destroy_order
import rego.v1

configured(resources) := {"path": "site-cluster.plan.json", "contents": {"configuration": {"root_module": {"module_calls": {"cluster": {"module": {"resources": resources}}}}}}}

machine(name, refs) := {"address": $"proxmox_virtual_environment_vm.{name}", "mode": "managed", "type": "proxmox_virtual_environment_vm", "expressions": {"pool_id": {"references": refs}}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_pool_id_off_the_pool_passes if {
	count(plan_pool_destroy_order.deny) == 0 with input as [configured([machine("talos_worker", ["proxmox_virtual_environment_pool.workers.pool_id", "proxmox_virtual_environment_pool.workers"])])]
}

test_pool_id_from_a_local_is_refused if {
	denies(plan_pool_destroy_order.deny, "module.cluster.proxmox_virtual_environment_vm.talos_worker does not read its pool_id off the pool's resource") with input as [configured([machine("talos_worker", ["local.site_name"])])]
}

test_no_pool_id_is_refused if {
	denies(plan_pool_destroy_order.deny, "does not read its pool_id off the pool's resource") with input as [configured([{"address": "proxmox_virtual_environment_vm.w", "mode": "managed", "type": "proxmox_virtual_environment_vm", "expressions": {}}])]
}

test_no_machine_is_refused if {
	denies(plan_pool_destroy_order.deny, "checked nothing") with input as [configured([])]
}
