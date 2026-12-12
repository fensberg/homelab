#!/usr/bin/env bash
#
# task sites: the sites the config declares, as sites=<JSON list>, for a
# workflow's matrix. From the template, not the rendered config, so it holds
# no vault credential: site keys are plaintext structure, and only their
# values are op:// references.
#
# With SITE set, that site alone - refused when the config does not declare
# it, rather than handed to a matrix that would then find no runner.
set -euo pipefail
declared="$(jq -c '.sites | keys' config/management.tpl.json)"
# No site is no runner: a job of the estate's would wait for one forever,
# and a matrix over nothing is refused by Actions without saying why.
if [ "${declared}" = "[]" ]; then
	echo "::error::the config declares no site, so there is no runner to converge or plan from" >&2
	exit 1
fi
if [ -n "${SITE:-}" ]; then
	if ! jq -e --arg s "${SITE}" 'index($s) != null' <<<"${declared}" >/dev/null; then
		echo "::error::site ${SITE} is not declared; the config declares ${declared}" >&2
		exit 1
	fi
	declared="$(jq -cn --arg s "${SITE}" '[$s]')"
fi
echo "sites=${declared}" >>"${GITHUB_OUTPUT:-/dev/stdout}"
