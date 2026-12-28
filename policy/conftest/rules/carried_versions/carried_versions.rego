# What goes together is pinned together: a version that comes with another is
# the one that comes with it, and Kubernetes is one our Talos runs.
#
# Talos is released with one etcd and runs a range of Kubernetes, which it
# writes in its own source. A Kubernetes outside it is one whose machines do
# not come up. kubectl has one kustomize inside it. The order reads all of it
# from whoever publishes it, into scripts/carried-versions.json, and pins what
# follows; this refuses a pin moved without it.
#
# An image a chart runs is written there too, with what it was built for, by
# what moves the chart (task render-image-digests). Traefik watches kinds of the
# Gateway API that older definitions lack, waits for them without end, and
# reports itself well with no route served: nothing after the merge would say.
package rules.carried_versions

import data.lib
import rego.v1

versions_file := "scripts/versions.env"

carried_file := "scripts/carried-versions.json"

pins := object.union_n([f.contents | some f in lib.at(versions_file)])

carried[key] := says if {
	some f in lib.at(carried_file)
	some key, says in f.contents.versions
}

# What each image was built for, by its repository.
needs[image] := says if {
	some f in lib.at(carried_file)
	some image, says in f.contents.images
}

# Every version a release runs of an image, by its repository.
runs_image contains [image.repository, image.tag] if {
	some f in lib.objects
	f.contents.kind == "HelmRelease"
	walk(f.contents.spec.values, [_, image])
	is_string(image.repository)
	is_string(image.tag)
}

# The minor version alone, as numbers, so 1.9 comes before 1.10.
minor(v) := [to_number(m[1]), to_number(m[2])] if {
	some m in regex.find_all_string_submatch_n(`^v?(\d+)\.(\d+)(?:\.\d+)?$`, v, 1)
}

runs(limits, v) if {
	at := minor(v)
	minor(limits.oldest) <= at
	at <= minor(limits.newest)
}

deny contains msg if {
	count(lib.at(versions_file)) == 0
	msg := "scripts/versions.env was not read, so nothing was held to what it comes with"
}

deny contains msg if {
	count([by | some by, says in carried; says.runs.KUBERNETES_VERSION]) == 0
	msg := "scripts/carried-versions.json does not say which Kubernetes our Talos runs, so none was held to it. Run task order-deliveries"
}

deny contains msg if {
	some by, says in carried
	pinned := object.get(pins, by, "nothing")
	pinned != says.at
	msg := $"{by} is {pinned}, and scripts/carried-versions.json says what {says.at} comes with. Run task order-deliveries, which reads it again and pins what follows"
}

deny contains msg if {
	some by, says in carried
	some key, version in says.carries
	pinned := object.get(pins, key, "nothing")
	pinned != version
	msg := $"{key} is {pinned}, and {by}={says.at} comes with {version}. It moves with {by} and not by itself: run task order-deliveries"
}

deny contains msg if {
	some by, says in carried
	some key, limits in says.runs
	pinned := object.get(pins, key, "nothing")
	not runs(limits, pinned)
	msg := $"{key} is {pinned}, and {by}={says.at} runs {limits.oldest} to {limits.newest}. Move {by} to a version that runs it first"
}

deny contains msg if {
	count(lib.objects) == 0
	msg := "nothing Flux applies was read, so no image was held to what it was built for"
}

deny contains msg if {
	count([image | some image, says in needs; says.needs.GATEWAY_API_VERSION]) == 0
	msg := "scripts/carried-versions.json does not say which Gateway API our Traefik was built for, so its definitions were held to nothing. Run task render-image-digests -- infrastructure/controllers/traefik.yaml"
}

deny contains msg if {
	some image, says in needs
	not [image, says.at] in runs_image
	msg := $"scripts/carried-versions.json says what {image} {says.at} was built for, and no release runs that one. Run task render-image-digests with the file of the release that runs it"
}

deny contains msg if {
	some image, says in needs
	some key, oldest in says.needs
	pinned := object.get(pins, key, "nothing")
	not as_new_as(pinned, oldest)
	msg := $"{key} is {pinned}, and {image} {says.at} was built for {oldest}. Move {key} first, and {image} once that is live"
}

as_new_as(v, oldest) if {
	semver.is_valid(v)
	semver.compare(v, oldest) >= 0
}
