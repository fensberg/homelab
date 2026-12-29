#!/usr/bin/env bash
#
# What Renovate is told on top of .github/renovate.json, as JSON: that each
# update our checks refuse alone has a pull request of its own. Run by
# versions.sh, before Renovate.
#
# An update is set aside while its pull request is open. Nothing else
# remembers it, so merging or closing that is all it takes to put the tool
# back with the rest.
#
# Reads GITHUB_TOKEN, GITHUB_REPOSITORY and GITHUB_RUN_ID, and from task
# update:trials TRIALS, what this run tried, and REFUSED, each update of the
# shared pull request that is refused with no trial. Writes the rules to stdout, and what
# it made of the trials to stderr.
set -euo pipefail
# No default for the second: not handed on, nothing would be parted and nothing
# would say so.
: "${GITHUB_RUN_ID:?}" "${REFUSED:?}"
# shellcheck source=scripts/tasks/update/github.sh
source "$(dirname "$0")/github.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

printf '%s' "${TRIALS:-[]}" >"$work/trials"
jobs_of "$GITHUB_RUN_ID" >"$work/ended"
# What each trial said (try.sh), beside how its job ended.
jq -r --slurpfile trials "$work/trials" \
	'.jobs[] | select(.name as $n | any($trials[0][]; .name == $n)) | .id' "$work/ended" >"$work/ids"
while IFS= read -r id; do
	ask "check-runs/${id}/annotations?per_page=100" |
		jq --argjson id "$id" '{id: $id, said: [.[] | select(.title == "Trial") | .message]}'
done <"$work/ids" >"$work/said"
jq --slurpfile said "$work/said" \
	'.jobs |= map(.id as $id | . + {said: ([$said[] | select(.id == $id) | .said[]])})' "$work/ended" >"$work/jobs"
# Of this repository's own branches: a fork can name one anything.
ask "pulls?state=open&per_page=100" >"$work/pulls"
if [ "$(jq length "$work/pulls")" -ge 100 ]; then
	echo "::error::a hundred pull requests or more are open, so one set aside could be missed" >&2
	exit 1
fi
parked="$(jq -r --arg repo "$GITHUB_REPOSITORY" \
	'[.[].head | select(.repo.full_name == $repo) | .ref | select(startswith("renovate/parked-"))] | join(" ")' "$work/pulls")"
# Every file an update can be in, for the directories one is known by.
go run -C scripts/procurement . set-aside -trials "$work/trials" -jobs "$work/jobs" -parked "$parked" \
	-refused "$(jq -r 'join(" ")' <<<"$REFUSED")" \
	-files "$(git ls-files -- '*.terraform.lock.hcl' '*go.sum' pnpm-lock.yaml '.github/*' 'infrastructure/*' 'scripts/tasks/*' 'tests/go/integration/*' | xargs)"
