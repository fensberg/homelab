# A job a pull request runs holds read access and nothing else (#1104).
#
# A pull request's job runs the change: its taskfile, its scripts, its own
# copy of every action under .github/workflows. Whatever that job holds, the
# change holds. So it holds a token that reads and nothing more: no
# permission that writes, no secret but the job's own token, no environment,
# which is what releases an environment's secrets, and no secrets handed to a
# workflow it calls.
#
# This replaced a question with a rule. Until 2026-12-19, `security
# challenge-keys` listed every key a change handed to a job or a step that
# had not held it, and a conversation asked a person whether each was
# meant. It was written (#613) after a job running a pull request's own code
# came to hold the job's token, a change that was reviewed and said nothing
# about the credential. The rule refuses that shape instead of asking about
# it. Keys on jobs that run from main are the review's and zizmor's.
#
# What a job reports to a person goes in its run's summary and annotations,
# which need no token: tally's list and the plan both do. A result that
# has to be a comment is a process of its own, designed when one is needed;
# a workflow_run that posts was set aside because zizmor refuses that
# trigger, and the suppression would have been permanent.
#
# Which jobs a pull request runs: every job of a workflow it or the merge
# queue triggers, unless the job's condition keeps it from that event, or it
# waits on a job that is kept from it and does not ask to run anyway. A
# condition with `||` in it is not read: it is taken to reach every event,
# so a condition this cannot read refuses rather than passes.
package rules.pull_request_keys

import data.lib
import rego.v1

# The events that run a change: a pull request, either kind, and the merge
# queue, which runs it merged onto main.
change_event(e) if e in {"pull_request", "pull_request_target", "merge_group"}

events_of(doc) := {e | some e in lib.triggers(doc); change_event(e)}

condition(job) := c if {
	c := job["if"]
	is_string(c)
} else := ""

event_pin := `github\.event_name\s*(==|!=)\s*'([a-z_]+)'`

# kept_from: the job's own condition keeps it from the event, by naming
# another event it runs on or this one it does not.
kept_from(cond, e) if {
	not contains(cond, "||")
	some m in regex.find_all_string_submatch_n(event_pin, cond, -1)
	m[1] == "=="
	m[2] != e
}

kept_from(cond, e) if {
	not contains(cond, "||")
	some m in regex.find_all_string_submatch_n(event_pin, cond, -1)
	m[1] == "!="
	m[2] == e
}

node(file, name) := $"{file}#{name}"

needs_of(job) := [job.needs] if is_string(job.needs)

needs_of(job) := job.needs if is_array(job.needs)

needs_of(job) := [] if not job.needs

# A job whose condition asks for a status runs after a need that was
# skipped; any other is skipped with it.
waits_on_its_needs(job) if not regex.match(`(always|failure|cancelled)\(\)`, condition(job))

# waiting is every job, with the jobs that are skipped when it is.
# graph.reachable leaves out a node that is not a key, so every job is one.
waiting[node(file, name)] := {node(file, other) |
	some [in_file, other, follower] in lib.jobs
	in_file == file
	waits_on_its_needs(follower)
	name in needs_of(follower)
} if {
	some [file, name, _] in lib.jobs
}

# kept is every job kept from the event: by its own condition, or by waiting
# on one that is.
kept(e) := graph.reachable(waiting, {node(file, name) |
	some [file, name, job] in lib.jobs
	kept_from(condition(job), e)
})

# reached is every job a pull request or the merge queue runs, with the
# workflow it is in: [file, name, job, doc].
reached contains [file, name, job, doc] if {
	some [file, name, job] in lib.jobs
	doc := lib.workflows[file]
	some e in events_of(doc)
	not node(file, name) in kept(e)
}

# --- What a job holds ----------------------------------------------------

permissions_of(job, doc) := job.permissions if {
	"permissions" in object.keys(job)
} else := doc.permissions if {
	"permissions" in object.keys(doc)
}

writes("write-all") := {"every scope"}

writes(p) := {scope | some scope, level in p; level == "write"} if is_object(p)

# expressions is every expression a job's text holds: a condition is one
# whole, and anything else holds them inside ${{ }}.
expressions(job) := {value |
	walk(job, [path, value])
	is_string(value)
	count(path) > 0
	path[count(path) - 1] == "if"
} | {m[1] |
	walk(job, [_, value])
	is_string(value)
	some m in regex.find_all_string_submatch_n(`\$\{\{([^}]*)\}\}`, value, -1)
}

# secrets_named is every secret a job's expressions read, by name, the job's
# own token aside. The whole context, or one read by index, is named as
# such.
secrets_named(job) := {m[1] |
	some x in expressions(job)
	some m in regex.find_all_string_submatch_n(`\bsecrets\.([A-Za-z_][A-Za-z0-9_]*)`, x, -1)
	m[1] != "GITHUB_TOKEN"
} | {"the whole secrets context" |
	some x in expressions(job)
	regex.match(`\bsecrets\s*(\[|\)|,|$)`, x)
}

deny contains msg if {
	some [file, name, _, doc] in reached
	not permissions_of(doc.jobs[name], doc)
	msg := $"{file}: job \"{name}\" runs on a pull request and states no permissions, on itself or its workflow, so its token is whatever the repository's setting gives. State them: read, and nothing that writes."
}

deny contains msg if {
	some [file, name, job, doc] in reached
	some scope in writes(permissions_of(job, doc))
	msg := $"{file}: job \"{name}\" runs on a pull request and its token can write {scope}. A job a pull request runs runs the change, so the change holds whatever it holds: read, and nothing else. What it reports goes in its run's summary or annotations, which need no token."
}

deny contains msg if {
	some [file, name, job, _] in reached
	some s in secrets_named(job)
	msg := $"{file}: job \"{name}\" runs on a pull request and reads {s} from secrets. A job a pull request runs runs the change, so the change would hold it. A key belongs to a job that runs from main."
}

deny contains msg if {
	some [file, name, job, _] in reached
	job.environment
	msg := $"{file}: job \"{name}\" runs on a pull request in an environment, which releases that environment's secrets to it, and so to the change. A job in an environment runs from main."
}

deny contains msg if {
	some [file, name, job, _] in reached
	"secrets" in object.keys(job)
	msg := $"{file}: job \"{name}\" runs on a pull request and hands secrets to the workflow it calls, which runs the change's copy of that workflow. A key belongs to a job that runs from main."
}

deny contains msg if {
	count(lib.workflows) < 5
	msg := $"only {count(lib.workflows)} workflows were read; this rule is reading the wrong directory"
}

deny contains msg if {
	count(lib.workflows) >= 5
	count(reached) == 0
	msg := "no job a pull request runs was found at all, so this held nothing: the workflows moved, or the reader stopped matching their events"
}
