package rules.allowed_actions_probe_test

import data.rules.allowed_actions_probe
import rego.v1

sha := "0123456789012345678901234567890123456789"

suppliers := {"path": "scripts/approved-suppliers.yml", "contents": {
	"actions_probe": "converge.yml/probe",
	"actions": [
		{"action": "actions/fetch"},
		{"action": "github/scan", "paths": ["start", "finish"]},
	],
}}

never := "github.run_attempt == '0'"

probe_steps := [
	{"name": "fetch", "uses": "$/.github/workflows/fetch", "if": never},
	{"name": "scan", "uses": "$/.github/workflows/scan", "if": never},
]

# The actions of ours that hold the commits.
holding(name, steps) := {"path": $".github/workflows/{name}/action.yml", "contents": {"runs": {"using": "composite", "steps": steps}}}

holders := [
	holding("fetch", [{"run": "echo"}, {"uses": "$/.github/workflows/scan"}, {"uses": $"actions/fetch@{sha}"}]),
	holding("scan", [{"uses": $"github/scan/start@{sha}"}, {"uses": $"github/scan/finish@{sha}"}]),
	holding("other", [{"uses": $"someone/else@{sha}"}]),
]

started := {"push": {"paths": ["scripts/approved-suppliers.yml"]}}

workflow(probe) := {"path": ".github/workflows/converge.yml", "contents": {"on": started, "jobs": {
	"converge": {"environment": "estate", "steps": [{"run": "converge"}]},
	"probe": probe,
}}}

good_probe := {"needs": "converge", "steps": [{"name": "Every allowed action", "uses": "$/.github/workflows/every"}]}

every_action(steps) := {"path": ".github/workflows/every/action.yml", "contents": {"runs": {"using": "composite", "steps": steps}}}

good_list := every_action(probe_steps)

beside_ours(files) := array.concat(files, holders)

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_probe_of_every_allowed_action_that_runs_nothing_passes if {
	count(allowed_actions_probe.deny) == 0 with input as beside_ours([suppliers, workflow(good_probe), good_list])
	count(allowed_actions_probe.deny) == 0 with input as beside_ours([suppliers, workflow(object.union(good_probe, {"needs": ["converge"]})), good_list])
}

test_an_environment_written_with_its_name_is_read if {
	named := {"path": ".github/workflows/converge.yml", "contents": {"on": started, "jobs": {
		"converge": {"environment": {"name": "estate"}, "steps": [{"run": "converge"}]},
		"probe": good_probe,
	}}}
	count(allowed_actions_probe.deny) == 0 with input as beside_ours([suppliers, named, good_list])
}

test_no_probe_is_refused if {
	denies(allowed_actions_probe.deny, "no job proves the allowed-actions setting") with input as [suppliers]
	denies(allowed_actions_probe.deny, "no job proves") with input as [object.union(suppliers, {"contents": {"actions_probe": "converge.yml/other"}}), workflow(good_probe)]
}

test_a_converge_the_list_does_not_start_is_refused if {
	elsewhere := json.patch(workflow(good_probe), [{"op": "replace", "path": "/contents/on", "value": {"push": {"paths": ["management/estate/**"]}}}])
	as_yaml := json.patch(workflow(good_probe), [{"op": "move", "from": "/contents/on", "path": "/contents/true"}])
	count(allowed_actions_probe.deny) == 0 with input as beside_ours([suppliers, as_yaml, good_list])
	denies(allowed_actions_probe.deny, "does not start on a push that changes scripts/approved-suppliers.yml") with input as [suppliers, elsewhere]
}

test_reading_no_workflow_is_refused if {
	denies(allowed_actions_probe.deny, "found no workflows") with input as [suppliers]
}

test_an_allowed_action_the_probe_misses_is_refused if {
	denies(allowed_actions_probe.deny, "does not reference github/scan/finish") with input as beside_ours([suppliers, workflow(good_probe), every_action(array.slice(probe_steps, 0, 1))])
}

test_a_probe_that_names_an_action_in_the_workflow_is_refused if {
	list_step := good_probe.steps[0]
	every steps in [
		probe_steps,
		[probe_steps[0]],
		array.concat([list_step], [probe_steps[0]]),
		[object.union(list_step, {"if": never})],
		[{"name": "Say", "run": "echo"}],
	] {
		denies(allowed_actions_probe.deny, "stops the converge that would allow it") with input as beside_ours([suppliers, workflow({"needs": "converge", "steps": steps}), good_list])
	}
	denies(allowed_actions_probe.deny, "stops the converge that would allow it") with input as beside_ours([suppliers, workflow({"needs": "converge"}), good_list])
}

test_a_list_that_cannot_be_read_is_refused if {
	denies(allowed_actions_probe.deny, "uses was not read") with input as [suppliers, workflow(good_probe)]
}

test_an_action_the_setting_does_not_allow_is_refused if {
	extra := array.concat(probe_steps, [{"name": "x", "uses": "$/.github/workflows/other", "if": never}])
	denies(allowed_actions_probe.deny, "references someone/else, which the setting does not allow") with input as beside_ours([suppliers, workflow(good_probe), every_action(extra)])
}

test_a_step_that_does_not_go_through_one_of_ours_is_refused if {
	every uses in ["actions/fetch@v4", $"actions/fetch@{sha}", "$/.github/workflows/gone"] {
		itself := array.concat(probe_steps, [{"name": "x", "uses": uses, "if": never}])
		denies(allowed_actions_probe.deny, "step 2 does not reach an action through one of ours") with input as beside_ours([suppliers, workflow(good_probe), every_action(itself)])
	}
	ran := array.concat(probe_steps, [{"run": "echo", "if": never}])
	denies(allowed_actions_probe.deny, "step 2 does not reach an action through one of ours") with input as beside_ours([suppliers, workflow(good_probe), every_action(ran)])
}

test_a_step_that_runs_or_is_given_something_is_refused if {
	given := array.concat(probe_steps, [{"name": "w", "uses": "$/.github/workflows/fetch", "if": never, "with": {"a": 1}}])
	denies(allowed_actions_probe.deny, "step 2 has with") with input as beside_ours([suppliers, workflow(good_probe), every_action(given)])
}

test_a_step_under_any_other_condition_is_refused if {
	bare := {"name": "f", "uses": "$/.github/workflows/fetch"}
	every step in [bare, object.union(bare, {"if": false}), object.union(bare, {"if": "false"}), object.union(bare, {"if": "github.run_attempt == '1'"})] {
		denies(allowed_actions_probe.deny, "step 2 does not have the condition") with input as beside_ours([suppliers, workflow(good_probe), every_action(array.concat(probe_steps, [step]))])
	}
}

test_a_probe_with_a_condition_of_its_own_is_refused if {
	denies(allowed_actions_probe.deny, "has a condition of its own") with input as [suppliers, workflow(object.union(good_probe, {"if": "success()"}))]
}

test_a_probe_that_does_not_follow_the_converge_is_refused if {
	denies(allowed_actions_probe.deny, "does not need the job that converges the estate") with input as [suppliers, workflow(object.remove(good_probe, ["needs"]))]
	elsewhere := {"path": ".github/workflows/converge.yml", "contents": {"jobs": {
		"converge": {"environment": "management", "steps": [{"run": "converge"}]},
		"probe": good_probe,
	}}}
	denies(allowed_actions_probe.deny, "does not need the job that converges the estate") with input as [suppliers, elsewhere]
}

test_reading_nothing_through_at_scripts_approved_suppliers_yml_is_refused if {
	some msg in allowed_actions_probe.deny with input as []
	msg == "the suppliers list was not read, so which job proves the allowed-actions setting was not checked"
}
