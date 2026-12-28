#!/usr/bin/env bash
#
# Puts back each label Renovate meant one of its pull requests to have. When it
# finds a label there it did not give, such as the one that asks it to build
# the branch again, it takes the labels as changed by somebody and leaves them.
# It notes its own as given all the same, so no later run gives it either: a
# pull request with two critical flaws looked like any other (#1334). Run by
# versions.sh, after Renovate.
#
# What it meant is in the note it keeps at the end of the description. Reads
# RENOVATE_TOKEN, which may set a label, GITHUB_TOKEN and GITHUB_REPOSITORY.
set -euo pipefail
: "${RENOVATE_TOKEN:?}"
# shellcheck source=scripts/tasks/update/github.sh
source "$(dirname "$0")/github.sh"

# Of this repository's own branches: a fork can name one anything.
pulls="$(ask 'pulls?state=open&per_page=100' | jq -c --arg repo "$GITHUB_REPOSITORY" '
	.[] | select(.head.repo.full_name == $repo and (.head.ref | startswith("renovate/")))
	| [.labels[].name] as $has
	| {number, meant: ([.body // "" | capture("<!--renovate-debug:(?<note>[A-Za-z0-9+/=]+)-->").note | @base64d | fromjson | .labels // []] | first)}
	| .missing = ((.meant // []) - $has)')"
unread=0
while read -r pull; do
	[ -n "$pull" ] || continue
	number="$(jq .number <<<"$pull")"
	if [ "$(jq .meant <<<"$pull")" = null ]; then
		echo "::error::#${number} does not say which labels Renovate meant it to have, where it noted that before"
		unread=1
		continue
	fi
	[ "$(jq '.missing | length' <<<"$pull")" -gt 0 ] || continue
	# The token is in no command line.
	curl --config - --proto '=https' -fsS -H 'Accept: application/vnd.github+json' --data "$(jq -c '{labels: .missing}' <<<"$pull")" \
		"https://api.github.com/repos/${GITHUB_REPOSITORY}/issues/${number}/labels" >/dev/null <<<"header = \"Authorization: Bearer ${RENOVATE_TOKEN}\""
	echo "#${number} is given what Renovate meant it to have: $(jq -r '.missing | join(", ")' <<<"$pull")"
done <<<"$pulls"
exit "$unread"
