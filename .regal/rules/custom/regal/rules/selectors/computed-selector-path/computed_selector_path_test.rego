package custom.regal.rules.selectors["computed-selector-path_test"]

import data.custom.regal.rules.selectors["computed-selector-path"] as rule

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

test_a_path_worked_out_as_the_rule_runs_is_refused if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib

deny contains m if {
	some name in ["a", "b"]
	some f in lib.at(concat("/", [name, "c.yml"]))
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
	some v in r
	v.title == "computed-selector-path"
	v.location.file == "rules/x.rego"
	v.location.row == 7
}

test_a_path_written_out_or_named_by_a_constant_is_not if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", `package rules.x

import data.lib as l

config := "c.yml"

deny contains m if {
	some f in l.at("a/c.yml")
	some g in l.at(config)
	m := concat("", [f.path, g.path])
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	r == set()
}

test_a_path_worked_out_is_refused_however_lib_is_named if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

import data.lib as l

deny contains m if {
	some f in l.at(input.where)
	some g in data.lib.at(input.where)
	m := concat("", [f.path, g.path])
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	{v.location.col | some v in r} == {12}
	count(r) == 2
}

test_a_function_returning_a_path_is_worked_out if {
	from_lib := rule.aggregate with input as lib_module
	from_rule := rule.aggregate with input as regal.parse_module("rules/x.rego", ` package rules.x

import data.lib

config(_) := "a.yml"

deny contains m if {
	some f in lib.at(config)
	m := f.path
}
`)
	r := rule.aggregate_report with input.aggregate as filed(from_lib, from_rule)
	count(r) == 1
}
