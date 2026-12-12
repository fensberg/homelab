#!/usr/bin/env bash
#
# A step of task package; reads OWNER and PACKAGE, writes version=.
#
# The version is when it was published and which one of that month it
# is: v2026.10.1, then v2026.10.2, and v2026.11.1 the month after. No
# leading zero on the month, so the name is also a semantic version and
# every tool that orders versions orders these. The counter continues
# from the registry, so it never repeats.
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
	echo "::error::could not list the versions of ${PACKAGE}: ${listed}"
	exit 1
fi
month="v$(date -u +%Y.%-m)"
n=0
while IFS= read -r tag; do
	case "$tag" in
	"${month}".*)
		m="${tag#"${month}".}"
		if [[ $m =~ ^[0-9]+$ ]] && [ "$m" -gt "$n" ]; then
			n="$m"
		fi
		;;
	esac
done <<<"$tags"
echo "version=${month}.$((n + 1))" >>"$GITHUB_OUTPUT"
