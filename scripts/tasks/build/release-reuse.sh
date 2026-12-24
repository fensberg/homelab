#!/usr/bin/env bash
#
# A step of task build; reads OWNER, PACKAGE, IMAGE, DIGEST and RELEASE,
# writes fingerprint= and needed=.
#
# Whether this exact release already exists (#514). Fingerprinted from
# the manifests it would ship, rendered for every environment it has
# settings for, with the image pinned: what reaches a cluster, and
# nothing else. A comment renders to nothing, so it makes no release - which is what it did before,
# delivering a "new" release identical to the one running.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
module="$(jq -r '.module' <<<"$RELEASE")"
rendered="${RUNNER_TEMP}/fingerprint"
rm -rf "$rendered"
mkdir -p "${rendered}/$(dirname "$module")"
cp -R "$module" "${rendered}/${module}"
printf '%s\n' "images:" "  - name: ${IMAGE}" "    digest: ${DIGEST}" >>"${rendered}/${module}/base/kustomization.yaml"
# Every environment the application has settings for: each
# directory of its own, but the base, that holds a kustomization.
built=0
: >"${RUNNER_TEMP}/fingerprint.yaml"
for kustomization in "${rendered}/${module}"/*/kustomization.yaml; do
	environment="$(dirname "$kustomization")"
	if [ "$(basename "$environment")" = base ]; then
		continue
	fi
	echo "--- $(basename "$environment")" >>"${RUNNER_TEMP}/fingerprint.yaml"
	kubectl kustomize "$environment" >>"${RUNNER_TEMP}/fingerprint.yaml"
	built=$((built + 1))
done
if [ "$built" -eq 0 ]; then
	echo "::error::${module} has settings for no environment, so there is nothing a site could run from a release of it"
	exit 1
fi
fingerprint="fp-$(sha256sum <"${RUNNER_TEMP}/fingerprint.yaml" | cut -c1-16)"
echo "fingerprint=${fingerprint}" >>"$GITHUB_OUTPUT"
case "$(gh api "users/${OWNER}" --jq .type)" in
Organization) base="orgs/${OWNER}" ;;
User) base="users/${OWNER}" ;;
*)
	echo "::error::could not tell whether ${OWNER} is an organization or a user"
	exit 1
	;;
esac
if ! listed="$(gh api --paginate "${base}/packages/container/${PACKAGE}/versions" \
	--jq ".[] | select(.metadata.container.tags | index(\"${fingerprint}\")) | .metadata.container.tags[]" 2>&1)"; then
	if grep -q "HTTP 404" <<<"$listed"; then
		listed=""
	else
		echo "::error::could not list the releases of ${PACKAGE}: ${listed}"
		exit 1
	fi
fi
if [ -n "$listed" ]; then
	echo "needed=false" >>"$GITHUB_OUTPUT"
	echo "$(grep -v '^fp-' <<<"$listed" | head -n 1) says it ships these exact manifests, which holds if main signed it" >>"$GITHUB_STEP_SUMMARY"
else
	echo "needed=true" >>"$GITHUB_OUTPUT"
fi
