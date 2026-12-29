#!/usr/bin/env bash
#
# task gate:all-passed: whether every lane this run owes passed, read
# explicitly from the lanes' results; and the tree that passed, recorded in
# tested/tree for the artifacts the queue and the ledger look for.
#
# Reads NEEDS (the job's needs, as JSON, with their results and outputs),
# IDENTICAL (task gate:already-tested's answer), GATE (the comparison's
# result), EVENT, REMOVAL (task gate:main-failing's answer as the run
# began), HEAD_BRANCH (the pull request's branch; empty in the queue),
# GITHUB_TOKEN and REPO.
# Writes tree= to $GITHUB_OUTPUT when it is set, else to stdout.
set -eo pipefail
: "${GITHUB_OUTPUT:=/dev/stdout}"

# What this run tested: the branch merged with main, which is what a
# pull_request run checks out. The queue looks for this tree, so it reruns
# nothing unless main has moved (already-tested). Recorded first, and
# uploaded only when the gate passes.
mkdir -p tested
git rev-parse 'HEAD^{tree}' | tee tested/tree
echo "tree=$(cat tested/tree)" >>"$GITHUB_OUTPUT"

# What main is failing now, and not when this run began. Rerunning
# a failed lane keeps the answer the run started with, so a lane
# main came to owe since then would never run (#856).
if [ "${EVENT}" != "push" ]; then
	now="$(GITHUB_OUTPUT=/dev/stdout bash "$(dirname "$0")/main-failing.sh")"
	if grep -qx 'removal=true' <<<"${now}" && [ "${REMOVAL}" != "true" ]; then
		echo "::error::main is now failing the removal check, and this run did not run it. Push, or update the branch, to run it."
		exit 1
	fi
fi
# The queue would land exactly what the pull request tested, and
# the lanes were skipped for it: said by the comparison itself, and
# only when the comparison succeeded.
if [ "${GATE}" = "success" ] && [ "${IDENTICAL}" = "true" ]; then
	echo "already tested: nothing was run again"
	exit 0
fi
# Whether there is an update to try, and what became of trying it, are said on
# every run but main's own. The rule that lets a tried chart through
# (policy/conftest/rules/site_updates_are_run) counts on this for whether it
# works, so a run without either job has not said yes (#1409).
if [ "${EVENT}" != "push" ]; then
	unsaid="$(jq -r '. as $needs | "updates-to-try", "mock-up" | select($needs[.] == null)' <<<"${NEEDS}")"
	if [ -n "${unsaid}" ]; then
		echo "::error::this run has no ${unsaid//$'\n'/ and no }, so nobody said whether an update it brings was tried"
		exit 1
	fi
fi
# Every need this run owes, and not the comparison, which does not
# run on a pull request. Main owes only what runs after a merge, and
# the removal check is owed elsewhere only while main is failing it.
# The mutation shards are owed none when the change reaches no mutant:
# skipped, and passed, only when the job that counts them succeeded and
# said none (epoch 16, decision 20). So is the mock-up of a site when the
# change has no update for one to try (#1409). An update that was set aside does not
# run them on its pull request, which is red until somebody has done the work
# it waits for (#1098). The queue names no branch here, so there it owes them
# like any other: it cannot land without them.
failed="$(jq -r --arg event "${EVENT}" --arg removal "${REMOVAL}" --arg branch "${HEAD_BRANCH:-}" '
  del(."already-tested")
  | if .shards.result == "success" and .shards.outputs.mutation == "[]" and .mutation.result == "skipped" then del(.mutation) else . end
  | if ."updates-to-try".result == "success" and ."updates-to-try".outputs.sites == "[]" and ."mock-up".result == "skipped" then del(."mock-up") else . end
  | if $event == "pull_request" and ($branch | startswith("renovate/parked-")) and .mutation.result == "skipped" then del(.mutation) else . end
  | if $event == "push" then with_entries(select(.key | IN("main-failing", "removal"))) else . end
  | if $removal == "true" then . else del(.removal) end
  | to_entries[] | select(.value.result != "success") | "\(.key) finished as \(.value.result)"' <<<"${NEEDS}")"
if [ -n "${failed}" ]; then
	echo "::error::${failed}"
	exit 1
fi
