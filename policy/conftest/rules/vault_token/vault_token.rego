# The vault's token reaches a job only through the masked action, which runs
# the command with every value the token can read masked by 1Password and
# proves the masking before it runs anything (#970). Anywhere else the token
# would let a command print a value the log keeps.
#
# So the token is named in one place in a job: the `token` the masked action
# is handed. The action itself is the one file that hands it on. Nothing
# turns 1Password's masking off, and no step takes every secret at once,
# which would carry the token with them.
package rules.vault_token

import data.lib
import rego.v1

token := "OP_SERVICE_ACCOUNT_TOKEN"

masked := ".github/workflows/masked"

handed := "${{ secrets.OP_SERVICE_ACCOUNT_TOKEN }}"

# A step handing the token to the masked action, and only that.
to_masked(doc, path, v) if {
	count(path) == 6
	[path[0], path[2], path[4], path[5]] == ["jobs", "steps", "with", "token"]
	v == handed
	lib.same_repo_action(doc.jobs[path[1]].steps[path[3]].uses) == masked
}

# Every place outside the masked action the token is named: as a key, or in
# a value.
named contains [file, where] if {
	some file, doc in lib.runnable
	not startswith(file, $"{masked}/")
	walk(doc, [path, v])
	count(path) > 0
	last := path[count(path) - 1]
	mentions(last, v)
	not to_masked(doc, path, v)
	where := concat(".", [$"{p}" | some p in path])
}

mentions(key, _) if contains($"{key}", token)

mentions(_, v) if {
	is_string(v)
	contains(v, token)
}

uses_masked contains file if {
	some [file, _, step, _] in lib.steps_with_env
	lib.same_repo_action(object.get(step, "uses", "")) == masked
}

deny contains msg if {
	some [file, where] in named
	msg := $"{file} names the vault's token at {where}. It reaches a job only as the masked action's token (uses: $/{masked}, with: token: {handed}), which masks every value the token can read before the command prints anything (#970). Run the command through that action."
}

deny contains msg if {
	some file, doc in lib.runnable
	walk(doc, [_, v])
	is_string(v)
	contains(v, "--no-masking")
	msg := $"{file} turns 1Password's masking off with --no-masking, so a vault value would reach the log as it is (#970)."
}

deny contains msg if {
	some file, doc in lib.runnable
	walk(doc, [_, v])
	is_string(v)
	regex.match(`toJSON\(\s*secrets\s*\)|secrets\s*\[`, v)
	msg := $"{file} takes the secrets all at once, which carries the vault's token past the masked action (#970). Name the one secret a step needs."
}

deny contains msg if {
	count(uses_masked) == 0
	msg := "no step runs through the masked action, so the vault-token rule checked nothing: the reading has stopped matching"
}
