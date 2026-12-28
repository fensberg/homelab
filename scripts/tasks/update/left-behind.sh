#!/usr/bin/env bash
#
# Which of Renovate's pull requests hold an update it does not mean them to:
# left-behind.sh <Renovate's report>. Their branches go to stdout, as a JSON
# list, and what each one holds to stderr. versions.sh runs it on what Renovate
# decided, before it writes anything, so that those branches are built from
# main and not from what is on them.
#
# Renovate adds to a branch that is there. It sees that an update has left one
# only by its own cache, and a run here starts with no cache: an update that
# was set aside stayed in the code of #1234, where nothing named it any more
# (#1398). The commit says what it was built from (commitBody in
# .github/renovate.json), and that is what is compared.
#
# Reads GITHUB_TOKEN, which may read pull requests, and GITHUB_REPOSITORY.
set -euo pipefail
report="${1:?}"
# shellcheck source=scripts/tasks/update/github.sh
source "$(dirname "$0")/github.sh"

# What each branch is meant to hold, in the words of its commit. An update that
# still waits its week is in a branch only when all of them wait.
meant="$(jq -c '[.repositories[]?.packageFiles[]?[]? | .packageFile as $file | .deps[]? | .depName as $name | .updates[]?
	| {branch: .branchName, waits: (.pendingChecks // false), line: ("- \($name // "") \(.newValue // "") \(.newDigest // "") in \($file)" | gsub(" +"; " "))}]
	| group_by(.branch) | map({key: (.[0].branch // ""), value: ((map(select(.waits | not)) | if . == [] then null else . end) // . | map(.line) | unique)}) | from_entries' "$report")"
if jq -e '.[""]' <<<"$meant" >/dev/null; then
	echo "::error::Renovate's report no longer says which branch an update is in, so what has left one cannot be told." >&2
	exit 1
fi
# Of this repository's own branches: a fork can name one anything.
pulls="$(ask 'pulls?state=open&per_page=100' | jq -r --arg repo "$GITHUB_REPOSITORY" \
	'.[] | select(.head.repo.full_name == $repo and (.head.ref | startswith("renovate/"))) | "\(.number) \(.head.ref) \(.user.login)"')"
again='[]'
while read -r number branch author; do
	[ -n "$number" ] || continue
	holds="$(jq -c --arg branch "$branch" '.[$branch] // empty' <<<"$meant")"
	[ -n "$holds" ] || continue
	# One that somebody else has committed to is theirs: built from main, it
	# would lose what they did. Renovate leaves it alone as well.
	extra="$(ask "pulls/${number}/commits?per_page=100" | jq -r --arg author "$author" --argjson meant "$holds" '
		if any(.[]; .author.login != $author) then "" else
			[.[-1].commit.message | split("\n")[] | select(startswith("- ")) | gsub(" +"; " ")] as $holds
			| if $holds != [] then $holds - $meant | map(ltrimstr("- ")) | join("; ")
			elif ($meant | length) > 1 then "its commit does not say what it holds" else "" end
		end')"
	[ -n "$extra" ] || continue
	echo "#${number} holds what it is not meant to: ${extra}" >&2
	again="$(jq -c --arg branch "$branch" '. + [$branch]' <<<"$again")"
done <<<"$pulls"
echo "$again"
