package rules.app_keys_test

import data.rules.app_keys
import rego.v1

trusted := {"contents": "read", "id-token": "write"}

mint(app) := {"uses": "$/.github/workflows/app-token", "with": {"client-id": $"$\{\{ vars.{app}_CLIENT_ID }}"}}

patrol_with(permissions, steps) := {"path": ".github/workflows/security-patrol.yml", "contents": {"jobs": {"keys": {"permissions": permissions, "steps": steps}}}}

proving(apps) := patrol_with(trusted, [mint(a) | some a in apps])

wf(name, doc) := {"path": $".github/workflows/{name}.yml", "contents": doc}

job(apps) := {"permissions": trusted, "steps": array.concat([{"run": "true"}], [mint(a) | some a in apps])}

holders := [
	wf("a", {"jobs": {"j": job(["ALPHA_BOT"]), "other": {"steps": [{"uses": "x/y@v1"}]}}}),
	wf("b", {"jobs": {"j": job(["BETA_BOT", "ALPHA_BOT"])}}),
	wf("signs-in-to-none", {"permissions": {"id-token": "write"}, "jobs": {"j": {"permissions": {"id-token": "write"}, "steps": [{"run": "true"}]}}}),
]

both := proving(["ALPHA_BOT", "BETA_BOT"])

denies(msgs, words) if {
	some msg in msgs
	contains(msg, words)
}

test_every_app_proved_passes if {
	count(app_keys.deny) == 0 with input as array.concat(holders, [both])
}

test_an_app_the_patrol_does_not_prove_is_named_with_who_signs_in if {
	some msg in app_keys.deny with input as array.concat(holders, [proving(["ALPHA_BOT"])])
	startswith(msg, "BETA_BOT is signed in to by b.yml")
}

test_a_patrol_that_writes_is_refused if {
	denies(app_keys.deny, "can write issues") with input as [patrol_with(object.union(trusted, {"issues": "write"}), [mint("ALPHA_BOT")])]
}

test_no_keys_job_is_refused if {
	denies(app_keys.deny, "has no \"keys\" job") with input as holders
}

test_a_keys_job_that_signs_in_to_nothing_is_refused if {
	denies(app_keys.deny, "signs in to no App") with input as array.concat(holders, [patrol_with(trusted, [])])
}

test_a_job_that_may_not_say_who_it_is_is_refused if {
	denies(app_keys.deny, "may not say who it is") with input as [both, wf("a", {"jobs": {"j": {"permissions": {"contents": "read"}, "steps": [mint("ALPHA_BOT")]}}})]
}

test_another_job_of_a_trusted_workflow_that_could_sign_in_is_refused if {
	every permissions in [{"id-token": "write"}, "write-all"] {
		denies(app_keys.deny, "job \"build\" may say who it is") with input as [both, wf("a", {"jobs": {"j": job(["ALPHA_BOT"]), "build": {"permissions": permissions, "steps": []}}})]
	}
}

test_a_trusted_workflow_whose_every_job_could_sign_in_is_refused if {
	denies(app_keys.deny, "lets every job of it") with input as [both, wf("a", {"permissions": {"id-token": "write"}, "jobs": {"j": job(["ALPHA_BOT"])}})]
}

# The job that signs what main published (#286).
signing(permissions, steps) := wf("a", {"jobs": {"j": job(["ALPHA_BOT"]), "sign": {"permissions": permissions, "steps": steps}}})

signs := [
	{"uses": "$/.github/workflows/mobilize"},
	{"uses": "$/.github/workflows/download-artifact"},
	{"run": "task sign"},
]

refused_signing := "job \"sign\" may say who it is"

test_the_job_that_signs_what_was_published_passes if {
	count(app_keys.deny) == 0 with input as [proving(["ALPHA_BOT"]), signing(trusted, signs)]
}

test_a_signing_job_that_does_anything_else_is_refused if {
	every step in [{"run": "task build"}, {"run": "true"}, {"run": "task sign", "shell": "sh {0}"}, {"uses": "x/y@v1"}, {"uses": "$/.github/workflows/masked"}] {
		denies(app_keys.deny, refused_signing) with input as [proving(["ALPHA_BOT"]), signing(trusted, array.concat(signs, [step]))]
	}
}

test_a_job_that_only_nearly_signs_is_refused if {
	every steps in [[], array.slice(signs, 0, 2), array.concat(array.slice(signs, 0, 2), [{"run": "task sign && true"}])] {
		denies(app_keys.deny, refused_signing) with input as [proving(["ALPHA_BOT"]), signing(trusted, steps)]
	}
}

test_a_signing_job_that_may_write_everything_is_refused if {
	denies(app_keys.deny, refused_signing) with input as [proving(["ALPHA_BOT"]), signing("write-all", signs)]
}
