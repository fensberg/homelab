# A plan takes at most one machine down: restarts, replaces or deletes it (#799).
#
# A change to more than one machine at once took every worker down together
# on 2026-10-22, and the converge's own runner with them: the hypervisor's
# provider applies a new size by stopping the machine and starting it again,
# and OpenTofu changes every instance of a resource in parallel. One machine
# down at a time is how a cluster is changed anywhere, so the rule is that and
# nothing about where the runner sits.
#
# ON THE PLAN'S CHANGES: what a plan made against a state would do to each
# machine, which is the only place a restart can be seen. A plan made from
# nothing only creates, and passes.
#
# FROM NOTHING ALLOWED: every change to a running machine counts as taking it
# down, unless each attribute it changes is one named below as applied in
# place. A replacement and a deletion take it down too, and count. A template
# is never running, and does not.
package rules.plan_restarts_one_machine_at_a_time

import data.lib
import rego.v1

machine := "proxmox_virtual_environment_vm"

# Attributes the provider changes on a running machine without stopping it.
applied_in_place := {"description", "tags"}

restarted contains c.address if {
	some [_, c] in lib.plan_changes
	running_machine(c)
	"update" in c.change.actions
	some k in changed(c)
	not k in applied_in_place
}

# A machine deleted, alone or to be replaced, is down as surely as one
# restarted: a plan that deleted every worker at once is the same outage.
restarted contains c.address if {
	some [_, c] in lib.plan_changes
	running_machine(c)
	"delete" in c.change.actions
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
	count(restarted) > 1
	msg := $"this plan takes {count(restarted)} machines down at once: {concat(", ", sort(restarted))}. A plan takes one machine down at a time, so change one machine in each pull request; a change every machine shares waits for the roll to replace them one by one (epoch 05)."
}
