# Every workflow that asks for one of the estate's own runners is one their
# group admits, and the group admits no other.
#
# WHY. The estate sets, at its source control, which workflows may use its
# runners, and the platform gives a runner to no other. A workflow moved onto
# the estate's runners without being named there is found out by the platform
# after the merge, as a job that waits for a runner for ever; and a name left
# there after its workflow stopped using them is a workflow that may reach the
# estate's network with nobody having decided it should.
#
# IT ALSO HOLDS THE GROUP TO BEING A WALL: one that admits chosen repositories
# and chosen workflows.
#
# ON WHAT TOFU WOULD MAKE. The groups are read off the estate's plan, with
# every value worked out, and the workflows off the workflows.
package rules.plan_runner_group

import data.lib
import rego.v1

groups contains r if {
	some [path, r] in lib.plan
	lib.plan_scope(path) == "estate"
	r.mode == "managed"
	r.type == "github_actions_runner_group"
}

walled contains r if {
	some r in groups
	r.values.restricted_to_workflows == true
}

# The workflow file a group admits, from owner/repository/.github/workflows/
# <file>@<ref>.
file_of(w) := file if {
	path := split(w, "@")[0]
	parts := split(path, "/")
	file := parts[count(parts) - 1]
}

admitted contains file_of(w) if {
	some r in walled
	some w in object.get(r.values, "selected_workflows", [])
	is_string(w)
}

# A label is the platform's or the estate's own: anything else - a group, an
# expression - is the estate's own, since nothing here can say it is not.
estates_own(runs_on) if {
	runs_on != null
	count(lib.runner_labels(runs_on)) == 0
}

estates_own(runs_on) if {
	some label in lib.runner_labels(runs_on)
	not lib.hosted_runner(label)
}

base(path) := parts[count(parts) - 1] if parts := split(path, "/")

asking contains base(file) if {
	some [file, _, job] in lib.jobs
	estates_own(object.get(job, "runs-on", null))
}

deny contains msg if {
	some r in groups
	r.values.visibility != "selected"
	msg := $"{r.address} admits repositories nobody chose: visibility is not \"selected\""
}

deny contains msg if {
	some r in groups
	not is_boolean(object.get(r.values, "restricted_to_workflows", null))
	msg := $"{r.address} does not say whether it admits any workflow: restricted_to_workflows is unset"
}

deny contains msg if {
	some r in groups
	r.values.restricted_to_workflows == false
	msg := $"{r.address} admits any workflow, a pull request's own copy of one among them: restricted_to_workflows is false"
}

deny contains msg if {
	some r in walled
	count([w | some w in object.get(r.values, "selected_workflows", []); is_string(w)]) == 0
	msg := $"{r.address} names no workflow it admits: selected_workflows is empty"
}

deny contains msg if {
	some w in asking
	not w in admitted
	msg := $"{w} asks for the estate's runner and no group admits it: it would wait for a runner for ever. Name it where the group's workflows are given"
}

deny contains msg if {
	some w in admitted
	not w in asking
	msg := $"{w} is admitted to the estate's runners and no job of it asks for one. Take it out of the group's workflows"
}

deny contains msg if {
	count(groups) == 0
	msg := "no group of runners is in the estate's plan, so nothing says which work the estate's runners take"
}

deny contains msg if {
	count(asking) == 0
	msg := "no workflow asks for the estate's runner, and a converge runs on one: the reading is wrong"
}

deny contains msg if {
	count(lib.workflows) < 5
	msg := $"only {count(lib.workflows)} workflow(s) were read, so this checked almost nothing"
}
