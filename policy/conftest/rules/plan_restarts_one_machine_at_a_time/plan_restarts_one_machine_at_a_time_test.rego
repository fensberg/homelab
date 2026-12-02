package rules.plan_restarts_one_machine_at_a_time_test

import data.rules.plan_restarts_one_machine_at_a_time as rule
import rego.v1

plan(changes) := {"path": "site.plan.json", "contents": {"resource_changes": changes}}

vm(name, actions, before, after) := {
	"address": $"module.cluster.proxmox_virtual_environment_vm.talos_worker[\"{name}\"]",
	"type": "proxmox_virtual_environment_vm",
	"mode": "managed",
	"change": {"actions": actions, "before": before, "after": after, "after_unknown": {}},
}

resized(name) := vm(name, ["update"], {"memory": [{"dedicated": 10240}]}, {"memory": [{"dedicated": 8192}]})

tagged(name) := vm(name, ["update"], {"tags": ["x"], "description": "a"}, {"tags": ["y"], "description": "b"})

moved(name) := vm(name, ["update"], {"something_new": 1}, {"something_new": 2})

unknown(name) := object.union(vm(name, ["update"], {}, {}), {"change": {"after_unknown": {"cpu": true}}})

was_template(name) := vm(name, ["update"], {"template": true, "memory": 1}, {"memory": 2})

becomes_template(name) := vm(name, ["update"], {"memory": 1}, {"template": true, "memory": 2})

deleted(name) := vm(name, ["delete"], {"memory": 1}, null)

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_one_machine_restarted_passes if {
	count(rule.deny) == 0 with input as [plan([resized("a")])]
}

test_two_machines_restarted_together_are_refused_by_name if {
	msgs := rule.deny with input as [plan([resized("a"), resized("b")])]
	denies(msgs, "takes 2 machines down at once")
	denies(msgs, "talos_worker[\"a\"]")
	denies(msgs, "talos_worker[\"b\"]")
}

test_the_restarts_are_counted_across_every_plan_handed_over if {
	denies(rule.deny, "takes 2 machines down") with input as [plan([resized("a")]), plan([resized("b")])]
}

test_a_change_applied_in_place_restarts_nothing if {
	count(rule.deny) == 0 with input as [plan([tagged("a"), tagged("b")])]
}

test_an_attribute_named_nowhere_counts_as_a_restart if {
	denies(rule.deny, "takes 2 machines down") with input as [plan([moved("a"), moved("b")])]
}

test_an_attribute_known_only_after_apply_counts_as_a_restart if {
	denies(rule.deny, "takes 2 machines down") with input as [plan([unknown("a"), unknown("b")])]
}

test_a_replacement_takes_the_machine_down_and_counts if {
	replaced := vm("b", ["delete", "create"], {}, {})
	denies(rule.deny, "takes 2 machines down") with input as [plan([resized("a"), replaced])]
}

test_new_machines_restart_nothing if {
	count(rule.deny) == 0 with input as [plan([vm("a", ["create"], null, {}), vm("b", ["create"], null, {})])]
}

test_a_template_before_the_change_is_never_running if {
	count(rule.deny) == 0 with input as [plan([was_template("a"), was_template("b")])]
}

test_a_template_after_the_change_is_never_running if {
	count(rule.deny) == 0 with input as [plan([becomes_template("a"), becomes_template("b")])]
}

test_another_kind_of_resource_is_not_a_machine if {
	other := object.union(resized("b"), {"type": "proxmox_virtual_environment_pool"})
	count(rule.deny) == 0 with input as [plan([resized("a"), other])]
}

test_a_plan_with_nothing_said_of_its_changes_is_refused if {
	denies(rule.deny, "checked nothing") with input as [{"path": "site.plan.json", "contents": {"planned_values": {}}}]
}

test_machines_deleted_together_are_refused if {
	denies(rule.deny, "takes 2 machines down") with input as [plan([deleted("a"), deleted("b")])]
}

test_one_machine_deleted_passes if {
	count(rule.deny) == 0 with input as [plan([deleted("a")])]
}
