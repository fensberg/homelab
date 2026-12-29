# The repository's allowed-actions setting is proved by the platform itself,
# straight after the estate converge applies it (#882).
#
# A pull request that changes the setting cannot prove it with its own checks:
# they run under the setting already applied, and the new one first applies
# when the estate converges after the merge. If it refuses an action a
# workflow needs, every job that needs it fails from then on (#878).
#
# The platform checks every action a job references while setting the job up,
# before any step runs - a step that will be skipped and an action nested in
# another included. So a job that uses an action of ours naming every allowed
# action, each in a step that never runs, is refused exactly when the setting
# refuses one of them: the same operation that relies on the setting, at the
# moment it changes. The suppliers list declares which job that is, under
# actions_probe; this holds the two to being that:
#
#   - the job names no action but ours, and only that one. An action a
#     workflow names itself is checked before any of its jobs start, so one
#     just added to the list would stop the converge that allows it (#1266);
#   - ours reaches every action the setting allows, and nothing else, each
#     through the action of ours that holds its commit. Any commit of an action
#     proves it, as the setting allows the action at every commit, so the one
#     the workflows use does, and it is written once (action_commits);
#   - it runs nothing: every step only references an action, under the one
#     condition that is never true - github.run_attempt == '0', as a run's
#     first attempt is 1 - worked out when the job runs, so the platform
#     cannot drop the step before setting the job up; the job itself has no
#     condition;
#   - it follows the job that converges the estate - the one given the
#     estate's environment;
#   - a merge that changes the list starts its workflow. Without that an
#     approved action is still refused until something else starts a converge
#     (#1266).
package rules.allowed_actions_probe

import data.lib
import rego.v1

suppliers_list := "scripts/approved-suppliers.yml"

suppliers := [f.contents | some f in lib.at(suppliers_list)]

# allowed is every action the setting allows, named as a step names one: its
# repository, and the path in it when not at the root - as
# management/estate/repository/workflows.tf makes the setting's patterns.
allowed contains name if {
	some list in suppliers
	some a in object.get(list, "actions", [])
	some p in object.get(a, "paths", ["."])
	name := named(a.action, p)
}

named(action, ".") := action

named(action, p) := $"{action}/{p}" if p != "."

probe contains [file, name, job] if {
	some [file, name, job] in lib.jobs
	[file, name] == lib.actions_probe
}

steps contains [where, i, step] if {
	where := lib.actions_probe_list
	some i, step in lib.steps_of(where)
}

# ours is where the action of ours a step names is, and nowhere for any other.
ours(step) := trim_prefix(object.get(step, "uses", ""), "$/")

witnessed contains split(inner.uses, "@")[0] if {
	some [_, _, step] in steps
	some inner in lib.steps_of(ours(step))
	is_string(inner.uses)
	not startswith(inner.uses, "$/")
}

# never is the one condition a probe's step has: a run's first attempt is 1.
never := "github.run_attempt == '0'"

deny contains msg if {
	count(lib.at(suppliers_list)) == 0
	msg := "the suppliers list was not read, so which job proves the allowed-actions setting was not checked"
}

deny contains msg if {
	count(lib.workflows) == 0
	msg := "found no workflows, so none was read for what starts the job that proves the setting"
}

deny contains msg if {
	count(probe) == 0
	msg := "no job proves the allowed-actions setting after the estate converges: the suppliers list's actions_probe names no job of a workflow, as <workflow file>/<job>"
}

deny contains msg if {
	some [file, name, job] in probe
	not only_uses_the_list(job)
	msg := $"{file} job {name} has to have one step, which uses the action of ours that names every allowed action and has nothing else but a name. The platform refuses a whole workflow that names an action the setting does not allow yet, so one named here stops the converge that would allow it."
}

deny contains msg if {
	count(probe) > 0
	not lib.actions[lib.actions_probe_list]
	msg := "the action of ours the allowed-actions probe uses was not read, so what it names was not checked"
}

deny contains msg if {
	count(probe) > 0
	some name in allowed
	not name in witnessed
	msg := $"the allowed-actions probe does not reference {name}, so a setting that refuses it would pass the probe. Give it a step using the action of ours under .github/workflows that holds the commit of {name}."
}

deny contains msg if {
	some name in witnessed
	not name in allowed
	msg := $"the allowed-actions probe references {name}, which the setting does not allow, so the probe would fail every converge. Take the step out, or declare {name} under actions: in the approved suppliers list."
}

deny contains msg if {
	some [where, i, step] in steps
	not lib.steps_of(ours(step))
	msg := $"{where}: step {i} does not reach an action through one of ours. Each step of the probe only names the action under .github/workflows that holds an allowed action's commit, as $/.github/workflows/<name>."
}

deny contains msg if {
	some [where, i, step] in steps
	some key in object.keys(step)
	not key in {"name", "uses", "if"}
	msg := $"{where}: step {i} has {key}. The probe runs nothing and is given nothing: a step has a name, the action it references, and a condition."
}

deny contains msg if {
	some [where, i, step] in steps
	object.get(step, "if", null) != never
	msg := $"{where}: step {i} does not have the condition `{never}`, which is worked out when the job runs and is never true. Any other either runs the step, or may let the platform drop it before the job is set up."
}

deny contains msg if {
	some [file, name, job] in probe
	"if" in object.keys(job)
	msg := $"{file} job {name} has a condition of its own. The probe is only a probe when its job is set up; skipped, it proves nothing."
}

deny contains msg if {
	some [file, name, job] in probe
	not follows_the_converge(file, job)
	msg := $"{file} job {name} does not need the job that converges the estate - the one given the estate's environment - so it can run before the setting it proves is applied."
}

deny contains msg if {
	some [file, _, _] in probe
	not suppliers_list in started_by(lib.workflows[file])
	msg := $"{file} does not start on a push that changes {suppliers_list}, so an action added there is approved and still refused until something else starts the converge. Name the list under on.push.paths."
}

only_uses_the_list(job) if {
	[step] := job.steps
	object.keys(step) == {"name", "uses"}
	startswith(step.uses, "$/")
}

# The files a push to which starts the workflow. The bare key `on` is read as
# true, as lib.triggers says.
started_by(workflow) := {p |
	on := object.get(workflow, "on", object.get(workflow, "true", {}))
	some p in object.get(on, ["push", "paths"], [])
}

follows_the_converge(file, job) if {
	some need in needs(object.get(job, "needs", []))
	some [other_file, other_name, other] in lib.jobs
	other_file == file
	other_name == need
	environment(other) == "estate"
}

needs(n) := [n] if is_string(n)

needs(n) := n if is_array(n)

environment(job) := job.environment if is_string(job.environment)

environment(job) := job.environment.name if is_object(job.environment)
