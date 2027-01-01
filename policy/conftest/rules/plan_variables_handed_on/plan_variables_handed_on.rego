# What a site's root is handed for its module, the module is given.
#
# WHY. The contractor hands a root its answers as variables: which site, and
# what each machine runs, so that a converge leaves every machine at its own
# version (#1520). A root that declares one and does not pass it on plans and
# applies without a word. The module's own default stands, and the default for
# what the machines run is the release's: every machine would be moved at once.
#
# So a variable the root and the module it calls both declare is an argument
# of that call, written from it. One only the root has is the root's own, and
# is asked nothing of.
package rules.plan_variables_handed_on

import data.lib
import rego.v1

both contains [path, name, called, call] if {
	some [path, called, call] in lib.plan_module_calls
	lib.plan_scope(path) == "site"
	some name, _ in object.get(object.get(call, "module", {}), "variables", {})
	lib.plan_variables[[path, name, _, _]]
}

deny contains msg if {
	count(both) == 0
	msg := "no variable was found that a site's root and its module both declare, so none was held to being handed on"
}

deny contains msg if {
	some [path, name, called, call] in both
	references := object.get(object.get(object.get(call, "expressions", {}), name, {}), "references", [])
	not $"var.{name}" in references
	msg := $"{path} declares \"{name}\" and so does the module {called}, and the call does not pass it on. The module then runs on its own default, and nothing says so"
}
