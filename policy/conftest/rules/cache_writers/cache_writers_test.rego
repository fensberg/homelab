package rules.cache_writers_test

import data.rules.cache_writers
import rego.v1

keeping := {"cache-mode": "write", "steps": [{"uses": "$/.github/workflows/offline", "with": {"keep": "true"}}]}

warm(events, mode, job) := {"path": ".github/workflows/warm.yml", "contents": {"true": events, "cache-mode": mode, "jobs": {"downloads": job}}}

keeper := warm({"push": {}}, "read", keeping)

checks(settings) := {"path": ".github/workflows/checks.yml", "contents": object.union({"true": {"pull_request": {}}, "jobs": {"j": {"steps": [{"run": "true"}]}}}, settings)}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_one_writer_and_the_rest_reading_passes if {
	count(cache_writers.deny) == 0 with input as [keeper, checks({"cache-mode": "none", "jobs": {"j": {"cache-mode": "read", "steps": []}}})]
}

test_a_workflow_that_does_not_say_is_refused if denies(cache_writers.deny, "checks.yml says nothing of its cache-mode") with input as [keeper, checks({})]

test_a_workflow_that_lets_every_job_write_is_refused if denies(cache_writers.deny, "checks.yml says write") with input as [keeper, checks({"cache-mode": "write"})]

test_a_value_github_does_not_know_is_refused if denies(cache_writers.deny, "checks.yml says readonly") with input as [keeper, checks({"cache-mode": "readonly"})]

test_another_job_that_writes_is_refused if {
	denies(cache_writers.deny, "job \"j\" says cache-mode write-only") with input as [keeper, checks({"cache-mode": "read", "jobs": {"j": {"cache-mode": "write-only", "steps": []}}})]
}

test_a_second_keeper_is_refused if {
	denies(cache_writers.deny, "2 jobs keep") with input as [keeper, checks({"cache-mode": "read", "jobs": {"j": keeping}})]
}

test_no_workflows_is_refused if denies(cache_writers.deny, "found no workflows") with input as []

test_no_keeper_is_refused if denies(cache_writers.deny, "0 jobs keep") with input as []

test_a_keeper_that_cannot_write_is_refused if {
	denies(cache_writers.deny, "does not say cache-mode: write") with input as [warm({"push": {}}, "read", object.remove(keeping, ["cache-mode"]))]
}

test_a_keeper_a_pull_request_runs_is_refused if {
	denies(cache_writers.deny, "runs on pull_request") with input as [warm({"push": {}, "pull_request": {}}, "read", keeping)]
}
