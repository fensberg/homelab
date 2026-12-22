package rules.secrets_in_environments_test

import data.rules.secrets_in_environments
import rego.v1

wf(doc) := {"path": ".github/workflows/w.yml", "contents": doc}

reads(name) := {"steps": [{"env": {"IT": $"$\{\{ secrets.{name} }}", "NOT_A_STRING": 1}}]}

kept := object.union(reads("VAULT_TOKEN"), {"environment": "estate"})

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_secret_read_in_an_environment_passes if {
	count(secrets_in_environments.deny) == 0 with input as [wf({"jobs": {"kept": kept, "own": reads("GITHUB_TOKEN")}})]
}

test_a_secret_read_outside_one_is_refused if {
	denies(secrets_in_environments.deny, "job \"loose\" reads BOT_KEY") with input as [wf({"jobs": {"kept": kept, "loose": reads("BOT_KEY")}})]
}

test_a_secret_read_for_a_whole_workflow_is_refused if {
	denies(secrets_in_environments.deny, "reads BOT_KEY for every job") with input as [wf({"env": {"K": "${{ secrets.BOT_KEY }}"}, "jobs": {"kept": kept}})]
}

test_secrets_handed_to_a_called_workflow_are_refused if {
	denies(secrets_in_environments.deny, "hands secrets to the workflow it calls") with input as [wf({"jobs": {"kept": kept, "calls": {"uses": "./.github/workflows/x.yml", "secrets": "inherit"}}})]
}

test_reading_no_secret_at_all_is_refused if {
	denies(secrets_in_environments.deny, "checked nothing") with input as [wf({"jobs": {"own": reads("GITHUB_TOKEN")}})]
}
