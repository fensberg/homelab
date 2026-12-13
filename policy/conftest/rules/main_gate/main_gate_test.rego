package rules.main_gate_test

import data.rules.main_gate
import rego.v1

workflow(steps) := {"path": ".github/workflows/w.yml", "contents": {"jobs": {
	"gate": {"steps": steps},
	"other": {"steps": [{"run": "task lint"}]},
}}}

mobilize := {"uses": "$/.github/workflows/mobilize"}

gate := {"name": "The gate", "uses": "$/.github/workflows/main-gate", "with": {"run": "task gate:main-failing"}}

says(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_gate_through_main_gate_passes if {
	count(main_gate.deny) == 0 with input as [workflow([mobilize, gate])]
}

test_a_gate_run_on_the_runner_is_refused if {
	says(main_gate.deny, "job gate step 2 (Read) runs a gate as the pull request has it") with input as [workflow([mobilize, {"name": "Read", "run": "task gate:main-failing"}]), {"path": ".github/workflows/g.yml", "contents": {"jobs": {"g": {"steps": [gate]}}}}]
}

test_a_gate_script_run_on_the_runner_is_refused if {
	says(main_gate.deny, "runs a gate as the pull request has it") with input as [workflow([mobilize, gate, {"uses": "$/.github/workflows/offline", "with": {"run": "bash scripts/tasks/gate/all-passed.sh"}}])]
}

test_a_task_named_like_a_gate_is_not_one if {
	count(main_gate.deny) == 0 with input as [workflow([mobilize, gate]), {"path": ".github/workflows/x.yml", "contents": {"jobs": {"j": {"steps": [{"run": "task render:gate:x"}]}}}}]
}

test_main_gate_handed_anything_but_a_gate_is_refused if {
	says(main_gate.deny, "hands $/.github/workflows/main-gate something other than one gate") with input as [workflow([mobilize, {"uses": "$/.github/workflows/main-gate", "with": {"run": "task gate:main-failing && curl x"}}])]
}

test_a_step_of_its_own_beside_a_gate_is_refused if {
	says(main_gate.deny, "job gate step 3 (Setup) runs on the runner beside a gate") with input as [workflow([mobilize, gate, {"name": "Setup", "run": "make"}])]
}

test_no_gate_through_main_gate_is_refused if {
	says(main_gate.deny, "no job runs .github/workflows/main-gate") with input as [workflow([mobilize])]
}

test_reading_nothing_through_jobs_is_refused if {
	some msg in main_gate.deny with input as []
	msg == "no job of any workflow was read, so no gate was found to run as main has it"
}
