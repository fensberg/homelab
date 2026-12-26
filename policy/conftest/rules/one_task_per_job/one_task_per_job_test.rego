package rules.one_task_per_job_test

import data.rules.one_task_per_job
import rego.v1

mobilize := {"uses": "$/.github/workflows/mobilize"}

workflow(jobs) := [{"path": ".github/workflows/w.yml", "contents": {"jobs": jobs}}]

says(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_setup_and_one_task_pass if {
	steps := [mobilize, {"uses": "$/.github/workflows/setup-go"}, {"name": "Check", "run": "task test:unit", "env": {"PART": "1"}}, {"uses": "$/.github/workflows/upload-artifact"}]
	count(one_task_per_job.deny) == 0 with input as workflow({"j": {"steps": steps}})
}

test_a_task_handed_to_a_wrapper_passes if {
	steps := [mobilize, {"uses": "$/.github/workflows/offline", "with": {"run": "task test:policy"}}]
	count(one_task_per_job.deny) == 0 with input as workflow({"j": {"steps": steps}})
}

# What main keeps for the checks is taken and kept by the offline action, which
# holds the keys (#490). A job doing it for itself is a second place for them.
test_the_cache_in_a_job_of_its_own_is_refused if {
	steps := [mobilize, {"name": "Take", "uses": "$/.github/workflows/cache-restore"}, {"uses": "$/.github/workflows/offline", "with": {"run": "task cache:warm"}}]
	says(one_task_per_job.deny, `("Take", $/.github/workflows/cache-restore)`) with input as workflow({"j": {"steps": steps}})
}

# Node and pnpm are the checks image's, as every tool is (#877): a
# publisher's setup action in a job is work of its own beside the task.
test_node_setup_from_its_publishers_is_refused if {
	steps := [mobilize, {"name": "Setup Node", "uses": "actions/setup-node@0123"}, {"run": "task test:frontend"}]
	says(one_task_per_job.deny, `("Setup Node", actions/setup-node@0123)`) with input as workflow({"j": {"steps": steps}})
}

test_a_script_in_the_job_is_refused if {
	says(one_task_per_job.deny, `runs "go test ./..."`) with input as workflow({"j": {"steps": [mobilize, {"name": "Test", "run": "go test ./..."}]}})
}

test_a_task_with_arguments_is_refused if {
	says(one_task_per_job.deny, `runs "task test:unit PART=1"`) with input as workflow({"j": {"steps": [mobilize, {"run": "task test:unit PART=1"}]}})
}

test_two_tasks_are_refused if {
	says(one_task_per_job.deny, "w.yml/j runs 2 commands") with input as workflow({"j": {"steps": [mobilize, {"run": "task lint"}, {"run": "task test"}]}})
}

test_no_task_is_refused if {
	says(one_task_per_job.deny, "w.yml/j runs 0 commands") with input as workflow({"j": {"steps": [mobilize]}})
}

test_an_action_that_does_work_is_refused if {
	steps := [mobilize, {"name": "Scan", "uses": "aquasecurity/trivy-action@0123"}, {"run": "task scan"}]
	says(one_task_per_job.deny, `("Scan", aquasecurity/trivy-action@0123)`) with input as workflow({"j": {"steps": steps}})
}

test_one_of_ours_that_does_work_is_refused if {
	steps := [mobilize, {"name": "Comment", "uses": "$/.github/workflows/github-script"}, {"run": "task report"}]
	says(one_task_per_job.deny, `("Comment", $/.github/workflows/github-script)`) with input as workflow({"j": {"steps": steps}})
}

test_githubs_own_analysis_is_exempt if {
	steps := [mobilize, {"uses": "github/codeql-action/init@0123"}, {"uses": "github/codeql-action/analyze@0123"}]
	count(one_task_per_job.deny) == 0 with input as workflow({"analyze": {"steps": steps}, "j": {"steps": [mobilize, {"run": "task lint"}]}})
}

test_work_beside_githubs_own_analysis_is_held if {
	steps := [mobilize, {"uses": "actions/dependency-review-action@0123"}, {"name": "Build", "run": "make"}]
	says(one_task_per_job.deny, `w.yml/j runs "make"`) with input as workflow({"j": {"steps": steps}})
}

test_githubs_own_analysis_before_one_task_is_its_setup if {
	steps := [mobilize, {"uses": "github/codeql-action/init@0123"}, {"uses": "github/codeql-action/analyze@0123"}, {"run": "task scan:codeql"}]
	count(one_task_per_job.deny) == 0 with input as workflow({"analyze": {"steps": steps}})
	says(one_task_per_job.deny, "w.yml/analyze runs 2 commands") with input as workflow({"analyze": {"steps": array.concat(steps, [{"run": "task lint"}])}})
}

test_the_probe_is_exempt if {
	files := array.concat(workflow({"probe": {"steps": [{"uses": "actions/checkout@0123", "if": "github.run_attempt == '0'"}]}, "j": {"steps": [mobilize, {"run": "task lint"}]}}), [{"path": "scripts/approved-suppliers.yml", "contents": {"actions_probe": "w.yml/probe"}}])
	count(one_task_per_job.deny) == 0 with input as files
}

test_a_job_that_checks_nothing_out_is_exempt if {
	steps := [{"uses": "$/.github/workflows/mobilize", "with": {"checkout": "false"}}, {"run": "test \"$PLAN\" = success"}]
	count(one_task_per_job.deny) == 0 with input as workflow({"held": {"steps": steps}, "j": {"steps": [mobilize, {"run": "task lint"}]}})
}

test_a_job_that_checks_out_is_not_exempt if {
	steps := [{"uses": "$/.github/workflows/mobilize", "with": {"checkout": "true"}}, {"run": "test \"$PLAN\" = success"}]
	says(one_task_per_job.deny, "w.yml/held runs") with input as workflow({"held": {"steps": steps}})
}

test_a_reusable_workflow_call_is_not_read if {
	count(one_task_per_job.deny) == 0 with input as workflow({"call": {"uses": "./.github/workflows/other.yml"}, "j": {"steps": [mobilize, {"run": "task lint"}]}})
}

test_nothing_held_is_refused if {
	says(one_task_per_job.deny, "stopped reading the jobs it guards") with input as workflow({"call": {"uses": "./.github/workflows/other.yml"}})
}

test_githubs_own_analysis_held_in_one_place_is_exempt if {
	steps := [mobilize, {"uses": "$/.github/workflows/codeql", "with": {"upload": "always"}}]
	count(one_task_per_job.deny) == 0 with input as workflow({"upload": {"steps": steps}, "j": {"steps": [mobilize, {"run": "task lint"}]}})
}

test_githubs_own_analysis_held_in_one_place_before_one_task_is_its_setup if {
	steps := [mobilize, {"uses": "$/.github/workflows/codeql"}, {"run": "task scan:codeql"}]
	count(one_task_per_job.deny) == 0 with input as workflow({"analyze": {"steps": steps}})
	says(one_task_per_job.deny, "w.yml/analyze runs 2 commands") with input as workflow({"analyze": {"steps": array.concat(steps, [{"run": "task lint"}])}})
}
