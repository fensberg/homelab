# Every control plane's configuration turns the built-in CNI and kube-proxy
# off, both of them.
#
# These are two settings and one decision. Talos ships Flannel and
# kube-proxy; Cilium replaces both. Disabling one without the other leaves
# either two CNIs fighting over pod networking, or kube-proxy and Cilium both
# programming service routing - and the second is the quieter of the two
# failures. See docs/epochs/03-workload.md, "Cilium arrives from OpenTofu,
# between bootstrap and the health gate".
#
# ON THE PLAN. Each machine's configuration is the patches the plan would
# hand Talos for it, read as Talos reads them, so a machine of any kind,
# however its patches are put together, is judged on what it is sent. A
# patch the plan cannot know yet is not read: a setting moved into one is
# refused here as missing, never passed.
#
# From Talos v1.14 each is a document of a control plane's: Flannel's is
# deleted to turn it off, and kube-proxy's says `enabled: false`. A worker's
# configuration carries neither, because both are deployed from the control
# planes.
package rules.plan_builtin_cni_off

import data.lib
import rego.v1

configurations contains r if {
	some [_, r] in lib.plan
	r.type == "talos_machine_configuration"
}

control_planes contains r if {
	some r in configurations
	r.values.machine_type == "controlplane"
}

# documents is every document of one kind a machine's patches give it, in order.
documents(r, kind) := [d |
	some patch in object.get(r.values, "config_patches", [])
	is_string(patch)
	d := yaml.unmarshal(patch)
	d.kind == kind
]

deleted(d) if d["$patch"] == "delete"

# Flannel is off when its document is deleted and nothing after the delete
# writes it again: the patches apply in order.
flannel_off(r) if {
	docs := documents(r, "KubeFlannelCNIConfig")
	count(docs) > 0
	deleted(docs[count(docs) - 1])
}

proxy_off(r) if {
	docs := documents(r, "KubeProxyConfig")
	count(docs) > 0
	every d in docs {
		d.enabled == false
	}
}

deny contains msg if {
	count(configurations) == 0
	msg := "no talos_machine_configuration is in any plan, so this checked nothing"
}

deny contains msg if {
	count(control_planes) == 0
	msg := "no control plane's configuration is in any plan, and a control plane's is where Talos deploys Flannel and kube-proxy from, so this checked nothing"
}

deny contains msg if {
	some r in control_planes
	not flannel_off(r)
	msg := $"{r.address}: the control plane's configuration does not delete the KubeFlannelCNIConfig document, or writes it again after. Talos would then install Flannel, which enforces no NetworkPolicy - the whole reason this estate moved to Cilium. Two CNIs would also both claim pod networking."
}

deny contains msg if {
	some r in control_planes
	not proxy_off(r)
	msg := $"{r.address}: the control plane's configuration does not set KubeProxyConfig enabled: false. Cilium is configured with kubeProxyReplacement, so leaving kube-proxy running means two things programming service routing on every node."
}

deny contains msg if {
	some r in configurations
	some d in documents(r, "KubeFlannelCNIConfig")
	not deleted(d)
	r.values.machine_type != "controlplane"
	msg := $"{r.address}: a machine that is not a control plane writes a KubeFlannelCNIConfig document, which nothing here runs."
}
