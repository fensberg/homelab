# The job that runs a branch's code cannot write, and the job that writes runs
# none. A job that checks the branch out and runs a command runs the branch's
# code: the plan builds and runs the branch's contractor, and every command
# is a task read from the branch's taskfile. So those only read; the comment
# is another job's, which runs only the scripts beside the github-script
# action and takes the plan as an artifact.
package rules.plan_writer

import data.lib
import rego.v1

plan_workflow := ".github/workflows/plan-infrastructure.yml"

writable(job) := sort([scope | some scope, level in object.get(job, "permissions", {}); level == "write"])

checks_the_branch_out(job) if {
	some step in object.get(job, "steps", [])
	endswith(object.get(step, "uses", ""), "/mobilize")
	object.get(object.get(step, "with", {}), "checkout", "") != "false"
}

runs_the_branch(job) if {
	checks_the_branch_out(job)
	some step in object.get(job, "steps", [])
	lib.command(step) != ""
}

plan_jobs contains [name, job] if {
	some name, job in lib.workflows[plan_workflow].jobs
	runs_the_branch(job)
}

writer_jobs contains [name, job] if {
	some name, job in lib.workflows[plan_workflow].jobs
	count(writable(job)) > 0
}

deny contains msg if {
	some [name, job] in plan_jobs
	count(object.get(job, "permissions", {})) == 0
	msg := $"the job {name} checks the branch out and runs it, and states no permissions of its own, so its token is whatever the workflow or the repository gives"
}

deny contains msg if {
	some [name, job] in plan_jobs
	count(writable(job)) > 0
	msg := $"the job {name} checks the branch out and runs it with a token that can write {concat(", ", writable(job))}. What plans only reads; the comment is another job's."
}

deny contains msg if {
	some [name, job] in writer_jobs
	some step in job.steps
	lib.command(step) != ""
	msg := $"the job {name} can write {concat(", ", writable(job))} and runs a command of its own (\"{object.get(step, "name", "")}\"). The job that writes runs only the scripts beside the github-script action."
}

deny contains msg if {
	some [name, job] in writer_jobs
	checks_the_branch_out(job)
	msg := $"the job {name} can write {concat(", ", writable(job))} and checks the branch out. It needs nothing from the repository: the plan arrives as an artifact."
}

deny contains msg if {
	lib.workflows[plan_workflow]
	count(plan_jobs) == 0
	msg := "no job of the plan workflow checks the branch out and runs it, so this has stopped reading the job it guards"
}

deny contains msg if {
	lib.workflows[plan_workflow]
	count(writer_jobs) == 0
	msg := "no job of the plan workflow can write to the pull request, so the plan is never reported"
}

deny contains msg if {
	not lib.workflows[plan_workflow]
	msg := $"{plan_workflow} is not there, so the job that runs a branch's code is not read"
}
