#!/usr/bin/env bash
#
# A step of task package.
#
# What the version brings, where a person and a pull request moving a
# site to it can read it: the pull requests merged since the last one,
# and the digest to pin. The release's tag is the version's name on the
# commit it was packed from.
#
# Every run, and not only the one that published: a version that was
# published and could not be described - the release refused, the run
# cancelled between the two - is described by the next run to find it,
# from what that version says of itself under main's signature. One already
# described is left.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
if [[ ! $VERSION =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	echo "::error::there is no version to describe: '${VERSION}' is not one"
	exit 1
fi
if gh release view "$VERSION" --repo "$REPO" >/dev/null 2>&1; then
	echo "${VERSION} is described already"
	exit 0
fi
if [[ ! $DIGEST =~ ^sha256:[0-9a-f]{64}$ ]] || [[ ! $SHA =~ ^[0-9a-f]{7,64}$ ]]; then
	echo "::error::nothing says what ${VERSION} was published as and from which commit, so it cannot be described"
	exit 1
fi
gh release create "$VERSION" --repo "$REPO" --target "$SHA" \
	--title "${NAME} ${VERSION}" --generate-notes \
	--notes "$(printf '%s\n' \
		"Published as \`${ARTIFACT}:${VERSION}\`" "" \
		"\`${DIGEST}\`" "" \
		"A site runs this when its own config pins it. Publishing it changed nothing that is running.")"
