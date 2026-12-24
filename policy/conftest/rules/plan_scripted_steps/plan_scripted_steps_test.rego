package rules.plan_scripted_steps_test

import data.rules.plan_scripted_steps
import rego.v1

configured(provisioners) := {"path": "site-cluster.plan.json", "contents": {"configuration": {"root_module": {"module_calls": {"cluster": {"module": {"resources": [{"address": "terraform_data.step", "mode": "managed", "type": "terraform_data", "name": "step", "expressions": {}, "provisioners": provisioners}]}}}}}}}

# As OpenTofu 1.13 writes a step: that there is one, and nothing of what
# runs it.
planned := configured([{"type": "local-exec"}])

source(name, step) := {"path": "modules/cluster/step.tf", "contents": {"resource": {"terraform_data": {name: [{"provisioner": {"local-exec": [step]}}]}}}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_step_run_by_bash_passes if {
	count(plan_scripted_steps.deny) == 0 with input as [planned, source("step", {"interpreter": ["/bin/bash", "-c"], "command": "true"})]
}

test_a_step_left_to_sh_is_refused if {
	denies(plan_scripted_steps.deny, "terraform_data.step: scripted steps do not name bash") with input as [planned, source("step", {"command": "true"})]
}

test_a_step_naming_sh_is_refused if {
	denies(plan_scripted_steps.deny, "do not name bash as what runs them") with input as [planned, source("step", {"interpreter": ["/bin/sh", "-c"]})]
}

test_a_step_whose_interpreter_is_worked_out_is_refused if {
	denies(plan_scripted_steps.deny, "do not name bash as what runs them") with input as [planned, source("step", {"interpreter": "${local.shell}"})]
}

test_a_step_no_file_here_writes_is_refused if {
	denies(plan_scripted_steps.deny, "module.cluster.terraform_data.step: no .tf file here writes this scripted step") with input as [planned, source("another", {"interpreter": ["/bin/bash", "-c"]})]
}

test_no_step_is_refused if {
	denies(plan_scripted_steps.deny, "checked nothing") with input as [configured([])]
}

test_no_source_is_refused if {
	denies(plan_scripted_steps.deny, "no .tf file was read") with input as [planned]
}
