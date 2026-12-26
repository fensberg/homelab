#!/usr/bin/env bash
#
# Has Renovate build again each pull request of its whose lock could not be
# written. By itself it does so only once the version moves again or somebody
# ticks a box, and until then the pull request cannot pass: ten were left so
# by one bad minute at GitHub (2026-12-26). Run by versions.sh, before
# Renovate.
#
# Renovate marks the commit such a lock is missing from, and builds a branch
# again when its pull request has this label, which it then takes off. One
# somebody else has committed to since has another commit at its head, with no
# mark, so what they did stays.
#
# Reads RENOVATE_TOKEN, which may read the marks and set a label, and
# GITHUB_REPOSITORY.
set -euo pipefail
: "${RENOVATE_TOKEN:?}" "${GITHUB_REPOSITORY:?}"

# api PATH [CURL ARGS...]: what GitHub answers. The token is in no command line.
api() {
	local path="$1"
	shift
	curl --config - --proto '=https' -fsS -H 'Accept: application/vnd.github+json' "$@" \
		"https://api.github.com/repos/${GITHUB_REPOSITORY}/${path}" <<<"header = \"Authorization: Bearer ${RENOVATE_TOKEN}\""
}

# Of this repository's own branches: a fork can name one anything.
pulls="$(api 'pulls?state=open&per_page=100' | jq -r --arg repo "$GITHUB_REPOSITORY" \
	'.[] | select(.head.repo.full_name == $repo and (.head.ref | startswith("renovate/"))) | "\(.number) \(.head.sha)"')"
while read -r number head; do
	[ -n "$number" ] || continue
	failed="$(api "commits/${head}/status" | jq 'any(.statuses[]; .context == "renovate/artifacts" and .state == "failure")')"
	[ "$failed" = true ] || continue
	api "issues/${number}/labels" --data '{"labels":["rebase"]}' >/dev/null
	echo "#${number} has no lock, so it is built again"
done <<<"$pulls"
