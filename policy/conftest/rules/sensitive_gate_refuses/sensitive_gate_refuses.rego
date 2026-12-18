# The sensitive-path gate can refuse.
#
# It is one property of the sensitive-path gate; the gate is described in
# rules.sensitive_gate_conversation. That a refusal from the standing order or
# the acknowledgement fails the gate's task is held by running it
# (TestTheGateAsksAboutWhatAChangeTouchesAndHandsOut); this holds that the
# workflow lets that failure fail the check.
package rules.sensitive_gate_refuses

import data.lib
import rego.v1

workflow := ".github/workflows/sensitive-paths.yml"

doc := lib.workflows[workflow]

deny contains msg if {
	not lib.workflows[workflow]
	msg := $"{workflow} is not there, so whether the gate can refuse cannot be read"
}

deny contains msg if {
	msg := "a step is allowed to fail without failing the job, so the gate cannot refuse"
	walk(doc, [path, true])
	path[count(path) - 1] == "continue-on-error"
}
