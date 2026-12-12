# A plan takes no running machine down with its work still on it (#799).
#
# OpenTofu restarts, rebuilds or deletes a machine with its pods on it: no
# drain, no disruption budget. On 2026-10-22 it restarted every worker at
# once to resize them, and the converge's own runner with them. The rule was
# first "one machine at a time", a count standing in for two properties.
# This holds the first: nothing goes down undrained. The second, that what
# cannot wait still fits on the machines a change leaves, is the engineer's
# trial, which asks the site's own scheduler (epoch 05, decision 5).
#
# What may go down, because something drains it or nothing needs to:
#   - a worker deleted: the converge holds the deletion back, and the roll
#     drains the worker and retires it, one at a time;
#   - an untrusted zone's machine, rebuilt or deleted: it runs only pull
#     requests' jobs, which run again, and is rebuilt by design.
# Nothing else. A control plane is replaced by surge, which is not built, and
# a machine of a kind this does not know is held to the same.
#
# ON THE PLAN'S CHANGES: what a plan made against a state would do to each
# machine, which is the only place a restart can be seen. A plan made from
# nothing only creates, and passes.
#
# FROM NOTHING ALLOWED: every change to a running machine counts as a
# restart unless each attribute it changes is one named below as applied in
# place. A template is never running.
package rules.plan_takes_no_machine_down_undrained

import data.lib
import rego.v1

machine := "proxmox_virtual_environment_vm"

# Attributes the provider changes on a running machine without stopping it.
applied_in_place := {"description", "tags"}

# A worker the converge holds back and the roll retires, drained.
retired_by_the_roll := {"talos_worker"}

# A machine rebuilt and removed with nothing to drain.
nothing_to_drain := {"dmz"}

restarted contains c.address if {
	# A plan that changes nothing is a plan, and the contractor's judge asks this
	# rule about real ones, so nothing refuses reading no change. What refuses
	# reading no plan is the deny on lib.change_plans below,
	# proved by TestTheConfigurationRulesHold.APlanTakesNoMachineDownUndrained.reads-nothing-through-change-plans
	# regal ignore:refuses-reading-nothing
	some [_, c] in lib.plan_changes
	running_machine(c)
	c.change.actions == ["update"]
	some k in changed(c)
	not k in applied_in_place
}

replaced contains c.address if {
	some [_, c] in lib.plan_changes
	running_machine(c)
	"delete" in c.change.actions
	"create" in c.change.actions
	not c.name in nothing_to_drain
}

deleted contains c.address if {
	some [_, c] in lib.plan_changes
	running_machine(c)
	c.change.actions == ["delete"]
	not c.name in retired_by_the_roll
	not c.name in nothing_to_drain
}

running_machine(c) if {
	c.type == machine
	not object.get(c.change, ["before", "template"], false)
	not object.get(c.change, ["after", "template"], false)
}

changed(c) := {k |
	before := object.get(c.change, "before", {})
	after := object.get(c.change, "after", {})
	some k in (object.keys(before) | object.keys(after))
	object.get(before, k, null) != object.get(after, k, null)
} | {k |
	some k, unknown in object.get(c.change, "after_unknown", {})
	unknown != false
}

deny contains msg if {
	count(lib.change_plans) == 0
	msg := "no plan of what a change would do is in any input, so this checked nothing"
}

deny contains msg if {
	some address in restarted
	msg := $"this plan restarts {address} where it stands, with its work still on it. Change a running machine by replacing it, which the roll does drained (epoch 05)."
}

deny contains msg if {
	some address in replaced
	msg := $"this plan rebuilds {address} with its work still on it. A worker is rebuilt by the roll, drained; a control plane by surge, which is not built yet (epoch 05)."
}

deny contains msg if {
	some address in deleted
	msg := $"this plan deletes {address} with its work still on it. Only a worker is taken away by the roll, drained; a control plane by surge, which is not built yet (epoch 05)."
}
