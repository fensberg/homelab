# The gate has to stand in front of the delivery in CI too.
#
# `pre-commit run` installs every hook repository before it runs any hook,
# cloning it and building its environment - which executes setup code. So a
# guard that is itself a hook reports after the download it exists to prevent,
# however early it is ordered and whatever fail_fast says. That is why
# githooks/pre-commit exists on a workstation, and the Format lane had no
# equivalent: its first act was `pre-commit run`, and seven third-party
# repositories were fetched and executed on the runner before anything could
# object.
#
# The lane's task now runs the same program first, with -before-install.
# Ordering is the entire property - a gate after the delivery is a receipt -
# and ordering is exactly what a test asserting "the step exists" would not
# notice. A job runs the lane as a task, so the task's commands are read here.
package rules.format_lane

import data.lib
import rego.v1

gate := "guard-deliveries -before-install"

tasks := object.get([f | some f in lib.at("taskfile.yml")][0].contents, "tasks", {})

text(c) := c if is_string(c)

text(c) := object.get(c, "cmd", "") if is_object(c)

# The Format lane: the task a job runs that runs pre-commit over every file,
# by its commands in order. task fix runs pre-commit over every file too, and
# fixes rather than checks; no job runs it.
lanes[name] := [text(c) | some c in object.get(task, "cmds", [])] if {
	some name, task in tasks
	some c in object.get(task, "cmds", [])
	contains(text(c), "pre-commit run --all-files")
	run_by_a_job(name)
}

first(cmds, words) := min({i | some i, c in cmds; contains(c, words)})

deny contains msg if {
	count(lanes) == 0
	msg := "no job runs a task that runs pre-commit run --all-files, so the Format lane cannot be read, and nothing in CI catches a hook that was skipped or never installed"
}

deny contains msg if {
	some name, cmds in lanes
	not first(cmds, gate)
	msg := $"taskfile.yml: the Format lane (task {name}) does not run the supplier gate before installing. Without it, `pre-commit run` clones and installs every third-party hook repository on the runner before anything can refuse one - so an unapproved supplier added in a pull request executes its setup code before any check says no."
}

deny contains msg if {
	some name, cmds in lanes
	at := first(cmds, gate)
	some later in ["scripts/take-delivery.sh", "pre-commit run --all-files"]
	first(cmds, later) < at
	msg := $"taskfile.yml: the Format lane (task {name}) runs \"{later}\" before the supplier gate. The gate then reports on code that has already been downloaded and had its setup executed, which is a receipt rather than a refusal."
}

run_by_a_job(name) if {
	some [_, _, job] in lib.jobs
	some step in object.get(job, "steps", [])
	trim_space(lib.command(step)) == $"task {name}"
}
