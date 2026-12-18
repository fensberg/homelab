# The sensitive-path gate: a change the procurement App makes is held to its
# standing order, and a key handed out is asked about in a conversation
# somebody other than its author has to resolve, keyed to the content it asks
# about. The sensitive paths it is named for went with the tripwire (#1067).
#
# What the gate does is one task (task review:sensitive-paths), and it is
# tested by running it: TestTheGateAsksAboutWhatAChangeTouchesAndHandsOut in
# tests/go/repo/sensitivepaths_test.go holds that the standing order is asked
# first, that a key handed out has a conversation of its own, and that no
# label stands in for it. Held here is what only the workflow can get wrong: that it runs at
# all. The workflow's other properties are that it can refuse
# (rules.sensitive_gate_refuses) and that it touches no label
# (rules.sensitive_gate_labels).
package rules.sensitive_gate_conversation

import data.lib
import rego.v1

workflow := ".github/workflows/sensitive-paths.yml"

doc := lib.workflows[workflow]

# The gate is the task: a job of the workflow runs it, on every run the job
# makes. The required check passes whatever its job runs, so a job that ran
# another task, or ran this one only sometimes, would pass every change
# unasked.
runs_the_review if {
	some job in object.get(doc, "jobs", {})
	some step in object.get(job, "steps", [])
	trim_space(object.get(step, "run", "")) == "task review:sensitive-paths"
	not "if" in object.keys(step)
}

deny contains msg if {
	not workflow in object.keys(lib.workflows)
	msg := $"{workflow} is not there, so nothing asks about a sensitive change"
}

deny contains msg if {
	"pull_request_review_thread" in lib.triggers(doc)
	msg := "the workflow triggers on pull_request_review_thread, which is not a workflow trigger. It is a webhook event only, so this workflow would never run - and anything relying on it to re-run after a resolution is a deadlock."
}

deny contains msg if {
	workflow in object.keys(lib.workflows)
	not runs_the_review
	msg := $"{workflow} has no step that runs `task review:sensitive-paths` on every run, so the check passes without asking about a sensitive change"
}
