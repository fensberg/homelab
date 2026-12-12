package rules.plan_flux_source_secret_test

import data.rules.plan_flux_source_secret
import rego.v1

# applied is the files as the rule harness hands them in: each one, and the
# list of what Flux applies naming every one of them.
applied(files) := array.concat(files, [{"path": "/tmp/x/flux-applied.json", "contents": {"flux_applied": [f.path | some f in files]}}])

secret(name) := {"path": "site-platform.plan.json", "contents": {"planned_values": {"root_module": {"child_modules": [{"resources": [{"address": "module.platform.kubernetes_secret.s", "type": "kubernetes_secret", "values": {"metadata": [{"name": name, "namespace": "flux-system"}]}}]}]}}}}

filler := [{"path": $"clusters/core/f{i}.yaml", "contents": {"kind": "ConfigMap"}} | some i in numbers.range(1, 10)]

source(ref) := {"path": "clusters/core/s.yaml", "contents": {"kind": "OCIRepository", "spec": {"secretRef": ref}}}

test_a_created_secret_passes if {
	count(plan_flux_source_secret.deny) == 0 with input as applied(array.concat(filler, [secret("registry"), source({"name": "registry"})]))
}

test_a_secret_nothing_creates_is_refused if {
	some msg in plan_flux_source_secret.deny with input as applied(array.concat(filler, [secret("registry"), source({"name": "flux-system"})]))
	contains(msg, `names secretRef "flux-system", which nothing in this repository creates`)
}

test_a_secret_named_deep_in_a_pod_is_read_too if {
	pod := {"path": "clusters/core/d.yaml", "contents": {"kind": "Deployment", "spec": {"template": {"spec": {"containers": [{"envFrom": [{"secretRef": {"name": "missing"}}]}]}}}}}
	some msg in plan_flux_source_secret.deny with input as applied(array.concat(filler, [secret("registry"), pod]))
	contains(msg, `"missing"`)
}

test_flux_own_definitions_are_not_read if {
	vendored := {"path": "infrastructure/flux-system/gotk-components.yaml", "contents": {"spec": {"secretRef": {"name": "anything"}}}}
	count(plan_flux_source_secret.deny) == 0 with input as applied(array.concat(filler, [secret("registry"), vendored]))
}

test_no_secret_created_is_refused if {
	some msg in plan_flux_source_secret.deny with input as applied(filler)
	contains(msg, "no kubernetes_secret was found")
}

test_too_few_manifests_is_refused if {
	some msg in plan_flux_source_secret.deny with input as [secret("registry")]
	contains(msg, "only 0 manifest(s) Flux applies were read")
}

test_reading_nothing_through_flux_is_refused if {
	some msg in plan_flux_source_secret.deny with input as []
	msg == "no Flux source was read, so no secret one names was checked"
}
