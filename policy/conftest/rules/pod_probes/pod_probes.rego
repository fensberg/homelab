# Kubernetes can tell whether a pod works.
#
# Without a readiness probe a pod is sent requests from the moment it
# starts, before it can answer one. Without a liveness probe one that hangs
# is left hanging: it runs, so nothing restarts it. A pod that runs to its
# end is outside this: a Job's, whose end is what says how it went.
#
# Checkov held this until it was retired (docs/epochs/18-renovate.md).
package rules.pod_probes

import data.lib
import rego.v1

probes := {
	"livenessProbe": "one that hangs is never restarted",
	"readinessProbe": "it is sent requests before it can answer them",
}

runs_to_its_end := {"CronJob", "Job"}

deny contains "no pod was read from what Flux applies, so none was checked for its probes" if {
	count(lib.pods) == 0
}

deny contains msg if {
	some [dir, doc, template] in lib.pods
	not doc.kind in runs_to_its_end
	some c in template.spec.containers
	some probe, without in probes
	not c[probe]
	msg := $"{dir}: {doc.kind} {doc.metadata.name}, container {c.name} has no {probe}, so {without}."
}
