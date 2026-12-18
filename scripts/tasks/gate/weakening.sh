#!/usr/bin/env bash
#
# task gate:weakening: whether a change weakens the checks, and if it does,
# whether that is all it does (policy/conftest/rules/weakening).
#
# Judged by main: main's rule and main's reader, never the change's, so a
# change cannot loosen the judge that reads it. In a job this runs as
# .github/workflows/main-gate checks it out, and runs the judging itself in
# the image the checks run in, with no network: the change's files are read
# as data and nothing of the change's runs. At a terminal it judges with
# origin/main's rule and the tools on PATH, or with RULES_FROM's.
#
# Reads BASE and HEAD, the change's two commits.
set -euo pipefail
: "${BASE:?}" "${HEAD:?}"
here="scripts/tasks/gate/weakening"
main="${MAIN:-main}"

if [ "${GITHUB_ACTIONS:-}" != true ]; then
	RULES_FROM="${RULES_FROM:-origin/$main}" exec bash "$here/judge.sh"
fi

git fetch --no-tags --quiet origin "+refs/heads/$main:refs/remotes/origin/$main"
rules="$(git rev-parse "origin/$main")"

# The image the checks run in, as main pins it for the builds pool.
image="$(bash scripts/tasks/gate/checks-image.sh "$rules")"
docker pull --quiet "$image" >/dev/null

docker run --rm --network none \
	-v "$PWD:$PWD:ro" -w "$PWD" \
	-e BASE -e HEAD -e RULES_FROM="$rules" -e HOME=/tmp \
	-e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' \
	"$image" bash "$here/judge.sh"
