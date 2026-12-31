# What the cluster refuses, and whether a refusal has a way round it: a pod it
# cannot count, a key to the machines that main did not declare, and whatever
# would become Flux, start beside Tuppr's key or order an upgrade.
#
# What each rule asks is proved against a real API server, which is offered
# both kinds and answers. That cannot see a rule that is right and applies to
# less than everything: a namespace left out, a label that excuses a pod, a
# refusal turned down to a warning. Each of those is one line, reads as
# configuration, and lets in exactly what nobody is looking at.
#
# The site's limit is a sum of what pods reserve. A pod let in without a
# reservation or a priority class is one the sum does not hold, and a way out
# for some pods is where such a pod will be put. If something cannot meet the
# rule, give it a reservation and a class.
#
# A key to the machines does anything its role may, and the role that upgrades
# a machine may do everything. If a program needs one, name it in the policy.
package rules.uncounted_pods

import data.lib
import rego.v1

# refusals is each thing the cluster refuses, by its policy's name: what the
# policy judges, when, and the words for it.
refusals := {
	"uncounted-pods": {"judges": "pods", "when": {"CREATE"}, "one": "pod", "what": "uncounted work"},
	"undeclared-talos-keys": {"judges": "serviceaccounts", "when": {"CREATE", "UPDATE"}, "one": "request for a key", "what": "a key nobody declared"},
	"closed-system": {"judges": "pods", "when": {"CREATE", "UPDATE"}, "one": "pod", "what": "whoever would become Flux"},
	"closed-runners": {"judges": "pods", "when": {"CREATE", "UPDATE"}, "one": "pod", "what": "a stranger beside a converge"},
	"undeclared-flux-orders": {"judges": "*", "when": {"CREATE", "UPDATE"}, "one": "order", "what": "work for Flux nobody declared"},
	"closed-tuppr": {"judges": "pods", "when": {"CREATE", "UPDATE"}, "one": "pod", "what": "a stranger beside Tuppr's key"},
	"undeclared-upgrades": {"judges": "*", "when": {"CREATE", "UPDATE"}, "one": "order", "what": "an upgrade nobody declared"},
}

policies(name) := [f | some f in lib.objects; f.contents.kind == "ValidatingAdmissionPolicy"; f.contents.metadata.name == name]

bindings(name) := [f | some f in lib.objects; f.contents.kind == "ValidatingAdmissionPolicyBinding"; f.contents.spec.policyName == name]

deny contains msg if {
	count(lib.objects) == 0
	msg := "no Kubernetes object was read, so nothing here says what the cluster refuses"
}

deny contains msg if {
	some name, r in refusals
	count(policies(name)) != 1
	msg := $"{count(policies(name))} ValidatingAdmissionPolicy named {name} were found, and the refusal of {r.what} is one"
}

deny contains msg if {
	some name, _ in refusals
	count(bindings(name)) != 1
	msg := $"{count(bindings(name))} bindings of {name} were found. A policy nothing binds refuses nothing, and two bindings may apply it differently."
}

deny contains msg if {
	some name, r in refusals
	some b in bindings(name)
	object.get(b.contents.spec, "validationActions", []) != ["Deny"]
	msg := $"{b.path}: the binding's validationActions are {object.get(b.contents.spec, "validationActions", [])}, not [Deny]: a {r.one} that breaks the rule is told so and let in"
}

deny contains msg if {
	some name, r in refusals
	some b in bindings(name)
	some key, _ in b.contents.spec
	not key in {"policyName", "validationActions"}
	msg := $"{b.path}: the binding sets {key}, which chooses which {r.judges} the rule applies to"
}

deny contains msg if {
	some name, r in refusals
	some p in policies(name)
	object.get(p.contents.spec, "failurePolicy", "") != "Fail"
	msg := $"{p.path}: the policy's failurePolicy is {object.get(p.contents.spec, "failurePolicy", "")}, not Fail: a rule that cannot be evaluated lets the {r.one} in"
}

deny contains msg if {
	some name, r in refusals
	some p in policies(name)
	p.contents.spec.matchConditions
	msg := $"{p.path}: the policy sets matchConditions, which excuse a {r.one} from being judged at all"
}

deny contains msg if {
	some name, r in refusals
	some p in policies(name)
	some key, _ in object.get(p.contents.spec, "matchConstraints", {})
	key != "resourceRules"
	msg := $"{p.path}: the policy's matchConstraints set {key}, which leaves some {r.judges} out"
}

deny contains msg if {
	some name, r in refusals
	some p in policies(name)
	not judges(p, r.judges)
	msg := $"{p.path}: the policy's resourceRules do not name {r.judges}, so it judges nothing"
}

deny contains msg if {
	some name, r in refusals
	some p in policies(name)
	judges(p, r.judges)
	missed := r.when - judged_when(p, r.judges)
	count(missed) > 0
	msg := $"{p.path}: the policy does not judge a {r.one} on {concat(" or ", missed)}, so that is the way round it"
}

judges(p, resource) if {
	some rule in object.get(p.contents.spec, ["matchConstraints", "resourceRules"], [])
	resource in object.get(rule, "resources", [])
}

judged_when(p, resource) := {operation |
	some rule in object.get(p.contents.spec, ["matchConstraints", "resourceRules"], [])
	resource in object.get(rule, "resources", [])
	some operation in object.get(rule, "operations", [])
}
