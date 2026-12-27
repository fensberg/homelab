# Nobody is given a right that leads to every other.
#
# Four rights read as small and are not. Whoever may impersonate is whoever
# they say they are. Whoever may approve certificates may have one made for
# any name. Whoever may bind or escalate a role may give themselves one they
# were refused. And whoever may write a Service's status may have traffic
# for an address of their choosing sent to them.
#
# The rights Trivy refuses at high or critical are its own (task
# scan:vulnerabilities): secrets, webhooks, a shell in a pod, everything at
# once. Checkov held these until it was retired
# (docs/epochs/18-renovate.md).
package rules.cluster_rights

import data.lib
import rego.v1

# Every rule of every role, as [where, role, API groups, resources, verbs].
rights contains [layer.path, $"{doc.kind} {doc.metadata.name}", set_of(r, "apiGroups"), set_of(r, "resources"), set_of(r, "verbs")] if {
	some [_, layer, docs] in lib.rendered_layers
	some doc in docs
	doc.kind in {"ClusterRole", "Role"}
	some r in object.get(doc, "rules", [])
}

rights contains [path, resource.address, set_of(r, "api_groups"), set_of(r, "resources"), set_of(r, "verbs")] if {
	some [path, resource] in lib.plan
	regex.match(`^kubernetes_(cluster_)?role(_v1)?$`, resource.type)
	some r in object.get(resource.values, "rule", [])
}

set_of(r, key) := {v | some v in object.get(r, key, [])}

# Whether a rule names one of these, or everything.
names(given, wanted) if count(given & (wanted | {"*"})) > 0

leads_to_every_other contains [where, role, "impersonate others"] if {
	some [where, role, groups, resources, verbs] in rights
	names(groups, {"", "authentication.k8s.io"})
	names(resources, {"groups", "serviceaccounts", "uids", "users"})
	names(verbs, {"impersonate"})
}

leads_to_every_other contains [where, role, "approve certificates for any name"] if {
	some [where, role, groups, resources, verbs] in rights
	names(groups, {"certificates.k8s.io"})
	names(resources, {"certificatesigningrequests/approval", "signers"})
	names(verbs, {"approve", "patch", "update"})
}

leads_to_every_other contains [where, role, "give themselves any role"] if {
	some [where, role, groups, resources, verbs] in rights
	names(groups, {"rbac.authorization.k8s.io"})
	names(resources, {"clusterrolebindings", "clusterroles", "rolebindings", "roles"})
	names(verbs, {"bind", "escalate"})
}

leads_to_every_other contains [where, role, "have a Service's traffic sent to them"] if {
	some [where, role, groups, resources, verbs] in rights
	names(groups, {""})
	names(resources, {"services/status"})
	names(verbs, {"patch", "update"})
}

deny contains "nothing Flux applies was read, so no role was checked for the rights it gives" if {
	count(lib.rendered_layers) == 0
}

deny contains "no plan was read, so no role OpenTofu makes was checked for the rights it gives" if {
	count(lib.plan) == 0
}

deny contains msg if {
	some [where, role, may] in leads_to_every_other
	msg := $"{where}: whoever has {role} may {may}, which leads to every other right. Take it out of the role."
}
