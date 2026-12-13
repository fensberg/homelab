# A gate runs main's script, never the pull request's (epoch 16, decision 16).
#
# A gate decides what runs and what may merge, and it reads GitHub's API to
# do it: it has a network and a token, which a pull request's code never
# has. So a gate, `task gate:<name>`, runs through
# .github/workflows/main-gate, which runs it as main has it, and main-gate
# runs nothing but a gate. A job that runs one has no step of its own: a
# step of its own is the pull request's code, on a runner with a network,
# beside the job's token.
#
# This is the half of the gates a pull request cannot pass by changing them.
# The other half is that a pull request checks its own gate scripts, with no
# network (tests/go/repo/main_failing_test.go), so one that breaks a gate
# fails before it merges.
package rules.main_gate

import data.lib
import rego.v1

the_action := ".github/workflows/main-gate"

# A gate, wherever a command names it: by its task, or by its script.
is_gate(command) if regex.match(`(^|[^a-z:-])task\s+gate:`, command)

is_gate(command) if contains(command, "scripts/tasks/gate/")

runs_main_gate(step) if lib.same_repo_action(object.get(step, "uses", "")) == the_action

gate_steps contains [file, name, i] if {
	some [file, name, job] in lib.jobs
	some i, step in object.get(job, "steps", [])
	runs_main_gate(step)
}

label(file, name, i, step) := $"{file} job {name} step {i + 1} ({object.get(step, "name", "unnamed")})"

deny contains msg if {
	count(lib.jobs) == 0
	msg := "no job of any workflow was read, so no gate was found to run as main has it"
}

deny contains msg if {
	count(lib.jobs) > 0
	count(gate_steps) == 0
	msg := $"no job runs {the_action}, so no gate runs as main has it"
}

deny contains msg if {
	some [file, name, job] in lib.jobs
	some i, step in object.get(job, "steps", [])
	not runs_main_gate(step)
	is_gate(lib.command(step))
	msg := $"{label(file, name, i, step)} runs a gate as the pull request has it. Run it through $/{the_action}, which runs main's."
}

deny contains msg if {
	some [file, name, job] in lib.jobs
	some i, step in object.get(job, "steps", [])
	runs_main_gate(step)
	not regex.match(`^task gate:[a-z][a-z-]*$`, object.get(object.get(step, "with", {}), "run", ""))
	msg := $"{label(file, name, i, step)} hands $/{the_action} something other than one gate, task gate:<name>"
}

deny contains msg if {
	some [file, name, i] in gate_steps
	some [f, n, job] in lib.jobs
	f == file
	n == name
	some j, step in job.steps
	step.run
	msg := $"{label(file, name, j, step)} runs on the runner beside a gate, with its network and token. A gate's job runs main's gate and setup alone."
}
