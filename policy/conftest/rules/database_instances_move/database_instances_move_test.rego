package rules.database_instances_move_test

import data.rules.database_instances_move as rule
import rego.v1

driver := {"path": "driver.yaml", "contents": {"kind": "HelmRelease", "metadata": {"name": "driver"}, "spec": {"chart": {"spec": {"chart": "proxmox-csi-plugin"}}, "values": {"storageClass": [{"name": "kept"}]}}}}

database(class, window) := {"path": "db.yaml", "contents": object.union(
	{"apiVersion": "postgresql.cnpg.io/v1", "kind": "Cluster", "metadata": {"name": "db"}},
	{"spec": object.union({"storage": {"storageClass": class}}, window)},
)}

rebuilds := {"nodeMaintenanceWindow": {"inProgress": true, "reusePVC": false}}

test_a_database_on_a_machines_disk_that_rebuilds_elsewhere_passes if {
	count(rule.deny) == 0 with input as [driver, database("local", rebuilds)]
}

test_a_database_on_a_machines_disk_that_waits_is_refused if {
	some msg in rule.deny with input as [driver, database("local", {})]
	contains(msg, "waits for it forever")
}

test_a_window_that_reuses_the_volume_is_refused if {
	count(rule.deny) == 1 with input as [driver, database("local", {"nodeMaintenanceWindow": {"inProgress": true, "reusePVC": true}})]
}

test_a_database_on_storage_that_outlives_a_machine_need_not_rebuild if {
	count(rule.deny) == 0 with input as [driver, database("kept", {})]
}

test_reading_nothing_through_objects_is_refused if {
	some msg in rule.deny with input as []
	msg == "nothing Flux applies was read, so no database was asked where its instances live"
}
