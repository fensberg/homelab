#!/usr/bin/env bash
#
# task rollback:upgrade: offer a revert of the Talos bump whose roll stopped,
# as a draft pull request, never merged here. Run only when
# task rollback:upgrade:plan said a revert is offered.
#
# TALOS_VERSION is put back as it was before the bump, and nothing else: the
# tree is main's with that one line changed, signed by GitHub as the
# converge's revert is.
#
# Reads GH_TOKEN, the procurement App's token; SHA, VERSION and PREVIOUS from
# the plan; REPO and RUN_URL. Prints the pull request's url, for
# $GITHUB_OUTPUT when it is set.
set -euo pipefail
: "${SHA:?}" "${VERSION:?}" "${PREVIOUS:?}" "${REPO:?}" "${RUN_URL:?}"
out="${GITHUB_OUTPUT:-/dev/stdout}"

versions="$(sed "s/^TALOS_VERSION=.*/TALOS_VERSION=$PREVIOUS/" scripts/versions.env)"$'\n'
tree=$(gh api "repos/$REPO/git/trees" \
	-f base_tree="$(git rev-parse "HEAD^{tree}")" \
	-f "tree[][path]=scripts/versions.env" \
	-f "tree[][mode]=100644" \
	-f "tree[][type]=blob" \
	-f "tree[][content]=$versions" \
	--jq .sha)
commit=$(gh api "repos/$REPO/git/commits" \
	-f message="revert: the machines go back from Talos $VERSION to $PREVIOUS" \
	-f tree="$tree" \
	-f "parents[]=$(git rev-parse HEAD)" \
	--jq .sha)
branch="revert/roll-stopped-${SHA::8}"
gh api "repos/$REPO/git/refs" -f ref="refs/heads/$branch" -f sha="$commit" >/dev/null
url=$(gh pr create --draft --base main --head "$branch" \
	--title "revert: the machine roll to Talos $VERSION stopped" \
	--body "$(printf '%s\n' \
		"The machine roll to Talos $VERSION stopped part-way. Merging this puts TALOS_VERSION in scripts/versions.env back to $PREVIOUS, as it was before ${SHA::8}, and changes nothing else; the next window then rolls the machines already moved back to $PREVIOUS, the same way they went forward. Talos moves between patch versions in either direction." \
		"" \
		"**Do not merge it if the failure is not the version's** - a runner, the cluster, a check of the roll's own. Read the issue the roll opened, and the run, first." \
		"" \
		"Run: $RUN_URL")")
echo "url=$url" >>"$out"
