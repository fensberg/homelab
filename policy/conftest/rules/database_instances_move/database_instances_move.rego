# A database on a machine's own disk rebuilds an instance on another machine
# when its own is gone.
#
# Epoch 01's "Storage: OpenEBS Local PV, not a replicated engine" put each
# instance on its machine's disk and gave up the volume when the machine goes,
# because "CNPG rebuilds a replica from the primary". By default it does not:
# it waits for the machine to return. On 2026-12-04 the roll removed wk-201,
# the state database stayed at two of three, and every converge waited for the
# third. The node maintenance window with reusePVC false is what makes the
# operator rebuild it.
package rules.database_instances_move

import data.lib
import rego.v1

deny contains msg if {
	count(lib.objects) == 0
	msg := "nothing Flux applies was read, so no database was asked where its instances live"
}

deny contains msg if {
	some f in lib.objects
	f.contents.kind == "Cluster"
	startswith(f.contents.apiVersion, "postgresql.cnpg.io/")
	some class in lib.classes_of(f.contents)
	lib.lives_on(class) == "machine"
	not rebuilds_elsewhere(f.contents.spec)
	msg := $"{f.path} keeps {f.contents.metadata.name} on \"{class}\", a machine's own disk, and does not set nodeMaintenanceWindow to inProgress: true, reusePVC: false. An instance whose machine is gone waits for it forever."
}

rebuilds_elsewhere(spec) if {
	spec.nodeMaintenanceWindow.inProgress == true
	spec.nodeMaintenanceWindow.reusePVC == false
}
