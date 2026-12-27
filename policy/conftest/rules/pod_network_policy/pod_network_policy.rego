# Every pod is held to a network policy.
#
# A pod no policy selects may reach every other pod, and be reached by every
# one: whoever gets into it is on the network of everything here. A policy
# selects a pod in its own namespace, by the pod's labels.
#
# Whether the policy allows too much is not asked: one that allows
# everything is somebody's decision, written down, and a pod nobody thought
# about is not. A policy that selects by an expression is not worked out
# here, and covers nothing until this rule reads it.
#
# Checkov held this until it was retired (docs/epochs/18-renovate.md).
package rules.pod_network_policy

import data.lib
import rego.v1

# Each policy, as [namespace, the labels it selects].
policies contains [object.get(doc.metadata, "namespace", ""), object.get(selector, "matchLabels", {})] if {
	some [_, _, docs] in lib.rendered_layers
	some doc in docs
	doc.kind == "NetworkPolicy"
	selector := object.get(doc.spec, "podSelector", {})
	count(object.get(selector, "matchExpressions", [])) == 0
}

covered(namespace, labels) if {
	some [where, wanted] in policies
	where == namespace
	every label, value in wanted {
		labels[label] == value
	}
}

deny contains "nothing Flux applies was read, so no network policy was" if {
	count(lib.rendered_layers) == 0
}

deny contains "no pod was read from what Flux applies, so none was checked for a network policy" if {
	count(lib.pods) == 0
}

deny contains msg if {
	some [dir, doc, template] in lib.pods
	not covered(object.get(doc.metadata, "namespace", ""), object.get(template, ["metadata", "labels"], {}))
	msg := $"{dir}: no NetworkPolicy selects the pods of {doc.kind} {doc.metadata.name}, so they may reach everything in the cluster and be reached by it. Write one in their namespace that selects their labels."
}
