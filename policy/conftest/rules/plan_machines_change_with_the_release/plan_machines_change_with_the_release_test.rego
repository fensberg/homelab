package rules.plan_machines_change_with_the_release_test

import data.rules.plan_machines_change_with_the_release as rule
import rego.v1

plan(changes) := {"path": "site.plan.json", "contents": {"resource_changes": changes}}

line(moves) := {"path": "line.json", "contents": {"site_line": {"moves": moves}}}

change(type, name, actions) := {
	"address": $"module.cluster.{type}.{name}[\"100\"]",
	"type": type, "name": name, "mode": "managed",
	"change": {"actions": actions, "before": {}, "after": {}, "after_unknown": {}},
}

vm(name, actions) := change("proxmox_virtual_environment_vm", name, actions)

sent(name, actions) := change("talos_machine_configuration_apply", name, actions)

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

leaves := "leaves the site on the release it runs"

# What #1099's plan held: the zone's machine rebuilt and every control plane
# sent another configuration.
test_a_provider_ahead_of_the_release_is_refused if {
	denies(rule.deny, "alters proxmox_virtual_environment_vm.dmz,") with input as [plan([vm("dmz", ["delete", "create"])]), line(false)]
	denies(rule.deny, "alters talos_machine_configuration_apply.control_plane,") with input as [plan([sent("control_plane", ["update"])]), line(false)]
}

test_the_machines_secrets_are_held_too if {
	denies(rule.deny, leaves) with input as [plan([change("talos_machine_secrets", "this", ["delete", "create"])]), line(false)]
}

test_with_the_release_it_passes if {
	count(rule.deny) == 0 with input as [plan([vm("dmz", ["delete", "create"]), sent("control_plane", ["update"])]), line(true)]
}

test_nobody_saying_whether_the_line_moves_is_refused if {
	denies(rule.deny, "nothing says whether") with input as [plan([sent("worker", ["update"])])]
}

test_a_machine_made_touches_none_that_stands if {
	count(rule.deny) == 0 with input as [plan([vm("talos_worker", ["create"]), sent("worker", ["create"])]), line(false)]
}

test_a_worker_taken_away_is_the_rolls if {
	count(rule.deny) == 0 with input as [plan([vm("talos_worker", ["delete"]), sent("worker", ["delete"])]), line(false)]
}

test_any_other_machine_taken_away_is_refused if {
	denies(rule.deny, leaves) with input as [plan([vm("dmz", ["delete"])]), line(false)]
}

test_a_worker_rebuilt_is_not_one_taken_away if {
	denies(rule.deny, leaves) with input as [plan([vm("talos_worker", ["delete", "create"])]), line(false)]
}

test_a_template_is_no_machine_that_stands if {
	built := json.patch(vm("talos_template", ["delete", "create"]), [{"op": "add", "path": "/change/after/template", "value": true}])
	count(rule.deny) == 0 with input as [plan([built]), line(false)]
}

test_what_is_not_a_machine_is_not_held if {
	count(rule.deny) == 0 with input as [plan([change("kubernetes_secret_v1", "one", ["update"])]), line(false)]
}

test_a_plan_that_changes_nothing_passes if {
	count(rule.deny) == 0 with input as [plan([vm("dmz", ["no-op"])]), line(false)]
}

test_a_plan_with_nothing_said_of_its_changes_is_refused if {
	denies(rule.deny, "no machine was looked for") with input as [line(false)]
}
