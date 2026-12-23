package rules.release_age_test

import data.rules.release_age
import rego.v1

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

workspace(age) := {"path": "pnpm-workspace.yaml", "contents": {"packages": ["."], "minimumReleaseAge": age}}

dependabot(days) := {"path": ".github/dependabot.yml", "contents": {"updates": [{"package-ecosystem": "npm", "directory": "/", "cooldown": {"default-days": days}}]}}

renovate(changes) := {"path": ".github/renovate.json", "contents": object.union({"minimumReleaseAge": "7 days"}, changes)}

test_a_day_and_a_week_pass if {
	count(release_age.deny) == 0 with input as [workspace(1440), dependabot(7), renovate({})]
}

test_less_than_a_day_is_refused if {
	denies(release_age.deny, "minimumReleaseAge is 60 minutes, want at least 1440") with input as [workspace(60), dependabot(7), renovate({})]
}

test_no_release_age_is_refused if {
	denies(release_age.deny, "minimumReleaseAge is 0 minutes") with input as [{"path": "pnpm-workspace.yaml", "contents": {"packages": ["."]}}, dependabot(7), renovate({})]
}

test_no_workspace_is_refused if {
	denies(release_age.deny, "0 pnpm-workspace.yaml were found") with input as [dependabot(7), renovate({})]
}

test_a_short_cooldown_is_refused if {
	denies(release_age.deny, "cooldown of 3 days, want at least 7") with input as [workspace(1440), dependabot(3), renovate({})]
}

test_no_npm_entry_is_refused if {
	denies(release_age.deny, "has no npm entry") with input as [workspace(1440), renovate({})]
}

the_rest := [workspace(1440), dependabot(7)]

test_no_renovate_configuration_is_refused if {
	denies(release_age.deny, "0 .github/renovate.json were found") with input as the_rest
}

test_renovate_with_no_wait_is_refused if {
	denies(release_age.deny, "sets no minimumReleaseAge") with input as array.concat(the_rest, [{"path": ".github/renovate.json", "contents": {}}])
}

test_renovate_waiting_three_days_is_refused if {
	denies(release_age.deny, "a minimumReleaseAge of \"3 days\"") with input as array.concat(the_rest, [renovate({"minimumReleaseAge": "3 days"})])
}

test_a_package_that_does_not_wait_is_refused if {
	denies(release_age.deny, "a minimumReleaseAge of null") with input as array.concat(the_rest, [renovate({"packageRules": [{"matchDepNames": ["a"], "minimumReleaseAge": null}]})])
}

test_a_version_with_no_date_is_refused if {
	denies(release_age.deny, "a minimumReleaseAgeBehaviour of \"timestamp-optional\"") with input as array.concat(the_rest, [renovate({"minimumReleaseAgeBehaviour": "timestamp-optional"})])
}

test_a_longer_wait_for_one_package_passes if {
	count(release_age.deny) == 0 with input as array.concat(the_rest, [renovate({"minimumReleaseAgeBehaviour": "timestamp-required", "packageRules": [{"minimumReleaseAge": "14 days"}]})])
}

test_a_wait_not_handed_to_pnpm_is_refused if {
	denies(release_age.deny, "does not set npm.minimumReleaseAgePackageManagerSync") with input as array.concat(the_rest, [renovate({"enabledManagers": ["npm"]})])
}

test_a_wait_handed_to_pnpm_passes if {
	count(release_age.deny) == 0 with input as array.concat(the_rest, [renovate({"enabledManagers": ["npm"], "npm": {"minimumReleaseAgePackageManagerSync": true}})])
}
