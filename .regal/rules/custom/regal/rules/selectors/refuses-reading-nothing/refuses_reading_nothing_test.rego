package custom.regal.rules.selectors["refuses-reading-nothing_test"]

import data.custom.regal.rules.selectors["refuses-reading-nothing"] as rule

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

test_a_place_nothing_refuses_reading_nothing_is_refused if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	some f in lib.at("a.yml")
	f.contents.bad
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
	some v in r
	v.title == "refuses-reading-nothing"
	contains(v.description, `lib.at("a.yml")`)
	v.location.row == 6
}

test_a_count_in_a_deny_that_iterates_refuses_nothing if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	some f in lib.at("a.yml")
	count(lib.workflows) == 0
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	{v.description | some v in r} == {
		`Nothing refuses lib.at("a.yml") reading nothing: write a deny that fires when it reads nothing there, by count(...) == 0 or by not`,
		`Nothing refuses lib.workflows reading nothing: write a deny that fires when it reads nothing there, by count(...) == 0 or by not`,
	}
}

test_a_count_or_a_not_through_the_rules_of_the_file_refuses if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

config := "a.yml"

read := [f | some f in lib.at(config)]

flows contains file if some file, _ in lib.workflows

deny contains m if {
	count(read) != 1
	m := "a.yml was not read"
}

deny contains m if {
	not flows["x.yml"]
	m := "x.yml was not read"
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	r == set()
}

test_only_a_deny_refuses if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

import data.lib as l

read_nothing if count(l.workflows) == 0

deny contains m if {
	some f in l.workflows
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}

test_a_deny_that_walks_iterates if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

import data.lib

deny contains m if {
	walk(lib.workflows, [_, v])
	count(lib.workflows) == 0
	m := v
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}

test_a_place_read_through_data_is_a_place if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

deny contains m if {
	some f in data.lib.workflows
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}
