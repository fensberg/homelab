# A step OpenTofu runs as a script names bash as what runs it.
#
# Left to the default, a local-exec step runs under the machine's /bin/sh,
# and which sh that is depends on the machine. The step that applies the
# network manifest is bash: its first line sets `pipefail`. It named no
# interpreter, so it worked from a workstation whose sh takes that option,
# and on the estate's own runner it stopped within milliseconds of starting,
# before it had asked the cluster anything. A change to the network could
# then be delivered by hand and never by a merge, and nothing said so until
# a merge tried (2026-10-11).
#
# THE PLAN SAYS WHICH STEPS THERE ARE, AND THE SOURCE WHAT RUNS EACH. Up to
# OpenTofu 1.12 the plan gave both, and from 1.13 it leaves out what runs
# them. So each step in a plan is looked up in the .tf files by its
# resource's type and name, and one that is in none of them, as a step of a
# module from elsewhere would be, is refused, since nothing says what runs
# it. An interpreter written as anything but the list itself is refused too:
# the source gives the expression and not what it comes to. Every step names
# bash, not only the ones that read as bash: a script is shell embedded in
# OpenTofu, which becomes structure rather than text (the refactor's shell
# step).
package rules.plan_scripted_steps

import data.lib
import rego.v1

bash := ["/bin/bash", "-c"]

# Every scripted step a plan has, as its address and its resource.
planned contains [address, r.type, r.name] if {
	some [_, address, r] in lib.plan_configuration
	some step in object.get(r, "provisioners", [])
	step.type == "local-exec"
}

# Every scripted step the source writes, and what it says runs it.
written contains [f.path, type, name, object.get(step, "interpreter", [])] if {
	some f in lib.opentofu
	some type, named in object.get(f.contents, "resource", {})
	some name, blocks in named
	some block in blocks
	some step in object.get(object.get(block, "provisioner", {}), "local-exec", [])
}

sourced contains [type, name] if some [_, type, name, _] in written

deny contains msg if {
	count(planned) == 0
	msg := "no scripted step is in any plan's configuration, so this checked nothing. If they were all removed, remove this rule with them."
}

deny contains msg if {
	count(lib.opentofu) == 0
	msg := "no .tf file was read, so what runs each scripted step was not checked"
}

deny contains msg if {
	some [address, type, name] in planned
	not [type, name] in sourced
	msg := $"{address}: no .tf file here writes this scripted step, so what runs it was not checked. If its module comes from elsewhere, write the step here, where it can be read."
}

deny contains msg if {
	some [path, type, name, interpreter] in written
	interpreter != bash
	msg := $"{path}: {type}.{name}: scripted steps do not name bash as what runs them. Left to the default the script runs under the machine's /bin/sh, and not every sh has pipefail: such a step runs from one machine and stops at its first line on another. Give the step interpreter = [\"/bin/bash\", \"-c\"]."
}
