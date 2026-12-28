package rules.plan_image_schematic_test

import data.rules.plan_image_schematic
import rego.v1

configured(resources) := planned(resources, [{"address": "proxmox_download_file.talos", "type": "proxmox_download_file", "values": {"checksum": a_hash, "checksum_algorithm": "sha256"}}])

planned(resources, values) := {"path": "site-cluster.plan.json", "contents": {
	"configuration": {"root_module": {"module_calls": {"cluster": {"module": {"resources": resources}}}}},
	"planned_values": {"root_module": {"resources": values}},
}}

a_hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

image(name, refs) := {"address": $"proxmox_download_file.{name}", "mode": "managed", "type": "proxmox_download_file", "expressions": {"file_name": {"references": refs}}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_path_of_version_and_schematic_passes if {
	count(plan_image_schematic.deny) == 0 with input as [configured([image("talos", ["local.talos_version", "local.schematic_id"]), image("dmz", ["local.talos_version", "local.dmz_schematic_id"])])]
}

test_a_path_without_the_schematic_is_refused if {
	denies(plan_image_schematic.deny, "module.cluster.proxmox_download_file.talos: the image path does not carry its schematic id") with input as [configured([image("talos", ["local.talos_version"])])]
}

test_a_path_without_the_version_is_refused if {
	denies(plan_image_schematic.deny, "does not carry the Talos version") with input as [configured([image("talos", ["local.schematic_id"])])]
}

test_a_constant_path_is_refused if {
	denies(plan_image_schematic.deny, "does not carry its schematic id") with input as [configured([{"address": "proxmox_download_file.talos", "mode": "managed", "type": "proxmox_download_file", "expressions": {"file_name": {"constant_value": "talos.iso"}}}])]
}

test_no_image_is_refused if {
	denies(plan_image_schematic.deny, "checked nothing") with input as [configured([])]
}

fine := [image("talos", ["local.talos_version", "local.schematic_id"])]

test_an_image_held_to_no_hash_is_refused if {
	every values in [
		{},
		{"checksum": "", "checksum_algorithm": "sha256"},
		{"checksum": null, "checksum_algorithm": null},
		{"checksum": "abc", "checksum_algorithm": "sha256"},
		{"checksum": a_hash, "checksum_algorithm": "md5"},
	] {
		denies(plan_image_schematic.deny, "proxmox_download_file.talos is downloaded without a SHA-256") with input as [planned(fine, [{"address": "proxmox_download_file.talos", "type": "proxmox_download_file", "values": values}])]
	}
}

test_no_download_planned_is_refused if {
	denies(plan_image_schematic.deny, "no image was held to a hash") with input as [planned(fine, [])]
}
