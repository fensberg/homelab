#!/usr/bin/env bash
#
# task package TARGET=<order>: publish the files a package order holds, as
# an OpenTofu module package under a calendar version (v2026.10.1),
# reusing one of the same files; then describe the version with a GitHub
# Release if it is not described yet. Each step is a script of its own
# beside this one, which tests/go/repo/fabricator_test.go runs.
#
# Reads TARGET and GH_TOKEN, which needs packages: write and contents: write.
set -euo pipefail
: "${TARGET:?name the work order: task package TARGET=<name>; task build:targets lists them}"
# shellcheck source=scripts/tasks/build/context.sh
source "$(dirname "$0")/../build/context.sh"

o="$(order "$TARGET")"
NAME="$(jq -r .name <<<"$o")"
MANIFEST="$(jq -r '.package // empty' <<<"$o")"
[ -n "$MANIFEST" ] || {
	echo "::error::${NAME} is not a package order" >&2
	exit 1
}
export NAME MANIFEST
export PACKAGE="${REPO_NAME}-${NAME}-release"
export ARTIFACT="ghcr.io/${REPO}-${NAME}-release"

step package/reuse
version="$(output package/reuse version)"
digest=""
if [ "$(output package/reuse needed)" = true ]; then
	step package/number
	version="$(output package/number version)"
	VERSION="$version" FINGERPRINT="$(output package/reuse fingerprint)" step package/publish
	digest="$(output package/publish digest)"
fi
VERSION="$version" DIGEST="$digest" SHA="${digest:+$SHA}" step package/describe
