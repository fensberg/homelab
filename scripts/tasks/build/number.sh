#!/usr/bin/env bash
#
# A step of task build; reads OWNER, PACKAGE and VERSION, writes tag=.
#
# The next counter for this version, from the tags the registry already
# holds. None yet - the package does not exist - is the first release.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
case "$(gh api "users/${OWNER}" --jq .type)" in
Organization) base="orgs/${OWNER}" ;;
User) base="users/${OWNER}" ;;
*)
	echo "::error::could not tell whether ${OWNER} is an organization or a user"
	exit 1
	;;
esac
tags=""
if listed="$(gh api --paginate "${base}/packages/container/${PACKAGE}/versions" --jq '.[].metadata.container.tags[]' 2>&1)"; then
	tags="$listed"
elif ! grep -q "HTTP 404" <<<"$listed"; then
	echo "::error::could not list the release tags of ${PACKAGE}: ${listed}"
	exit 1
fi
n=0
while IFS= read -r tag; do
	case "$tag" in
	"${VERSION}"-*)
		m="${tag#"${VERSION}"-}"
		if [[ $m =~ ^[0-9]+$ ]] && [ "$m" -gt "$n" ]; then
			n="$m"
		fi
		;;
	esac
done <<<"$tags"
echo "tag=${VERSION}-$((n + 1))" >>"$GITHUB_OUTPUT"
