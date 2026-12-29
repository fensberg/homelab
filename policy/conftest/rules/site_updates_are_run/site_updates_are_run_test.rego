package rules.site_updates_are_run_test

import data.rules.site_updates_are_run
import rego.v1

# A change, as judge.sh hands it over: each file it touches, before and after.
change(files) := [{"path": "change.json", "contents": {"weakening": {"files": files, "proof_reasons": {}}}}]

file(path, status, before, after) := {"path": path, "status": status, "before": before, "after": after}

env(before, after) := file("scripts/versions.env", "M", before, after)

namespace := {"kind": "Namespace", "metadata": {"name": "traefik"}}

chart(version, tag) := {
	"kind": "HelmRelease",
	"metadata": {"name": "traefik"},
	"spec": {
		"chart": {"spec": {"chart": "traefik", "version": version}},
		"values": {"image": {"tag": tag}},
	},
}

controller := "infrastructure/controllers/traefik.yaml"

says(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_handed_the_repository_it_says_nothing if {
	count(site_updates_are_run.deny) == 0 with input as [{"path": controller, "contents": chart("41", "v3")}]
}

test_a_change_to_anything_else_says_nothing if {
	count(site_updates_are_run.deny) == 0 with input as change([file("docs/x.md", "M", null, null), file("a.yaml", "M", {"image": "a:1"}, {"image": "a:2"})])
}

test_every_version_a_site_runs_is_refused_when_it_moves if {
	every name, kind in site_updates_are_run.on_a_site {
		denied := site_updates_are_run.deny with input as change([env({name: "1.0", "GO_VERSION": "1"}, {name: "1.1", "GO_VERSION": "1"})])
		count(denied) == 1
		says(denied, $"{name} moves to another version (1.0 to 1.1), and no check has run {kind}")
	}
}

test_a_tool_moves_freely if {
	count(site_updates_are_run.deny) == 0 with input as change([env({"GO_VERSION": "1.27.4", "TALOS_VERSION": "v1"}, {"GO_VERSION": "1.27.5", "TALOS_VERSION": "v1"})])
}

test_a_version_in_neither_list_is_refused if {
	says(site_updates_are_run.deny, "moves NEW_VERSION, and nothing says whether a site runs it") with input as change([env({"NEW_VERSION": "1"}, {"NEW_VERSION": "2"})])
	says(site_updates_are_run.deny, "moves NEW_VERSION, and nothing says whether a site runs it") with input as change([env({}, {"NEW_VERSION": "1"})])
}

test_a_chart_that_moves_is_refused_though_a_namespace_comes_first if {
	denied := site_updates_are_run.deny with input as change([file(controller, "M", [namespace, chart("41", "v3")], [namespace, chart("43", "v3")])])
	says(denied, "HelmRelease traefik moves to another version (spec.chart.spec.version), and no check has run a chart")
}

test_an_image_moved_without_its_chart_is_refused if {
	says(site_updates_are_run.deny, "(spec.values.image.tag)") with input as change([file(controller, "M", [chart("41", "v3")], [chart("41", "v4")])])
}

pod(image) := {"kind": "Deployment", "metadata": {"name": "tunnel"}, "spec": {"template": {"spec": {"containers": [{"image": image}]}}}}

test_a_pods_image_is_refused_as_an_image if {
	denied := site_updates_are_run.deny with input as change([file("infrastructure/controllers/t.yaml", "M", [pod("t:1")], [pod("t:2")])])
	says(denied, "Deployment tunnel moves to another version (spec.template.spec.containers.0.image), and no check has run an image")
}

test_a_chart_moved_to_another_file_at_another_version_is_refused if {
	from := file(controller, "D", [chart("41", "v3")], null)
	to := file("clusters/site0/traefik.yaml", "A", null, [chart("43", "v3")])
	count(site_updates_are_run.deny) == 1 with input as change([from, to])
}

test_a_setting_changed_moves_nothing if {
	after := json.patch(chart("41", "v3"), [{"op": "add", "path": "/spec/values/replicas", "value": 2}])
	count(site_updates_are_run.deny) == 0 with input as change([file(controller, "M", [chart("41", "v3")], [after])])
}

test_something_new_or_gone_is_no_update if {
	count(site_updates_are_run.deny) == 0 with input as change([file(controller, "A", null, [chart("41", "v3")])])
	count(site_updates_are_run.deny) == 0 with input as change([file(controller, "D", [chart("41", "v3")], null)])
}

test_a_file_that_cannot_be_read_is_refused if {
	says(site_updates_are_run.deny, $"{controller} after this change could not be read") with input as change([file(controller, "M", [chart("41", "v3")], null)])
	says(site_updates_are_run.deny, "scripts/versions.env before this change could not be read") with input as change([env(null, {"GO_VERSION": "1"})])
}

test_a_kind_a_check_runs_is_let_through_and_no_other if {
	both := change([
		file(controller, "M", [chart("41", "v3")], [chart("43", "v3")]),
		env({"TALOS_VERSION": "v1"}, {"TALOS_VERSION": "v2"}),
	])
	denied := site_updates_are_run.deny with input as both with site_updates_are_run.run_by as {"a chart": "test / updates"}
	count(denied) == 1
	says(denied, "TALOS_VERSION")
}

test_an_image_in_a_charts_values_is_refused if {
	values := "modules/infrastructure/cluster/cloud-controllers/machines-values.yaml"
	denied := site_updates_are_run.deny with input as change([file(values, "M", [{"image": {"tag": "v1"}}], [{"image": {"tag": "v2"}}])])
	says(denied, $"values {values} moves to another version (image.tag), and no check has run an image")
}

# What a mock-up can try is a chart that moves and that something says how to
# tell the works of. It is handed on, and is refused all the same until the
# merge gate asks for the mock-up.
test_only_a_chart_that_moves_and_has_a_test_is_tried if {
	moves := [
		file(controller, "M", [chart("41", "v3")], [chart("43", "v3")]),
		file("infrastructure/controllers/t.yaml", "M", [pod("t:1")], [pod("t:2")]),
	]
	site_updates_are_run.to_try == {"traefik"} with input as tried(moves, ["traefik", "tunnel", "cert-manager"])
	site_updates_are_run.to_try == set() with input as tried(moves, ["cert-manager"])
	stays := [file(controller, "M", [chart("41", "v3")], [chart("41", "v3")])]
	site_updates_are_run.to_try == set() with input as tried(stays, ["traefik"])
	says(site_updates_are_run.deny, "HelmRelease traefik moves") with input as tried(moves, ["traefik"])
}

tried(files, names) := [{"path": "change.json", "contents": {"weakening": {"files": files, "proof_reasons": {}, "tried": names}}}]
