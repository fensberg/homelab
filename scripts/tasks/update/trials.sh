#!/usr/bin/env bash
#
# task update:trials: what to try, when the shared pull request is red. It
# holds every routine update, and one our checks refuse holds up the rest, so
# each update whose tool a failed check takes is tried alone (#1098).
#
# An update that nothing here has run needs no trial. It is refused by a rule
# (policy/conftest/rules/site_updates_are_run), which is asked which those are
# whatever the checks say, and set-aside.sh parts them from the rest (#1446).
#
# Tries nothing when there is no such pull request, when its checks passed or
# are still running, and when it conflicts with main: Renovate builds it
# again for that by itself.
#
# Reads GITHUB_TOKEN and GITHUB_REPOSITORY. Writes trials= and refused=, each
# a JSON list, to $GITHUB_OUTPUT when it is set, else to stdout.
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

ask "pulls?state=open&head=${GITHUB_REPOSITORY%%/*}:${shared}" >"$work/pull"
number="$(jq -r '.[0].number // empty' "$work/pull")"
if [ -z "$number" ]; then
	echo "refused=[]" >>"$GITHUB_OUTPUT"
	nothing "no shared pull request is open"
fi
head="$(jq -r '.[0].head.sha' "$work/pull")"
git fetch --quiet --no-tags origin "$head"

# What Renovate's order writes in the shared pull request moves with the pins,
# and is no update of its own.
mapfile -t ordered < <(jq -r '.packageRules[] | select(any(.postUpgradeTasks.commands[]?; endswith(" order")))
	| .postUpgradeTasks.fileFilters[]' .github/renovate.json)
if [ "${#ordered[@]}" -eq 0 ]; then
	echo "::error::.github/renovate.json names nothing an order writes, so it was not read as it is written now."
	exit 1
fi
written="$(git diff --name-only HEAD..."$head" -- "${ordered[@]/#/:(glob)}" | jq -R . | jq -s .)"
refused="$(ASK=refused BASE="$(git rev-parse HEAD)" HEAD="$head" bash "$(dirname "$0")/../gate/weakening.sh" |
	jq -c --argjson written "$written" '. - $written')"
echo "Nothing here has run, of what #${number} moves: $(jq -r 'if . == [] then "nothing" else join(", ") end' <<<"$refused")."
echo "refused=${refused}" >>"$GITHUB_OUTPUT"

# Merged here, because GitHub works it out after main has moved and says
# nothing until it has: ten trials ran on a pull request in conflict
# (2026-12-26). It ends with 1 for a conflict, and with more when it failed.
conflicts=0
git merge-tree --write-tree HEAD "$head" >"$work/merged" || conflicts=$?
[ "$conflicts" -ne 1 ] || nothing "#${number} conflicts with main, so Renovate builds it again"
[ "$conflicts" -eq 0 ] || exit "$conflicts"
ask "actions/workflows/pr-validation.yml/runs?event=pull_request&head_sha=${head}&per_page=1" | jq '.workflow_runs[0] // {}' >"$work/run"
[ "$(jq -r '.status // "missing"' "$work/run")" = completed ] || nothing "the checks of #${number} have not finished"
[ "$(jq -r .conclusion "$work/run")" = failure ] || nothing "no check of #${number} that an update can be tried against failed"
jobs_of "$(jq -r .id "$work/run")" >"$work/jobs"

# What it moves: a pin in versions.env by its name, and anything else by the
# directory it is in. The Node packages, which are at the top, are one update
# by the name npm.
updates="$(
	git diff --unified=0 HEAD..."$head" -- scripts/versions.env | sed -n 's/^+\([A-Z][A-Z0-9_]*\)=.*/\1/p'
	git diff --name-only HEAD..."$head" -- "${ordered[@]/#/:(exclude,glob)}" |
		sed -E 's#^(package\.json|pnpm-lock\.yaml|pnpm-workspace\.yaml)$#npm/&#' | xargs -r -n1 dirname
)"
# What update:try can be told, by .github/workflows/renovate.yml and by try.sh.
trials="$(go run -C scripts/procurement . trials -jobs "$work/jobs" -updates "$(sort -u <<<"$updates" | xargs)" \
	-carries "SHARD PROOFS_CHANGED_SINCE ENGINEER_NEEDS_SCHEDULER ZIZMOR_OFFLINE")"
[ "$trials" != "[]" ] || nothing "no check of #${number} that failed takes a tool it moves"
echo "Trying, for #${number}:"
jq -r '.[].name' <<<"$trials"
echo "trials=${trials}" >>"$GITHUB_OUTPUT"
