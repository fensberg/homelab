package rules.flux_controllers_test

import data.rules.flux_controllers
import rego.v1

names := ["helm-controller", "kustomize-controller", "notification-controller", "source-controller"]

digest := concat("", ["sha256:", concat("", [s | some _ in numbers.range(1, 64); s := "a"])])

path := "infrastructure/flux-system/gotk-components.yaml"

deployment(name, image) := {"path": path, "contents": {"kind": "Deployment", "metadata": {"name": name}, "spec": {"template": {"spec": {"containers": [{"image": image, "args": args(name)}]}}}}}

args("kustomize-controller") := ["--override-manager=talos"]

args(name) := [] if name != "kustomize-controller"

pinned(n) := deployment(n, $"ghcr.io/fluxcd/{n}@{digest}")

install := [pinned(n) | some n in names]

test_every_controller_pinned_passes if {
	count(flux_controllers.deny) == 0 with input as install
}

test_a_controller_left_on_its_tag_is_refused if {
	tagged := array.concat([pinned(n) | some n in names; n != "source-controller"], [deployment("source-controller", "ghcr.io/fluxcd/source-controller:v1.2.3")])
	some msg in flux_controllers.deny with input as tagged
	contains(msg, "runs ghcr.io/fluxcd/source-controller by tag, not by digest")
}

test_a_short_digest_is_not_a_pin if {
	count(flux_controllers.deny) == 4 with input as [deployment(n, $"ghcr.io/fluxcd/{n}@sha256:aaaa") | some n in names]
}

test_too_few_controllers_is_refused if {
	some msg in flux_controllers.deny with input as [pinned("source-controller")]
	contains(msg, "found 1 controller image(s)")
}

test_a_namespace_in_the_install_is_refused if {
	ns := {"path": path, "contents": {"kind": "Namespace", "metadata": {"name": "flux-system"}}}
	some msg in flux_controllers.deny with input as array.concat(install, [ns])
	contains(msg, "declares the Namespace flux-system")
}

test_kustomize_controller_without_the_override_is_refused if {
	bare := deployment("kustomize-controller", $"ghcr.io/fluxcd/kustomize-controller@{digest}")
	without := array.concat([pinned(n) | some n in names; n != "kustomize-controller"], [json.patch(bare, [{"op": "replace", "path": "/contents/spec/template/spec/containers/0/args", "value": ["--log-level=info"]}])])
	some msg in flux_controllers.deny with input as without
	contains(msg, "runs without --override-manager=talos")
}

test_no_kustomize_controller_is_refused if {
	some msg in flux_controllers.deny with input as [pinned(n) | some n in names; n != "kustomize-controller"]
	contains(msg, "declares no Deployment kustomize-controller")
}
