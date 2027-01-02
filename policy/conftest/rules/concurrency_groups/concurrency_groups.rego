# A concurrency group names the subject whose newer run replaces it: a pull
# request's number, a comment's issue and the comment itself, and the event
# when a pull request shares a workflow with another (#573, #574).
#
# And where nothing is replaced, nothing is lost. GitHub keeps one waiting run
# of a group unless `queue: max` says otherwise, and a newer one throws it out.
# A timer's run would throw out a merge's, and what was merged would not be
# carried out. actionlint does not know `queue` and is told to let it by
# (.github/actionlint.yaml, #1352), so what it holds is checked here.
package rules.concurrency_groups

import data.lib
import rego.v1

groups contains [file, file, doc.concurrency, lib.triggers(doc)] if {
	some file, doc in lib.workflows
	doc.concurrency
}

groups contains [file, $"{file} job {name}", job.concurrency, lib.triggers(doc)] if {
	some file, doc in lib.workflows
	some name, job in object.get(doc, "jobs", {})
	job.concurrency
}

group_of(c) := c if is_string(c)

group_of(c) := c.group if is_object(c)

needs(triggers) := {[ref, why] |
	some [ref, why, when] in [
		["github.event.pull_request.number", "so it is not keyed by the pull request: a merged pull request reports its base branch as github.ref, and its closing run cancels whatever runs there (#573)", pr(triggers)],
		["github.event.issue.number", "so every comment shares one group: a comment event has no pull_request (#574)", "issue_comment" in triggers],
		["github.event.comment", "so a comment that asks for nothing still replaces a run in progress (#574)", "issue_comment" in triggers],
		["github.event_name", "so a pull request's run can share a group with another event's and cancel it (#573)", pr_and_other(triggers)],
	]
	when
}

prs := {"pull_request", "pull_request_target"}

default pr(_) := false

pr(triggers) if count(triggers & prs) > 0

pr_and_other(triggers) if {
	pr(triggers)
	count(triggers - prs) > 0
}

pr_and_other(triggers) := false if not pr(triggers)

pr_and_other(triggers) := false if count(triggers - prs) == 0

queue_of(c) := object.get(c, "queue", "single") if is_object(c)

queue_of(c) := "single" if is_string(c)

cancels(c) := object.get(c, "cancel-in-progress", false) if is_object(c)

cancels(c) := false if is_string(c)

deny contains msg if {
	count(groups) == 0
	msg := "no concurrency group was found in any workflow, so the concurrency rule examined nothing"
}

deny contains msg if {
	some [_, where, c, triggers] in groups
	group := group_of(c)
	some [ref, why] in needs(triggers)
	not contains(group, ref)
	msg := $"{where}: the concurrency group \"{group}\" does not use {ref}, {why}"
}

deny contains msg if {
	some [_, where, c, _] in groups
	not queue_of(c) in {"single", "max"}
	msg := $"{where}: the concurrency group's queue is \"{queue_of(c)}\", and GitHub knows single and max"
}

deny contains msg if {
	some [_, where, c, _] in groups
	queue_of(c) == "max"
	cancels(c) != false
	msg := $"{where}: the concurrency group queues every run and cancels the one in progress, which GitHub refuses"
}

# A workflow's own group, where each waits for hours with nothing said.
deny contains msg if {
	some [where, where, c, triggers] in groups
	{"push", "schedule"} & triggers == {"push", "schedule"}
	not contains(group_of(c), "github.event_name")
	cancels(c) == false
	queue_of(c) != "max"
	msg := $"{where}: a merge and a timer share the concurrency group \"{group_of(c)}\", which keeps one waiting run: the timer's next one throws out a merge's that waits. Set queue: max"
}
