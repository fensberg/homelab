# A pool is taken down after the machines in it, because each machine depends
# on it.
#
# WHAT THIS GUARDS. On destroy, OpenTofu reverses the dependency graph - so an
# edge from the machine to its pool is what makes the machine go first.
# Without that edge the two are unordered, and Proxmox refuses to delete a
# pool with a machine in it, which stops a teardown half-done.
#
# The other way round it has happened: a machine's place in its pool was a
# resource of its own with no edge to the machine, and twice in one session a
# teardown stopped with state deliberately preserved.
#
# The pool's name written out again gives the same id and creates no edge at
# all, which is why it cannot be spelled that way. The id being identical is
# exactly what makes this easy to get wrong and impossible to see in review.
#
# ON THE PLAN'S CONFIGURATION: what each machine's pool_id is made from. Read
# off the pool, it refers to the pool's resource.
package rules.plan_pool_destroy_order

import data.lib
import rego.v1

machines contains [address, r] if {
	some [_, address, r] in lib.plan_configuration
	r.type == "proxmox_virtual_environment_vm"
}

off_the_pool(r) if {
	some ref in object.get(object.get(r.expressions, "pool_id", {}), "references", [])
	startswith(ref, "proxmox_virtual_environment_pool.")
}

deny contains msg if {
	count(machines) == 0
	msg := "no machine is in any plan's configuration, so this checked nothing"
}

deny contains msg if {
	some [address, r] in machines
	not off_the_pool(r)
	msg := $"{address} does not read its pool_id off the pool's resource. It must, so that OpenTofu takes the machine down before its pool. The same name written out creates no dependency edge, and Proxmox refuses to delete a pool with a machine in it - a teardown that stops half-done."
}
