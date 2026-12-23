# A package version is not taken the day it is published.
#
# A malicious release is usually found and pulled within hours, so waiting
# is cheap insurance. Three things wait: pnpm refuses a version under a day
# old, whoever installs; and Dependabot, with its cooldown, and Renovate hold
# a routine update back seven days. pnpm's wait is a day, not seven,
# because a security update aims at a package's newest version, and at seven
# days one that releases weekly could never be fixed (the operator,
# 2026-12-17). Semgrep's rule asks seven of pnpm, and is silenced on the
# strength of this one.
package rules.release_age

import data.lib
import rego.v1

workspace := lib.at("pnpm-workspace.yaml")

day := 1440

week := 7

npm_updates := [u | some f in lib.at(".github/dependabot.yml"); some u in object.get(f.contents, "updates", []); u["package-ecosystem"] == "npm"]

# Renovate's own wait, for the kinds of dependency it has taken over from
# Dependabot. Anywhere in its configuration: a rule for one package can set
# either again, and what a rule sets is what holds for that package. It drops
# the wait itself for a version that mends an advisory.
renovate_file := ".github/renovate.json"

renovate := [f.contents | some f in lib.at(renovate_file)]

waits_a_week(age) if {
	some [_, days] in regex.find_all_string_submatch_n(`^([0-9]+) days$`, age, 1)
	to_number(days) >= week
}

# Renovate looks at the age of a package a file names. One only the lock names
# is pnpm's to choose, by pnpm's own wait of a day, unless Renovate hands it
# the week.
hands_no_wait_to_pnpm contains config if {
	some config in renovate
	"npm" in object.get(config, "enabledManagers", [])
	object.get(config, ["npm", "minimumReleaseAgePackageManagerSync"], false) != true
}

deny contains msg if {
	count(workspace) != 1
	msg := $"{count(workspace)} pnpm-workspace.yaml were found, so how long pnpm waits for a new version cannot be read"
}

deny contains msg if {
	some f in workspace
	object.get(f.contents, "minimumReleaseAge", 0) < day
	msg := $"{f.path}: minimumReleaseAge is {object.get(f.contents, "minimumReleaseAge", 0)} minutes, want at least {day}: pnpm would take a version published within the day, before a malicious release is usually pulled."
}

deny contains msg if {
	count(npm_updates) == 0
	msg := ".github/dependabot.yml has no npm entry, so how long a routine update waits cannot be read"
}

deny contains msg if {
	some u in npm_updates
	object.get(u, ["cooldown", "default-days"], 0) < week
	msg := $"Dependabot's npm entry has a cooldown of {object.get(u, ["cooldown", "default-days"], 0)} days, want at least {week}: pnpm waits only a day, so a routine update would take a version almost as soon as it is published."
}

deny contains msg if {
	count(renovate) != 1
	msg := $"{count(renovate)} {renovate_file} were found, so how long Renovate waits for a new version cannot be read"
}

deny contains msg if {
	count([config | some config in renovate; not config.minimumReleaseAge]) > 0
	msg := $"{renovate_file} sets no minimumReleaseAge, so Renovate would propose a version the hour it is published"
}

deny contains msg if {
	some config in renovate
	walk(config, [path, age])
	path[count(path) - 1] == "minimumReleaseAge"
	not waits_a_week(age)
	msg := $"{renovate_file} has a minimumReleaseAge of {json.marshal(age)}, want at least \"{week} days\": it is proposed before a malicious release is usually pulled."
}

deny contains msg if {
	some config in renovate
	walk(config, [path, behaviour])
	path[count(path) - 1] == "minimumReleaseAgeBehaviour"
	behaviour != "timestamp-required"
	msg := $"{renovate_file} has a minimumReleaseAgeBehaviour of {json.marshal(behaviour)}: a version whose date cannot be read would be proposed as if it had waited."
}

deny contains msg if {
	count(hands_no_wait_to_pnpm) > 0
	msg := $"{renovate_file} moves Node packages and does not set npm.minimumReleaseAgePackageManagerSync: one that only the lock names would be taken a day after it is published"
}
