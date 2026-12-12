#!/usr/bin/env bash
#
# task update: submit each delivery task update:plan found, as a pull request
# moving the one pin line, opened by the procurement App.
#
# Through the API rather than git push. A commit created there is signed by
# GitHub on the App's behalf, which the ruleset requiring signatures on every
# branch accepts; a push from this runner would be unsigned and refused - the
# same reasoning scripts/signedpush documents.
#
# Reads GH_TOKEN, the procurement App's token; DELIVERIES, as task
# update:plan wrote it; REPO and RUN_URL.
set -euo pipefail
: "${DELIVERIES:?}" "${REPO:?}" "${RUN_URL:?}"
summary="${GITHUB_STEP_SUMMARY:-/dev/stderr}"
scratch="${RUNNER_TEMP:-$(mktemp -d)}"
while IFS= read -r delivery; do
	name="$(jq -r '.name' <<<"$delivery")"
	pin="$(jq -r '.pin' <<<"$delivery")"
	pins="$(jq -r '.pins' <<<"$delivery")"
	build="$(jq -r '.build' <<<"$delivery")"
	recorded="$(jq -r '.recorded' <<<"$delivery")"
	branch="expedite/${name}-${build}"

	# A delivery already submitted is picked up again, not submitted
	# twice - the release window may not have come round yet.
	pr="$(gh pr list --repo "$REPO" --head "$branch" --state open --json number --jq '.[0].number // empty')"
	if [ -n "$pr" ]; then
		echo "${name}: pull request #${pr} already carries this delivery"
		continue
	fi

	# Edit main as it is now, not the checkout: main can have moved
	# since this run started, and the commit's parent is main.
	base="$(gh api "repos/${REPO}/git/ref/heads/main" --jq .object.sha)"
	base_tree="$(gh api "repos/${REPO}/git/commits/${base}" --jq .tree.sha)"
	gh api "repos/${REPO}/contents/${pins}?ref=${base}" --jq .content | base64 -d >"$scratch/pin.env"

	sed -i -E "s#^${pin}=[0-9]*\$#${pin}=${build}#" "$scratch/pin.env"
	if ! grep -qx "${pin}=${build}" "$scratch/pin.env"; then
		echo "::error::could not find the ${pin} line in ${pins}; its shape has changed and this needs updating"
		exit 1
	fi

	blob="$(gh api "repos/${REPO}/git/blobs" -f content="$(base64 -w0 "$scratch/pin.env")" -f encoding=base64 --jq .sha)"
	tree="$(gh api "repos/${REPO}/git/trees" \
		-f base_tree="$base_tree" \
		-f "tree[][path]=${pins}" \
		-f "tree[][mode]=100644" \
		-f "tree[][type]=blob" \
		-f "tree[][sha]=${blob}" \
		--jq .sha)"
	title="feat(${name}): take delivery of build ${build}"
	message="$(printf '%s\n' \
		"$title" \
		"" \
		"Its supplier published a new build, and clients refuse a server on an" \
		"older one. Pins it; the fabricator builds the image and the release" \
		"from the pin." \
		"" \
		"Taken by expediting: ${RUN_URL}")"
	# No author, committer or signature field: GitHub signs on the App's
	# behalf and attributes the commit to it.
	commit="$(gh api "repos/${REPO}/git/commits" -f message="$message" -f tree="$tree" -f "parents[]=${base}" --jq .sha)"
	gh api "repos/${REPO}/git/refs" -f ref="refs/heads/${branch}" -f sha="$commit" >/dev/null

	url="$(gh pr create --repo "$REPO" --base main --head "$branch" \
		--title "$title" \
		--body "$(printf '%s\n' \
			"## What this is" \
			"" \
			"The supplier of ${name} published build **${build}**. Clients update themselves and refuse a server on an older build, so this pins it in \`${pins}\`: \`${recorded:-unknown}\` → \`${build}\`." \
			"" \
			"## What happens next" \
			"" \
			"Nothing needs you. At 4am on the first site's clock the expediter merges this under its standing order, which covers this one line and refuses anything more. The fabricator then builds the image and the release, procurement delivers it, and the same window merges that delivery if the supplier's build is all that changed. A release carrying anything else waits for a review." \
			"" \
			"Taken by expediting: ${RUN_URL}")")"
	echo "${name}: opened ${url##*/}" >>"$summary"
done < <(jq -c '.[]' <<<"$DELIVERIES")
