#!/usr/bin/env bash
#
# task record:publish SITE=<site>, and a step of task converge: publish the site's as-built record (#554) where a
# pull request's plan takes it with no token (#1055).
#
# A package of this repository's in the registry, beside the platform's
# releases, tagged by the site's key: the tag is always the newest record of
# that site, and the plan pulls it anonymously before its network is gone.
# Only main publishes one. The job that runs this is main's converge, and no
# job a pull request runs may hold packages: write
# (policy/conftest/rules/pull_request_keys), so a record a pull request
# made can never be the one a plan reads.
#
# Written from as-built/<site>, where the converge leaves it, and what was
# pushed is left in published/ for task sign.
# A run that took no record publishes nothing, and the tag stays on the one
# before.
set -eo pipefail
: "${SITE:?SITE names the site whose record to publish}"
: "${GH_TOKEN:?GH_TOKEN pushes to the registry}"
: "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY names the repository the record is of}"
record="as-built/${SITE}"
commit="${GITHUB_SHA:-$(git rev-parse HEAD)}"
if [ ! -d "${record}" ] || [ -z "$(ls -A "${record}")" ]; then
	echo "no record of ${SITE} was taken, so none is published; plans read the one before"
	exit 0
fi
package="ghcr.io/${GITHUB_REPOSITORY,,}-as-built"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
tar -C "${record}" -cf "${work}/record.tar" .
echo "${GH_TOKEN}" | oras login ghcr.io -u "${GITHUB_ACTOR:-x-access-token}" --password-stdin
# From the directory holding it, so the layer is named for the file and not
# for a path on this runner. The source links the package to the
# repository, so the job's own token may push to it again.
digest="$(
	cd "${work}"
	oras push "${package}:${SITE}" \
		--format json \
		--artifact-type application/vnd.homelab.as-built.record \
		--annotation "org.opencontainers.image.source=https://github.com/${GITHUB_REPOSITORY}" \
		--annotation "org.opencontainers.image.revision=${commit}" \
		record.tar:application/x-tar | jq -r .digest
)"
if [[ ! ${digest} =~ ^sha256:[0-9a-f]{64}$ ]]; then
	echo "::error::the registry did not say what the record of ${SITE} was published as, so it cannot be signed" >&2
	exit 1
fi
mkdir -p published
echo "${package}@${digest} ${commit}" >"published/as-built-${SITE}"
echo "published the record of ${SITE} as ${package}:${SITE}"
