# The machines' own API is closed to every pod but the few that work with it,
# and closing it takes nothing else from anybody.
#
# Whether Cilium does what the policy says is tried on a cluster. This is what
# a cluster would say too late: one line of the policy left out turns it into
# a refusal of everything, for every pod of a site at once, and a name in it
# that is nobody's locks out what the site needs.
package rules.closed_talos_api

import data.lib
import rego.v1

policy_name := "closed-talos-api"

policies := [f | some f in lib.objects; f.contents.kind == "CiliumClusterwideNetworkPolicy"; f.contents.metadata.name == policy_name]

# The parts of every rule of the network's that is over the whole cluster.
parts contains [f.path, f.contents.metadata.name, part] if {
	some f in lib.objects
	f.contents.kind == "CiliumClusterwideNetworkPolicy"
	some part in array.concat(object.get(f.contents, "specs", []), [s | s := f.contents.spec])
}

accounts contains f.contents.metadata.name if {
	some f in lib.objects
	f.contents.kind == "ServiceAccount"
	startswith(f.contents.apiVersion, "v1")
	f.contents.metadata.namespace == "kube-system"
}

# Who is let through: whom a part names as not held by it.
let_through(key) := {value |
	some p in policies
	some part in p.contents.specs
	some e in part.endpointSelector.matchExpressions
	e.key == key
	e.operator == "NotIn"
	some value in e.values
}

closes(part) if {
	some rule in part.egressDeny
	object.keys(rule) == {"toEntities", "toPorts"}
	"all" in rule.toEntities
	some at in rule.toPorts
	some p in at.ports
	p == {"port": "50000", "protocol": "TCP"}
}

deny contains msg if {
	count(lib.facts) == 0
	msg := "no facts file was read, so nothing says which namespace is the runners'"
}

deny contains msg if {
	count(policies) != 1
	msg := $"{count(policies)} CiliumClusterwideNetworkPolicy named {policy_name} were found, and one closes the machines' API to the pods"
}

deny contains msg if {
	some [path, name, part] in parts
	some way in ["egress", "ingress"]
	object.get(part, ["enableDefaultDeny", way], true) != false
	msg := $"{path}: a part of {name} does not say enableDefaultDeny.{way}: false, so every pod it holds loses all {way} that no other policy allows"
}

deny contains msg if {
	some p in policies
	some part in p.contents.specs
	not closes(part)
	msg := $"{p.path}: a part of {policy_name} does not refuse TCP 50000 to all, so its pods reach the machines' API"
}

# A namespace let through whole, that no other part narrows, is the runners' or
# Tuppr's.
deny contains msg if {
	namespaces := let_through("k8s:io.kubernetes.pod.namespace")
	want := {lib.facts["runner-namespaces"].runners, "kube-system", "tuppr"}
	namespaces != want
	msg := $"{policy_name} lets the namespaces {concat(", ", sort(namespaces))} past its first part, and that is for {concat(", ", sort(want))}: the runners, Tuppr, and the system's own, which its second part holds"
}

deny contains msg if {
	some account in let_through("k8s:io.cilium.k8s.policy.serviceaccount")
	not account in accounts
	msg := $"{policy_name} lets through the account {account} of kube-system, and nothing here makes one: what it was for is locked out"
}
