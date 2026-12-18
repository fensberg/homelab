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

# The image the checks run in, as main pins it for the builds pool: one
# image, by digest, in the file declaring that pool.
mapfile -t declaring < <(git grep -l -e 'name: pull-requests-builds' "$rules" -- 'infrastructure/*.yaml' 'clusters/*.yaml' | sed "s|^$rules:||")
mapfile -t images < <(for f in "${declaring[@]}"; do git show "$rules:$f"; done |
	sed -n 's/^[[:space:]]*image:[[:space:]]*\(ghcr\.io\/[a-z0-9./-]*@sha256:[0-9a-f]\{64\}\)[[:space:]]*$/\1/p' | sort -u)
if [ "${#images[@]}" -ne 1 ]; then
	echo "::error::main pins ${#images[@]} image(s) for the builds pool where the weakening gate needs exactly one: ${images[*]:-none}"
	exit 1
fi
docker pull --quiet "${images[0]}" >/dev/null

docker run --rm --network none \
	-v "$PWD:$PWD:ro" -w "$PWD" \
	-e BASE -e HEAD -e RULES_FROM="$rules" -e HOME=/tmp \
	-e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' \
	"${images[0]}" bash "$here/judge.sh"
