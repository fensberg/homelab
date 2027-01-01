package rules.plan_variables_handed_on_test

import data.rules.plan_variables_handed_on as rule
import rego.v1

plan(scope, expressions) := {"path": $"/tmp/plans/{scope}/a-root.plan.json", "contents": {"configuration": {"root_module": {
	"variables": {"shared": {}, "the_roots": {}},
	"module_calls": {"m": {
		"expressions": expressions,
		"module": {"variables": {"shared": {}, "the_modules": {}}},
	}},
}}}}

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_a_variable_passed_on_passes if {
	count(rule.deny) == 0 with input as [plan("site", {"shared": {"references": ["var.shared"]}})]
}

test_a_variable_not_passed_on_is_refused if {
	denies(rule.deny, "declares \"shared\" and so does the module m") with input as [plan("site", {})]
}

test_another_value_in_its_place_is_refused if {
	denies(rule.deny, "does not pass it on") with input as [plan("site", {"shared": {"constant_value": null}})]
	denies(rule.deny, "does not pass it on") with input as [plan("site", {"shared": {"references": ["var.the_roots"]}})]
}

test_reading_nothing_is_refused if {
	denies(rule.deny, "no variable was found") with input as []
	denies(rule.deny, "no variable was found") with input as [plan("estate", {})]
}
