#!/usr/bin/env bash
#
# task gate:main-failing: what main is failing, as the outputs of
# pr-validation.yml's main-failing job.
#
# The removal check runs after a merge, because it takes half an hour and is a
# check on the checks (epoch 16, decisions 2 and 10). When it fails on main,
# every pull request runs it, on its own tree: one that clears it can land,
# which is how a fix gets in, and any other cannot. So nothing else has to stop
# merges, and nothing has to be told a pull request is a fix. The mutation
# tests run in full at night instead, and a surviving mutant there holds
# nothing: it keeps one issue open (decision 20).
#
# Reads the newest finished run on main and ignores one that was cancelled,
# which says nothing. A run being rerun is not finished, and is read as the
# attempt before it: rerunning a failure does not clear it (#856). On main itself everything runs. A failure to read fails
# the job, and the gate with it: not knowing is not green.
#
# Prints, for $GITHUB_OUTPUT:
#   removal   true when the removal check should run
set -euo pipefail

removal=false

api() {
	curl --proto '=https' -fsS \
		-H "Authorization: Bearer ${GITHUB_TOKEN}" \
		-H 'Accept: application/vnd.github+json' \
		"https://api.github.com/repos/${REPO}/actions/$1" || {
			echo "::error title=This should not continue::GitHub did not answer when asked whether main is failing. A failing main must not be missed, so the other checks were not started." >&2
			return 1
		}
}

if [ "${EVENT}" = "push" ]; then
	removal=true
else
	runs="$(api 'workflows/pr-validation.yml/runs?event=push&branch=main&per_page=20')"
	run="$(jq -r 'first(.workflow_runs[] | select((.status == "completed" and .conclusion != "cancelled") or (.status != "completed" and .run_attempt > 1)) | "\(.id) \(.status) \(.run_attempt)") // ""' <<<"${runs}")"
	if [ -n "${run}" ]; then
		read -r id status attempt <<<"${run}"
		if [ "${status}" = "completed" ]; then
			jobs="$(api "runs/${id}/jobs?filter=latest&per_page=100")"
		else
			jobs="$(api "runs/${id}/attempts/$((attempt - 1))/jobs?per_page=100")"
			echo "main's run is being rerun, so this reads the attempt before it" >&2
		fi
		failing="$(jq -r '.jobs[] | select(.conclusion == "failure" or .conclusion == "timed_out") | .name' <<<"${jobs}")"
		if grep -q '^test / app removal$' <<<"${failing}"; then
			removal=true
			echo "main is failing the removal check, so this runs it" >&2
		fi
	fi
fi

echo "removal=${removal}"
