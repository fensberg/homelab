#!/usr/bin/env bash
#
# A step of task build; no secret reaches the build. Writes digest=.
#
# No secret reaches the build. The images are public, and a build
# argument survives in the layer metadata; the registry credential
# belongs to the login step above and nowhere else.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
if [ -n "$REUSED" ]; then
	echo "digest=${REUSED}" >>"$GITHUB_OUTPUT"
	exit 0
fi
# A list of flags, built above as one line; split into words here.
read -ra pins <<<"${PINS:-}"
docker build "${pins[@]}" \
	--build-context "reads=${READS_DIR}" \
	--label "org.opencontainers.image.revision=${SHA}" \
	--label "org.opencontainers.image.source=${SOURCE}" \
	-t "${IMAGE}:${SHA}" \
	-t "${IMAGE}:latest" \
	-t "${IMAGE}:${FINGERPRINT}" \
	"$CONTEXT"
docker push "${IMAGE}:${SHA}"
docker push "${IMAGE}:latest"
docker push "${IMAGE}:${FINGERPRINT}"
digest="$(docker inspect --format='{{index .RepoDigests 0}}' "${IMAGE}:${SHA}")"
{
	echo "### ${IMAGE##*/}"
	echo ""
	echo "Built from \`${CONTEXT}\` at ${SHA}."
	echo ""
	echo "\`${digest}\`"
} >>"$GITHUB_STEP_SUMMARY"
echo "digest=${digest#*@}" >>"$GITHUB_OUTPUT"
