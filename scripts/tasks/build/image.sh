#!/usr/bin/env bash
#
# task build TARGET=<order>: build the work order's image and publish it,
# reusing one of the same inputs (#514); and, for an order that makes a
# release, release it: the application's own directory with the image pinned
# by digest, under the version the image reports. Each step is a script of
# its own beside this one, which tests/go/repo/fabricator_test.go runs.
#
# Reads TARGET and GH_TOKEN, which needs packages: write.
set -euo pipefail
: "${TARGET:?name the work order: task build TARGET=<name>; task build:targets lists them}"
# shellcheck source=scripts/tasks/build/context.sh
source "$(dirname "$0")/context.sh"

o="$(order "$TARGET")"
name="$(jq -r .name <<<"$o")"
export CONTEXT ORDER_PINS READS RELEASE IMAGE PACKAGE
CONTEXT="$(jq -r .context <<<"$o")"
ORDER_PINS="$(jq -r '.pins // empty' <<<"$o")"
READS="$(jq -c .reads <<<"$o")"
RELEASE="$(jq -c .release <<<"$o")"
IMAGE="ghcr.io/${REPO}-${name}"

PACKAGE="${REPO_NAME}-${name}"
step build/pins
PINS="$(output build/pins args)" step build/reuse
step build/reads
echo "$TOKEN" | docker login ghcr.io -u "$ACTOR" --password-stdin
PINS="$(output build/pins args)" \
FINGERPRINT="$(output build/reuse fingerprint)" \
REUSED="$(output build/reuse digest)" \
READS_DIR="$(output build/reads dir)" \
	step build/publish

[ "$RELEASE" != null ] || exit 0
PACKAGE="${REPO_NAME}-${name}-release"
DIGEST="$(output build/publish digest)"
export DIGEST
step build/release-reuse
[ "$(output build/release-reuse needed)" = true ] || exit 0
step build/version
VERSION="$(output build/version version)" step build/number
ARTIFACT="${IMAGE}-release" \
	TAG="$(output build/number tag)" \
	FINGERPRINT="$(output build/release-reuse fingerprint)" \
	step build/release
