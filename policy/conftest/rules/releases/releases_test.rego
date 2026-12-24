package rules.releases_test

import data.rules.releases
import rego.v1

digest := concat("", ["sha256:", concat("", ["a" | some _ in numbers.range(1, 64)])])

source(r) := [
	{"path": "clusters/x.yaml", "contents": {"kind": "ConfigMap", "metadata": {"name": "other"}}},
	{"path": "clusters/x.yaml", "contents": {"kind": "OCIRepository", "metadata": {"name": "thing"}, "spec": {"ref": r}}},
]

says(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_tag_and_a_digest_pass if {
	count(releases.deny) == 0 with input as source({"tag": "1.0.0-1", "digest": digest})
}

test_a_tag_alone_is_not_pinned if {
	count(releases.deny) == 1 with input as source({"tag": "1.0.0-1"})
	says(releases.deny, "is not pinned by digest") with input as source({"tag": "1.0.0-1"})
}

test_a_digest_alone_has_no_tag if {
	count(releases.deny) == 1 with input as source({"digest": digest})
	says(releases.deny, "has no tag") with input as source({"digest": digest})
}

test_a_digest_cut_short_is_not_pinned if {
	says(releases.deny, "is not pinned by digest") with input as source({"tag": "1.0.0-1", "digest": "sha256:abc"})
}

test_nothing_pinned_is_both if {
	count(releases.deny) == 2 with input as source({"semver": "*"})
}

test_flux_own_definitions_are_not_a_release if {
	count(releases.deny) == 0 with input as [{"path": "infrastructure/flux-system/gotk-components.yaml", "contents": {"kind": "OCIRepository", "metadata": {"name": "x"}}}]
}

test_reading_nothing_through_objects_is_refused if {
	some msg in releases.deny with input as []
	msg == "nothing Flux applies was read, so no release was checked for its digest"
}

chart(ref, url) := [
	{"path": "clusters/x.yaml", "contents": {"kind": "OCIRepository", "metadata": {"name": "driver", "namespace": "sources"}, "spec": {"url": url, "ref": {"tag": "1.0.0", "digest": digest}}}},
	{"path": "clusters/x.yaml", "contents": {"kind": "HelmRelease", "metadata": {"name": "thing"}, "spec": {"chartRef": ref}}},
]

taken := {"kind": "OCIRepository", "name": "driver", "namespace": "sources"}

test_a_source_named_for_its_chart_passes if {
	count(releases.deny) == 0 with input as chart(taken, "oci://registry.example/charts/driver")
}

test_a_source_of_another_chart_is_refused if {
	says(releases.deny, "address ending in it") with input as chart(taken, "oci://registry.example/charts/other-driver")
}

test_a_chart_from_no_source_is_refused if {
	every wrong in [{"name": "gone"}, {"namespace": "elsewhere"}, {"kind": "HelmChart"}] {
		says(releases.deny, "address ending in it") with input as chart(object.union(taken, wrong), "oci://registry.example/charts/driver")
	}
}

test_a_chart_with_no_namespace_for_its_source_is_refused if {
	says(releases.deny, "address ending in it") with input as chart(object.remove(taken, ["namespace"]), "oci://registry.example/charts/driver")
}
