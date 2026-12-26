package rules.plan_runner_image_signed_test

import data.rules.plan_runner_image_signed
import rego.v1

plan(configs) := {"path": "site-cluster.plan.json", "contents": {"planned_values": {"root_module": {"child_modules": [{"resources": configs}]}}}}

runners(image) := {"path": "infrastructure/configs/runners.yaml", "contents": {
	"apiVersion": "helm.toolkit.fluxcd.io/v2", "kind": "HelmRelease", "metadata": {"name": "self-hosted"},
	"spec": {"chartRef": {"name": "gha-runner-scale-set"}, "values": {"template": {"spec": {"containers": [{"name": "runner", "image": image}]}}}},
}}

pinned := "ghcr.io/o/r-runner@sha256:aa11"

machine(address, patches) := {"address": address, "type": "talos_machine_configuration", "mode": "data", "values": {"config_patches": patches}}

by_main := "https://github.com/o/r/.github/workflows/fabricator.yml@refs/heads/main"

rule(image, subject) := {"image": image, "keyless": {"issuer": "https://token.actions.githubusercontent.com", "subject": subject}}

check(rules) := yaml.marshal({"apiVersion": "v1alpha1", "kind": "ImageVerificationConfig", "rules": rules})

good := check([rule("ghcr.io/o/r-runner", by_main)])

denies(words) if {
	some msg in plan_runner_image_signed.deny
	contains(msg, words)
}

test_the_runners_image_signed_by_main_passes if {
	count(plan_runner_image_signed.deny) == 0 with input as [runners(pinned), plan([machine("m", [good, null])])]
}

test_the_same_image_by_its_tag_passes if {
	count(plan_runner_image_signed.deny) == 0 with input as [runners("ghcr.io/o/r-runner:latest"), plan([machine("m", [good])])]
}

test_a_machine_without_the_check_is_refused if {
	denies("w is given 0 ImageVerificationConfig") with input as [runners(pinned), plan([machine("m", [good]), machine("w", [])])]
}

test_a_name_the_runners_do_not_use_is_refused if {
	denies("m checks") with input as [runners(pinned), plan([machine("m", [check([rule("ghcr.io/o/r-runners", by_main)])])])]
}

test_another_branch_signing_is_refused if {
	denies("m checks") with input as [runners(pinned), plan([machine("m", [check([rule("ghcr.io/o/r-runner", "https://github.com/o/r/.github/workflows/fabricator.yml@refs/heads/other")])])])]
}

test_an_image_let_past_is_refused if {
	denies("m checks") with input as [runners(pinned), plan([machine("m", [check([{"image": "ghcr.io/o/r-runner", "skip": true}])])])]
}

test_a_check_on_another_image_too_is_refused if {
	denies("m checks") with input as [runners(pinned), plan([machine("m", [check([rule("ghcr.io/o/r-runner", by_main), rule("registry.k8s.io/*", by_main)])])])]
}

test_no_machine_is_refused if {
	denies("checked nothing") with input as [runners(pinned), plan([])]
}

test_no_runner_image_is_refused if {
	denies("which image the machines must check is unknown") with input as [plan([machine("m", [good])])]
}
