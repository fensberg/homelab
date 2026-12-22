# A machine that stands is changed by moving the site to a release, and by
# nothing else a pull request holds (#1103).
#
# WHY. A site's modules come from the release its line in
# management/versions.json names, but its root is read from main, and the
# root says which version of each provider writes a machine's configuration.
# So a provider's bump reached the machines the moment it merged, ahead of
# the modules it was written for: it rebuilt the untrusted zone's machine,
# and the control planes refused what it wrote (#1101). The plan had said so,
# to nobody.
#
# So the two move together: a change whose plan alters a machine that stands
# moves the site's line in the same pull request, or it is refused.
#
# WHAT ALTERS A MACHINE. Anything planned for a machine or for what it is
# configured from, unless it is one of these:
#   - a machine made, with its configuration: none that stands is touched;
#   - a worker taken away: the roll drains it and retires it.
# Whether a machine may go down at all is
# rules.plan_takes_no_machine_down_undrained, which holds a release too.
#
# ON THE PLAN OF WHAT MERGING DOES, from the site's as-built record. What the
# site would do once it runs the change's own modules arrives by moving the
# line, and the contractor says so of that plan. A plan made from nothing
# only creates, and passes.
package rules.plan_machines_change_with_the_release

import data.lib
import rego.v1

# What a machine is configured from: its configuration as it is sent, and the
# secrets and the first start every machine's is made with.
configures := {"talos_machine_configuration_apply", "talos_machine_secrets", "talos_machine_bootstrap"}

# Nothing that stands is touched by these.
touches_nothing := {["no-op"], ["read"], ["create"]}

# A worker, as a machine and as the configuration sent to it.
retired_by_the_roll := {"talos_worker", "worker"}

of_a_machine(c) if lib.running_machine(c)

of_a_machine(c) if c.type in configures

retired(c) if {
	c.change.actions == ["delete"]
	c.name in retired_by_the_roll
}

# By what it is and never by its key: the log is public, and a key can be
# another thing's name.
altered contains $"{c.type}.{c.name}" if {
	# A plan that changes nothing is the commonest there is, so nothing
	# refuses reading no change. What refuses reading no plan is the deny on
	# lib.change_plans below,
	# proved by TestTheConfigurationRulesHold.AMachineChangesWithTheRelease.reads-nothing-through-change-plans
	# regal ignore:refuses-reading-nothing
	some [_, c] in lib.plan_changes
	of_a_machine(c)
	not c.change.actions in touches_nothing
	not retired(c)
}

deny contains msg if {
	count(lib.change_plans) == 0
	msg := "no plan of what a change would do is in any input, so no machine was looked for"
}

deny contains msg if {
	count(altered) > 0
	count(lib.site_line_moves) == 0
	msg := $"this plan alters {concat(", ", sort(altered))}, and nothing says whether the change moves the site to a release"
}

deny contains msg if {
	count(altered) > 0
	false in lib.site_line_moves
	msg := $"this plan alters {concat(", ", sort(altered))}, and the change leaves the site on the release it runs. A machine that stands is changed by moving the site's line in management/versions.json, in the same pull request: a provider's new version merged ahead of the release it is for has rebuilt a machine and left it unconfigured (#1101)."
}
