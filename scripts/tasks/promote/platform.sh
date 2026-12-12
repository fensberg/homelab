#!/usr/bin/env bash
#
# task promote:platform: bring the platform's newest release to the gate,
# as a pull request moving each site's line in management/versions.json and
# nothing else. Opened by procurement, never merged here.
#
# Procurement's token, not the job's own: a pull request opened with the
# job's token starts no workflow, so its plan would never be made.
#
# Reads GH_TOKEN, the procurement App's token; READ_TOKEN, REPO and
# RUN_URL.
set -euo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
# The newest release, as the packaging job described it: its
# version is the tag and what it was published as is in its notes.
version="$(GH_TOKEN="$READ_TOKEN" gh api "repos/${REPO}/releases/latest" --jq .tag_name)"
digest="$(GH_TOKEN="$READ_TOKEN" gh api "repos/${REPO}/releases/latest" --jq .body | grep -oE 'sha256:[0-9a-f]{64}' | head -n 1 || true)"
if [[ ! $version =~ ^v20[0-9]{2}\.[0-9]+\.[0-9]+$ ]] || [[ ! $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
	echo "::error::the newest release does not say a version of the platform and what it was published as, so there is nothing to deliver"
	exit 1
fi

main="$(gh api "repos/${REPO}/git/ref/heads/main" --jq .object.sha)"
base_tree="$(gh api "repos/${REPO}/git/commits/${main}" --jq .tree.sha)"
pins="management/versions.json"
moved="$RUNNER_TEMP/versions.json"
gh api "repos/${REPO}/contents/${pins}?ref=${main}" --jq .content | base64 -d >"$moved"
before="$(sha256sum <"$moved")"
go run -C scripts/procurement . deliver-platform -pins "$moved" -version "$version" -digest "$digest"
if [ "$(sha256sum <"$moved")" = "$before" ]; then
	echo "the platform: every site already runs ${version}" >>"$GITHUB_STEP_SUMMARY"
	exit 0
fi

branch="deliver/platform-${version}"
if [ -n "$(gh pr list --repo "$REPO" --head "$branch" --state open --json number --jq '.[0].number // empty')" ]; then
	echo "the platform: ${version} is already at the gate" >>"$GITHUB_STEP_SUMMARY"
	exit 0
fi

blob="$(gh api "repos/${REPO}/git/blobs" -f content="$(base64 -w0 "$moved")" -f encoding=base64 --jq .sha)"
tree="$(gh api "repos/${REPO}/git/trees" -f base_tree="$base_tree" \
	-f "tree[][path]=${pins}" -f "tree[][mode]=100644" -f "tree[][type]=blob" -f "tree[][sha]=${blob}" --jq .sha)"
commit="$(gh api "repos/${REPO}/git/commits" -f tree="$tree" -f "parents[]=${main}" \
	-f message="feat(platform): release ${version}" --jq .sha)"
gh api "repos/${REPO}/git/refs" -f ref="refs/heads/${branch}" -f sha="$commit" >/dev/null
url="$(gh pr create --repo "$REPO" --base main --head "$branch" --title "feat(platform): release ${version}" \
	--body "$(printf '%s\n' \
		"## Actions for you" "" \
		"Read the plan below before merging: it says what this release would do to each site. Merging converges every site onto it." "" \
		"## What this is" "" \
		"The fabricator published the platform as \`${version}\` (\`${digest}\`). This moves each site's line in \`${pins}\` to it, and changes nothing else." "" \
		"Procurement opened this; it is never merged without review." "" \
		"Delivered by: ${RUN_URL}")")"
echo "the platform: ${version} delivered as ${url##*/}" >>"$GITHUB_STEP_SUMMARY"

# An older release still at the gate is behind this one, and
# merging it would move the sites backwards.
gh pr list --repo "$REPO" --state open --json number,headRefName \
	--jq ".[] | select(.headRefName | startswith(\"deliver/platform-\")) | select(.headRefName != \"${branch}\") | .number" |
	while IFS= read -r old; do
		gh pr close "$old" --repo "$REPO" --delete-branch --comment "Superseded by ${url##*/}, which delivers a newer release." >/dev/null
	done
