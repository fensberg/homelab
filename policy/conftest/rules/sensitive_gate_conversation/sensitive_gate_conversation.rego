# The sensitive-path gate: a change to a sensitive path, or a key handed
# out, is asked about in a conversation somebody other than its author has to
# resolve, keyed to the content it asks about.
#
# What the gate does is one task (task review:sensitive-paths), and it is
# tested by running it: TestTheGateAsksAboutWhatAChangeTouchesAndHandsOut in
# tests/go/repo/sensitivepaths_test.go holds that the tripwire opens the
# conversation keyed to a digest of the sensitive files alone, that a key
# handed out has a conversation of its own, and that no label stands in for
# either. Held here is what only the workflow can get wrong: that it runs at
# all. The workflow's other properties are that it can refuse
# (rules.sensitive_gate_refuses) and that it touches no label
# (rules.sensitive_gate_labels).
package rules.sensitive_gate_conversation

import data.lib
import rego.v1

workflow := ".github/workflows/sensitive-paths.yml"

doc := lib.workflows[workflow]

deny contains msg if {
	not workflow in object.keys(lib.workflows)
	msg := $"{workflow} is not there, so nothing asks about a sensitive change"
}

deny contains msg if {
	"pull_request_review_thread" in lib.triggers(doc)
	msg := "the workflow triggers on pull_request_review_thread, which is not a workflow trigger. It is a webhook event only, so this workflow would never run - and anything relying on it to re-run after a resolution is a deadlock."
}
