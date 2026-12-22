# A stored secret is read only by a job in an environment (#889). An
# environment hands its secret to a job on the default branch and to no other
# (rules.plan_environments). A secret of the repository's is handed to any
# workflow on any branch, so whoever can push one can read it.
#
# The job's own token is not stored: GitHub makes it for the job. A secret
# taken by index, or all of them at once, is rules.vault_token's to refuse.
package rules.secrets_in_environments

import data.lib
import rego.v1

stored(value) := {m[1] |
	is_string(value)
	some m in regex.find_all_string_submatch_n(`\bsecrets\.([A-Za-z_][A-Za-z0-9_]*)`, value, -1)
	m[1] != "GITHUB_TOKEN"
}

# read_by is every place a workflow names a stored secret.
read_by contains [file, path, secret] if {
	some file, doc in lib.workflows
	walk(doc, [path, v])
	some secret in stored(v)
}

deny contains msg if {
	some [file, path, secret] in read_by
	path[0] == "jobs"
	name := path[1]
	not lib.workflows[file].jobs[name].environment
	msg := $"{file}: job \"{name}\" reads {secret} and is in no environment, so a workflow on any branch could read it too. Put the secret in an environment, or sign in without one (.github/workflows/app-token)."
}

deny contains msg if {
	some [file, path, secret] in read_by
	path[0] != "jobs"
	msg := $"{file} reads {secret} for every job of it, whatever environment each is in. Hand it to the one job that needs it."
}

deny contains msg if {
	some file, doc in lib.workflows
	some name, job in doc.jobs
	"secrets" in object.keys(job)
	msg := $"{file}: job \"{name}\" hands secrets to the workflow it calls. A job that calls a workflow can be in no environment, so what it hands on is the repository's own."
}

deny contains msg if {
	count(read_by) == 0
	msg := "no workflow reads a stored secret, so the rule on where they are read checked nothing: the reading has stopped matching"
}
