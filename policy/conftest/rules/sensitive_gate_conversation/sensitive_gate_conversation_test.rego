package rules.sensitive_gate_conversation_test

import data.rules.sensitive_gate_conversation
import rego.v1

gate := {"steps": [{"run": "task review:sensitive-paths"}]}

test_the_gate_as_it_stands_passes if {
	count(sensitive_gate_conversation.deny) == 0 with input as [{"path": ".github/workflows/sensitive-paths.yml", "contents": {"on": {"pull_request": null}, "jobs": {"tripwire": gate}}}]
}

test_no_workflow_is_refused if {
	some msg in sensitive_gate_conversation.deny with input as []
	contains(msg, "is not there")
}

test_the_review_thread_trigger_is_refused if {
	i := [{"path": ".github/workflows/sensitive-paths.yml", "contents": {"on": {"pull_request": null, "pull_request_review_thread": null}, "jobs": {"tripwire": gate}}}]
	some msg in sensitive_gate_conversation.deny with input as i
	contains(msg, "pull_request_review_thread, which is not a workflow trigger")
}

test_a_job_running_another_task_is_refused if {
	i := [{"path": ".github/workflows/sensitive-paths.yml", "contents": {"on": {"pull_request": null}, "jobs": {"tripwire": {"steps": [{"run": "task lint"}]}}}}]
	some msg in sensitive_gate_conversation.deny with input as i
	contains(msg, "has no step that runs `task review:sensitive-paths` on every run")
}

test_the_review_run_only_sometimes_is_refused if {
	i := [{"path": ".github/workflows/sensitive-paths.yml", "contents": {"on": {"pull_request": null}, "jobs": {"tripwire": {"steps": [{"run": "task review:sensitive-paths", "if": "false"}]}}}}]
	some msg in sensitive_gate_conversation.deny with input as i
	contains(msg, "has no step that runs `task review:sensitive-paths` on every run")
}
