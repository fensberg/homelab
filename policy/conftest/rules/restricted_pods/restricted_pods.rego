# A pod gets no more of its machine than its job needs.
#
# What a pod may do if somebody gets into it is what its manifest leaves
# open, and Kubernetes leaves most of it open: a container runs as whatever
# user its image names, root among them, may gain rights it was not started
# with, holds a dozen of the kernel's capabilities, and may make any system
# call. So each is closed here, by name. They are what Kubernetes' own
# "restricted" standard asks of a container's user, privileges, capabilities
# and seccomp profile, and one thing more: no capability is added at all,
# where the standard lets one be.
#
# A setting of the pod's holds for a container that does not say otherwise,
# as Kubernetes reads it. What the rest of the standard asks - no part of
# the machine's own network, processes or disk - Trivy refuses
# (task scan:vulnerabilities).
#
# Checkov held this until it was retired (docs/epochs/18-renovate.md).
package rules.restricted_pods

import data.lib
import rego.v1

containers contains [$"{dir}: {doc.kind} {doc.metadata.name}, container {c.name}", settings, own] if {
	some [dir, doc, template] in lib.pods
	some c in array.concat(object.get(template.spec, "initContainers", []), template.spec.containers)
	own := object.get(c, "securityContext", {})
	settings := object.union(object.get(template.spec, "securityContext", {}), own)
}

deny contains "no pod was read from what Flux applies, so none was checked for what it may do" if {
	count(lib.pods) == 0
}

deny contains msg if {
	some [who, settings, _] in containers
	not settings.runAsNonRoot == true
	msg := $"{who} may run as root. Set runAsNonRoot: true, and a user its image can run as."
}

deny contains msg if {
	some [who, settings, _] in containers
	settings.runAsUser == 0
	msg := $"{who} is told to run as user 0, which is root. Name another user."
}

deny contains msg if {
	some [who, _, own] in containers
	not own.allowPrivilegeEscalation == false
	msg := $"{who} may gain rights it was not started with. Set allowPrivilegeEscalation: false on the container."
}

deny contains msg if {
	some [who, _, own] in containers
	not "ALL" in object.get(own, ["capabilities", "drop"], [])
	msg := $"{who} keeps capabilities it was never asked to need. Set capabilities.drop: [ALL] on the container."
}

deny contains msg if {
	some [who, _, own] in containers
	some capability in object.get(own, ["capabilities", "add"], [])
	msg := $"{who} is given the capability {capability}. Nothing here needs one: take it away."
}

deny contains msg if {
	some [who, settings, _] in containers
	not object.get(settings, ["seccompProfile", "type"], "") in {"RuntimeDefault", "Localhost"}
	msg := $"{who} may make any system call. Set seccompProfile.type: RuntimeDefault."
}
