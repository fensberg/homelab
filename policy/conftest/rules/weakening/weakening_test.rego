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
	skip := file(".checkov.yaml", "M", {"skip-check": ["CKV_A"]}, {"skip-check": ["CKV_A", "CKV_B"]})
	says(weakening.deny, ".checkov.yaml suppresses more: skip-check CKV_B") with input as change([skip, code])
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

policy(p) := {"egress": [{"job": "w.yml/j", "policy": p, "hosts": ["a:443"]}]}

test_a_job_held_less_is_a_weakening if {
	says(weakening.deny, "holds w.yml/j less: block becomes audit") with input as change([file("scripts/approved-suppliers.yml", "M", policy("block"), policy("audit")), code])
}

test_a_job_taken_offline_is_held_more_not_less if {
	count(weakening.deny) == 0 with input as change([file("scripts/approved-suppliers.yml", "M", policy("block"), policy("offline")), code])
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
