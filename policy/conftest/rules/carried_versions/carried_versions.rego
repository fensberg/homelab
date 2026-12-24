# What goes together is pinned together: a version that comes with another is
# the one that comes with it, and Kubernetes is one our Talos runs.
#
# Talos is released with one etcd and runs a range of Kubernetes, which it
# writes in its own source. A Kubernetes outside it is one whose machines do
# not come up. kubectl has one kustomize inside it, and the Gateway API's
# definitions are of the one version their chart was made from. The order
# reads all of it from whoever publishes it, into scripts/carried-versions.json,
# and pins what follows; this refuses a pin moved without it.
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
