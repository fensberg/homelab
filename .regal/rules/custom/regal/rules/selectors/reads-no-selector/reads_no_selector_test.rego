package custom.regal.rules.selectors["reads-no-selector_test"]

import data.custom.regal.rules.selectors["reads-no-selector"] as rule

lib_module := regal.parse_module("lib.rego", `package lib

at(path) := [f | some f in input; f.path == path]

workflows := at(".github/workflows/x.yml")

everything := [f | some f in input]

known := {"a.yml"}

paths_of(x) := [f.path | some f in everything][x]

first(x) := at("a.yml")[x]
`)

# Entries as Regal hands them on, each with the file it came from.
filed(from_lib, from_rule) := {object.union(e, {"aggregate_source": {"file": file}}) |
	some [entries, file] in [[from_lib, "lib.rego"], [from_rule, "rules/x.rego"]]
	some e in entries
}

test_a_rule_reading_through_no_selector_is_refused if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	some f in input
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
	some v in r
	v.title == "reads-no-selector"
	v.location.row == 1
}

test_a_rule_reading_through_a_selector_is_not if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	count(lib.workflows) == 0
	m := "nothing"
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	r == set()
}

test_a_rule_reading_only_what_lib_knows_without_the_input_is_refused if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	some m in lib.known
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}

test_a_rule_reading_through_a_selector_of_the_whole_input_is_not if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	count(lib.everything) == 0
	m := "nothing"
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	r == set()
}

test_a_rule_reading_through_a_helper_reads_where_its_selectors_do if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

import data.lib

deny contains m if {
	m := lib.paths_of(0)
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	r == set()
}

test_a_helper_reaching_only_a_selector_that_picks_by_path_reads_nowhere_named if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

import data.lib

deny contains m if {
	m := lib.first(0).path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}

test_a_rules_tests_are_not_a_rule if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x_test

import data.lib

test_x if {
	true
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	r == set()
}

test_a_package_other_than_lib_is_no_selector if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

deny contains m if {
	count(data.other.workflows) == 0
	m := "nothing"
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}
