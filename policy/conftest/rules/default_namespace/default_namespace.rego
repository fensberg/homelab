# Nothing is put in the default namespace.
#
# A namespace is what a network policy, a role and a limit are drawn around.
# The default one is where a thing lands that names none, so nothing is
# drawn around it, and what is there was often never meant to be.
#
# Checkov held this until it was retired (docs/epochs/18-renovate.md).
package rules.default_namespace

import data.lib
import rego.v1

# Kinds that live in a namespace, and land in the default one when neither
# they nor the layer they are in names any.
namespaced := {
	"ConfigMap", "CronJob", "DaemonSet", "Deployment", "HelmRelease",
	"Ingress", "Job", "NetworkPolicy", "PersistentVolumeClaim", "Pod",
	"ReplicaSet", "Role", "RoleBinding", "Secret", "Service",
	"ServiceAccount", "StatefulSet",
}

deny contains "nothing Flux applies was read, so nothing was checked for the namespace it is in" if {
	count(lib.rendered_layers) == 0
}

deny contains "no plan was read, so nothing OpenTofu makes was checked for the namespace it is in" if {
	count(lib.plan) == 0
}

deny contains msg if {
	some [_, layer, docs] in lib.rendered_layers
	some doc in docs
	doc.metadata.namespace == "default"
	msg := $"{layer.path}: {doc.kind} {doc.metadata.name} is put in the default namespace. Put it in one of its own."
}

deny contains msg if {
	some [_, layer, docs] in lib.rendered_layers
	some doc in docs
	doc.kind in namespaced
	not doc.metadata.namespace
	msg := $"{layer.path}: {doc.kind} {doc.metadata.name} names no namespace, and lands in the default one. Name the one it belongs in."
}

deny contains msg if {
	some [path, r] in lib.plan
	startswith(r.type, "kubernetes_")
	some m in r.values.metadata
	m.namespace == "default"
	msg := $"{path}: {r.address} is put in the default namespace. Put it in one of its own."
}
