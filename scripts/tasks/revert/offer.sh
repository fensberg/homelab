#!/usr/bin/env bash
#
# task revert:offer: offer the revert of the commit a run on main failed
# after, as a pull request for the operator to merge or leave. Run only when
# task revert:offer:plan said offer=true.
#
# The revert is made with plain git on a branch cut from origin/main, and
# published through scripts/signedpush, the program the operator publishes
# with: every commit on every branch here must be signed, an App cannot hold
# a signing key, and GitHub signs a commit it creates through the API with an
# installation token. The token is handed to signedpush in its environment,
# never on a command line or in .git/config (zizmor's artipacked).
#
# Reads FAILED, WHAT, GH_TOKEN and SIGNEDPUSH_TOKEN, an App installation
# token with contents and pull-requests write. Writes url= to $GITHUB_OUTPUT
# when it is set, else to stdout.
set -euo pipefail
: "${SIGNEDPUSH_TOKEN:?an App installation token, which gets a commit signed}"
# shellcheck source=scripts/tasks/revert/context.sh
source "$(dirname "$0")/context.sh"

subject="$(git log -1 --format=%s "$SHA")"
origin="$(gh api "repos/${REPO}/commits/${SHA}/pulls" --jq '.[0].number // empty')"
git switch -q -c "$branch" origin/main
if ! git revert --no-commit "$SHA"; then
	git revert --abort
	echo "::error::${short} no longer reverts cleanly onto main, which has moved on since. Nothing is offered: revert it by hand, or fix forward."
	exit 1
fi
git -c user.name=revert -c user.email=revert@invalid commit -q \
	-m "revert: ${subject:0:90}" \
	-m "This reverts commit ${SHA}: ${WHAT} failed after it (${RUN_URL})."

scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
printf '%s\n' \
	"## Actions for you" \
	"" \
	"Read the failed run first: ${RUN_URL}" \
	"" \
	"- **If the change broke it, merge this.** It takes ${origin:+#${origin}, }${short} out, and main is what it was before." \
	"- **If it failed by chance, do not merge it.** Run the failed jobs again; when they pass, this is closed for you." \
	"" \
	"## What this is" \
	"" \
	"${WHAT} failed after ${short} merged: ${subject}" \
	"" \
	"A merged pull request cannot be reopened. To land the change again once it is fixed, revert this." \
	>"$scratch/body.md"
go build -C scripts/signedpush -o "$scratch/signedpush" .
"$scratch/signedpush" -branch "$branch" -open-pr \
	-title "revert: ${origin:+#${origin} }broke ${FAILED} (${short})" \
	-body-file "$scratch/body.md" -draft=false
url="$(GH_TOKEN="$SIGNEDPUSH_TOKEN" gh pr list --repo "$REPO" --head "$branch" --state open --json url --jq '.[0].url // empty')"
if [ -z "$url" ]; then
	echo "::error::signedpush published ${branch}, and no pull request is open from it"
	exit 1
fi
echo "url=${url}" >>"$GITHUB_OUTPUT"
echo "${WHAT} failed after this merge; its revert is offered as ${url}" >>"$GITHUB_STEP_SUMMARY"
