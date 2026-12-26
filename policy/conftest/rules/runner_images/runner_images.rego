# Every runner scale set starts from an image pinned by digest, or from the
# newest one main signed.
#
# Without an image the scale set silently falls back to the chart's default
# runner, which carries none of the toolchain the program shells out to. And
# a tag can be moved by anyone who can push to the registry, so the estate
# would be converged by whatever that tag resolves to on the day - a change
# nothing in this repository would record or review. The one tag let by is that
# of the image every machine checks the signature of (lib.signed_image), and it
# is asked for at every start: a machine that has an older one would run that.
package rules.runner_images

import data.lib
import rego.v1

sets contains f if {
	some f in lib.objects
	f.contents.kind == "HelmRelease"
	lib.chart_of(f) == "gha-runner-scale-set"
}

images(f) := {v |
	walk(f.contents.spec.values, [path, v])
	count(path) > 0
	path[count(path) - 1] == "image"
	is_string(v)
}

deny contains msg if {
	not lib.signed_image
	msg := "config/facts/runner-image.json names no image, so which one the machines check the signature of is unknown"
}

deny contains msg if {
	not "self-hosted" in {f.contents.metadata.name | some f in sets}
	msg := $"the runner scale sets found are {sort({f.contents.metadata.name | some f in sets})}, and the one every site's converge runs on (self-hosted) is not among them"
}

deny contains msg if {
	some f in sets
	count(images(f)) == 0
	msg := $"{f.path}: the runner scale set {f.contents.metadata.name} names no image. Without one the scale set silently falls back to the chart's default runner, which carries none of the toolchain the program shells out to - a converge would fail at Render with \"1Password CLI not found on PATH\"."
}

deny contains msg if {
	some f in sets
	walk(f.contents.spec.values, [_, container])
	container.image == lib.signed_image
	object.get(container, "imagePullPolicy", "") != "Always"
	msg := $"{f.path}: the runner scale set {f.contents.metadata.name} starts from {container.image} and does not say imagePullPolicy: Always. A machine that has an older one runs that, and a tool that moved reaches some runners and not others."
}

deny contains msg if {
	some f in sets
	some image in images(f)
	not contains(image, "@sha256:")
	not image == lib.signed_image
	msg := $"{f.path}: the runner scale set image \"{image}\" is not pinned by digest. A tag can be moved by anyone who can push to the registry, so the estate would be converged by whatever that tag resolves to on the day - a change nothing in this repository would record or review. Use image@sha256:..., or the one image the machines check the signature of (config/facts/runner-image.json), by latest."
}
