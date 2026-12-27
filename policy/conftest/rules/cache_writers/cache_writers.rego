# One job writes to the Actions cache, and GitHub holds every other to reading
# it (#1304).
#
# What main's jobs write there is what every pull request's checks read, and
# the code among it, compiled, can be held to nothing afterwards. A job that
# says nothing of its cache-mode may write, so every workflow says read or
# none, and the one job that keeps what the checks fetch says write. GitHub
# gives each job a cache token of that kind, so a program inside another job
# cannot write either.
#
# actionlint does not know the key yet and is told to let it by
# (.github/actionlint.yaml, #1352), so what it would have checked is checked
# here: that the value is one GitHub knows.
package rules.cache_writers

import data.lib
import rego.v1

# The jobs that keep what they fetch, by what they do and not by their name.
keepers contains [file, name] if {
	some [file, name, job] in lib.jobs
	some step in job.steps
	object.get(object.get(step, "with", {}), "keep", "false") in {"true", true}
}

harmless := {"read", "none"}

deny contains msg if {
	count(lib.workflows) == 0
	msg := "found no workflows, so nothing says which job writes to the cache"
}

deny contains msg if {
	count(keepers) != 1
	msg := $"{count(keepers)} jobs keep what they fetch in the Actions cache, and it is to be one: what is in it is believed by every check, so there is one place to look at"
}

deny contains msg if {
	some file, doc in lib.workflows
	mode := object.get(doc, "cache-mode", "nothing")
	not mode in harmless
	msg := $"{file} says {mode} of its cache-mode, and is to say read, or none where no job of it restores anything. Left out, GitHub lets every job of it write to the cache the checks read."
}

deny contains msg if {
	some [file, name, job] in lib.jobs
	mode := job["cache-mode"]
	not mode in harmless
	not [file, name] in keepers
	msg := $"{file}: job \"{name}\" says cache-mode {mode}, and only the job that keeps what the checks fetch may write to the cache"
}

deny contains msg if {
	some [file, name, job] in lib.jobs
	[file, name] in keepers
	object.get(job, "cache-mode", "nothing") != "write"
	msg := $"{file}: job \"{name}\" keeps what it fetches and does not say cache-mode: write, so GitHub drops what it saves and the run is green all the same"
}

deny contains msg if {
	some [file, _] in keepers
	some event in lib.triggers(lib.workflows[file])
	not event in {"push", "schedule", "workflow_dispatch"}
	msg := $"{file} keeps what it fetches and runs on {event}: only what has merged may write to the cache"
}
