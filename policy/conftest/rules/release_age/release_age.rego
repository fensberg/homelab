# A package version is not taken the day it is published.
#
# A malicious release is usually found and pulled within hours, so waiting
# is cheap insurance. Two things wait, for two kinds of update: pnpm refuses
# a version under a day old, whoever installs; and Dependabot holds a routine
# update back seven days with its cooldown. pnpm's wait is a day, not seven,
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
