# Every machine a site builds lands in a pool named for what it is for.
#
# WHAT THIS GUARDS, which is not tidiness. The pools exist so that somebody
# looking at the hypervisor can tell a control plane from a worker without
# coming back here to read HCL. That property does not break by someone
# deleting a pool - that is a visible, deliberate change. It breaks by
# ADDITION: a new class of machine arrives, its resource block is written
# beside the others, and nothing anywhere says it belongs in a pool. The
# hypervisor grows an ungrouped machine and the grouping quietly stops
# meaning "all of them".
#
# And a machine is made INSIDE its pool, not added to it afterwards. The
# converge's token reaches the site's pools and nothing beside them (#923), so
# the hypervisor refuses it a machine made in none.
#
# ON THE PLAN. Every machine the plan would make, each instance of each, says
# its own pool.
package rules.plan_pool_membership

import data.lib
import rego.v1

machines contains r if {
	some [_, r] in lib.plan
	r.type == "proxmox_virtual_environment_vm"
}

added_afterwards contains r.address if {
	some [_, r] in lib.plan
	r.type == "proxmox_pool_membership"
}

# Asked through a rule, because a machine that says no pool has nothing to
# compare, and asked in the deny itself that was no answer and passed.
in_a_pool(r) if {
	is_string(r.values.pool_id)
	r.values.pool_id != ""
}

deny contains msg if {
	count(machines) == 0
	msg := "no machine is in any plan, so this checked nothing"
}

deny contains msg if {
	some address in added_afterwards
	msg := $"{address} adds a machine to a pool after it is made. The converge's token may not make a machine outside the site's pools, so give the machine itself its pool_id."
}

deny contains msg if {
	some r in machines
	not in_a_pool(r)
	msg := $"{r.address} is made in no pool. Give it the pool_id of the pool for the function it serves: the converge's token may make a machine nowhere else, and the hypervisor groups machines by what they are for."
}
