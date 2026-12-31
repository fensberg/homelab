package rules.majors_are_named_test

import data.rules.majors_are_named
import rego.v1

# A change, as judge.sh hands it over: each file it touches, before and after.
change(files) := [{"path": "change.json", "contents": {"weakening": {"files": files, "proof_reasons": {}}}}]

file(path, before, after) := {"path": path, "status": "M", "before": before, "after": after}

says(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

# uv's lock: the tools our own file names, with what each is held to, and every
# package by its version and what it asks for.
uv(tools, packages) := {"package": array.concat(
	[{"name": "ours", "version": "0", "source": {"virtual": "."}, "metadata": {"requires-dev": {name: [{"name": name, "specifier": at}] | some name, at in tools}}}],
	[{"name": name, "version": p[0], "source": {"registry": "r"}, "dependencies": [{"name": d} | some d in p[1]]} | some name, p in packages],
)}

uv_lock(before, after) := file("scripts/python/uv.lock", before, after)

date(at) := uv({"kubernetes": "==37.0.3"}, {"kubernetes": ["37.0.3", ["python-dateutil"]], "python-dateutil": [at, []]})

test_a_major_only_the_lock_names_is_refused if {
	msgs := majors_are_named.deny with input as change([uv_lock(date("2.9.0.post0"), date("4.0.0"))])
	count(msgs) == 1
	says(msgs, "python-dateutil goes from 2 to 4 in scripts/python/uv.lock")
}

test_a_minor_only_the_lock_names_passes if {
	count(majors_are_named.deny) == 0 with input as change([uv_lock(date("2.9.0"), date("2.10.1"))])
}

test_a_major_brought_by_a_tool_that_moved_passes if {
	before := uv({"k": "==1.0"}, {"k": ["1.0", ["mid"]], "mid": ["1.0", ["deep"]], "deep": ["1.0", []]})
	after := uv({"k": "==1.1"}, {"k": ["1.1", ["mid"]], "mid": ["1.1", ["deep"]], "deep": ["2.0", []]})
	count(majors_are_named.deny) == 0 with input as change([uv_lock(before, after)])
}

test_a_major_beside_a_tool_that_does_not_bring_it_is_refused if {
	before := uv({"k": "==1.0", "z": "==1.0"}, {"k": ["1.0", ["deep"]], "z": ["1.0", []], "deep": ["1.0", []]})
	after := uv({"k": "==1.0", "z": "==1.1"}, {"k": ["1.0", ["deep"]], "z": ["1.1", []], "deep": ["2.0", []]})
	says(majors_are_named.deny, "deep goes from 1 to 2") with input as change([uv_lock(before, after)])
}

test_a_major_named_in_our_own_file_passes if {
	after := uv({"kubernetes": "==37.0.3", "python-dateutil": "==4.0.0"}, {"kubernetes": ["37.0.3", ["python-dateutil"]], "python-dateutil": ["4.0.0", []]})
	count(majors_are_named.deny) == 0 with input as change([uv_lock(date("2.9.0"), after)])
}

test_a_package_that_is_new_is_no_update if {
	after := uv({"kubernetes": "==37.0.3"}, {"kubernetes": ["37.0.3", ["python-dateutil"]], "python-dateutil": ["2.9.0", ["tzdata"]], "tzdata": ["7.1", []]})
	count(majors_are_named.deny) == 0 with input as change([uv_lock(date("2.9.0"), after)])
}

# certifi and tzdata are numbered by the year.
test_a_new_year_is_no_major if {
	count(majors_are_named.deny) == 0 with input as change([uv_lock(date("2026.6"), date("2027.1"))])
	says(majors_are_named.deny, "goes from 4 to 2027") with input as change([uv_lock(date("4.0"), date("2027.1"))])
}

pnpm(specifier, tool, nested) := {
	"importers": {".": {"devDependencies": {"@a/tool": {"specifier": specifier, "version": tool}}}},
	"packages": {$"@a/tool@{tool}": {}, $"nested@{nested}": {}},
	"snapshots": {$"@a/tool@{tool}(peer@1.0.0)": {"dependencies": {"nested": nested}}, $"nested@{nested}": {}},
}

pnpm_lock(before, after) := file("pnpm-lock.yaml", before, after)

test_a_major_only_pnpms_lock_names_is_refused if {
	says(majors_are_named.deny, "nested goes from 1 to 2 in pnpm-lock.yaml") with input as change([pnpm_lock(pnpm("1.0.0", "1.0.0", "1.4.0"), pnpm("1.0.0", "1.0.0", "2.0.0"))])
}

test_a_major_brought_by_an_npm_package_that_moved_passes if {
	count(majors_are_named.deny) == 0 with input as change([pnpm_lock(pnpm("1.0.0", "1.0.0", "1.4.0"), pnpm("1.1.0", "1.1.0", "2.0.0"))])
}

test_a_major_forced_in_pnpms_settings_passes if {
	after := object.union(pnpm("1.0.0", "1.0.0", "2.0.0"), {"overrides": {"nested": "2.0.0"}})
	count(majors_are_named.deny) == 0 with input as change([pnpm_lock(pnpm("1.0.0", "1.0.0", "1.4.0"), after)])
}

# npm holds one package at several majors at once. One more is a new one.
test_a_second_major_beside_the_first_is_refused if {
	after := object.union(pnpm("1.0.0", "1.0.0", "1.4.0"), {"packages": {"nested@3.0.0": {}}})
	says(majors_are_named.deny, "nested goes from 1 to 3") with input as change([pnpm_lock(pnpm("1.0.0", "1.0.0", "1.4.0"), after)])
}

test_a_lock_that_was_not_read_is_refused if {
	says(majors_are_named.deny, "scripts/python/uv.lock after this change") with input as change([uv_lock(date("2.9.0"), null)])
	says(majors_are_named.deny, "pnpm-lock.yaml before this change") with input as change([pnpm_lock({}, pnpm("1.0.0", "1.0.0", "1.4.0"))])
}

test_a_lock_that_comes_or_goes_moves_nothing if {
	came := object.union(uv_lock(null, date("4.0.0")), {"status": "A"})
	count(majors_are_named.deny) == 0 with input as change([came])
	went := object.union(uv_lock(date("4.0.0"), null), {"status": "D"})
	count(majors_are_named.deny) == 0 with input as change([went])
}

test_another_file_is_not_looked_at if {
	count(majors_are_named.deny) == 0 with input as change([file("package.json", null, null)])
	count(majors_are_named.deny) == 0 with input as []
}
