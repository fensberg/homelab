package rules.plan_takes_no_machine_down_undrained_test

import data.rules.plan_takes_no_machine_down_undrained as rule
import rego.v1

plan(changes) := {"path": "site.plan.json", "contents": {"resource_changes": changes}}

vm(kind, key, actions, before, after) := {
	"address": $"module.cluster.proxmox_virtual_environment_vm.{kind}[\"{key}\"]",
	"type": "proxmox_virtual_environment_vm",
	"name": kind,
	"mode": "managed",
	"change": {"actions": actions, "before": before, "after": after, "after_unknown": {}},
}

resized(kind, key) := vm(kind, key, ["update"], {"memory": [{"dedicated": 10240}]}, {"memory": [{"dedicated": 8192}]})

rebuilt(kind, key) := vm(kind, key, ["delete", "create"], {"memory": 1}, {"memory": 1})

deleted(kind, key) := vm(kind, key, ["delete"], {"memory": 1}, null)

tagged(key) := vm("talos_worker", key, ["update"], {"tags": ["x"], "description": "a"}, {"tags": ["y"], "description": "b"})

unknown(key) := object.union(vm("talos_worker", key, ["update"], {}, {}), {"change": {"after_unknown": {"cpu": true}}})

was_template(key) := vm("talos_template", key, ["update"], {"template": true, "memory": 1}, {"memory": 2})

becomes_template(key) := vm("talos_template", key, ["update"], {"memory": 1}, {"template": true, "memory": 2})

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_one_machine_restarted_in_place_is_refused if {
	denies(rule.deny, "restarts module.cluster.proxmox_virtual_environment_vm.talos_worker[\"200\"] where it stands") with input as [plan([resized("talos_worker", "200")])]
}

test_a_change_applied_in_place_restarts_nothing if {
	count(rule.deny) == 0 with input as [plan([tagged("200"), tagged("201")])]
}

test_an_attribute_known_only_after_apply_counts_as_a_restart if {
	denies(rule.deny, "where it stands") with input as [plan([unknown("200")])]
}

test_workers_deleted_are_the_rolls_at_any_count if {
	count(rule.deny) == 0 with input as [plan([deleted("talos_worker", "201"), deleted("talos_worker", "202")])]
}

test_a_control_plane_deleted_is_refused if {
	denies(rule.deny, "deletes module.cluster.proxmox_virtual_environment_vm.talos_cp[\"102\"]") with input as [plan([deleted("talos_cp", "102")])]
}

test_a_machine_of_a_kind_not_known_is_held_like_a_control_plane if {
	denies(rule.deny, "deletes") with input as [plan([deleted("something_new", "1")])]
}

test_a_worker_rebuilt_in_the_plan_is_refused if {
	denies(rule.deny, "rebuilds module.cluster.proxmox_virtual_environment_vm.talos_worker[\"200\"]") with input as [plan([rebuilt("talos_worker", "200")])]
}

test_an_untrusted_machine_is_rebuilt_or_deleted_with_nothing_to_drain if {
	count(rule.deny) == 0 with input as [plan([rebuilt("dmz", "zone0-100"), deleted("dmz", "zone1-100")])]
}

test_new_machines_restart_nothing if {
	count(rule.deny) == 0 with input as [plan([vm("talos_worker", "203", ["create"], null, {}), vm("talos_cp", "103", ["create"], null, {})])]
}

test_a_template_before_the_change_is_never_running if {
	count(rule.deny) == 0 with input as [plan([was_template("node0")])]
}

test_a_template_after_the_change_is_never_running if {
	count(rule.deny) == 0 with input as [plan([becomes_template("node0")])]
}

test_another_kind_of_resource_is_not_a_machine if {
	other := object.union(deleted("talos_cp", "100"), {"type": "proxmox_virtual_environment_pool"})
	count(rule.deny) == 0 with input as [plan([other])]
}

test_a_plan_with_nothing_said_of_its_changes_is_refused if {
	denies(rule.deny, "checked nothing") with input as [{"path": "site.plan.json", "contents": {"planned_values": {}}}]
}

# The contractor's judge asks this rule about a converge's own plan, and one
# that changes nothing is the commonest there is.
test_a_plan_that_changes_nothing_is_not_refused if {
	count(rule.deny) == 0 with input as [{"path": "site.plan.json", "contents": {"resource_changes": []}}]
}
