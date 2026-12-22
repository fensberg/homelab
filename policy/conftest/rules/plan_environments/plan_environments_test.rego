package rules.plan_environments_test

import data.rules.plan_environments
import rego.v1

environment(values) := {
	"address": "github_repository_environment.this", "type": "github_repository_environment", "mode": "managed",
	"values": object.union(
		{
			"environment": "vault", "can_admins_bypass": false,
			"deployment_branch_policy": [{"custom_branch_policies": true, "protected_branches": false}],
		},
		values,
	),
}

branch(pattern) := {
	"address": "github_repository_environment_deployment_policy.this", "type": "github_repository_environment_deployment_policy",
	"mode": "managed", "values": {"environment": "vault", "branch_pattern": pattern},
}

estate(resources) := {"path": "estate/estate.plan.json", "contents": {"planned_values": {"root_module": {"resources": resources}}}}

workflow(job) := {"path": ".github/workflows/a.yml", "contents": {"jobs": {"job": job}}}

held := estate([environment({}), branch("main")])

refused(says) if {
	some msg in plan_environments.deny
	contains(msg, says)
}

test_an_environment_held_to_main_passes if {
	every job in [{}, {"environment": "vault"}, {"environment": {"name": "vault", "url": "https://example.test"}}] {
		count(plan_environments.deny) == 0 with input as [held, workflow(job)]
	}
}

test_a_plan_with_no_environment_is_refused if {
	refused("makes no environment") with input as [estate([branch("main")]), workflow({})]
}

test_one_open_to_any_branch_is_refused if {
	every held_to in [[], [{"custom_branch_policies": false, "protected_branches": true}]] {
		refused("does not hold its credential to branches it names") with input as [estate([environment({"deployment_branch_policy": held_to}), branch("main")])]
	}
}

test_one_an_administrator_passes_by_is_refused if {
	refused("an administrator may pass by") with input as [estate([environment({"can_admins_bypass": true}), branch("main")])]
}

test_one_that_admits_another_branch_is_refused if {
	refused("hands its credential to a job on main, release/*") with input as [estate([environment({}), branch("main"), branch("release/*")])]
	refused("and may only on main") with input as [estate([environment({})])]
}

test_one_nobody_declared_is_refused if {
	refused("names the environment staging") with input as [held, workflow({"environment": "staging"})]
	refused("names the environment staging") with input as [held, workflow({"environment": {"name": "staging"}})]
}

test_no_job_read_is_refused if {
	refused("no job of any workflow was read") with input as [held]
}
