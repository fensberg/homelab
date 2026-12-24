# A site that stands keeps the Kubernetes it runs, until there is a way to
# move it one machine at a time.
#
# WHY. Which Kubernetes a machine runs is in its configuration, and a converge
# sends every machine its configuration at once: every control plane would
# restart its part of the cluster together. Moving it in order is epoch 05's
# Kubernetes stage, which is not built. This rule goes when that comes.
#
# BOTH PLANS OF A CHANGE: what merging does, and what the site would do once
# it runs the change's modules. Refused only on the first, a new Kubernetes
# would merge, and every later release of the platform would carry it and be
# refused, whatever else was in it. A site not built yet has nothing before,
# and takes whichever it is given.
package rules.plan_keeps_a_sites_kubernetes

import data.lib
import rego.v1

deny contains msg if {
	count(lib.site_kubernetes) == 0
	msg := "no plan says which Kubernetes the site's machines are to run, so none was held to the one it runs"
}

deny contains msg if {
	some [stands, wanted] in lib.site_kubernetes
	stands != null
	wanted != null
	wanted != stands
	msg := $"this plan moves a site that stands from Kubernetes {stands} to {wanted}, which would reach every machine at once. Nothing moves it one machine at a time yet: that is the Kubernetes stage of docs/epochs/05-node-lifecycle.md. Until then a site takes another Kubernetes by being built again"
}
