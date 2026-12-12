#!/usr/bin/env bash
#
# A step of task build; reads IMAGE, DIGEST and RELEASE, writes version=.
#
# Started once, with the environment the order gives it, and read from
# its own log. A build whose version cannot be read fails rather than
# guessing one: a release named for the wrong version is worse than no
# release.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
pattern="$(jq -r '.version.pattern' <<<"$RELEASE")"
# Each variable the order names gets its own random throwaway value.
# They exist only so the image will start; nothing reaches the
# probe, and nothing password-shaped is written in the repository.
envs=()
while IFS= read -r name; do
	envs+=(-e "${name}=probe-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')")
done < <(jq -r '.version.env[]' <<<"$RELEASE")
docker run -d --name version-probe "${envs[@]}" "${IMAGE}@${DIGEST}" >/dev/null
version=""
for _ in $(seq 1 "${PROBE_ATTEMPTS:-60}"); do
	found="$(docker logs version-probe 2>&1 | sed -n "s/.*${pattern}.*/\1/p")"
	version="${found%%$'\n'*}"
	[ -n "$version" ] && break
	sleep "${PROBE_INTERVAL:-5}"
done
docker rm -f version-probe >/dev/null
if [ -z "$version" ]; then
	echo "::error::the built image never printed a line matching the order's version pattern, so there is no version to release it as"
	exit 1
fi
echo "version=${version}" >>"$GITHUB_OUTPUT"
