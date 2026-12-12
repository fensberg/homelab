#!/usr/bin/env bash
#
# Stage the application's directory alone, the image pinned by digest, and
# push it as the release. A step of task build; writes digest=.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
module="$(jq -r '.module' <<<"$RELEASE")"
stage="${RUNNER_TEMP}/release"
rm -rf "$stage"
mkdir -p "${stage}/$(dirname "$module")"
cp -R "$module" "${stage}/${module}"
# The image this release runs, pinned by digest over whatever the
# manifests in git name. In the base, so that every environment's
# settings run the same image.
printf '%s\n' "images:" "  - name: ${IMAGE}" "    digest: ${DIGEST}" >>"${stage}/${module}/base/kustomization.yaml"
flux push artifact "oci://${ARTIFACT}:${TAG}" \
	--path="$stage" \
	--source="$SOURCE" \
	--revision="${TAG}@sha1:${SHA}" \
	--annotations="org.opencontainers.image.base.name=${IMAGE}@${DIGEST}" \
	--reproducible \
	--output=json >"${RUNNER_TEMP}/pushed.json"
pushed="$(jq -r '.digest' "${RUNNER_TEMP}/pushed.json")"
flux tag artifact "oci://${ARTIFACT}:${TAG}" --tag "${FINGERPRINT}"
echo "digest=${pushed}" >>"$GITHUB_OUTPUT"
{
	echo ""
	echo "Released as \`${ARTIFACT}:${TAG}\` (\`${pushed}\`), from \`${module}\`."
} >>"$GITHUB_STEP_SUMMARY"
