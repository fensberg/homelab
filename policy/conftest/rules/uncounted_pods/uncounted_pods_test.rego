package rules.uncounted_pods_test

import data.rules.uncounted_pods
import rego.v1

policy(spec) := {"path": "p.yaml", "contents": {"kind": "ValidatingAdmissionPolicy", "metadata": {"name": "uncounted-pods"}, "spec": spec}}

binding(spec) := {"path": "p.yaml", "contents": {"kind": "ValidatingAdmissionPolicyBinding", "metadata": {"name": "uncounted-pods"}, "spec": spec}}

good_policy := {"failurePolicy": "Fail", "matchConstraints": {"resourceRules": [{"apiGroups": [""], "apiVersions": ["v1"], "operations": ["CREATE"], "resources": ["pods"]}]}, "validations": [{"expression": "true"}]}

good_binding := {"policyName": "uncounted-pods", "validationActions": ["Deny"]}

# the_others is each other refusal as it should be, beside every case below that
# is about pods.
the_others := array.concat(keys(["CREATE", "UPDATE"]), upgrades(["CREATE", "UPDATE"]))

keys(operations) := refusal("undeclared-talos-keys", "serviceaccounts", operations)

upgrades(operations) := [doc |
	some name, judged in {"closed-runners": "pods", "closed-system": "pods", "closed-tuppr": "pods", "undeclared-flux-orders": "*", "undeclared-upgrades": "*"}
	when := {"pods": operations, "*": ["CREATE", "UPDATE"]}[judged]
	some doc in refusal(name, judged, when)
]

refusal(name, judged, operations) := [
	{"path": "k.yaml", "contents": {"kind": "ValidatingAdmissionPolicy", "metadata": {"name": name}, "spec": {"failurePolicy": "Fail", "matchConstraints": {"resourceRules": [{"apiGroups": ["*"], "apiVersions": ["*"], "operations": operations, "resources": [judged]}]}}}},
	{"path": "k.yaml", "contents": {"kind": "ValidatingAdmissionPolicyBinding", "metadata": {"name": name}, "spec": {"policyName": name, "validationActions": ["Deny"]}}},
]

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_the_refusal_as_it_should_be_passes if {
	count(uncounted_pods.deny) == 0 with input as array.concat([policy(good_policy), binding(good_binding)], the_others)
}

test_a_refusal_turned_to_a_warning_is_refused if {
	denies(uncounted_pods.deny, "told so and let in") with input as [policy(good_policy), binding(object.union(good_binding, {"validationActions": ["Warn"]}))]
}

test_a_binding_that_chooses_its_pods_is_refused if {
	denies(uncounted_pods.deny, "chooses which pods the rule applies to") with input as [policy(good_policy), binding(object.union(good_binding, {"matchResources": {"namespaceSelector": {}}}))]
}

test_a_policy_that_lets_pods_in_when_it_fails_is_refused if {
	denies(uncounted_pods.deny, "cannot be evaluated lets the pod in") with input as [policy(object.union(good_policy, {"failurePolicy": "Ignore"})), binding(good_binding)]
}

test_a_policy_that_excuses_pods_is_refused if {
	denies(uncounted_pods.deny, "excuse a pod from being judged") with input as [policy(object.union(good_policy, {"matchConditions": [{"name": "x", "expression": "true"}]})), binding(good_binding)]
}

test_a_policy_that_leaves_namespaces_out_is_refused if {
	denies(uncounted_pods.deny, "leaves some pods out") with input as [policy(object.union(good_policy, {"matchConstraints": {"resourceRules": good_policy.matchConstraints.resourceRules, "namespaceSelector": {}}})), binding(good_binding)]
}

test_a_policy_that_judges_no_pod_is_refused if {
	denies(uncounted_pods.deny, "do not name pods") with input as [policy(object.union(good_policy, {"matchConstraints": {"resourceRules": [{"resources": ["deployments"]}]}})), binding(good_binding)]
}

test_a_policy_nothing_binds_is_refused if {
	some msg in uncounted_pods.deny with input as [policy(good_policy)]
	contains(msg, "A policy nothing binds refuses nothing")
}

test_no_policy_is_refused if {
	some msg in uncounted_pods.deny with input as [binding(good_binding)]
	contains(msg, "0 ValidatingAdmissionPolicy named uncounted-pods were found")
}

test_a_key_that_may_be_widened_later_is_refused if {
	denies(uncounted_pods.deny, "does not judge a request for a key on UPDATE") with input as array.concat([policy(good_policy), binding(good_binding)], keys(["CREATE"]))
}

test_a_pod_beside_tupprs_key_that_may_be_changed_later_is_refused if {
	denies(uncounted_pods.deny, "does not judge a pod on UPDATE") with input as array.concat([policy(good_policy), binding(good_binding)], upgrades(["CREATE"]))
}

test_no_refusal_of_upgrades_is_refused if {
	denies(uncounted_pods.deny, "0 ValidatingAdmissionPolicy named undeclared-upgrades were found") with input as [policy(good_policy), binding(good_binding)]
}

test_no_refusal_of_keys_is_refused if {
	denies(uncounted_pods.deny, "0 ValidatingAdmissionPolicy named undeclared-talos-keys were found") with input as [policy(good_policy), binding(good_binding)]
}

test_reading_nothing_is_refused if {
	denies(uncounted_pods.deny, "no Kubernetes object was read") with input as []
}
