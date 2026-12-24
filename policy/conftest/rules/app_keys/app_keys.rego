# Every App a workflow signs in to is proved by the patrol (#527), and only
# the job that signs in can.
#
# No App's key is stored: a job says which workflow and branch it is, and the
# App's own policies say which of those it trusts (#889). A policy trusts a
# whole workflow, so any job of it that may say who it is can sign in too,
# past the action that asks for the least. So only the signing-in jobs may.
#
# And one other kind: the job that signs what main published, because a
# signature carries the same statement of which workflow and branch made it
# (#286, decided 2026-12-24). It could take the App's token too, so it is held
# to doing nothing else: `task sign`, after the checkout and the collecting of
# what to sign. A build, an action of anybody else's or a second command in
# it, and it is refused like any other.
#
# An App is signed in to only when there is something to do, so a way in that
# has stopped working is found on the day it is needed. The patrol's keys job
# signs in to each and throws the token away - which holds only for the Apps
# it is given. And it watches; it changes nothing.
package rules.app_keys

import data.lib
import rego.v1

patrol := ".github/workflows/security-patrol.yml"

app_token := ".github/workflows/app-token"

app_pattern := `vars\.([A-Z][A-Z0-9_]*)_CLIENT_ID\b`

apps_in(value) := {m[1] | some m in regex.find_all_string_submatch_n(app_pattern, value, -1)}

# signs_in is every job that signs in to an App, and which.
signs_in contains [file, name, app] if {
	some [file, name, job] in lib.jobs
	some step in job.steps
	lib.same_repo_action(step.uses) == app_token
	some app in apps_in(step["with"]["client-id"])
}

proved contains app if {
	some [file, "keys", app] in signs_in
	file == patrol
}

signers contains [file, name] if some [file, name, _] in signs_in

signing_steps := {".github/workflows/mobilize", ".github/workflows/download-artifact"}

is_signing(step) if {
	step.run == "task sign"
	not step.shell
}

only_signs(job) if {
	job.permissions["id-token"] == "write"
	some signing in job.steps
	is_signing(signing)
	every step in job.steps {
		signs_or_collects(step)
	}
}

signs_or_collects(step) if is_signing(step)

signs_or_collects(step) if lib.same_repo_action(object.get(step, "uses", "")) in signing_steps

says_who_it_is(permissions) if permissions["id-token"] == "write"

says_who_it_is("write-all")

deny contains msg if {
	not lib.workflows[patrol].jobs.keys
	msg := $"{patrol} has no \"keys\" job, so no App is proved to still let us in"
}

deny contains msg if {
	lib.workflows[patrol].jobs.keys
	count(proved) == 0
	msg := $"the keys job of {patrol} signs in to no App, so it proves nothing"
}

deny contains msg if {
	some app in {a | some [_, _, a] in signs_in}
	not app in proved
	where := concat(", ", sort({basename(f) | some [f, _, a] in signs_in; a == app}))
	msg := $"{app} is signed in to by {where} and the patrol's keys job does not prove it still answers, so it can stop working unseen until the day it is needed. Add a step there that signs in to it the way its own consumer does."
}

deny contains msg if {
	some name, job in lib.workflows[patrol].jobs
	some scope, level in object.get(job, "permissions", {})
	level == "write"
	scope != "id-token"
	msg := $"the patrol's {name} job can write {scope}. It watches, and proves each App by a token it throws away; it changes nothing."
}

deny contains msg if {
	some [file, name, app] in signs_in
	not says_who_it_is(object.get(lib.workflows[file].jobs[name], "permissions", {}))
	msg := $"{file}: job \"{name}\" signs in to {app} and may not say who it is, so GitHub refuses it. Give the job `id-token: write`."
}

deny contains msg if {
	some file in {f | some [f, _, _] in signs_in}
	some name, job in lib.workflows[file].jobs
	says_who_it_is(job.permissions)
	not [file, name] in signers
	not only_signs(job)
	msg := $"{file}: job \"{name}\" may say who it is and signs in to nothing. The App trusts this whole workflow, so this job could take a token with everything the App holds. Take its `id-token: write` away. Only a job that does nothing but `task sign` may keep it without signing in."
}

deny contains msg if {
	some file in {f | some [f, _, _] in signs_in}
	says_who_it_is(lib.workflows[file].permissions)
	msg := $"{file} lets every job of it say who it is, and an App trusts this workflow. Give `id-token: write` to the job that signs in, and to no other."
}

basename(path) := parts[count(parts) - 1] if parts := split(path, "/")
