# A run on a trigger anybody's pull request reaches, holding secrets, never
# puts the pull request's code in the workspace, where every later step and
# every ./ action executes from.
package rules.privileged_workspace

import data.lib
import rego.v1

privileged contains [file, doc] if {
	some file, doc in lib.workflows
	count(lib.triggers(doc) & {"issue_comment", "pull_request_target", "workflow_run"}) > 0
}

moves_workspace := `\bgit\b[^\n;&|]*\s(checkout|switch|reset|restore|pull|merge|read-tree|stash\s+apply)\b`

# No workflow need run on a privileged trigger. What must hold is that the
# triggers were read at all: a reading that finds none finds nothing to refuse.
read contains trigger if {
	some doc in lib.workflows
	some trigger in lib.triggers(doc)
}

deny contains msg if {
	count(lib.runnable) == 0
	msg := "no workflow or action was read, so no privileged run was checked for what it runs"
}

deny contains msg if {
	count(read) == 0
	msg := "no workflow's triggers could be read, so no privileged run could be found - the reading has stopped matching"
}

deny contains msg if {
	some [file, doc] in privileged
	some name, job in object.get(doc, "jobs", {})
	some step in object.get(job, "steps", [])
	run := lib.command(step)
	m := regex.find_n(moves_workspace, run, 1)[0]
	msg := $"{file} job \"{name}\" step \"{object.get(step, "name", "")}\" runs \"{trim_space(m)}\". This workflow runs with secrets on a trigger that anybody's pull request can reach, and that command replaces what is in the workspace - where every later step, and every ./ action, executes from. A pull request's code belongs in its own worktree, read and never run."
}

deny contains msg if {
	some [file, doc] in privileged
	some name, job in object.get(doc, "jobs", {})
	some step in object.get(job, "steps", [])
	run := lib.command(step)
	regex.match(`refs/pull/|pull_request\.head`, run)
	not contains(run, "git worktree add")
	msg := $"{file} job \"{name}\" step \"{object.get(step, "name", "")}\" fetches a pull request's code without its own worktree. In a run holding secrets, a pull request is data. Fetch it into a worktree of its own - `git worktree add --detach <dir> <commit>` - so nothing that executes from the workspace can be reached by it."
}
