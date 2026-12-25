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
# Built by BuildKit in a container of its own, which writes the layers in
# zstd: Docker's own builder pushes gzip only. Every job that runs the
# runner image pulls it, 1.39 GB, and zstd unpacked its largest layer in a
# fifth of gzip's time (epoch 16, decision 20; #1043). Pinned by digest,
# from the BuildKit project's own image (scripts/approved-suppliers.yml).
buildkit="docker.io/moby/buildkit:v0.35.2@sha256:806a47f64ca083ba5729962932a9a5221cce2caf09948e20e671161835091f0c"
builder="fabricator-$$"
docker buildx create --name "$builder" --driver docker-container --driver-opt "image=${buildkit}" >/dev/null
trap 'docker buildx rm "$builder" >/dev/null 2>&1 || true' EXIT
# Not tagged latest here: that is the newest one main signed, so the job that
# signs it says it (scripts/tasks/signature/sign.sh).
#
# What was pushed, by its digest: the image is never in the runner's own
# store, so the digest is read from what BuildKit says it pushed.
metadata="$(mktemp)"
docker buildx build --builder "$builder" "${pins[@]}" \
	--build-context "reads=${READS_DIR}" \
	--label "org.opencontainers.image.revision=${SHA}" \
	--label "org.opencontainers.image.source=${SOURCE}" \
	-t "${IMAGE}:${SHA}" \
	-t "${IMAGE}:${FINGERPRINT}" \
	--output "type=image,push=true,compression=zstd,force-compression=true,oci-mediatypes=true" \
	--metadata-file "$metadata" \
	"$CONTEXT"
pushed="$(jq -r '."containerimage.digest" // empty' "$metadata")"
if [[ ! $pushed =~ ^sha256:[0-9a-f]{64}$ ]]; then
	echo "::error::BuildKit pushed ${IMAGE} and said no digest for it: '${pushed}'"
	exit 1
fi
digest="${IMAGE}@${pushed}"
{
	echo "### ${IMAGE##*/}"
	echo ""
	echo "Built from \`${CONTEXT}\` at ${SHA}."
	echo ""
	echo "\`${digest}\`"
} >>"$GITHUB_STEP_SUMMARY"
echo "digest=${digest#*@}" >>"$GITHUB_OUTPUT"
