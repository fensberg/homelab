package rules.runner_images_test

import data.rules.runner_images
import rego.v1

set(name, image) := {"path": "clusters/r.yaml", "contents": {"kind": "HelmRelease", "metadata": {"name": name}, "spec": {"chart": {"spec": {"chart": "gha-runner-scale-set"}}, "values": {"template": {"spec": {"containers": [{"name": "runner", "image": image}]}}}}}}

pinned := "ghcr.io/o/runner:1@sha256:aaaa"

signed := {"path": "config/facts/runner-image.json", "contents": {"image": "ghcr.io/o/runner"}}

test_pinned_sets_pass if {
	count(runner_images.deny) == 0 with input as [signed, set("self-hosted", pinned), set("pr-builds", pinned)]
}

test_an_image_on_a_tag_is_refused if {
	some msg in runner_images.deny with input as [set("self-hosted", pinned), set("pr-builds", "ghcr.io/o/runner:latest")]
	contains(msg, `"ghcr.io/o/runner:latest" is not pinned by digest`)
}

test_a_set_with_no_image_is_refused if {
	bare := {"path": "clusters/r.yaml", "contents": {"kind": "HelmRelease", "metadata": {"name": "self-hosted"}, "spec": {"chart": {"spec": {"chart": "gha-runner-scale-set"}}, "values": {}}}}
	some msg in runner_images.deny with input as [bare]
	contains(msg, "names no image")
}

test_the_converges_set_missing_is_refused if {
	some msg in runner_images.deny with input as [set("pr-builds", pinned)]
	contains(msg, "(self-hosted) is not among them")
}

by_latest(policy) := json.patch(set("self-hosted", "ghcr.io/o/runner:latest"), [{"op": "add", "path": "/contents/spec/values/template/spec/containers/0/imagePullPolicy", "value": policy}])

test_the_signed_image_passes_by_latest if {
	count(runner_images.deny) == 0 with input as [signed, by_latest("Always")]
}

test_the_signed_image_kept_on_a_machine_is_refused if {
	some msg in runner_images.deny with input as [signed, by_latest("IfNotPresent")]
	contains(msg, "does not say imagePullPolicy: Always")
}

test_the_signed_image_with_nothing_said_is_refused if {
	some msg in runner_images.deny with input as [signed, set("self-hosted", "ghcr.io/o/runner:latest")]
	contains(msg, "does not say imagePullPolicy: Always")
}

test_the_signed_image_on_another_tag_is_refused if {
	some msg in runner_images.deny with input as [signed, set("self-hosted", "ghcr.io/o/runner:1")]
	contains(msg, `"ghcr.io/o/runner:1" is not pinned by digest`)
}

test_another_image_by_latest_is_refused if {
	some msg in runner_images.deny with input as [signed, set("self-hosted", "ghcr.io/o/other:latest")]
	contains(msg, `"ghcr.io/o/other:latest" is not pinned by digest`)
}

test_no_signed_image_named_is_refused if {
	some msg in runner_images.deny with input as [set("self-hosted", pinned)]
	contains(msg, "names no image, so which one the machines check")
}
