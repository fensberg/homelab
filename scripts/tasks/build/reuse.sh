#!/usr/bin/env bash
#
# A step of task build; reads OWNER, PACKAGE, CONTEXT, READS and PINS,
# writes fingerprint= and, when one exists, digest=.
#
# Whether this exact image already exists (#514). The fingerprint is
# the whole of what the image is made from (fingerprint.sh), and a build of
# the same fingerprint is reused rather than repeated. Rebuilding is not free
# here even when it succeeds: a game server's build downloads the game
# again and is never byte-identical, so every rebuild used to become a
# new digest, a new release and a new counter value for nothing.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
fingerprint="$(bash "$(dirname "$0")/fingerprint.sh")"
echo "fingerprint=${fingerprint}" >>"$GITHUB_OUTPUT"
case "$(gh api "users/${OWNER}" --jq .type)" in
Organization) base="orgs/${OWNER}" ;;
User) base="users/${OWNER}" ;;
*)
	echo "::error::could not tell whether ${OWNER} is an organization or a user"
	exit 1
	;;
esac
if ! listed="$(gh api --paginate "${base}/packages/container/${PACKAGE}/versions" \
	--jq ".[] | select(.metadata.container.tags | index(\"${fingerprint}\")) | .name" 2>&1)"; then
	if grep -q "HTTP 404" <<<"$listed"; then
		listed=""
	else
		echo "::error::could not list the builds of ${PACKAGE}: ${listed}"
		exit 1
	fi
fi
digest="${listed%%$'\n'*}"
if [ -n "$digest" ]; then
	echo "digest=${digest}" >>"$GITHUB_OUTPUT"
	echo "${digest} says it is built from these exact inputs, and is reused if main signed it" >>"$GITHUB_STEP_SUMMARY"
fi
