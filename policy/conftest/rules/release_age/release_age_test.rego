package rules.release_age_test

import data.rules.release_age
import rego.v1

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

workspace(age) := {"path": "pnpm-workspace.yaml", "contents": {"packages": ["."], "minimumReleaseAge": age}}

dependabot(days) := {"path": ".github/dependabot.yml", "contents": {"updates": [{"package-ecosystem": "npm", "directory": "/", "cooldown": {"default-days": days}}]}}

test_a_day_and_a_week_pass if {
	count(release_age.deny) == 0 with input as [workspace(1440), dependabot(7)]
}

test_less_than_a_day_is_refused if {
	denies(release_age.deny, "minimumReleaseAge is 60 minutes, want at least 1440") with input as [workspace(60), dependabot(7)]
}

test_no_release_age_is_refused if {
	denies(release_age.deny, "minimumReleaseAge is 0 minutes") with input as [{"path": "pnpm-workspace.yaml", "contents": {"packages": ["."]}}, dependabot(7)]
}

test_no_workspace_is_refused if {
	denies(release_age.deny, "0 pnpm-workspace.yaml were found") with input as [dependabot(7)]
}

test_a_short_cooldown_is_refused if {
	denies(release_age.deny, "cooldown of 3 days, want at least 7") with input as [workspace(1440), dependabot(3)]
}

test_no_npm_entry_is_refused if {
	denies(release_age.deny, "has no npm entry") with input as [workspace(1440)]
}
