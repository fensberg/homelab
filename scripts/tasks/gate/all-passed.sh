#!/usr/bin/env bash
#
# task gate:all-passed: whether every lane this run owes passed, read
# explicitly from the lanes' results; and the tree that passed, recorded in
# tested/tree for the artifacts the queue and the ledger look for.
#
# Reads NEEDS (the job's needs, as JSON), IDENTICAL and WHOLE (task
# gate:already-tested's answers), LEDGER and GATE (the ledger's and the
# comparison's results), EVENT, REMOVAL and MUTATION (task
# gate:main-failing's answers as the run began), GITHUB_TOKEN and REPO.
# Writes tree= to $GITHUB_OUTPUT when it is set, else to stdout.
set -eo pipefail
: "${GITHUB_OUTPUT:=/dev/stdout}"

# What this run tested: the branch merged with main, which is what a
# pull_request run checks out. The queue looks for this tree, so it reruns
# nothing unless main has moved (already-tested); and when this run proved
# the whole ledger, a queue landing the same tree does not prove it again
# (#885). Recorded first, and uploaded only when the gate passes.
mkdir -p tested
git rev-parse 'HEAD^{tree}' | tee tested/tree
echo "tree=$(cat tested/tree)" >>"$GITHUB_OUTPUT"

# What main is failing now, and not when this run began. Rerunning
# a failed lane keeps the answer the run started with, so a lane
# main came to owe since then would never run (#856).
if [ "${EVENT}" != "push" ]; then
	now="$(GITHUB_OUTPUT=/dev/stdout bash "$(dirname "$0")/main-failing.sh")"
	if grep -qx 'mutation=true' <<<"${now}" && [ "${MUTATION}" != "true" ]; then
		echo "::error::main is now failing the ledger, and this run did not run all of it. Push, or update the branch, to run it."
		exit 1
	fi
	if grep -qx 'removal=true' <<<"${now}" && [ "${REMOVAL}" != "true" ]; then
		echo "::error::main is now failing the removal check, and this run did not run it. Push, or update the branch, to run it."
		exit 1
	fi
fi
# The queue would land exactly what the pull request tested, and
# the lanes were skipped for it: said by the comparison itself, and
# only when the comparison succeeded.
if [ "${GATE}" = "success" ] && [ "${IDENTICAL}" = "true" ]; then
	# The pull request proved part of the ledger; the queue proves the
	# whole of it, unless it already passed on this tree.
	if [ "${LEDGER}" = "success" ] || { [ "${LEDGER}" = "skipped" ] && [ "${WHOLE}" = "true" ]; }; then
		echo "already tested: nothing was run again but the whole ledger"
		exit 0
	fi
	echo "::error::the whole ledger finished as ${LEDGER} on what the queue would land"
	exit 1
fi
# Every need this run owes, and not the comparison, which does not
# run on a pull request. Main owes only what runs after a merge, and
# the removal check is owed elsewhere only while main is failing it.
# The ledger is skipped, and passes, where the whole of it has
# already passed on this tree.
if [ "${LEDGER}" = "skipped" ] && [ "${WHOLE}" = "true" ]; then
	NEEDS="$(jq 'del(.meta)' <<<"${NEEDS}")"
fi
failed="$(jq -r --arg event "${EVENT}" --arg removal "${REMOVAL}" '
  del(."already-tested")
  | if $event == "push" then with_entries(select(.key | IN("main-failing", "removal", "meta"))) else . end
  | if $removal == "true" then . else del(.removal) end
  | to_entries[] | select(.value.result != "success") | "\(.key) finished as \(.value.result)"' <<<"${NEEDS}")"
if [ -n "${failed}" ]; then
	echo "::error::${failed}"
	exit 1
fi
