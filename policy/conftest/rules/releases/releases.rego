# Every release a site runs is pinned by digest.
#
# A release is published under a tag, and a tag in a registry is a pointer
# anyone who can push may move. Pinned by tag alone, the bytes a site runs
# could change with no pull request, no review and nothing in git recording
# it - which is the property a site's block exists to give it. So every
# OCIRepository names a digest, and the tag beside it is for the people
# reading the diff.
#
# Found by what it is, so a source added anywhere Flux reads is held to it
# without this rule being told. Flux's own CRDs are vendored verbatim and
# describe the kind rather than being one.
#
# A chart is taken the same way, and its source is named for the chart it
# holds: a release then says which chart it installs, and a rule about the
# runners or the storage driver finds them by it (lib.chart_of).
package rules.releases

import data.lib
import rego.v1

digest := `^sha256:[0-9a-f]{64}$`

sources contains f if {
	some f in lib.objects
	f.contents.kind == "OCIRepository"
	not endswith(f.path, "gotk-components.yaml")
}

ref(f) := object.get(object.get(f.contents, "spec", {}), "ref", {})

deny contains msg if {
	count(lib.objects) == 0
	msg := "nothing Flux applies was read, so no release was checked for its digest"
}

deny contains msg if {
	some f in sources
	given := object.get(ref(f), "digest", "")
	not regex.match(digest, given)
	msg := $"{f.path}: the release \"{f.contents.metadata.name}\" is not pinned by digest (ref.digest is \"{given}\"). A tag can be moved in the registry without a pull request, so the site would run whatever it points at today. Pin the digest the fabricator reported for this release."
}

deny contains msg if {
	some f in sources
	object.get(ref(f), "tag", "") == ""
	msg := $"{f.path}: the release \"{f.contents.metadata.name}\" has no tag, so a diff moving its digest says nothing a person can read. Name the version beside the digest."
}

deny contains msg if {
	some f in lib.objects
	f.contents.kind == "HelmRelease"
	chart := f.contents.spec.chartRef
	not holds_its_chart(chart)
	msg := $"{f.path}: the release \"{f.contents.metadata.name}\" takes its chart from \"{chart.name}\", and no OCIRepository of that name and namespace has an address ending in it. Name the source for the chart it holds, which is how every other rule knows what the release installs, and write its namespace."
}

holds_its_chart(chart) if {
	chart.kind == "OCIRepository"
	some f in sources
	f.contents.metadata.name == chart.name
	f.contents.metadata.namespace == chart.namespace
	endswith(f.contents.spec.url, $"/{chart.name}")
}
