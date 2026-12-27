# A pod that speaks to the cluster's API says so, under a name of its own.
#
# Kubernetes hands every pod a token for its API unless told not to, so a
# pod that never needed one holds one for whoever gets into it. So a pod
# says whether it is handed one, or names the account it speaks as. And a
# pod that names none runs as its namespace's default one, so rights given
# to that account are given to every such pod there, those not written yet
# among them.
#
# Checkov held this until it was retired (docs/epochs/18-renovate.md).
package rules.cluster_identity

import data.lib
import rego.v1

# Every account a binding gives rights to, as [where, binding, subjects].
bindings contains [layer.path, $"{doc.kind} {doc.metadata.name}", object.get(doc, "subjects", [])] if {
	some [_, layer, docs] in lib.rendered_layers
	some doc in docs
	doc.kind in {"ClusterRoleBinding", "RoleBinding"}
}

bindings contains [path, r.address, object.get(r.values, "subject", [])] if {
	some [path, r] in lib.plan
	regex.match(`^kubernetes_(cluster_)?role_binding(_v1)?$`, r.type)
}

deny contains "no pod was read from what Flux applies, so none was checked for the token it holds" if {
	count(lib.pods) == 0
}

deny contains "nothing Flux applies was read, so no binding was checked for whom it gives rights to" if {
	count(lib.rendered_layers) == 0
}

deny contains "no plan was read, so no binding OpenTofu makes was checked for whom it gives rights to" if {
	count(lib.plan) == 0
}

deny contains msg if {
	some [dir, doc, template] in lib.pods
	not is_boolean(object.get(template.spec, "automountServiceAccountToken", null))
	object.get(template.spec, "serviceAccountName", "default") == "default"
	msg := $"{dir}: {doc.kind} {doc.metadata.name} does not say whether its pods hold a token for the cluster's API, and are handed one. Set automountServiceAccountToken: false, or name an account of their own where they use it."
}

deny contains msg if {
	some [where, binding, subjects] in bindings
	some s in subjects
	s.kind == "ServiceAccount"
	s.name == "default"
	msg := $"{where}: {binding} gives rights to the default account, and so to every pod of its namespace that names no other. Give the pod that needs them an account of its own."
}
