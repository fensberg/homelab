package rules.vault_token_test

import data.rules.vault_token
import rego.v1

masked_step := {"name": "Converge", "uses": "$/.github/workflows/masked", "with": {"token": "${{ secrets.OP_SERVICE_ACCOUNT_TOKEN }}", "run": "./toolshed/contractor converge-site"}}

base := {"jobs": {"converge": {"steps": [masked_step]}}}

wf(doc) := {"path": ".github/workflows/w.yml", "contents": doc}

action := {"path": ".github/workflows/masked/action.yml", "contents": {"runs": {"using": "composite", "steps": [{"env": {"OP_SERVICE_ACCOUNT_TOKEN": "${{ inputs.token }}"}, "run": "op run -- x"}]}}}

with_step(step) := object.union(base, {"jobs": {"converge": {"steps": [masked_step, step]}}})

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_the_token_handed_to_the_masked_action_passes if {
	count(vault_token.deny) == 0 with input as [wf(base), action]
}

test_the_token_in_a_steps_environment_is_refused if {
	denies(vault_token.deny, "names the vault's token at jobs.converge.steps.1.env.OP_SERVICE_ACCOUNT_TOKEN") with input as [wf(with_step({"env": {"OP_SERVICE_ACCOUNT_TOKEN": "${{ secrets.OP_SERVICE_ACCOUNT_TOKEN }}"}, "run": "x"}))]
}

test_the_token_under_another_name_is_refused if {
	denies(vault_token.deny, "names the vault's token at jobs.converge.steps.1.env.VAULT") with input as [wf(with_step({"env": {"VAULT": "${{ secrets.OP_SERVICE_ACCOUNT_TOKEN }}"}, "run": "x"}))]
}

test_the_token_handed_to_another_action_is_refused if {
	denies(vault_token.deny, "steps.1.with.token") with input as [wf(with_step({"uses": "$/.github/workflows/other", "with": {"token": "${{ secrets.OP_SERVICE_ACCOUNT_TOKEN }}"}}))]
}

test_the_masked_action_handed_something_else_is_refused if {
	denies(vault_token.deny, "steps.1.with.token") with input as [wf(with_step({"uses": "$/.github/workflows/masked", "with": {"token": "${{ secrets.OP_SERVICE_ACCOUNT_TOKEN }}x"}}))]
}

test_the_token_in_a_composite_action_elsewhere_is_refused if {
	other := {"path": ".github/actions/a/action.yml", "contents": action.contents}
	denies(vault_token.deny, ".github/actions/a/action.yml names the vault's token") with input as [wf(base), other]
}

test_turning_the_masking_off_is_refused if {
	denies(vault_token.deny, "--no-masking") with input as [wf(with_step({"run": "op run --no-masking -- x"}))]
}

test_every_secret_at_once_is_refused if {
	denies(vault_token.deny, "takes the secrets all at once") with input as [wf(with_step({"env": {"ALL": "${{ toJSON(secrets) }}"}}))]
	denies(vault_token.deny, "takes the secrets all at once") with input as [wf(with_step({"env": {"ONE": "${{ secrets[inputs.name] }}"}}))]
}

test_no_step_through_the_masked_action_is_refused if {
	denies(vault_token.deny, "checked nothing") with input as [wf({"jobs": {"build": {"steps": [{"run": "x"}]}}})]
}
