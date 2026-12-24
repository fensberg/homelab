#!/usr/bin/env bash
#
# task promote: bring each application's newest release to the gate, as a
# pull request moving the pin in every site that follows its releases.
# Opened by procurement, never merged here.
#
# Through the API rather than git push: a commit created there is signed by
# GitHub on the App's behalf, which the ruleset requiring signatures on
# every branch accepts. One pull request per release, on a branch named for
# it; an older delivery of the same workload still open is closed, because
# branches here cannot be force-updated.
#
# Reads GH_TOKEN, the procurement App's token; READ_TOKEN, one that can
# read the registry; REPO, OWNER, REPO_NAME, ORDERS (task build:targets'
# orders=) and RUN_URL.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
case "$(GH_TOKEN="$READ_TOKEN" gh api "users/${OWNER}" --jq .type)" in
Organization) base_path="orgs/${OWNER}" ;;
User) base_path="users/${OWNER}" ;;
*)
	echo "::error::could not tell whether ${OWNER} is an organization or a user"
	exit 1
	;;
esac
main="$(gh api "repos/${REPO}/git/ref/heads/main" --jq .object.sha)"
base_tree="$(gh api "repos/${REPO}/git/commits/${main}" --jq .tree.sha)"

# Each site that was given applications says which in a file of its
# own, found there rather than named: which sites those are is the
# Flux tree's to say. A release goes to every site whose block for
# the application follows new releases, in one pull request, and to
# no other - a site that holds its pin keeps what it runs, which is
# how two sites run two versions.
mapfile -t sites < <(gh api "repos/${REPO}/git/trees/${base_tree}?recursive=1" \
	--jq '.tree[].path | select(test("^clusters/[^/]+/applications\\.yaml$"))')
if [ "${#sites[@]}" -eq 0 ]; then
	echo "no site has been given an application, so there is nowhere to deliver a release" >>"$GITHUB_STEP_SUMMARY"
	exit 0
fi

while IFS= read -r name; do
	package="${REPO_NAME}-${name}-release"
	# jq's program, in single quotes so the shell leaves it alone. It
	# takes a tag that names a release and no other: a fingerprint is a tag
	# as well, and so is where cosign keeps an image's signatures. It
	# names no variable of its own: a `$` inside single quotes reads to
	# a linter as an expansion somebody forgot.
	read -r tag digest < <(GH_TOKEN="$READ_TOKEN" gh api --paginate "${base_path}/packages/container/${package}/versions" \
		--jq '.[] | {at: .created_at, name: .name, tag: (.metadata.container.tags | map(select(test("^[0-9][0-9A-Za-z.]*-[0-9]+$"))) | .[0])} | select(.tag != null) | "\(.at) \(.tag) \(.name)"' |
		sort -r | head -n 1 | cut -d' ' -f2-)
	if [ -z "${tag:-}" ]; then
		echo "::error::${package} holds no release, although the ${name} order makes one"
		exit 1
	fi

	# The verb moves the pin in a site's file, and leaves alone a site
	# that does not run the application or holds its pin.
	moved="$RUNNER_TEMP/moved"
	rm -rf "$moved"
	mkdir -p "$moved"
	taken=()
	for i in "${!sites[@]}"; do
		gh api "repos/${REPO}/contents/${sites[$i]}?ref=${main}" --jq .content | base64 -d >"${moved}/${i}.yaml"
		before="$(sha256sum <"${moved}/${i}.yaml")"
		go run -C scripts/procurement . deliver -releases "${moved}/${i}.yaml" -name "$name" -tag "$tag" -digest "$digest"
		if [ "$(sha256sum <"${moved}/${i}.yaml")" != "$before" ]; then
			taken+=("$i")
		fi
	done
	if [ "${#taken[@]}" -eq 0 ]; then
		echo "${name}: every site that follows its releases already runs ${tag}" >>"$GITHUB_STEP_SUMMARY"
		continue
	fi

	# A workflow on a branch can write to the registry, so what is
	# delivered is what main signed, and as the release it says inside: a
	# tag can be moved onto an older one (#286).
	subject="ghcr.io/${REPO,,}-${name}-release@${digest}"
	SUBJECT="$subject" bash scripts/tasks/signature/verify.sh >/dev/null
	command -v oras >/dev/null || {
		bash scripts/take-delivery.sh oras >&2
		export PATH="${HOME}/.local/bin:${PATH}"
	}
	inside="$(oras manifest fetch "$subject" | jq -r '.annotations["org.opencontainers.image.revision"] // empty')"
	if [ "${inside%%@*}" != "$tag" ]; then
		echo "::error::${package} has ${tag} on what was published as '${inside%%@*}', so it is not delivered" >&2
		exit 1
	fi

	branch="deliver/${name}-${tag}"
	if [ -n "$(gh pr list --repo "$REPO" --head "$branch" --state open --json number --jq '.[0].number // empty')" ]; then
		echo "${name}: ${tag} is already at the gate" >>"$GITHUB_STEP_SUMMARY"
		continue
	fi

	entries=()
	files=""
	for i in "${taken[@]}"; do
		blob="$(gh api "repos/${REPO}/git/blobs" -f content="$(base64 -w0 "${moved}/${i}.yaml")" -f encoding=base64 --jq .sha)"
		entries+=(-f "tree[][path]=${sites[$i]}" -f "tree[][mode]=100644" -f "tree[][type]=blob" -f "tree[][sha]=${blob}")
		files="${files}${files:+, }\`${sites[$i]}\`"
	done
	tree="$(gh api "repos/${REPO}/git/trees" -f base_tree="$base_tree" "${entries[@]}" --jq .sha)"
	commit="$(gh api "repos/${REPO}/git/commits" -f tree="$tree" -f "parents[]=${main}" \
		-f message="feat(${name}): release ${tag}" --jq .sha)"
	gh api "repos/${REPO}/git/refs" -f ref="refs/heads/${branch}" -f sha="$commit" >/dev/null
	url="$(gh pr create --repo "$REPO" --base main --head "$branch" --title "feat(${name}): release ${tag}" \
		--body "$(printf '%s\n' \
			"## Actions for you" "" \
			"Merging this releases ${name} ${tag} to every site named below, which restarts it there. Merge when that disturbs nobody." "" \
			"## What this is" "" \
			"The fabricator published \`${tag}\` (\`${digest}\`). This moves the pin in ${files} to it, and changes nothing else." "" \
			"Procurement opened this; it is never merged without review." "" \
			"Delivered by: ${RUN_URL}")")"
	echo "${name}: ${tag} delivered as ${url##*/}" >>"$GITHUB_STEP_SUMMARY"

	# Older deliveries of this workload are superseded by this one.
	gh pr list --repo "$REPO" --state open --json number,headRefName \
		--jq ".[] | select(.headRefName | startswith(\"deliver/${name}-\")) | select(.headRefName != \"${branch}\") | .number" |
		while IFS= read -r old; do
			gh pr close "$old" --repo "$REPO" --delete-branch --comment "Superseded by ${url##*/}, which delivers a newer release." >/dev/null
		done
done < <(jq -r '.[] | select(.release) | .name' <<<"$ORDERS")
