package lib_test

import data.lib
import rego.v1

# What the rules read lib's selectors for is tested with each rule; these
# are the forms of a file no rule's tests happen to hand it.

test_a_yaml_file_is_yaml_whichever_way_its_name_is_spelt if {
	lib.is_yml("a/b.yml")
	lib.is_yml("a/b.yaml")
	not lib.is_yml("a/b.json")
}

test_triggers_are_read_in_every_form_github_takes if {
	lib.triggers({"on": "push"}) == {"push"}
	lib.triggers({"on": ["push", "pull_request"]}) == {"push", "pull_request"}
	lib.triggers({"true": {"schedule": []}}) == {"schedule"}
	lib.triggers({}) == set()
}

test_a_condition_keeps_a_job_from_the_events_it_names_away if {
	lib.kept_from("github.event_name == 'push'", "pull_request")
	lib.kept_from("github.event_name != 'pull_request'", "pull_request")
	not lib.kept_from("", "pull_request")
	not lib.kept_from("github.event_name == 'pull_request'", "pull_request")
	not lib.kept_from("github.event_name != 'push'", "pull_request")
	not lib.kept_from("github.event_name == 'push' || github.event_name == 'pull_request'", "pull_request")
	not lib.kept_from("github.event.pull_request.head.repo.full_name == github.repository", "pull_request")
	not lib.kept_from("inputs.run_it == 'yes'", "pull_request")
}

test_an_actions_steps_are_read_with_their_environment if {
	action := {"path": ".github/actions/a/action.yml", "contents": {"env": {"A": "1"}, "runs": {"using": "composite", "steps": [{"run": "x", "env": {"B": "2"}}]}}}
	some [file, where, step, envs] in lib.steps_with_env with input as [action]
	file == ".github/actions/a/action.yml"
	where == ""
	step.run == "x"
	envs == [{"A": "1"}, {"B": "2"}]
}

test_a_plans_scope_is_the_directory_the_harness_wrote_it_under if {
	lib.plan_scope("/tmp/x/site/site0-cluster.plan.json") == "site"
	lib.plan_scope("/tmp/x/estate/estate.plan.json") == "estate"
	not lib.plan_scope("/tmp/x/elsewhere/a.plan.json")
	not lib.plan_scope("a.plan.json")
}

test_a_fact_is_known_by_its_name_and_found_nowhere_else if {
	read := lib.facts with input as [
		{"path": "config/facts/a-fact.json", "contents": {"key": "value"}},
		{"path": "config/facts/deeper/b.json", "contents": {}},
		{"path": "config/c.json", "contents": {}},
		{"path": "config/facts/notes.yaml", "contents": {}},
	]
	read == {"a-fact": {"key": "value"}}
}

test_a_plans_module_calls_and_variables_are_read_from_its_root if {
	plan := {"path": "/tmp/x/site/a.plan.json", "contents": {
		"configuration": {"root_module": {
			"module_calls": {"m": {"source": "../tree/parts/m"}},
			"variables": {"tree": {"default": ""}, "unset": {}},
		}},
		"variables": {"tree": {"value": "../tree"}},
	}}
	calls := lib.plan_module_calls with input as [plan, {"path": "a.yaml", "contents": {"kind": "x"}}]
	calls == {["/tmp/x/site/a.plan.json", "m", {"source": "../tree/parts/m"}]}
	vars := lib.plan_variables with input as [plan]
	vars == {
		["/tmp/x/site/a.plan.json", "tree", {"default": ""}, "../tree"],
		["/tmp/x/site/a.plan.json", "unset", {}, null],
	}
}

test_a_plans_outputs_are_read_from_its_root if {
	plan := {"path": "/tmp/x/estate/whole.plan.json", "contents": {"configuration": {"root_module": {"outputs": {"o": {"expression": {"references": ["module.m.use"]}}}}}}}
	outputs := lib.plan_outputs with input as [plan, {"path": "a.yaml", "contents": {"kind": "x"}}]
	outputs == {["/tmp/x/estate/whole.plan.json", "o", {"expression": {"references": ["module.m.use"]}}]}
}

test_what_flux_applies_is_read_as_the_harness_renders_it if {
	layer := {"path": "/tmp/x/layer-0-0.json", "contents": {"layer": {"name": "l", "path": "d"}, "documents": [{"kind": "ConfigMap"}]}}
	lib.rendered_layers == {["/tmp/x/layer-0-0.json", {"name": "l", "path": "d"}, [{"kind": "ConfigMap"}]]} with input as [layer, {"path": "a.yaml", "contents": {"kind": "x"}}]
}

test_a_pinned_plan_is_read_apart_from_the_plans_a_change_makes if {
	resources := {"planned_values": {"root_module": {"resources": [{"address": "a.b", "type": "a", "values": {}}]}}}
	made := {"path": "/tmp/x/site/site0-platform.plan.json", "contents": resources}
	pinned := {"path": "/tmp/x/pinned/site0-platform.plan.json", "contents": {"pinned_plan": object.union(resources, {"configuration": {"root_module": {"outputs": {"o": {}}}}})}}
	count(lib.plan) == 1 with input as [made, pinned]
	{p | some [p, _] in lib.pinned_plan} == {"/tmp/x/pinned/site0-platform.plan.json"} with input as [made, pinned]
	count(lib.plan_outputs) == 0 with input as [pinned]
}

test_a_runner_is_read_as_it_is_written if {
	lib.hosted_runner("ubuntu-24.04")
	not lib.hosted_runner("self-hosted")
	lib.runner_labels("ubuntu-latest") == ["ubuntu-latest"]
	lib.runner_labels(["a", 3]) == ["a", ""]
	lib.runner_labels({"group": "g"}) == []
}

test_an_outside_action_is_named_by_its_repository if {
	sha := "0123456789012345678901234567890123456789"
	refs := [$"actions/fetch@{sha}", $"github/scan/start@{sha}", $"someone/builds@{sha}", "$/.github/workflows/shared", "alone@v1"]
	workflow := {"path": ".github/workflows/w.yml", "contents": {"jobs": {"a": {"steps": [{"uses": r} | some r in refs]}}}}
	composite := {"path": ".github/workflows/shared/action.yml", "contents": {"runs": {"using": "composite", "steps": [{"uses": $"else/where@{sha}"}]}}}
	lib.outside_actions == {"actions/fetch", "github/scan/start", "someone/builds", "else/where"} with input as [workflow, composite]
}

test_what_the_allowed_actions_probe_names_is_not_a_use if {
	sha := "0123456789012345678901234567890123456789"
	workflow := {"path": ".github/workflows/w.yml", "contents": {"jobs": {
		"real": {"steps": [{"uses": $"actions/fetch@{sha}"}]},
		"probe": {"steps": [{"uses": "$/.github/workflows/every"}]},
	}}}
	every_action := {"path": ".github/workflows/every/action.yml", "contents": {"runs": {"using": "composite", "steps": [{"uses": $"else/where@{sha}"}]}}}
	suppliers := {"path": "scripts/approved-suppliers.yml", "contents": {"actions_probe": "w.yml/probe"}}
	lib.actions_probe == [".github/workflows/w.yml", "probe"] with input as [workflow, suppliers]
	lib.actions_probe_list == ".github/workflows/every" with input as [workflow, suppliers]
	lib.outside_actions == {"actions/fetch"} with input as [workflow, every_action, suppliers]
	lib.outside_actions == {"actions/fetch", "else/where"} with input as [workflow, every_action]
}

test_what_a_probe_with_another_step_names_is_a_use if {
	sha := "0123456789012345678901234567890123456789"
	workflow := {"path": ".github/workflows/w.yml", "contents": {"jobs": {"probe": {"steps": [{"uses": "$/.github/workflows/every"}, {"uses": $"actions/fetch@{sha}"}]}}}}
	every_action := {"path": ".github/workflows/every/action.yml", "contents": {"runs": {"using": "composite", "steps": [{"uses": $"else/where@{sha}"}]}}}
	suppliers := {"path": "scripts/approved-suppliers.yml", "contents": {"actions_probe": "w.yml/probe"}}
	lib.outside_actions == {"actions/fetch", "else/where"} with input as [workflow, every_action, suppliers]
}

test_a_probe_written_in_another_form_is_no_probe if {
	lib.actions_probe == [] with input as [{"path": "scripts/approved-suppliers.yml", "contents": {"actions_probe": "w.yml"}}]
	lib.actions_probe == [] with input as [{"path": "scripts/approved-suppliers.yml", "contents": {"actions_probe": ["w.yml/probe"]}}]
	lib.actions_probe == [] with input as []
}

test_an_action_written_in_another_form_is_named_as_written if {
	workflow := {"path": ".github/workflows/w.yml", "contents": {"jobs": {"a": {"steps": [{"uses": "./.github/workflows/local"}, {"uses": "docker://example.test/image:1"}]}}}}
	lib.outside_actions == {"./.github/workflows/local", "docker://example.test/image:1"} with input as [workflow]
}

test_what_the_pinned_actions_run_is_read_from_what_was_fetched if {
	fetched := {"path": "/tmp/offline/pinned-actions.json", "contents": {"pinned_actions": {"owner/action@abc": ["owner/other@def"]}}}
	lib.what_pinned_actions_run == {"owner/action@abc": ["owner/other@def"]} with input as [fetched, {"path": "plan.json", "contents": {"planned_values": {}}}]
}

test_nothing_fetched_is_nothing_pinned if {
	lib.what_pinned_actions_run == {} with input as [{"path": "plan.json", "contents": {"planned_values": {}}}]
}

test_a_change_handed_in_is_read_by_what_it_is if {
	handed := {"path": "/tmp/gate/change.json", "contents": {"weakening": {"files": [{"path": "a_test.go"}], "proof_reasons": {}}}}
	lib.weakening == {"files": [{"path": "a_test.go"}], "proof_reasons": {}} with input as [handed, {"path": "plan.json", "contents": {"planned_values": {}}}]
}

test_no_change_handed_in_is_a_change_of_nothing if {
	lib.weakening == {"files": [], "proof_reasons": {}} with input as [{"path": "plan.json", "contents": {"planned_values": {}}}]
}

test_a_plans_changes_are_read_from_a_plan_made_against_a_state if {
	change := {"address": "a.b", "type": "t", "mode": "managed", "change": {"actions": ["update"]}}
	plan := {"path": "site.plan.json", "contents": {"resource_changes": [change]}}
	none := {"path": "empty.plan.json", "contents": {"resource_changes": []}}
	other := {"path": "a.yaml", "contents": {"kind": "x"}}
	changes := lib.plan_changes with input as [plan, none, other]
	changes == {["site.plan.json", change]}
	plans := lib.change_plans with input as [plan, none, other]
	plans == {"site.plan.json", "empty.plan.json"}
}

said_to_run(before, after) := {"path": "a.plan.json", "contents": {"resource_changes": [{
	"type": "kubernetes_config_map", "name": "machine_image",
	"change": {"before": before, "after": after},
}]}}

test_a_plan_says_which_kubernetes_a_site_runs if {
	old := {"data": {"kubernetes_version": "1.37.1"}}
	new := {"data": {"kubernetes_version": "1.37.4"}}
	lib.site_kubernetes == {["1.37.1", "1.37.4"]} with input as [said_to_run(old, new)]
	lib.site_kubernetes == {[null, "1.37.4"]} with input as [said_to_run(null, new)]
	lib.site_kubernetes == set() with input as [said_to_run({"data": {}}, {"data": {}})]
}

test_a_steps_command_is_its_run_or_the_run_it_hands_one_of_our_actions if {
	lib.command({"run": "x"}) == "x"
	lib.command({"uses": "$/.github/workflows/masked", "with": {"run": "y"}}) == "y"
	lib.command({"uses": "./.github/actions/a", "with": {"run": "z"}}) == "z"
	lib.command({"uses": "actions/checkout@0", "with": {"run": "w"}}) == ""
	lib.command({"uses": "$/.github/workflows/masked"}) == ""
}

test_what_flux_applies_is_picked_by_the_list_the_harness_hands_in if {
	applied := {"path": "/tmp/x/flux-applied.json", "contents": {"flux_applied": ["a/b.yaml"]}}
	kept := {"path": "a/b.yaml", "contents": {"kind": "x"}}
	other := {"path": "a/c.yaml", "contents": {"kind": "x"}}
	lib.flux == {kept} with input as [applied, kept, other]
}

test_nothing_handed_in_is_nothing_flux_applies if {
	count(lib.flux) == 0 with input as [{"path": "a/b.yaml", "contents": {"kind": "x"}}]
}

test_site_line_moves_is_only_what_was_said if {
	said := {"path": "line.json", "contents": {"site_line": {"moves": false}}}
	lib.site_line_moves == {false} with input as [said, {"path": "a.json", "contents": {"site_line": {"moves": "no"}}}]
	count(lib.site_line_moves) == 0 with input as [{"path": "plan.json", "contents": {"resource_changes": []}}]
}

test_a_release_says_its_chart_either_way if {
	lib.chart_of({"contents": {"spec": {"chart": {"spec": {"chart": "thing"}}}}}) == "thing"
	lib.chart_of({"contents": {"spec": {"chartRef": {"kind": "OCIRepository", "name": "thing"}}}}) == "thing"
	not lib.chart_of({"contents": {"spec": {}}})
}

rendered(kind, spec) := {"path": "l.json", "contents": {"layer": {"path": "apps"}, "documents": [{"kind": kind, "metadata": {"name": "x"}, "spec": spec}]}}

test_a_pod_is_found_wherever_its_object_keeps_it if {
	pod := {"metadata": {"labels": {"a": "b"}}, "spec": {"containers": [{"name": "c"}]}}
	{template | some ["apps", _, template] in lib.pods} == {pod} with input as [rendered("Deployment", {"template": pod})]
	{template | some ["apps", _, template] in lib.pods} == {pod} with input as [rendered("CronJob", {"jobTemplate": {"spec": {"template": pod}}})]
	{doc | some ["apps", doc, doc] in lib.pods} == {{"kind": "Pod", "metadata": {"name": "x"}, "spec": pod.spec}} with input as [rendered("Pod", pod.spec)]
	lib.pods == set() with input as [rendered("Service", {"ports": []})]
	lib.pods == set() with input as [rendered("HelmRelease", {"values": {"template": pod}})]
}

test_yaml_files_are_every_mapping_in_a_yaml_file if {
	files := [{"path": "a.yml", "contents": {"a": 1}}, {"path": "b.yaml", "contents": {}}, {"path": "c.json", "contents": {}}, {"path": "d.yml", "contents": ["x"]}]
	{f.path | some f in lib.yaml_files} == {"a.yml", "b.yaml"} with input as files
}
