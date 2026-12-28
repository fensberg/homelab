#!/usr/bin/env bash
#
# Which of Renovate's pull requests hold an update it no longer means them to:
# left-behind.sh <Renovate's report>. Their branches go to stdout, as a JSON
# list, and what each one holds to stderr. Run by versions.sh, after Renovate.
#
# When an update leaves a pull request, Renovate takes it out of the
# description. It builds the branch again only when its own cache says that
# another set of updates was in it, and a run here starts with no cache. So an
# update that was set aside stayed in the code of #1234, where nothing named
# it any more (#1398). The commit says what it was built from
# (commitBody in .github/renovate.json), and that is what is compared.
#
# Reads GITHUB_TOKEN, which may read pull requests, and GITHUB_REPOSITORY.
set -euo pipefail
report="${1:?}"
# shellcheck source=scripts/tasks/update/github.sh
source "$(dirname "$0")/github.sh"

# What each branch is meant to hold, in the words of its commit. One that
# somebody else has committed to is left alone by Renovate, and by this.
meant="$(jq -c '[.repositories[]?.branches[]? | {key: .branchName, value: {
	edited: (.result == "pr-edited"),
	holds: [.upgrades[]? | "- \(.depName // "") \(.newValue // "") \(.newDigest // "") in \(.packageFile)" | gsub(" +"; " ")] | unique}}] | from_entries' "$report")"
# Of this repository's own branches: a fork can name one anything.
pulls="$(ask 'pulls?state=open&per_page=100' | jq -r --arg repo "$GITHUB_REPOSITORY" \
	'.[] | select(.head.repo.full_name == $repo and (.head.ref | startswith("renovate/"))) | "\(.number) \(.head.ref) \(.head.sha)"')"
if [ -n "$pulls" ] && [ "$meant" = '{}' ]; then
	echo "::error::Renovate's report names no branch, so nothing says what its pull requests are meant to hold." >&2
	exit 1
fi
again='[]'
while read -r number branch head; do
	[ -n "$number" ] || continue
	branch_meant="$(jq -c --arg branch "$branch" '.[$branch] // empty' <<<"$meant")"
	[ -n "$branch_meant" ] && [ "$(jq .edited <<<"$branch_meant")" = false ] || continue
	extra="$(ask "git/commits/${head}" | jq -r --argjson meant "$branch_meant" '
		[.message | split("\n")[] | select(startswith("- ")) | gsub(" +"; " ")] as $holds
		| if $holds != [] then $holds - $meant.holds | map(ltrimstr("- ")) | join("; ")
		elif ($meant.holds | length) > 1 then "its commit does not say what it holds" else "" end')"
	[ -n "$extra" ] || continue
	echo "#${number} holds what it is no longer meant to: ${extra}" >&2
	again="$(jq -c --arg branch "$branch" '. + [$branch]' <<<"$again")"
done <<<"$pulls"
echo "$again"
