# The Format lane sets up Go on the toolchain the estate pins: by reading
# GO_VERSION itself, through the shared setup action, which takes no version
# of its own and reads the pin, or by running in the checks image on its Go. A lane on a toolchain of its own validates
# against a Go the estate does not run. That it runs the supplier gate before
# it installs anything is rules.format_lane.
package rules.format_lane_go

import data.lib
import rego.v1

tasks := object.get([f | some f in lib.at("taskfile.yml")][0].contents, "tasks", {})

# The Format lane: the job that runs a task that runs pre-commit over every
# file.
lanes contains [file, name, job] if {
	some [file, name, job] in lib.jobs
	some step in object.get(job, "steps", [])
	words := split(trim_space(lib.command(step)), " ")
	count(words) == 2
	words[0] == "task"
	some c in object.get(tasks[words[1]], "cmds", [])
	contains($"{c}", "pre-commit run --all-files")
}

reads_the_pin(job) if {
	walk(job, [_, v])
	is_string(v)
	contains(v, "${{ env.GO_VERSION }}")
}

reads_the_pin(job) if {
	shared := lib.actions[".github/workflows/setup-go"]
	not "go-version" in object.keys(object.get(shared, "inputs", {}))
	some step in job.steps
	lib.same_repo_action(object.get(step, "uses", "")) == ".github/workflows/setup-go"
	walk(shared, [_, v])
	v == "${{ env.GO_VERSION }}"
}

# Or with no network, in the checks image (#877): its Go is the one the lock
# orders at GO_VERSION, which the image holds or a change that moves it
# installs over that one (#1444), so long as the check runs that Go and does
# not choose a toolchain of its own.
reads_the_pin(job) if {
	some step in job.steps
	lib.same_repo_action(object.get(step, "uses", "")) == ".github/workflows/offline"
	some check in lib.actions[".github/workflows/offline"].runs.steps
	check.id == "check"
	contains(check.run, "-e GOTOOLCHAIN=local ")
}

deny contains msg if {
	count(lib.actions) == 0
	msg := "none of this repository's own actions was read, so the Go the Format lane sets up was not checked"
}

deny contains msg if {
	count(lanes) == 0
	msg := "no job runs the Format lane's task, so the lane's Go cannot be read"
}

deny contains msg if {
	some [file, name, job] in lanes
	not reads_the_pin(job)
	msg := $"{file}: the Format lane ({name}) sets up Go without reading GO_VERSION from scripts/versions.env, so it can validate on a different toolchain than the one the estate pins"
}
