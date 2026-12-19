package rules.pull_request_keys_test

import data.rules.pull_request_keys
import rego.v1

filler := [{"path": $".github/workflows/filler{i}.yml", "contents": {"on": {"push": null}, "permissions": {"contents": "write"}, "jobs": {"j": {"runs-on": "ubuntu-latest"}}}} | some i in numbers.range(1, 4)]

with_workflow(doc) := array.concat(filler, [{"path": ".github/workflows/synthetic.yml", "contents": doc}])

reads := {"contents": "read"}

# one job, on a pull request, holding read and whatever the job adds.
on_pr(job) := with_workflow({"on": {"pull_request": null}, "permissions": reads, "jobs": {"check": job}})

refused(words) if {
	some msg in pull_request_keys.deny
	contains(msg, words)
}

test_a_job_that_reads_passes if {
	count(pull_request_keys.deny) == 0 with input as on_pr({"runs-on": "ubuntu-24.04", "steps": [{"run": "task check", "env": {"GH_TOKEN": "${{ github.token }}"}}]})
}

test_a_job_that_can_write_is_refused if {
	refused(`job "check" runs on a pull request and its token can write pull-requests`) with input as on_pr({"permissions": {"contents": "read", "pull-requests": "write"}})
}

test_a_write_the_workflow_grants_is_refused if {
	refused("its token can write security-events") with input as with_workflow({"on": {"pull_request": null}, "permissions": {"security-events": "write"}, "jobs": {"check": {}}})
}

test_write_all_is_refused_and_read_all_passes if {
	refused("its token can write every scope") with input as on_pr({"permissions": "write-all"})
	count(pull_request_keys.deny) == 0 with input as on_pr({"permissions": "read-all"})
}

test_an_identity_token_is_a_write if {
	refused("its token can write id-token") with input as on_pr({"permissions": {"id-token": "write"}})
}

test_permissions_stated_nowhere_are_refused if {
	refused("states no permissions") with input as with_workflow({"on": {"pull_request": null}, "jobs": {"check": {}}})
}

test_a_secret_is_refused_wherever_it_is_read if {
	refused("reads APP_KEY from secrets") with input as on_pr({"steps": [{"with": {"private-key": "${{ secrets.APP_KEY }}"}}]})
	refused("reads APP_KEY from secrets") with input as on_pr({"env": {"K": "x-${{ secrets.APP_KEY }}-y"}})
	refused("reads APP_KEY from secrets") with input as on_pr({"if": "secrets.APP_KEY != ''"})
}

test_the_whole_secrets_context_is_refused if {
	refused("reads the whole secrets context") with input as on_pr({"env": {"ALL": "${{ toJSON(secrets) }}"}})
	refused("reads the whole secrets context") with input as on_pr({"env": {"ONE": "${{ secrets[inputs.name] }}"}})
}

test_the_jobs_own_token_is_not_a_secret if {
	count(pull_request_keys.deny) == 0 with input as on_pr({"env": {"GITHUB_TOKEN": "${{ secrets.GITHUB_TOKEN }}"}})
}

test_a_word_outside_an_expression_is_not_a_secret if {
	count(pull_request_keys.deny) == 0 with input as on_pr({"steps": [{"name": "Read secrets.APP_KEY from nowhere", "run": "task check"}]})
}

test_an_environment_is_refused if {
	refused("in an environment") with input as on_pr({"environment": "management"})
}

test_secrets_handed_to_a_called_workflow_are_refused if {
	refused("hands secrets to the workflow it calls") with input as on_pr({"uses": "./.github/workflows/x.yml", "secrets": "inherit"})
}

test_the_merge_queue_runs_a_change_too if {
	refused("its token can write contents") with input as with_workflow({"on": {"merge_group": null}, "permissions": {"contents": "write"}, "jobs": {"check": {}}})
}

test_a_workflow_no_pull_request_triggers_is_not_read if {
	pr := {"path": ".github/workflows/pr.yml", "contents": {"on": "pull_request", "permissions": reads, "jobs": {"x": {}}}}
	count(pull_request_keys.deny) == 0 with input as array.concat(with_workflow({"on": {"push": null, "schedule": null}, "permissions": {"contents": "write"}, "jobs": {"check": {"environment": "estate"}}}), [pr])
}

test_a_job_pinned_to_another_event_is_not_reached if {
	doc := {"on": {"pull_request": null, "push": null}, "permissions": reads, "jobs": {
		"check": {},
		"upload": {"if": "github.event_name == 'push'", "permissions": {"security-events": "write"}},
	}}
	count(pull_request_keys.deny) == 0 with input as with_workflow(doc)
}

test_a_job_kept_from_pull_requests_still_runs_in_the_queue if {
	doc := {"on": {"pull_request": null, "merge_group": null, "push": null}, "permissions": reads, "jobs": {"check": {}, "upload": {"if": "github.event_name != 'pull_request'", "permissions": {"contents": "write"}}}}
	refused(`job "upload" runs on a pull request and its token can write contents`) with input as with_workflow(doc)
	count(pull_request_keys.deny) == 0 with input as with_workflow(json.patch(doc, [{"op": "remove", "path": "/on/merge_group"}]))
}

test_a_condition_with_an_or_is_read_as_reaching_everything if {
	job := {"if": "github.event_name == 'push' || inputs.force", "permissions": {"contents": "write"}}
	refused("its token can write contents") with input as with_workflow({"on": {"pull_request": null, "push": null}, "permissions": reads, "jobs": {"check": job}})
}

test_a_job_waiting_on_a_kept_job_is_kept_with_it if {
	doc := {"on": {"pull_request": null, "push": null}, "permissions": reads, "jobs": {
		"check": {},
		"offer": {"if": "always() && github.event_name == 'push'"},
		"open": {"needs": "offer", "if": "needs.offer.outputs.offer == 'true'", "env": {"K": "${{ secrets.APP_KEY }}"}},
		"after": {"needs": ["open"], "environment": "staging"},
	}}
	count(pull_request_keys.deny) == 0 with input as with_workflow(doc)
}

test_a_job_that_runs_whatever_its_needs_did_is_reached if {
	doc := {"on": {"pull_request": null, "push": null}, "permissions": reads, "jobs": {
		"offer": {"if": "github.event_name == 'push'"},
		"report": {"needs": "offer", "if": "always()", "permissions": {"pull-requests": "write"}},
	}}
	refused(`job "report" runs on a pull request and its token can write pull-requests`) with input as with_workflow(doc)
}

test_too_few_workflows_is_a_wrong_directory if {
	refused("only 1 workflows were read") with input as [{"path": ".github/workflows/a.yml", "contents": {"on": "pull_request", "permissions": reads, "jobs": {"x": {}}}}]
}

test_no_job_reached_at_all_is_refused if {
	refused("no job a pull request runs was found at all") with input as array.concat(filler, [{"path": ".github/workflows/x.yml", "contents": {"on": "push", "jobs": {"x": {}}}}])
}
