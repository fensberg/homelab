package rules.weakening_test

import data.rules.weakening
import rego.v1

# A change, as judge.sh hands it over: each file it touches, before and after.
change(files) := with_reasons(files, {})

with_reasons(files, reasons) := [{"path": "change.json", "contents": {"weakening": {"files": files, "proof_reasons": reasons}}}]

file(path, status, before, after) := {"path": path, "status": status, "before": before, "after": after}

code := file("scripts/contractor/main.go", "M", null, null)

doc := file("docs/epochs/16-fast-feedback.md", "M", null, null)

go(tests) := {"tests": tests}

says(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_handed_the_repository_it_says_nothing if {
	count(weakening.deny) == 0 with input as [{"path": "tests/go/x/a_test.go", "contents": {"package": "repo"}}]
	count(weakening.warn) == 0 with input as [{"path": "tests/go/x/a_test.go", "contents": {"package": "repo"}}]
}

test_a_change_that_weakens_nothing_says_nothing if {
	count(weakening.deny) == 0 with input as change([code, doc])
	count(weakening.warn) == 0 with input as change([code, doc])
}

test_a_go_test_removed_beside_code_is_refused_naming_both if {
	gone := file("tests/go/x/a_test.go", "M", go({"Test_a": 2, "Test_b": 1}), go({"Test_a": 2}))
	says(weakening.deny, "1 Go test(s) fewer in tests/go/x: Test_b gone") with input as change([gone, code])
	says(weakening.deny, "scripts/contractor/main.go") with input as change([gone, code])
}

test_a_go_test_removed_alone_is_said_and_passes if {
	gone := file("tests/go/x/a_test.go", "M", go({"Test_a": 2, "Test_b": 1}), go({"Test_a": 2}))
	count(weakening.deny) == 0 with input as change([gone, doc])
	says(weakening.warn, "1 Go test(s) fewer in tests/go/x: Test_b gone") with input as change([gone, doc])
}

test_a_go_test_moved_to_another_file_has_not_gone if {
	from := file("tests/go/x/a_test.go", "M", go({"Test_a": 2, "Test_b": 1}), go({"Test_a": 2}))
	to := file("tests/go/x/b_test.go", "A", null, go({"Test_b": 1}))
	count(weakening.deny) == 0 with input as change([from, to, code])
}

test_a_go_test_with_fewer_assertions_beside_code_is_said_not_refused if {
	edited := file("tests/go/x/a_test.go", "M", go({"Test_a": 3}), go({"Test_a": 1}))
	count(weakening.deny) == 0 with input as change([edited, code])
	says(weakening.warn, "the Go test Test_a keeps 1 of its 3 assertions") with input as change([edited, code])
}

test_a_deny_removed_beside_code_is_refused if {
	rule := file(
		"policy/conftest/rules/x/x.rego", "M",
		{"package": "rules.x", "rules": {"deny": 3}},
		{"package": "rules.x", "rules": {"deny": 2}},
	)
	says(weakening.deny, "1 deny rule(s) of rules.x removed") with input as change([rule, code])
}

test_a_rules_test_removed_beside_code_is_refused if {
	tests := file(
		"policy/conftest/rules/x/x_test.rego", "M",
		{"package": "rules.x_test", "rules": {"test_a": 1, "test_b": 1, "says": 1}},
		{"package": "rules.x_test", "rules": {"test_a": 1, "says": 1}},
	)
	says(weakening.deny, "1 rule test(s) of rules.x_test removed") with input as change([tests, code])
}

test_a_tofu_run_removed_beside_code_is_refused if {
	suite := file(
		"modules/m/tests/a.tftest.hcl", "M",
		{"run": {"one": [{"assert": [{}]}], "two": [{"assert": [{}]}]}},
		{"run": {"one": [{"assert": [{}]}]}},
	)
	says(weakening.deny, "the tofu test run \"two\" in modules/m/tests is removed") with input as change([suite, code])
}

test_a_tofu_run_moved_within_its_suite_has_not_gone if {
	from := file("modules/m/tests/a.tftest.hcl", "M", {"run": {"one": [{}], "two": [{}]}}, {"run": {"one": [{}]}})
	to := file("modules/m/tests/b.tftest.hcl", "A", null, {"run": {"two": [{}]}})
	count(weakening.deny) == 0 with input as change([from, to, code])
}

test_a_tofu_run_with_fewer_asserts_is_said if {
	suite := file(
		"modules/m/tests/a.tftest.hcl", "M",
		{"run": {"one": [{"assert": [{}, {}]}]}},
		{"run": {"one": [{"assert": [{}]}]}},
	)
	count(weakening.deny) == 0 with input as change([suite, code])
	says(weakening.warn, "keeps 1 of its 2 asserts") with input as change([suite, code])
}

precondition(n) := {"resource": {"proxmox_vm": {"cp": [{"lifecycle": [{"precondition": [{} | some _ in numbers.range(1, n)]}]}]}}}

test_a_precondition_removed_with_its_module_alone_passes if {
	module := file("modules/m/main.tf", "M", precondition(2), precondition(1))
	count(weakening.deny) == 0 with input as change([module, doc])
	says(weakening.warn, "1 precondition(s) of resource.proxmox_vm.cp") with input as change([module, doc])
}

test_a_precondition_removed_beside_other_code_is_refused if {
	module := file("modules/m/main.tf", "M", precondition(2), precondition(1))
	says(weakening.deny, "1 precondition(s) of resource.proxmox_vm.cp in modules/m removed") with input as change([module, code])
}

test_a_proof_removed_with_a_reason_alone_passes if {
	proof := file("tests/mutations/Test_x.a.yml", "D", null, null)
	count(weakening.deny) == 0 with input as with_reasons([proof], {"Test_x.a.yml": "the guard went in #1"})
}

test_a_proof_removed_without_a_reason_is_refused if {
	proof := file("tests/mutations/Test_x.a.yml", "D", null, null)
	says(weakening.deny, "Removes-proof: Test_x.a.yml:") with input as change([proof])
}

test_a_renamed_proof_has_not_gone if {
	count(weakening.deny) == 0 with input as change([file("tests/mutations/Test_y.a.yml", "R", null, null), code])
}

# A proof, as its file holds it: what it proves is its guard, and the rule it
# names or else the file it changes.
proving(name, status, doc) := file(
	$"tests/mutations/{name}", status,
	{"D": doc, "A": null}[status],
	{"D": null, "A": doc}[status],
)

of_rule(rule) := {"guard": "Test_g", "rule": rule, "file": "a.yml", "find": "x"}

of_file(path) := {"guard": "Test_g", "file": path, "find": "x"}

test_a_proof_replaced_by_one_of_the_same_rule_has_not_gone if {
	old := proving("Test_g.old.yml", "D", of_rule("one"))
	new := proving("Test_g.new.yml", "A", object.union(of_rule("one"), {"file": "b.yml"}))
	count(weakening.deny) == 0 with input as with_reasons([old, new, code], {"Test_g.old.yml": "new proves it"})
}

test_a_proof_replaced_by_one_of_the_same_file_has_not_gone if {
	old := proving("Test_g.old.yml", "D", of_file("a.rego"))
	new := proving("Test_g.new.yml", "A", of_file("a.rego"))
	count(weakening.deny) == 0 with input as with_reasons([old, new, code], {"Test_g.old.yml": "new proves it"})
}

test_a_proof_replaced_still_says_why if {
	old := proving("Test_g.old.yml", "D", of_rule("one"))
	new := proving("Test_g.new.yml", "A", of_rule("one"))
	says(weakening.deny, "Removes-proof: Test_g.old.yml:") with input as change([old, new, code])
}

test_a_proof_replaced_by_another_rules_is_refused if {
	old := proving("Test_g.old.yml", "D", of_rule("one"))
	new := proving("Test_g.new.yml", "A", of_rule("two"))
	says(weakening.deny, "Test_g.old.yml is removed\nand changes besides") with input as with_reasons([old, new, code], {"Test_g.old.yml": "why"})
}

test_a_proof_replaced_by_another_guards_is_refused if {
	old := proving("Test_g.old.yml", "D", of_file("a.rego"))
	new := proving("Test_h.new.yml", "A", object.union(of_file("a.rego"), {"guard": "Test_h"}))
	says(weakening.deny, "Test_g.old.yml is removed\nand changes besides") with input as with_reasons([old, new, code], {"Test_g.old.yml": "why"})
}

test_two_proofs_replaced_by_one_is_refused if {
	olds := [proving("Test_g.a.yml", "D", of_rule("one")), proving("Test_g.b.yml", "D", of_rule("one"))]
	new := proving("Test_g.new.yml", "A", of_rule("one"))
	says(weakening.deny, "Test_g.b.yml is removed\nand changes besides") with input as with_reasons(array.concat(olds, [new, code]), {"Test_g.a.yml": "why", "Test_g.b.yml": "why"})
}

ledger(entries, ceiling) := {"owed_ceiling": ceiling, "unprovable": entries}

test_an_excuse_added_beside_code_is_refused if {
	excuses := file(
		"tests/mutations.yml", "M",
		ledger([{"path": "a_test.go", "reason": "meta"}], 16),
		ledger([{"path": "a_test.go", "reason": "meta"}, {"path": "b_test.go", "reason": "table"}], 16),
	)
	says(weakening.deny, "tests/mutations.yml excuses more: unprovable b_test.go") with input as change([excuses, code])
}

test_a_ceiling_raised_is_a_weakening if {
	excuses := file("tests/coverage-blocklist.yml", "M", {"ceiling": 14, "blocked": []}, {"ceiling": 15, "blocked": []})
	says(weakening.deny, "raises ceiling from 14 to 15") with input as change([excuses, code])
}

test_an_excuse_reworded_is_not_one_added if {
	excuses := file(
		"tests/mutations.yml", "M",
		ledger([{"path": "a_test.go", "reason": "meta"}], 16),
		ledger([{"path": "a_test.go", "reason": "table"}], 16),
	)
	count(weakening.deny) == 0 with input as change([excuses, code])
}

test_a_suppression_added_beside_code_is_refused if {
	skip := file(".trivyignore.yaml", "M", {"misconfigurations": ["A"]}, {"misconfigurations": ["A", "B"]})
	says(weakening.deny, ".trivyignore.yaml suppresses more: misconfigurations B") with input as change([skip, code])
}

test_a_flaw_accepted_beside_code_is_refused if {
	review := file(".github/dependency-review.yml", "M", {"allow-ghsas": ["GHSA-a"]}, {"allow-ghsas": ["GHSA-a", "GHSA-b"]})
	says(weakening.deny, ".github/dependency-review.yml suppresses more: allow-ghsas GHSA-b") with input as change([review, code])
}

egress(hosts) := {"egress": [{"job": "w.yml/j", "policy": "block", "hosts": hosts, "reason": "why"}]}

test_a_host_added_beside_code_is_refused if {
	list := file("scripts/approved-suppliers.yml", "M", egress(["a:443"]), egress(["a:443", "b:443"]))
	says(weakening.deny, "allows more: egress w.yml/j hosts b:443") with input as change([list, code])
}

test_a_supplier_added_alone_passes if {
	list := file("scripts/approved-suppliers.yml", "M", egress(["a:443"]), egress(["a:443", "b:443"]))
	count(weakening.deny) == 0 with input as change([list, doc])
}

test_a_host_already_held_by_another_job_is_still_one_added if {
	before := {"egress": [{"job": "w.yml/j", "hosts": ["a:443"]}, {"job": "w.yml/k", "hosts": []}]}
	after := {"egress": [{"job": "w.yml/j", "hosts": ["a:443"]}, {"job": "w.yml/k", "hosts": ["a:443"]}]}
	says(weakening.deny, "egress w.yml/k hosts a:443") with input as change([file("scripts/approved-suppliers.yml", "M", before, after), code])
}

test_a_supplier_reworded_is_not_one_added if {
	before := {"egress": [{"job": "w.yml/j", "hosts": ["a:443"], "reason": "one"}]}
	after := {"egress": [{"job": "w.yml/j", "hosts": ["a:443"], "reason": "two"}]}
	count(weakening.deny) == 0 with input as change([file("scripts/approved-suppliers.yml", "M", before, after), code])
}

test_a_host_taken_away_is_not_a_weakening if {
	list := file("scripts/approved-suppliers.yml", "M", egress(["a:443", "b:443"]), egress(["a:443"]))
	count(weakening.deny) == 0 with input as change([list, code])
}

# A list with one source of definitions, at the addresses given.
defines(source, urls) := {"tools": [{"source": source, "version": "V", "schema": concat(" ", urls), "reason": "why"}]}

redefined(before, after) := file("scripts/approved-suppliers.yml", "M", defines("a/a", before), after)

crds := "https://h.example/a/a/v{version}/crds/"

one := $"{crds}one.yaml"

two := $"{crds}two.yaml"

test_another_definition_from_the_same_place_is_not_a_weakening if {
	count(weakening.deny) == 0 with input as change([redefined([one], defines("a/a", [two])), code])
	count(weakening.warn) == 0 with input as change([redefined([one], defines("a/a", [two])), code])
	count(weakening.deny) == 0 with input as change([redefined([one], defines("a/a", [one, two])), code])
}

test_a_definition_from_another_place_is_refused if {
	every url in [
		"https://h.example/a/a/v{version}/other/two.yaml",
		"https://h.example/a/a/main/crds/two.yaml",
		"https://h.example/b/b/v{version}/crds/two.yaml",
		$"{crds}..%2f..%2ftwo.yaml",
		$"{crds}two.yaml?from=b",
		crds,
	] {
		says(weakening.deny, "allows more: tools a/a schema") with input as change([redefined([one], defines("a/a", [one, url])), code])
	}
}

test_a_definition_from_a_new_source_is_refused if {
	says(weakening.deny, "allows more: tools b/b schema") with input as change([redefined([one], defines("b/b", [two])), code])
}

fetches(url) := {"tools": [{"source": "a/a", "version": "V", "schema": one, "fetch": url}]}

test_another_file_of_a_tool_that_runs_is_refused if {
	says(weakening.deny, "allows more: tools a/a fetch") with input as change([file("scripts/approved-suppliers.yml", "M", fetches(one), fetches(two)), code])
}

policy(p) := {"egress": [{"job": "w.yml/j", "policy": p, "hosts": ["a:443"]}]}

test_a_job_held_less_is_a_weakening if {
	says(weakening.deny, "holds w.yml/j less: block becomes audit") with input as change([file("scripts/approved-suppliers.yml", "M", policy("block"), policy("audit")), code])
}

test_a_job_taken_offline_is_held_more_not_less if {
	count(weakening.deny) == 0 with input as change([file("scripts/approved-suppliers.yml", "M", policy("block"), policy("offline")), code])
}

# A job moved offline, beside one that was offline already: the hosts its
# fetch reaches are taken on with it (#1152).
moved(policy_before, hosts_after, fetch_hosts) := file(
	"scripts/approved-suppliers.yml", "M",
	{"egress": [{"job": "w.yml/j", "policy": policy_before, "hosts": ["a:443"]}, {"job": "w.yml/o", "policy": "offline", "hosts": fetch_hosts}]},
	{"egress": [{"job": "w.yml/j", "policy": "offline", "hosts": hosts_after}, {"job": "w.yml/o", "policy": "offline", "hosts": fetch_hosts}]},
)

test_a_job_moved_offline_takes_on_the_fetchs_hosts if {
	count(weakening.deny) == 0 with input as change([moved("block", ["a:443", "f:443"], ["f:443"]), code])
}

test_a_job_moved_offline_with_a_host_no_offline_job_had_is_refused if {
	says(weakening.deny, "allows more: egress w.yml/j hosts n:443") with input as change([moved("block", ["a:443", "f:443", "n:443"], ["f:443"]), code])
}

test_a_job_already_offline_gaining_a_fetch_host_is_refused if {
	says(weakening.deny, "allows more: egress w.yml/j hosts f:443") with input as change([moved("offline", ["a:443", "f:443"], ["f:443"]), code])
}

test_a_job_moved_offline_with_a_host_only_a_blocked_job_had_is_refused if {
	before := {"egress": [{"job": "w.yml/j", "policy": "block", "hosts": ["a:443"]}, {"job": "w.yml/b", "policy": "block", "hosts": ["f:443"]}]}
	after := {"egress": [{"job": "w.yml/j", "policy": "offline", "hosts": ["a:443", "f:443"]}, {"job": "w.yml/b", "policy": "block", "hosts": ["f:443"]}]}
	says(weakening.deny, "allows more: egress w.yml/j hosts f:443") with input as change([file("scripts/approved-suppliers.yml", "M", before, after), code])
}

test_a_blocked_job_gaining_an_offline_jobs_host_is_refused if {
	before := {"egress": [{"job": "w.yml/j", "policy": "block", "hosts": ["a:443"]}, {"job": "w.yml/o", "policy": "offline", "hosts": ["f:443"]}]}
	after := {"egress": [{"job": "w.yml/j", "policy": "block", "hosts": ["a:443", "f:443"]}, {"job": "w.yml/o", "policy": "offline", "hosts": ["f:443"]}]}
	says(weakening.deny, "allows more: egress w.yml/j hosts f:443") with input as change([file("scripts/approved-suppliers.yml", "M", before, after), code])
}

test_a_go_test_renamed_has_not_gone if {
	renamed := file("tests/go/x/a_test.go", "M", go({"Test_a": 1, "Test_old": 1}), go({"Test_a": 1, "Test_new": 1}))
	count(weakening.deny) == 0 with input as change([renamed, code])
}

test_a_rules_test_renamed_has_not_gone if {
	renamed := file(
		"policy/conftest/rules/x/x_test.rego", "M",
		{"package": "rules.x_test", "rules": {"test_a": 1, "test_old": 1}},
		{"package": "rules.x_test", "rules": {"test_a": 1, "test_new": 1}},
	)
	count(weakening.deny) == 0 with input as change([renamed, code])
}

test_a_document_that_is_not_markdown_is_prose if {
	gone := file("tests/go/x/a_test.go", "M", go({"Test_a": 2, "Test_b": 1}), go({"Test_a": 2}))
	count(weakening.deny) == 0 with input as change([gone, file("docs/diagram.svg", "M", null, null)])
}

allowlist(paths) := {"allowlists": [{"description": "why", "paths": paths}]}

test_a_suppression_named_by_nothing_but_what_it_holds_is_read if {
	skip := file(".gitleaks.toml", "M", allowlist(["a.json"]), allowlist(["a.json", "b.json"]))
	says(weakening.deny, ".gitleaks.toml suppresses more: allowlists  b.json") with input as change([skip, code])
}

# zizmor's configuration holds its exemptions by audit, under rules, rather
# than as a list: an ignore, a policy loosened, an audit disabled (#1104).
zizmor(rules) := {"rules": rules}

test_a_zizmor_exemption_added_beside_code_is_refused if {
	skip := file(".github/zizmor.yml", "M", zizmor({}), zizmor({"template-injection": {"ignore": ["x.yml:3"]}}))
	says(weakening.deny, ".github/zizmor.yml suppresses more: template-injection ignore x.yml:3") with input as change([skip, code])
}

test_a_zizmor_audit_disabled_is_a_suppression if {
	off := file(".github/zizmor.yml", "M", zizmor({}), zizmor({"unpinned-uses": {"disable": true}}))
	says(weakening.deny, ".github/zizmor.yml suppresses more: unpinned-uses disable true") with input as change([off, code])
}

test_a_zizmor_exemption_added_alone_passes if {
	skip := file(".github/zizmor.yml", "M", zizmor({}), zizmor({"template-injection": {"ignore": ["x.yml:3"]}}))
	count(weakening.deny) == 0 with input as change([skip, doc])
	says(weakening.warn, ".github/zizmor.yml suppresses more") with input as change([skip, doc])
}

test_a_zizmor_exemption_removed_weakens_nothing if {
	kept := file(".github/zizmor.yml", "M", zizmor({"template-injection": {"ignore": ["x.yml:3"]}}), zizmor({}))
	count(weakening.deny) == 0 with input as change([kept, code])
}

# A host added for a job may come with that job's workflow file, as a check
# taken out of a module comes with its .tf: the job and its reach are one
# thing to approve (#1104). Nothing else comes with it.
workflow := file(".github/workflows/w.yml", "M", null, null)

test_a_host_added_with_its_jobs_workflow_is_said_and_passes if {
	list := file("scripts/approved-suppliers.yml", "M", egress(["a:443"]), egress(["a:443", "b:443"]))
	count(weakening.deny) == 0 with input as change([list, workflow, doc])
	says(weakening.warn, "allows more: egress w.yml/j hosts b:443") with input as change([list, workflow, doc])
}

test_a_host_added_with_another_workflow_is_refused if {
	list := file("scripts/approved-suppliers.yml", "M", egress(["a:443"]), egress(["a:443", "b:443"]))
	other := file(".github/workflows/v.yml", "M", null, null)
	says(weakening.deny, ".github/workflows/v.yml") with input as change([list, other])
}

test_a_job_held_less_does_not_bring_its_workflow if {
	before := {"egress": [{"job": "w.yml/j", "policy": "block", "hosts": ["a:443"]}]}
	after := {"egress": [{"job": "w.yml/j", "policy": "audit", "hosts": ["a:443"]}]}
	says(weakening.deny, ".github/workflows/w.yml") with input as change([file("scripts/approved-suppliers.yml", "M", before, after), workflow])
}

test_a_supplier_added_does_not_bring_a_workflow if {
	before := {"suppliers": [{"host": "a:443", "reason": "why"}]}
	after := {"suppliers": [{"host": "a:443", "reason": "why"}, {"host": "w.yml/j", "reason": "why"}]}
	says(weakening.deny, ".github/workflows/w.yml") with input as change([file("scripts/approved-suppliers.yml", "M", before, after), workflow])
}

# A retirement: a guard goes with what it guarded, and every other file only
# loses (#1135).
lost(path, added) := object.union(file(path, "M", null, null), {"added": added})

a_guard_gone := file("tests/go/x/a_test.go", "M", go({"Test_a": 1, "Test_b": 1}), go({"Test_a": 1}))

test_a_guard_retired_with_what_it_guarded_is_said_and_passes if {
	gone := object.union(file("scripts/x/comment.go", "D", null, null), {"added": 0})
	trimmed := lost("scripts/x/main.go", 0)
	count(weakening.deny) == 0 with input as change([a_guard_gone, gone, trimmed, doc])
	says(weakening.warn, "retires something with its checks: 1 Go test(s) fewer in tests/go/x: Test_b gone") with input as change([a_guard_gone, gone, trimmed, doc])
	says(weakening.warn, "only loses: scripts/x/comment.go, scripts/x/main.go") with input as change([a_guard_gone, gone, trimmed, doc])
}

test_a_retirement_that_gains_one_line_is_refused_naming_it if {
	gone := object.union(file("scripts/x/comment.go", "D", null, null), {"added": 0})
	says(weakening.deny, "scripts/x/main.go") with input as change([a_guard_gone, gone, lost("scripts/x/main.go", 1)])
	not says(weakening.deny, "scripts/x/comment.go") with input as change([a_guard_gone, gone, lost("scripts/x/main.go", 1)])
}

test_a_file_the_judge_did_not_count_is_read_as_gaining if {
	says(weakening.deny, "scripts/x/main.go") with input as change([a_guard_gone, lost("scripts/x/main.go", null)])
	says(weakening.deny, "scripts/x/main.go") with input as change([a_guard_gone, file("scripts/x/main.go", "M", null, null)])
}

test_a_file_that_only_loses_beside_nothing_weakened_says_nothing if {
	count(weakening.deny) == 0 with input as change([lost("scripts/x/main.go", 0)])
	count(weakening.warn) == 0 with input as change([lost("scripts/x/main.go", 0)])
}

# The coverage floors (#1132): a floor lowered or taken away is a weakening,
# and the baseline is a file that checks, so it comes with one.
floors(languages, tiers) := {"_comment": ["why"], "baselines": languages, "tiers": tiers}

baseline(before, after) := file("tests/coverage-baseline.json", "M", before, after)

test_a_coverage_floor_lowered_beside_code_is_refused if {
	lowered := baseline(floors({"go/x": 75.7}, {"js": 24}), floors({"go/x": 67.5}, {"js": 24}))
	says(weakening.deny, "tests/coverage-baseline.json lowers the baselines floor of go/x from 75.7 to 67.5") with input as change([lowered, code])
}

test_a_tier_floor_lowered_alone_is_said_and_passes if {
	lowered := baseline(floors({"go/x": 75.7}, {"js": 24}), floors({"go/x": 75.7}, {"js": 20}))
	count(weakening.deny) == 0 with input as change([lowered, doc])
	says(weakening.warn, "lowers the tiers floor of js from 24 to 20") with input as change([lowered, doc])
}

test_a_coverage_floor_taken_away_is_a_weakening if {
	gone := baseline(floors({"go/x": 75.7, "go/y": 50}, {}), floors({"go/y": 50}, {}))
	says(weakening.deny, "takes away the baselines floor of go/x, 75.7") with input as change([gone, code])
}

test_a_coverage_floor_raised_or_a_note_added_is_not_a_weakening if {
	raised := baseline(floors({"go/x": 75.7}, {"js": 24}), {"_comment": ["why", "and why now"], "baselines": {"go/x": 80}, "tiers": {"js": 24}})
	count(weakening.deny) == 0 with input as change([raised, code])
	count(weakening.warn) == 0 with input as change([raised, code])
}

test_a_floor_lowered_with_the_retirement_that_lowers_it_passes if {
	lowered := baseline(floors({"go/x": 75.7}, {}), floors({"go/x": 67.5}, {}))
	gone := object.union(file("scripts/x/comment.go", "D", null, null), {"added": 0})
	count(weakening.deny) == 0 with input as change([a_guard_gone, lowered, gone])
}
