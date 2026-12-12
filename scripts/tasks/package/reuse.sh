#!/usr/bin/env bash
#
# A step of task package; reads OWNER, PACKAGE and MANIFEST, writes
# fingerprint=, needed= and version=.
#
# Whether this exact package already exists. Fingerprinted from the
# files it would hold as git has them at this commit: the same files
# are the same package, whatever else the merge changed. So a merge
# that touched nothing a site runs publishes no version.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
# What the package holds, as tracked files. A held path is a file,
# a directory - everything beneath it - or a pattern whose * stands
# for one name; :(glob) is what keeps a * from crossing a slash.
specs=()
while IFS= read -r held; do
	specs+=(":(glob)${held}")
done < <(jq -r '.holds[]' "$MANIFEST")
git ls-files -- "${specs[@]}" | LC_ALL=C sort >"${RUNNER_TEMP}/held"
if [ ! -s "${RUNNER_TEMP}/held" ]; then
	echo "::error::${MANIFEST} holds no tracked file, so there is nothing to publish"
	exit 1
fi
mapfile -t files <"${RUNNER_TEMP}/held"
fingerprint="fp-$(git ls-tree -r HEAD -- "${files[@]}" | sha256sum | cut -c1-16)"
echo "fingerprint=${fingerprint}" >>"$GITHUB_OUTPUT"

case "$(gh api "users/${OWNER}" --jq .type)" in
Organization) base="orgs/${OWNER}" ;;
User) base="users/${OWNER}" ;;
*)
	echo "::error::could not tell whether ${OWNER} is an organization or a user"
	exit 1
	;;
esac
# A package that does not exist yet is the first publish: 404, and
# nothing to reuse. Any other failure is not evidence of that.
if ! listed="$(gh api --paginate "${base}/packages/container/${PACKAGE}/versions" \
	--jq ".[] | select(.metadata.container.tags | index(\"${fingerprint}\")) | .metadata.container.tags[]" 2>&1)"; then
	if grep -q "HTTP 404" <<<"$listed"; then
		listed=""
	else
		echo "::error::could not list the versions of ${PACKAGE}: ${listed}"
		exit 1
	fi
fi
if [ -n "$listed" ]; then
	existing="$(grep -v '^fp-' <<<"$listed" | head -n 1)"
	echo "needed=false" >>"$GITHUB_OUTPUT"
	echo "version=${existing}" >>"$GITHUB_OUTPUT"
	echo "no version: ${existing} already holds these exact files" >>"$GITHUB_STEP_SUMMARY"
else
	echo "needed=true" >>"$GITHUB_OUTPUT"
fi
