package custom.regal.rules.selectors["exclusion-names-its-mutant_test"]

import data.custom.regal.rules.selectors["exclusion-names-its-mutant"] as rule

test_an_exclusion_in_a_selector_that_names_no_mutant_is_refused if {
	r := rule.report with input as regal.parse_module("lib.rego", `package lib

picked contains f if {
	some f in input
	not f.skipped
}
`)
	count(r) == 1
	some v in r
	v.title == "exclusion-names-its-mutant"
	v.location.row == 5
}

test_an_exclusion_that_names_its_mutant_is_not if {
	r := rule.report with input as regal.parse_module("lib.rego", `package lib

picked contains f if {
	some f in input
	not f.skipped # exempts: proved by TestTheConfigurationRulesHold.a-probes-witnesses-taken-for-uses
}
`)
	r == set()
}

test_a_helper_that_picks_no_file_excludes_nothing if {
	r := rule.report with input as regal.parse_module("lib.rego", `package lib

label(l) := "" if not is_string(l)
`)
	r == set()
}

test_a_rule_outside_lib_is_not_asked if {
	r := rule.report with input as regal.parse_module("rules/x.rego", `package rules.x

picked contains f if {
	some f in input
	not f.skipped
}
`)
	r == set()
}
