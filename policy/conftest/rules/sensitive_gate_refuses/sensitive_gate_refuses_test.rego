package rules.sensitive_gate_refuses_test

import data.rules.sensitive_gate_refuses
import rego.v1

review := {"name": "Review the sensitive paths", "run": "task review:sensitive-paths"}

workflow(step) := [{"path": ".github/workflows/sensitive-paths.yml", "contents": {"on": {"pull_request": null}, "jobs": {"tripwire": {"steps": [step]}}}}]

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_the_gate_as_it_stands_passes if {
	count(sensitive_gate_refuses.deny) == 0 with input as workflow(review)
}

test_a_step_that_may_fail_is_refused if {
	denies(sensitive_gate_refuses.deny, "the gate cannot refuse") with input as workflow(object.union(review, {"continue-on-error": true}))
}

test_a_job_that_may_fail_is_refused if {
	i := [{"path": ".github/workflows/sensitive-paths.yml", "contents": {"jobs": {"tripwire": {"continue-on-error": true, "steps": [review]}}}}]
	denies(sensitive_gate_refuses.deny, "the gate cannot refuse") with input as i
}

test_no_workflow_is_refused if {
	denies(sensitive_gate_refuses.deny, "is not there") with input as []
}
