#!/usr/bin/env bash
#
# task gate:already-tested: whether the merge queue is being asked to test
# something that has already been tested.
#
# A pull request passes this workflow before it may join the queue, and the
# queue then runs it again on the pull request as it would land: on top of
# main as it now is, and of anything ahead of it. That second run says
# something only when the two differ. So this compares the two as trees,
# which is the files themselves and not the commits that carry them, and
# asks that the workflow did pass on the pull request's own head.
#
# Reads GITHUB_TOKEN, REPO, QUEUED (the queue's branch), MAIN_MUTATION and
# MAIN_REMOVAL (task gate:main-failing's answers). Writes identical= and
# whole-ledger= to $GITHUB_OUTPUT when it is set, else to stdout.
set -eo pipefail
: "${GITHUB_OUTPUT:=/dev/stdout}"
identical=false
tree="$(git rev-parse 'HEAD^{tree}')"
proved="$(curl --proto '=https' -fsS -H "Authorization: Bearer ${GITHUB_TOKEN}" -H 'Accept: application/vnd.github+json' \
	"https://api.github.com/repos/${REPO}/actions/artifacts?name=whole-ledger-${tree}&per_page=100" |
	jq '[.artifacts[] | select(.expired | not)] | length')"
if [ "${proved}" -ge 1 ]; then
	echo "whole-ledger=true" >>"$GITHUB_OUTPUT"
	echo "::notice::the whole ledger has already passed on this tree, so the queue does not prove it again"
else
	echo "whole-ledger=false" >>"$GITHUB_OUTPUT"
fi
# The queue names its branch for the pull request at its head:
# gh-readonly-queue/<base>/pr-<number>-<the commit it sits on>.
number="$(sed -n 's#^refs/heads/gh-readonly-queue/.*/pr-\([0-9][0-9]*\)-[0-9a-f]*$#\1#p' <<<"${QUEUED}")"
if [ "${MAIN_MUTATION}" = true ] || [ "${MAIN_REMOVAL}" = true ]; then
	echo "::notice::main is failing, so what would land has to clear it"
elif [ -z "${number}" ]; then
	echo "::notice::the queue's branch is not named for one pull request, so everything runs"
else
	git fetch --no-tags --depth=1 origin "refs/pull/${number}/head"
	tested="$(git rev-parse 'FETCH_HEAD^{commit}')"
	tree="$(git rev-parse 'HEAD^{tree}')"
	# A pull request's run tests the branch merged with main and keeps
	# that tree's id. Found for this pull request's head, the queue
	# would land what passed; not found, main has moved since.
	# curl and jq rather than gh, which the pull-request pools'
	# image does not carry.
	kept="$(curl --proto '=https' -fsS -H "Authorization: Bearer ${GITHUB_TOKEN}" -H 'Accept: application/vnd.github+json' \
		"https://api.github.com/repos/${REPO}/actions/artifacts?name=tested-tree-${tree}&per_page=100" |
		jq --arg head "${tested}" '[.artifacts[] | select(.expired | not) | select(.workflow_run.head_sha == $head)] | length')"
	if [ "${kept}" -ge 1 ]; then
		identical=true
		echo "::notice::what would land is, file for file, what pull request ${number} passed at ${tested}"
	else
		echo "::notice::pull request ${number} at ${tested} did not pass this tree, so everything runs"
	fi
fi
echo "identical=${identical}" >>"$GITHUB_OUTPUT"
