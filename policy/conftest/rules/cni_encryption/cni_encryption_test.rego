package rules.cni_encryption_test

import data.rules.cni_encryption
import rego.v1

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

config(d) := {"path": "modules/infrastructure/cluster/cni/cilium.yaml", "contents": {"kind": "ConfigMap", "metadata": {"name": "cilium-config"}, "data": d}}

test_a_render_that_encrypts_passes if {
	count(cni_encryption.deny) == 0 with input as [config({"enable-wireguard": "true", "mtu": "1450"})]
}

test_a_render_that_does_not_encrypt_is_refused if {
	denies(cni_encryption.deny, "does not encrypt pod traffic") with input as [config({"enable-wireguard": "false"})]
	denies(cni_encryption.deny, "does not encrypt pod traffic") with input as [config({"mtu": "1450"})]
}

test_a_render_with_no_config_is_refused if {
	denies(cni_encryption.deny, "0 ConfigMap named cilium-config") with input as []
}
