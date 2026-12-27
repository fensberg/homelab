# A weakening comes alone (#1067, decided 2026-12-18).
#
# WHY. The guards guard the code: a change that breaks a property fails
# them. Nothing guards the guards the same way, because a change that
# weakens one passes by construction - a deleted assertion is three green
# lines and a smaller file. Edits to a guard are held by its mutation proof
# (test / mutation): a guard weakened past catching its own mutant fails.
# What no proof can hold is a guard that is not there any more, and an
# allowance widened beside it. Those are what this judges.
#
# WHAT IT REFUSES. A change that weakens the checks and does anything else
# besides. A weakening is:
#
#   - a guard that goes away: a Go test or a rule's test (fewer in its
#     package: one renamed has not gone), a deny rule, a tofu
#     test's run block, a precondition, postcondition or validation, a
#     mutation proof;
#   - an excuse added: an entry in the mutation ledger's or the coverage
#     blocklist's, or either's ceiling raised;
#   - a floor lowered or taken away in tests/coverage-baseline.json: a
#     language's coverage or a tier's count of tests (#1132);
#   - a supplier or a host added to scripts/approved-suppliers.yml, or a
#     suppression added (.trivyignore.yaml, .gitleaks.toml,
#     .github/zizmor.yml, .github/dependency-review.yml). Not the hosts of the offline fetch a job takes
#     on as it is moved offline, which an offline job named already (#1152).
#
# Alone means the change touches only files that check (tests, rules, the
# lists, the suppressions, the suppliers), the files the weakening is in -
# a module's .tf for its checks, a job's workflow for the hosts it is given
# - and prose. Then the whole diff is the weakening, and the approval of it is
# the acknowledgement: no conversation, no second click.
#
# A retirement is alone too: every other file it touches only loses lines,
# or goes. A guard whose only subject goes with it can go neither first, which
# leaves the subject unguarded and its floors to lower beside it, nor after,
# when it fails on what is no longer there (#1135). A change that only
# removes is still the whole of what is approved. One line gained anywhere
# but the checks and prose, and it is a weakening beside other work again.
#
# What is left is the operator's to let through, by GitHub's bypass of the
# ruleset that requires this check (weakening, in
# management/estate/repository/rulesets.tf). It is meant to be rare: a
# bypass that keeps happening says this rule is wrong.
#
# A guard that stays and has fewer assertions is said, not refused.
#
# WHAT IT READS. Not the repository: one document, lib.weakening, which
# scripts/tasks/gate/weakening/judge.sh makes from git, Semgrep, OPA and
# Conftest's own parsers - every file the change touches, parsed as it was
# before and as it is after. Handed the repository's files, as every rule
# here is, it finds no such document and says nothing. A revert is read
# against main as it was before the merge it reverts, by the script, so a
# return to what was already approved weakens nothing.
package rules.weakening

import data.lib
import rego.v1

change := lib.weakening

# --- What kind of file each is -------------------------------------------

prose(path) if endswith(path, ".md")

prose(path) if startswith(path, "docs/")

go_tests(path) if endswith(path, "_test.go")

rules_file(path) if endswith(path, ".rego")

tofu_tests(path) if endswith(path, ".tftest.hcl")

tofu(path) if endswith(path, ".tf")

proof(path) if {
	startswith(path, "tests/mutations/")
	endswith(path, ".yml")
}

excuses := {"tests/mutations.yml", "tests/coverage-blocklist.yml"}

floors_file := "tests/coverage-baseline.json"

suppressions := {".trivyignore.yaml", ".gitleaks.toml", ".github/dependency-review.yml", zizmor_config}

# zizmor holds its exemptions by audit under rules, a map rather than a list:
# each value under an audit is one, an ignore, a policy or a disable (#1104).
zizmor_config := ".github/zizmor.yml"

suppliers := "scripts/approved-suppliers.yml"

checks(path) if go_tests(path)

checks(path) if rules_file(path)

checks(path) if tofu_tests(path)

checks(path) if proof(path)

checks(path) if path in excuses

checks(path) if path in suppressions

checks(path) if path == suppliers

checks(path) if path == floors_file

# A file that only loses: gone, or gaining no line, as judge.sh counts them.
# A count it did not find is not a count of none.
only_loses(f) if f.status == "D"

only_loses(f) if f.added == 0

# --- What each side of the change holds ----------------------------------

# Go tests, from Semgrep: each test by name, and its assertions. Counted by
# the package (the directory) they are in, so a test renamed or moved within
# it has not gone: a name here is a sentence, and sentences are reworded.
go_tests_in(which, d) := {name |
	some f in change.files
	go_tests(f.path)
	dir(f.path) == d
	some name, _ in object.get(object.get(f, which, {}), "tests", {})
}

go_dirs contains dir(f.path) if {
	some f in change.files
	go_tests(f.path)
}

go_names(which) := {name |
	some d in go_dirs
	some name in go_tests_in(which, d)
}

go_assertions(which, name) := sum([n |
	some f in change.files
	go_tests(f.path)
	n := object.get(object.get(f, which, {}), "tests", {})[name]
])

# Rules and their tests, counted by package, from OPA's parser.
rule_heads(which) := {[pkg, kind] |
	some f in change.files
	rules_file(f.path)
	doc := object.get(f, which, {})
	pkg := doc.package
	some head, _ in doc.rules
	kind := guarding(head)
}

guarding("deny") := "deny"

guarding(head) := "test" if startswith(head, "test_")

# By package and kind, as Go tests are by package: a rule test renamed has
# not gone.
rule_count(which, pkg, kind) := sum([n |
	some f in change.files
	rules_file(f.path)
	doc := object.get(f, which, {})
	doc.package == pkg
	some head, n in doc.rules
	guarding(head) == kind
])

dir(path) := concat("/", array.slice(split(path, "/"), 0, count(split(path, "/")) - 1))

# A tofu test's run blocks, by directory and name: tofu test reads every
# file of a directory as one suite, so a block moved between files has not
# gone.
runs(which) := {[dir(f.path), name] |
	some f in change.files
	tofu_tests(f.path)
	some name, _ in object.get(object.get(f, which, {}), "run", {})
}

asserts(which, d, name) := sum([count(object.get(block, "assert", [])) |
	some f in change.files
	tofu_tests(f.path)
	dir(f.path) == d
	some block in object.get(object.get(f, which, {}), "run", {})[name]
])

# OpenTofu's own checks, counted by the block they are in.
tofu_check_kinds := {"precondition", "postcondition", "validation"}

tofu_checks(which) := {[dir(f.path), address, kind] |
	some f in change.files
	tofu(f.path)
	walk(object.get(f, which, {}), [path, value])
	count(path) > 0
	kind := path[count(path) - 1]
	kind in tofu_check_kinds
	is_array(value)
	address := block_address(path)
}

tofu_check_count(which, d, address, kind) := sum([count(value) |
	some f in change.files
	tofu(f.path)
	dir(f.path) == d
	walk(object.get(f, which, {}), [path, value])
	count(path) > 0
	path[count(path) - 1] == kind
	is_array(value)
	block_address(path) == address
])

# The block a check is in, by its labels: lifecycle is where a resource
# keeps them, not part of its name.
block_address(path) := concat(".", [s |
	some s in array.slice(path, 0, count(path) - 1)
	is_string(s)
	s != "lifecycle"
])

file_named(path) := [f | some f in change.files; f.path == path]

# The entries of a list file: each section's entries by what names them,
# with every value that is not a sentence about it. A reason reworded is
# not an entry added.
descriptive := {"reason", "what", "why", "description", "statement", "comment", "note", "closed_by"}

names_an_entry := ["job", "group", "source", "host", "url", "repo", "action", "path", "id"]

owner(entry) := entry if not is_object(entry)

owner(entry) := name if {
	is_object(entry)
	names := [v | some k in names_an_entry; v := object.get(entry, k, null); is_string(v)]
	count(names) > 0
	name := names[0]
}

owner(entry) := "" if {
	is_object(entry)
	count([k | some k in names_an_entry; is_string(object.get(entry, k, null))]) == 0
}

entries(doc) := {[section, owner(entry), concat("/", [s | some s in path; is_string(s)]), value] |
	some section, list in doc
	is_array(list)
	some entry in list
	walk(entry, [path, value])
	not is_object(value)
	not is_array(value)
	not is_number(value)
	not some_descriptive(path)
}

some_descriptive(path) if {
	some step in path
	step in descriptive
}

some_descriptive(path) if "policy" in path

# How far a job's reach is held, from most to least: with no network at all,
# to the hosts it names, to anywhere with each reach logged. A job moved down
# this list is held less.
held := {"offline": 0, "block": 1, "audit": 2}

policies(which) := {entry.job: entry.policy |
	some f in file_named(suppliers)
	some entry in object.get(object.get(f, which, {}), "egress", [])
	is_string(entry.job)
	is_string(entry.policy)
}

entries_of(path, which) := entries(object.get(file_named(path)[0], which, {})) if count(file_named(path)) > 0

entries_of(path, _) := set() if count(file_named(path)) == 0

zizmor_rules(which) := {[audit, concat("/", [s | some s in path; is_string(s)]), value] |
	some f in file_named(zizmor_config)
	some audit, rule in object.get(object.get(f, which, {}), "rules", {})
	walk(rule, [path, value])
	not is_object(value)
	not is_array(value)
}

# Each floor by its section and name: a language's coverage, a tier's tests.
floors(which) := {[section, key]: n |
	some f in file_named(floors_file)
	some section, named in object.get(f, which, {})
	is_object(named)
	some key, n in named
	is_number(n)
}

ceilings(path, which) := {key: n |
	some f in file_named(path)
	some key, n in object.get(f, which, {})
	is_number(n)
}

# --- What the change weakens ---------------------------------------------

what_rule_lost(pkg, "deny", n) := $"{n} deny rule(s) of {pkg} removed"

what_rule_lost(pkg, "test", n) := $"{n} rule test(s) of {pkg} removed"

weakens contains $"{count(before) - count(after)} Go test(s) fewer in {d}: {concat(", ", sort([n | some n in before; not n in after]))} gone" if {
	some d in go_dirs
	before := go_tests_in("before", d)
	after := go_tests_in("after", d)
	count(after) < count(before)
}

weakens contains msg if {
	some [pkg, kind] in rule_heads("before")
	after := rule_count("after", pkg, kind)
	before := rule_count("before", pkg, kind)
	after < before
	msg := what_rule_lost(pkg, kind, before - after)
}

weakens contains $"the tofu test run \"{name}\" in {d} is removed" if {
	some [d, name] in runs("before")
	not [d, name] in runs("after")
}

weakens contains $"{before - after} {kind}(s) of {address} in {d} removed" if {
	some [d, address, kind] in tofu_checks("before")
	before := tofu_check_count("before", d, address, kind)
	after := tofu_check_count("after", d, address, kind)
	after < before
}

weakens contains $"the mutation proof {f.path} is removed" if {
	some f in change.files
	proof(f.path)
	f.status == "D"
}

weakens contains $"{path} excuses more: {entry[0]} {entry[1]}" if {
	some path in excuses
	some entry in entries_of(path, "after")
	not entry in entries_of(path, "before")
}

weakens contains $"{path} raises {key} from {before} to {after}" if {
	some path in excuses
	some key, after in ceilings(path, "after")
	before := ceilings(path, "before")[key]
	after > before
}

weakens contains $"{floors_file} lowers the {section} floor of {key} from {before} to {after}" if {
	some [section, key], before in floors("before")
	after := floors("after")[[section, key]]
	after < before
}

weakens contains $"{floors_file} takes away the {section} floor of {key}, {before}" if {
	some [section, key], before in floors("before")
	not [section, key] in object.keys(floors("after"))
}

weakens contains $"{path} suppresses more: {entry[0]} {entry[1]} {entry[3]}" if {
	some path in suppressions
	some entry in entries_of(path, "after")
	not entry in entries_of(path, "before")
}

weakens contains $"{zizmor_config} suppresses more: {entry[0]} {entry[1]} {entry[2]}" if {
	some entry in zizmor_rules("after")
	not entry in zizmor_rules("before")
}

weakens contains $"{suppliers} allows more: {entry[0]} {entry[1]} {entry[2]} {entry[3]}" if {
	some entry in entries_of(suppliers, "after")
	not entry in entries_of(suppliers, "before")
	not offline_fetch_host(entry)
}

weakens contains $"{suppliers} holds {job} less: {before} becomes {after}" if {
	some job, after in policies("after")
	before := policies("before")[job]
	object.get(held, after, 3) > object.get(held, before, 3)
}

# A job moved offline is held more: its code reaches nothing. Its entry's
# hosts are then the offline fetch's, which reads what the lockfiles name
# and runs none of the change, and a host an offline entry already named
# before the change is one that fetch was already approved to reach. So
# moving a job offline does not weaken for the hosts it takes on; a host no
# offline entry named before still does, as does one added to a job that
# stays blocked or audited (#1152).
offline_fetch_host(entry) if {
	entry[0] == "egress"
	entry[2] == "hosts"
	policies("after")[entry[1]] == "offline"
	policies("before")[entry[1]] != "offline"
	some f in file_named(suppliers)
	some other in object.get(object.get(f, "before", {}), "egress", [])
	other.policy == "offline"
	entry[3] in object.get(other, "hosts", [])
}

# --- Alone, or refused ---------------------------------------------------

beside contains f.path if {
	count(weakens) > 0
	some f in change.files
	not prose(f.path)
	not checks(f.path)
	not weakened_in(f.path)
	not only_loses(f)
}

# What a retirement takes with it: the files that only lose.
retired contains f.path if {
	some f in change.files
	not prose(f.path)
	not checks(f.path)
	only_loses(f)
}

# A file a weakening is in may come with it: a precondition taken out of a
# module is a change to that module's .tf.
weakened_in(path) if {
	tofu(path)
	some f in change.files
	f.path == path
	some [d, address, kind] in tofu_checks("before")
	d == dir(path)
	tofu_check_count("after", d, address, kind) < tofu_check_count("before", d, address, kind)
}

# And a host added for a job may come with that job's workflow file: the
# job and its reach are one thing to approve, and the warning still names
# the host (#1104). Hosts alone: a job held less, a supplier or anything
# else brings nothing with it.
weakened_in(path) if {
	some entry in entries_of(suppliers, "after")
	not entry in entries_of(suppliers, "before")
	entry[0] == "egress"
	entry[2] == "hosts"
	path == concat("", [".github/workflows/", split(entry[1], "/")[0]])
}

deny contains msg if {
	count(beside) > 0
	msg := sprintf(
		"This change weakens the checks:\n  - %s\nand changes besides:\n  - %s\nA weakening comes alone: take it out into a pull request of its own, which then holds nothing but it, so approving that pull request is approving the weakening. A refactor that moves or retires many guards at once is the operator's to let through, by bypassing the weakening ruleset.",
		[concat("\n  - ", sort(weakens)), concat("\n  - ", sort(beside))],
	)
}

# A proof removed says why, in the change's own commits, so the reason
# travels in history and nothing is kept to clear (#814).
deny contains msg if {
	some f in change.files
	proof(f.path)
	f.status == "D"
	name := basename(f.path)
	not object.get(object.get(change, "proof_reasons", {}), name, "") != ""
	msg := $"{f.path} is removed and no commit of the change says why. Name it in a trailer: Removes-proof: {name}: <why the guard no longer needs it>"
}

basename(path) := parts[count(parts) - 1] if parts := split(path, "/")

warn contains $"This change weakens the checks, and nothing else: {concat("; ", sort(weakens))}. Approving it is approving that." if {
	count(weakens) > 0
	count(beside) == 0
	count(retired) == 0
}

warn contains $"This change retires something with its checks: {concat("; ", sort(weakens))}. Everything else it touches only loses: {concat(", ", sort(retired))}. Approving it is approving that." if {
	count(weakens) > 0
	count(beside) == 0
	count(retired) > 0
}

warn contains $"the Go test {name} keeps {after} of its {before} assertions; its mutation proof, where it has one, is what holds the rest" if {
	some name in go_names("after")
	name in go_names("before")
	before := go_assertions("before", name)
	after := go_assertions("after", name)
	after < before
}

warn contains $"the tofu test run \"{name}\" in {d} keeps {after} of its {before} asserts" if {
	some [d, name] in runs("after")
	[d, name] in runs("before")
	before := asserts("before", d, name)
	after := asserts("after", d, name)
	after < before
}
