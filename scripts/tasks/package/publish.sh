#!/usr/bin/env bash
#
# A step of task package; writes digest=.
#
# Packed from git, not from the checkout: exactly the tracked files the
# manifest holds, as they are at this commit, at the paths they have in
# the repository. Pushed as the artifact type OpenTofu fetches a module
# package as, and tagged with its fingerprint so the same files are not
# published twice.
#
# Its digest is the push's own answer. Asked for afterwards by its tag, it
# would be whatever is under the tag by then, and main would sign that.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
mapfile -t files <"${RUNNER_TEMP}/held"
git archive --format=zip -o "${RUNNER_TEMP}/package.zip" HEAD -- "${files[@]}"

echo "$TOKEN" | oras login ghcr.io -u "$ACTOR" --password-stdin
# From the directory holding it, so the layer is named for the file
# and not for a path on this runner.
digest="$(
	cd "$RUNNER_TEMP"
	oras push "${ARTIFACT}:${VERSION}" \
		--artifact-type application/vnd.opentofu.modulepkg \
		--format json \
		--annotation "org.opencontainers.image.revision=${SHA}" \
		--annotation "org.opencontainers.image.source=${SOURCE}" \
		--annotation "org.opencontainers.image.version=${VERSION}" \
		package.zip:archive/zip | jq -r .digest
)"
if [[ ! $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
	echo "::error::the registry did not say what ${VERSION} was published as, so there is no digest for a site to pin"
	exit 1
fi
oras tag "${ARTIFACT}@${digest}" "${FINGERPRINT}"
echo "digest=${digest}" >>"$GITHUB_OUTPUT"
{
	echo "### ${ARTIFACT##*/} ${VERSION}"
	echo ""
	echo "\`${ARTIFACT}:${VERSION}\`"
	echo ""
	echo "\`${digest}\`"
} >>"$GITHUB_STEP_SUMMARY"
