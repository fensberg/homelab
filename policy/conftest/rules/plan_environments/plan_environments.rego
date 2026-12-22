# Every environment a job is handed a credential in is declared, and hands it
# out on main and nowhere else.
#
# WHY. An environment is where a vault's token is kept, and any job that names
# one is handed it, on whatever branch the environment admits. Two of the
# three were made by hand and admitted every branch, so a branch here could
# add a job naming one and be given a token that writes a site's vault. They
# were locked by hand, and nothing would have noticed one unlocked, or a new
# one made open (#829, #428).
#
# THREE THINGS. Every environment in the estate's plan admits only the
# branches it names, and nobody passes that by; the branches it names are
# main; and every environment a workflow names is one of them - GitHub makes
# one nobody declared the first time a job asks for it, admitting every
# branch.
#
# ON WHAT TOFU WOULD MAKE, with every value worked out.
package rules.plan_environments

import data.lib
import rego.v1

# The branch the estate is built from, as an offline plan stands in for it.
built_from := "main"

made contains r if {
	some [path, r] in lib.plan
	lib.plan_scope(path) == "estate"
	r.mode == "managed"
}

environments contains r if {
	some r in made
	r.type == "github_repository_environment"
}

# admits is every branch an environment hands its credential to, by name.
admits(name) := {r.values.branch_pattern |
	some r in made
	r.type == "github_repository_environment_deployment_policy"
	r.values.environment == name
}

# Only the branches it names, rather than any or every protected one.
by_name(r) if {
	some held in r.values.deployment_branch_policy
	held.custom_branch_policies == true
	held.protected_branches == false
}

# The environment a job names, as a name or as an object with one.
named(job) := job.environment if is_string(job.environment)

named(job) := job.environment.name if is_object(job.environment)

deny contains msg if {
	count(environments) == 0
	msg := "the estate's plan makes no environment, so where a job is handed a credential was not checked"
}

deny contains msg if {
	count(lib.jobs) == 0
	msg := "no job of any workflow was read, so no environment one names was found to be declared"
}

deny contains msg if {
	some r in environments
	not by_name(r)
	msg := $"the environment {r.values.environment} does not hold its credential to branches it names, so a job on any branch may be handed it. Give it a deployment_branch_policy with custom_branch_policies = true and protected_branches = false."
}

deny contains msg if {
	some r in environments
	not r.values.can_admins_bypass == false
	msg := $"an administrator may pass by the rules of the environment {r.values.environment}. Set can_admins_bypass = false."
}

deny contains msg if {
	some r in environments
	branches := admits(r.values.environment)
	branches != {built_from}
	msg := $"the environment {r.values.environment} hands its credential to a job on {concat(", ", branches)}, and may only on {built_from}: a job on any other branch runs what nobody has reviewed."
}

deny contains msg if {
	declared := {r.values.environment | some r in environments}
	some [file, name, job] in lib.jobs
	not named(job) in declared
	msg := $"job {name} in {file} names the environment {named(job)}, which the estate does not declare. GitHub makes one nobody declared when a job first asks for it, open to every branch. Add it in management/estate/repository/environments.tf."
}
