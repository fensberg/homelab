package rules.plan_builtin_cni_off_test

import data.rules.plan_builtin_cni_off
import rego.v1

plan(configs) := {"path": "site-cluster.plan.json", "contents": {"planned_values": {"root_module": {"child_modules": [{"resources": configs}]}}}}

machine(address, patches) := {"address": address, "type": "talos_machine_configuration", "mode": "data", "values": {"machine_type": "controlplane", "config_patches": patches}}

worker(address, patches) := {"address": address, "type": "talos_machine_configuration", "mode": "data", "values": {"machine_type": "worker", "config_patches": patches}}

no_flannel := "apiVersion: v1alpha1\nkind: KubeFlannelCNIConfig\n$patch: delete\n"

flannel := "apiVersion: v1alpha1\nkind: KubeFlannelCNIConfig\nbackendType: vxlan\n"

no_proxy := "apiVersion: v1alpha1\nkind: KubeProxyConfig\nenabled: false\n"

proxy := "apiVersion: v1alpha1\nkind: KubeProxyConfig\nenabled: true\n"

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_control_plane_with_both_off_passes if {
	count(plan_builtin_cni_off.deny) == 0 with input as [plan([machine("m[\"100\"]", [no_flannel, no_proxy, null]), worker("w[\"200\"]", ["apiVersion: v1alpha1\nkind: KubeletConfig\n"])])]
}

test_flannel_left_in_is_refused if {
	denies(plan_builtin_cni_off.deny, "m[\"100\"]: the control plane's configuration does not delete the KubeFlannelCNIConfig document") with input as [plan([machine("m[\"100\"]", [no_proxy])])]
}

test_flannel_written_again_after_its_delete_is_refused if {
	denies(plan_builtin_cni_off.deny, "does not delete the KubeFlannelCNIConfig document, or writes it again after") with input as [plan([machine("m[\"100\"]", [no_flannel, flannel, no_proxy])])]
}

test_kube_proxy_left_on_is_refused if {
	denies(plan_builtin_cni_off.deny, "KubeProxyConfig enabled: false") with input as [plan([machine("m[\"100\"]", [no_flannel])])]
}

test_a_later_patch_turning_it_back_on_is_refused if {
	denies(plan_builtin_cni_off.deny, "KubeProxyConfig enabled: false") with input as [plan([machine("m[\"100\"]", [no_flannel, no_proxy, proxy])])]
}

test_the_settings_talos_v1_14_moved_are_not_read_as_turning_them_off if {
	old := "cluster:\n  network:\n    cni:\n      name: none\n  proxy:\n    disabled: true\n"
	denies(plan_builtin_cni_off.deny, "does not delete the KubeFlannelCNIConfig document") with input as [plan([machine("m[\"100\"]", [old])])]
	denies(plan_builtin_cni_off.deny, "KubeProxyConfig enabled: false") with input as [plan([machine("m[\"100\"]", [old])])]
}

test_a_setting_only_in_a_patch_not_yet_known_is_refused if {
	denies(plan_builtin_cni_off.deny, "KubeFlannelCNIConfig") with input as [plan([machine("m[\"200\"]", [null])])]
}

test_a_worker_writing_flannel_is_refused if {
	denies(plan_builtin_cni_off.deny, "w[\"200\"]: a machine that is not a control plane writes a KubeFlannelCNIConfig document") with input as [plan([machine("m[\"100\"]", [no_flannel, no_proxy]), worker("w[\"200\"]", [flannel])])]
}

test_no_control_plane_is_refused if {
	denies(plan_builtin_cni_off.deny, "checked nothing") with input as [plan([worker("w[\"200\"]", [])])]
	denies(plan_builtin_cni_off.deny, "checked nothing") with input as [plan([])]
}
