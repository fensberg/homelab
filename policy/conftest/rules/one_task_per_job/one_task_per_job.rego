# A job's work is one task: the command a person runs (epoch 16, decision
# 18, criterion 10). What runs in CI and what runs on a workstation were two
# copies, and the copies drifted: a lane checked what no local command did,
# and a local verb swept what no lane ran. With the job's body one `task`
# command, there is one copy.
#
# A job is its setup - the steps that bring the repository and the tools to
# the runner - and then exactly one `task <name>`, run directly or handed to
# one of the command wrappers (masked, offline, main-gate). Its inputs come
# in through the step's env, never on the command line, so the command a
# person types is the same word for word.
#
# Three kinds of job are not held to it, each for a reason of its kind:
#
#   - GitHub's own analysis - CodeQL, Scorecard, dependency review - runs as
#     GitHub ships it. Its action is the tool; there is nothing for a task to
#     wrap that a person would run. Followed by a task that reads what it
#     found, as CodeQL's pull-request run is (#1104), its actions are that
#     job's setup, and the job is held to its one task like any other.
#   - The allowed-actions probe references every allowed action and runs
#     none (allowed_actions_probe); a task would be one more thing it ran.
#   - A job that checks nothing out runs none of the change's code, on
#     purpose: it holds the token that writes on the pull request, or it is
#     the check a merge is held to. A task would be the change's own
#     taskfile, so the change would hold the token or grade itself.
package rules.one_task_per_job

import data.lib
import rego.v1

# The steps that set a job up, which a job may have as many of as it needs.
setup := {
	".github/workflows/mobilize",
	".github/actions/versions",
	".github/workflows/setup-go",
	".github/workflows/app-token",
	".github/workflows/upload-artifact",
	".github/workflows/download-artifact",
	".github/workflows/upload-sarif",
}

# Setup the JavaScript tier takes from its publishers.
setup_from_publishers := {"pnpm/action-setup", "actions/setup-node"}

# Ours, that run the command they are handed.
wrappers := {".github/workflows/masked", ".github/workflows/offline", ".github/workflows/main-gate"}

githubs_own := {"github/codeql-action", "ossf/scorecard-action", "actions/dependency-review-action"}

repository_of(uses) := concat("/", array.slice(split(split(uses, "@")[0], "/"), 0, 2))

is_setup(step) if lib.same_repo_action(object.get(step, "uses", "")) in setup

is_setup(step) if {
	uses := object.get(step, "uses", "")
	not lib.same_repo_action(uses)
	repository_of(uses) in setup_from_publishers
}

# GitHub's analysis, in a job that also runs a task, sets up what the task
# reads.
is_setup(step) if githubs_own_step(step)

is_command(step) if is_string(step.run)

is_command(step) if lib.same_repo_action(object.get(step, "uses", "")) in wrappers

githubs_own_step(step) if repository_of(object.get(step, "uses", "")) in githubs_own

# CodeQL's init and analyze, held in one place for the two jobs that run them
# (action_commits): still GitHub's analysis, as GitHub ships it.
githubs_own_step(step) if lib.same_repo_action(object.get(step, "uses", "")) == ".github/workflows/codeql"

analysis_or_setup(step) if githubs_own_step(step)

analysis_or_setup(step) if is_setup(step)

# GitHub's analysis is a job of its setup and GitHub's own actions alone: one
# that does anything else beside them is held like any other.
githubs_analysis(job) if {
	some step in object.get(job, "steps", [])
	githubs_own_step(step)
	every step in job.steps {
		analysis_or_setup(step)
	}
}

checks_nothing_out(job) if {
	some step in object.get(job, "steps", [])
	lib.same_repo_action(object.get(step, "uses", "")) == ".github/workflows/mobilize"
	step.with.checkout == "false"
}

exempt(file, name, job) if githubs_analysis(job)

exempt(file, name, job) if [file, name] == lib.actions_probe

exempt(file, name, job) if checks_nothing_out(job)

# A reusable workflow's call has no steps of its own.
held(file, name, job) if {
	is_array(job.steps)
	not exempt(file, name, job)
}

label(file, name) := $"{trim_prefix(file, ".github/workflows/")}/{name}"

step_name(step) := object.get(step, "name", object.get(step, "uses", "a step"))

deny contains msg if {
	some [file, name, job] in lib.jobs
	held(file, name, job)
	some step in job.steps
	not is_setup(step)
	not is_command(step)
	msg := $"{label(file, name)} has a step that does work and is neither its setup nor its one task (\"{step_name(step)}\", {object.get(step, "uses", "")}). A job's work is one `task` command, the one a person runs; move the work into the task."
}

deny contains msg if {
	some [file, name, job] in lib.jobs
	held(file, name, job)
	some step in job.steps
	is_command(step)
	command := trim_space(lib.command(step))
	not regex.match(`^task [a-z][a-z0-9:-]*$`, command)
	msg := $"{label(file, name)} runs \"{split(command, "\n")[0]}\" in \"{step_name(step)}\". A job's command is `task <name>` and nothing else, its inputs in the step's env, so it is word for word what a person runs."
}

deny contains msg if {
	some [file, name, job] in lib.jobs
	held(file, name, job)
	count([step | some step in job.steps; is_command(step)]) != 1
	msg := $"{label(file, name)} runs {count([step | some step in job.steps; is_command(step)])} commands. A job's work is exactly one `task` command; a job that does two things is two jobs, or one task that does both."
}

deny contains msg if {
	count(lib.workflows) > 0
	count([1 | some [file, name, job] in lib.jobs; held(file, name, job)]) == 0
	msg := "no job of any workflow is held to running one task, so this has stopped reading the jobs it guards"
}
