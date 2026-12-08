package rules.flux_controllers_test

import data.rules.flux_controllers
import rego.v1

names := ["helm-controller", "kustomize-controller", "notification-controller", "source-controller"]

digest := concat("", ["sha256:", concat("", [s | some _ in numbers.range(1, 64); s := "a"])])

deployment(image) := {"path": "clusters/core/flux-system/gotk-components.yaml", "contents": {"kind": "Deployment", "spec": {"template": {"spec": {"containers": [{"image": image}]}}}}}

pinned(n) := deployment($"ghcr.io/fluxcd/{n}@{digest}")

test_every_controller_pinned_passes if {
	count(flux_controllers.deny) == 0 with input as [pinned(n) | some n in names]
}

test_a_controller_left_on_its_tag_is_refused if {
	install := array.concat([pinned(n) | some n in names; n != "source-controller"], [deployment("ghcr.io/fluxcd/source-controller:v1.2.3")])
	some msg in flux_controllers.deny with input as install
	contains(msg, "runs ghcr.io/fluxcd/source-controller by tag, not by digest")
}

test_a_short_digest_is_not_a_pin if {
	count(flux_controllers.deny) == 4 with input as [deployment($"ghcr.io/fluxcd/{n}@sha256:aaaa") | some n in names]
}

test_too_few_controllers_is_refused if {
	some msg in flux_controllers.deny with input as [pinned("source-controller")]
	contains(msg, "found 1 controller image(s)")
}
