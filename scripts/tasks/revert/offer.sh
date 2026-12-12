#!/usr/bin/env bash
#
# task revert:offer: offer the revert of the commit a run on main failed
# after, as a pull request for the operator to merge or leave. Run only when
# task revert:offer:plan said offer=true.
#
# The revert is GitHub's own: revertPullRequest opens a pull request taking
# back the one that merged the commit, as the Revert button does, and GitHub
# signs the commit it makes. Every branch here must hold signed commits, and
# an App cannot hold a signing key; this was once a revert made with git and
# published through scripts/signedpush for that reason, which GitHub's revert
# answers without a build (#1041). A commit no pull request merged has
# nothing for GitHub to revert, and is refused.
#
# Reads FAILED, WHAT and GH_TOKEN, an App installation token with contents
# and pull-requests write, so the pull request is the App's and its checks
# run. Writes url= to $GITHUB_OUTPUT when it is set, else to stdout.
set -euo pipefail
# shellcheck source=scripts/tasks/revert/context.sh
source "$(dirname "$0")/context.sh"

merged="$(gh api "repos/${REPO}/commits/${SHA}/pulls" \
	--jq '[.[] | select(.merged_at)][0] // empty | "\(.number) \(.node_id) \(.title)"')"
if [ -z "$merged" ]; then
	echo "::error::no pull request merged ${short}, and GitHub reverts a pull request. Nothing is offered: revert it by hand, or fix forward."
	exit 1
fi
read -r origin id title <<<"$merged"

body="$(printf '%s\n' \
	"## Actions for you" \
	"" \
	"Read the failed run first: ${RUN_URL}" \
	"" \
	"- **If the change broke it, merge this.** It takes #${origin}, ${short} out, and main is what it was before." \
	"- **If it failed by chance, do not merge it.** Run the failed jobs again; when they pass, this is closed for you." \
	"" \
	"## What this is" \
	"" \
	"${WHAT} failed after ${short} merged: ${title}" \
	"" \
	"A merged pull request cannot be reopened. To land the change again once it is fixed, revert this.")"
query="$(
	cat <<'GRAPHQL'
mutation($id: ID!, $title: String!, $body: String!) {
  revertPullRequest(input: {pullRequestId: $id, title: $title, body: $body}) {
    revertPullRequest { url }
  }
}
GRAPHQL
)"
url="$(gh api graphql -f query="$query" \
	-f id="$id" -f title="revert: #${origin} ${broke}" -f body="$body" \
	--jq '.data.revertPullRequest.revertPullRequest.url // empty')"
if [ -z "$url" ]; then
	echo "::error::GitHub was asked to revert #${origin}, and opened no pull request"
	exit 1
fi
echo "url=${url}" >>"$GITHUB_OUTPUT"
echo "${WHAT} failed after this merge; its revert is offered as ${url}" >>"$GITHUB_STEP_SUMMARY"
