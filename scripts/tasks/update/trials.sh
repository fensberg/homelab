#!/usr/bin/env bash
#
# task update:trials: what to try, when the shared pull request is red. It
# holds every routine update, and one our checks refuse holds up the rest, so
# each update whose tool a failed check takes is tried alone (#1098).
#
# Tries nothing when there is no such pull request, when its checks passed or
# are still running, and when it conflicts with main: Renovate builds it
# again for that by itself.
#
# Reads GITHUB_TOKEN and GITHUB_REPOSITORY. Writes trials=, a JSON list, to
# $GITHUB_OUTPUT when it is set, else to stdout.
set -euo pipefail
: "${GITHUB_OUTPUT:=/dev/stdout}"
# shellcheck source=scripts/tasks/update/github.sh
source "$(dirname "$0")/github.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

nothing() {
	echo "Nothing to try: $1."
	echo "trials=[]" >>"$GITHUB_OUTPUT"
	exit 0
}

number="$(ask "pulls?state=open&head=${GITHUB_REPOSITORY%%/*}:${shared}" | jq -r '.[0].number // empty')"
[ -n "$number" ] || nothing "no shared pull request is open"
ask "pulls/${number}" >"$work/pull"
[ "$(jq -r .mergeable "$work/pull")" != false ] || nothing "#${number} conflicts with main, so Renovate builds it again"
head="$(jq -r .head.sha "$work/pull")"
ask "actions/workflows/pr-validation.yml/runs?event=pull_request&head_sha=${head}&per_page=1" | jq '.workflow_runs[0] // {}' >"$work/run"
[ "$(jq -r '.status // "missing"' "$work/run")" = completed ] || nothing "the checks of #${number} have not finished"
[ "$(jq -r .conclusion "$work/run")" = failure ] || nothing "the checks of #${number} did not fail"
jobs_of "$(jq -r .id "$work/run")" >"$work/jobs"

# What it moves: a pin in versions.env by its name, and anything else by the
# directory it is in. The lock moves with the pins, and the Node packages,
# which are at the top, are one update by the name npm.
git fetch --quiet --no-tags origin "$head"
updates="$(
	git diff --unified=0 HEAD...FETCH_HEAD -- scripts/versions.env | sed -n 's/^+\([A-Z][A-Z0-9_]*\)=.*/\1/p'
	git diff --name-only HEAD...FETCH_HEAD -- ':!scripts/versions.env' ':!scripts/deliveries.lock' |
		sed -E 's#^(package\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml)$#npm/&#' | xargs -r -n1 dirname
)"
# What update:try can be told, by .github/workflows/renovate.yml and by try.sh.
trials="$(go run -C scripts/procurement . trials -jobs "$work/jobs" -updates "$(sort -u <<<"$updates" | xargs)" \
	-carries "SHARD PROOFS_CHANGED_SINCE ENGINEER_NEEDS_SCHEDULER ZIZMOR_OFFLINE")"
[ "$trials" != "[]" ] || nothing "no check of #${number} that failed takes a tool it moves"
echo "Trying, for #${number}:"
jq -r '.[].name' <<<"$trials"
echo "trials=${trials}" >>"$GITHUB_OUTPUT"
