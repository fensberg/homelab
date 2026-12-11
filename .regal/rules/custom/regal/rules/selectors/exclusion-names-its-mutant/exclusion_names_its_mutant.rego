# METADATA
# description: An exclusion in a selector of lib names the mutant that shows it exempts something
# custom:
#   category: selectors
package custom.regal.rules.selectors["exclusion-names-its-mutant"]

import data.custom.regal.places
import data.custom.regal.selectors
import data.regal.ast
import data.regal.result

# An exclusion in a selector exempts what it excludes from every rule that
# reads through it, so it is a silencing: it says, on its line, which mutant
# takes it out and is refused (tests/silencers.yml). A helper that picks no
# file excludes nothing from anybody.
report contains violation if {
	selectors.package_name == "lib"
	some rule in input.rules
	count(places.base(selectors.lib_rules, rule.head.ref[0].value)) > 0
	some expr in rule.body
	expr.negated
	not _marked(selectors.row_col(expr.location)[0])
	violation := result.fail(rego.metadata.chain(), result.location(expr))
}

_marked(row) if {
	some comment in ast.comments_decoded
	comment.row == row
	contains(comment.text, "exempts: proved by ")
}
