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
# tell the works of. It is handed on.
test_only_a_chart_that_moves_and_has_a_test_is_tried if {
	moves := [
		file(controller, "M", [chart("41", "v3")], [chart("43", "v3")]),
		file("infrastructure/controllers/t.yaml", "M", [pod("t:1")], [pod("t:2")]),
	]
	site_updates_are_run.to_try == {"traefik"} with input as tried(moves, ["traefik", "tunnel", "cert-manager"])
	site_updates_are_run.to_try == set() with input as tried(moves, ["cert-manager"])
	stays := [file(controller, "M", [chart("41", "v3")], [chart("41", "v3")])]
	site_updates_are_run.to_try == set() with input as tried(stays, ["traefik"])
}

moving := file(controller, "M", [chart("41", "v3")], [chart("43", "v4")])

test_a_chart_a_mock_up_tries_is_let_through if {
	count(site_updates_are_run.deny) == 0 with input as tried([moving, file("tests/charts/traefik.tgz", "M", null, null)], ["traefik"])
	says(site_updates_are_run.deny, "HelmRelease traefik moves") with input as tried([moving], ["cert-manager"])
}

test_what_moves_beside_a_tried_chart_is_still_refused if {
	other := file("infrastructure/controllers/t.yaml", "M", [pod("t:1")], [pod("t:2")])
	denied := site_updates_are_run.deny with input as tried([moving, other, env({"TALOS_VERSION": "v1"}, {"TALOS_VERSION": "v2"})], ["traefik", "tunnel"])
	count(denied) == 2
	says(denied, "Deployment tunnel moves")
	says(denied, "TALOS_VERSION moves")
}

test_a_chart_taken_from_a_source_of_its_own_is_still_refused if {
	source := {"kind": "OCIRepository", "metadata": {"name": "traefik"}, "spec": {"ref": {"tag": "1"}}}
	moved := json.patch(source, [{"op": "replace", "path": "/spec/ref/tag", "value": "2"}])
	says(site_updates_are_run.deny, "OCIRepository traefik moves") with input as tried([file(controller, "M", [source], [moved])], ["traefik"])
}

# The mock-up is run as the change has it, so a change to it could say that
# anything works.
test_a_change_to_what_tries_it_is_not_let_through_with_it if {
	every path in [
		".github/workflows/pr-validation.yml",
		"scripts/take-delivery.sh",
		"scripts/tasks/mock-up.sh",
		"scripts/tasks/mock-up/works/traefik.sh",
		"taskfile.yml",
	] {
		denied := site_updates_are_run.deny with input as tried([moving, file(path, "M", {}, {})], ["traefik"])
		count(denied) == 1
		says(denied, $"also changes what tries it: {path}")
	}
}

network := "modules/infrastructure/cluster/cni/cilium.yaml"

agent(image) := {"kind": "DaemonSet", "metadata": {"name": "cilium"}, "spec": {"template": {"spec": {"containers": [{"image": image}]}}}}

new_network := file(network, "M", [agent("c:1")], [agent("c:2")])

new_pin := env({"CILIUM_VERSION": "1"}, {"CILIUM_VERSION": "2"})

test_the_network_is_let_through_when_it_is_tried if {
	moves := [new_network, new_pin]
	site_updates_are_run.to_try == {"cilium"} with input as tried(moves, ["cilium"])
	count(site_updates_are_run.deny) == 0 with input as tried(moves, ["cilium"])
	site_updates_are_run.to_try == set() with input as tried(moves, ["traefik"])
	count(site_updates_are_run.deny) == 2 with input as tried(moves, ["traefik"])
}

# The mock-up moves what the file has. A pin that moves without it has been
# tried by nothing.
test_the_networks_pin_alone_is_still_refused if {
	site_updates_are_run.to_try == set() with input as tried([new_pin], ["cilium"])
	says(site_updates_are_run.deny, "CILIUM_VERSION moves") with input as tried([new_pin], ["cilium"])
	settings := file(network, "M", [agent("c:1")], [agent("c:1"), namespace])
	says(site_updates_are_run.deny, "CILIUM_VERSION moves") with input as tried([settings, new_pin], ["cilium"])
}

test_what_moves_beside_a_tried_network_is_still_refused if {
	other := file("infrastructure/controllers/t.yaml", "M", [pod("t:1")], [pod("t:2")])
	denied := site_updates_are_run.deny with input as tried([new_network, other, env({"TALOS_VERSION": "v1"}, {"TALOS_VERSION": "v2"})], ["cilium", "tunnel"])
	count(denied) == 2
	says(denied, "Deployment tunnel moves")
	says(denied, "TALOS_VERSION moves")
}

test_a_network_that_is_in_another_file_too_is_still_refused if {
	other := file("infrastructure/controllers/t.yaml", "M", [agent("c:1")], [agent("c:2")])
	says(site_updates_are_run.deny, "DaemonSet cilium moves") with input as tried([new_network, other], ["cilium"])
}

test_a_change_to_what_tries_the_network_is_not_let_through_with_it if {
	denied := site_updates_are_run.deny with input as tried([new_network, new_pin, file("scripts/tasks/mock-up/works/cilium.sh", "M", {}, {})], ["cilium"])
	count(denied) == 2
	says(denied, "CILIUM_VERSION moves to another version (1 to 2), and the change also changes what tries it")
}

new_talos := env({"TALOS_VERSION": "v1", "TALOSCTL_VERSION": "v1"}, {"TALOS_VERSION": "v2", "TALOSCTL_VERSION": "v2"})

new_images := file("modules/infrastructure/machine-image/disk-images.json", "M", {"sha256": {"v1": "a"}}, {"sha256": {"v2": "b"}})

test_talos_is_let_through_with_its_talosctl_when_it_is_tried if {
	moves := [new_talos, new_images]
	site_updates_are_run.to_try == {"talos"} with input as tried(moves, ["talos"])
	count(site_updates_are_run.deny) == 0 with input as tried(moves, ["talos"])
	site_updates_are_run.refused == set() with input as tried(moves, ["talos"])
	site_updates_are_run.to_try == set() with input as tried(moves, ["cilium"])
	count(site_updates_are_run.deny) == 2 with input as tried(moves, ["cilium"])
}

# A site would be sent to images nobody has recorded.
test_talos_without_its_disk_images_is_still_refused if {
	site_updates_are_run.to_try == set() with input as tried([new_talos], ["talos"])
	denied := site_updates_are_run.deny with input as tried([new_talos], ["talos"])
	count(denied) == 2
	says(denied, "TALOS_VERSION moves")
	says(denied, "TALOSCTL_VERSION moves")
}

test_a_talosctl_that_moves_alone_is_still_refused if {
	alone := env({"TALOS_VERSION": "v1", "TALOSCTL_VERSION": "v1"}, {"TALOS_VERSION": "v1", "TALOSCTL_VERSION": "v2"})
	site_updates_are_run.to_try == set() with input as tried([alone, new_images], ["talos"])
	says(site_updates_are_run.deny, "TALOSCTL_VERSION moves") with input as tried([alone, new_images], ["talos"])
}

test_a_change_to_what_tries_talos_is_not_let_through_with_it if {
	denied := site_updates_are_run.deny with input as tried([new_talos, new_images, file("scripts/tasks/mock-up/works/talos.sh", "M", {}, {})], ["talos"])
	count(denied) == 1
	says(denied, "TALOS_VERSION moves to another version (v1 to v2), and the change also changes what tries it")
}

# A version that reaches a site by its pin alone is tried by itself, whatever
# else is or is not moved, and refused where nothing says how to try it.
test_a_version_tried_by_its_pin_is_let_through_by_itself if {
	every pin, name in site_updates_are_run.by_pin {
		moves := [env({pin: "1", "GO_VERSION": "1"}, {pin: "2", "GO_VERSION": "1"})]
		site_updates_are_run.to_try == {name} with input as tried(moves, [name, "traefik"])
		count(site_updates_are_run.deny) == 0 with input as tried(moves, [name])
		site_updates_are_run.to_try == set() with input as tried(moves, ["traefik"])
		says(site_updates_are_run.deny, $"{pin} moves") with input as tried(moves, ["traefik"])
	}
}

test_a_version_tried_by_its_pin_lets_no_other_through if {
	moves := [env({"KUBERNETES_VERSION": "1", "FLUX_VERSION": "1"}, {"KUBERNETES_VERSION": "2", "FLUX_VERSION": "2"})]
	denied := site_updates_are_run.deny with input as tried(moves, ["kubernetes"])
	count(denied) == 1
	says(denied, "FLUX_VERSION moves")
}

test_a_change_to_what_tries_a_pin_is_not_let_through_with_it if {
	moves := [env({"KUBERNETES_VERSION": "1"}, {"KUBERNETES_VERSION": "2"}), file("scripts/tasks/mock-up/works/kubernetes.sh", "M", {}, {})]
	denied := site_updates_are_run.deny with input as tried(moves, ["kubernetes"])
	count(denied) == 1
	says(denied, "and the change also changes what tries it")
}

tried(files, names) := [{"path": "change.json", "contents": {"weakening": {"files": files, "proof_reasons": {}, "tried": names}}}]

test_every_tool_no_check_uses_is_refused_when_it_moves if {
	every name, first in site_updates_are_run.used_first_by {
		denied := site_updates_are_run.deny with input as change([env({name: "1.0", "GO_VERSION": "1"}, {name: "1.1", "GO_VERSION": "1"})])
		count(denied) == 1
		says(denied, $"{name} moves to another version (1.0 to 1.1), and no check of a pull request uses it. {first} would be the first")
	}
}

lock := "management/cluster/.terraform.lock.hcl"

locked(version, hash) := {"provider": {"registry.opentofu.org/tailscale/tailscale": [{"version": version, "hashes": [hash]}]}}

test_a_provider_that_moves_is_refused if {
	denied := site_updates_are_run.deny with input as change([file(lock, "M", locked("0.29.2", "h1:a"), locked("0.30.0", "h1:b"))])
	count(denied) == 1
	says(denied, "The provider tailscale/tailscale moves to another version (0.29.2 to 0.30.0)")
}

test_a_provider_that_stays_or_is_new_or_goes_is_no_update if {
	count(site_updates_are_run.deny) == 0 with input as change([file(lock, "M", locked("0.29.2", "h1:a"), locked("0.29.2", "h1:b"))])
	count(site_updates_are_run.deny) == 0 with input as change([file(lock, "A", null, locked("0.29.2", "h1:a"))])
	count(site_updates_are_run.deny) == 0 with input as change([file(lock, "M", locked("0.29.2", "h1:a"), {})])
}

test_a_provider_lock_that_cannot_be_read_is_refused if {
	says(site_updates_are_run.deny, $"{lock} after this change could not be read") with input as change([file(lock, "M", locked("0.29.2", "h1:a"), null)])
}

wrapper := ".github/workflows/download-artifact/action.yml"

step(uses) := {"runs": {"steps": [{"name": "it", "uses": uses}]}}

test_an_action_only_main_uses_is_refused_when_it_moves if {
	denied := site_updates_are_run.deny with input as change([file(wrapper, "M", step("actions/download-artifact@aaa"), step("actions/download-artifact@bbb"))])
	count(denied) == 1
	says(denied, "The action actions/download-artifact moves to another version (aaa to bbb)")
}

test_an_action_a_check_uses_moves_freely if {
	every action in site_updates_are_run.actions_checks_use {
		count(site_updates_are_run.deny) == 0 with input as change([file(wrapper, "M", step($"{action}/part@aaa"), step($"{action}/part@bbb"))])
	}
}

test_an_action_that_is_new_or_our_own_is_no_update if {
	count(site_updates_are_run.deny) == 0 with input as change([file(wrapper, "M", step("$/.github/workflows/mobilize"), step("actions/download-artifact@bbb"))])
	count(site_updates_are_run.deny) == 0 with input as change([file(wrapper, "M", step("$/.github/workflows/a"), step("$/.github/workflows/b"))])
}

# The list of every action allowed held commits of its own, and was passed by.
test_an_action_that_moves_in_any_action_of_ours_is_read if {
	list := ".github/actions/allowed-actions/action.yml"
	says(site_updates_are_run.deny, "The action actions/download-artifact moves to another version (aaa to bbb)") with input as change([file(list, "M", step("actions/download-artifact@aaa"), step("actions/download-artifact@bbb"))])
}

test_a_workflow_that_cannot_be_read_is_refused if {
	says(site_updates_are_run.deny, $"{wrapper} after this change could not be read") with input as change([file(wrapper, "M", step("a/b@aaa"), null)])
}

# --- What is refused, by what Renovate moves it as -------------------------

# It is asked for as the refusals are made, so a refusal of an update with
# nothing named would leave that one where it holds up the rest.
test_each_refused_update_is_named_as_renovate_moves_it if {
	image := "infrastructure/controllers/t.yaml"
	moves := [
		moving,
		file(image, "M", [pod("t:1")], [pod("t:2")]),
		env({"TALOS_VERSION": "v1", "AGE_VERSION": "1", "NEW_VERSION": "1", "GO_VERSION": "1"}, {"TALOS_VERSION": "v2", "AGE_VERSION": "2", "NEW_VERSION": "2", "GO_VERSION": "2"}),
		file(lock, "M", locked("0.29.2", "h1:a"), locked("0.30.0", "h1:b")),
		file(wrapper, "M", step("actions/download-artifact@aaa"), step("actions/download-artifact@bbb")),
	]
	site_updates_are_run.refused == {"TALOS_VERSION", "AGE_VERSION", "NEW_VERSION", "tailscale/tailscale", controller, image, wrapper} with input as change(moves)
}

test_a_tried_chart_is_refused_only_beside_what_tries_it if {
	site_updates_are_run.refused == set() with input as tried([moving], ["traefik"])
	site_updates_are_run.refused == {controller} with input as tried([moving, file("taskfile.yml", "M", {}, {})], ["traefik"])
}

test_nothing_is_named_when_nothing_is_refused if {
	site_updates_are_run.refused == set() with input as change([env({"GO_VERSION": "1"}, {"GO_VERSION": "2"}), file(controller, "M", [chart("41", "v3")], [chart("41", "v3")])])
}
