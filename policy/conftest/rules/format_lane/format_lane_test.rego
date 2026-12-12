package rules.format_lane_test

import data.rules.format_lane
import rego.v1

taskfile(cmds) := {"path": "taskfile.yml", "contents": {"tasks": {"lint:format": {"cmds": cmds}}}}

job := {"path": ".github/workflows/pr-validation.yml", "contents": {"jobs": {"format": {"steps": [{"run": "task lint:format"}]}}}}

gate := "go run -C scripts/security . guard-deliveries -before-install"

deliver := "scripts/take-delivery.sh pre-commit pre-commit-hooks"

run := "SKIP=tofu-fmt pre-commit run --all-files --show-diff-on-failure"

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_the_gate_first_passes if {
	count(format_lane.deny) == 0 with input as [taskfile([gate, deliver, run]), job]
}

test_a_command_written_as_a_map_is_read if {
	count(format_lane.deny) == 0 with input as [taskfile([{"cmd": gate}, deliver, {"cmd": run}]), job]
}

test_no_gate_is_refused if {
	denies(format_lane.deny, "does not run the supplier gate before installing") with input as [taskfile([deliver, run]), job]
}

test_a_delivery_before_the_gate_is_refused if {
	denies(format_lane.deny, `runs "scripts/take-delivery.sh" before the supplier gate`) with input as [taskfile([deliver, gate, run]), job]
}

test_a_task_that_fixes_and_no_job_runs_is_not_the_lane if {
	fix := {"path": "taskfile.yml", "contents": {"tasks": {"lint:format": {"cmds": [gate, deliver, run]}, "fix": {"cmds": ["pre-commit run --all-files"]}}}}
	count(format_lane.deny) == 0 with input as [fix, job]
}

test_a_lane_no_job_runs_is_refused if {
	denies(format_lane.deny, "no job runs a task that runs pre-commit run --all-files") with input as [taskfile([gate, deliver, run])]
}

test_no_format_lane_is_refused if {
	denies(format_lane.deny, "no job runs a task that runs pre-commit run --all-files") with input as [taskfile([gate]), job]
}
