#!/usr/bin/env bash
#
# A step of task build; reads CONTEXT and ORDER_PINS, writes args=.
#
# Every build argument a Dockerfile declares without a default is a
# pin, and it is filled from scripts/versions.env or from the order's
# own pins file - automatically, so no workflow restates the list. The runner image's list was written out
# by hand and a test checked four of its five entries; that shape is
# what this replaces.
#
# A bare ARG that neither file pins fails here, naming it,
# rather than building with an empty value - which for a version is
# "whatever the installer's default is today".
#
# tests/go/repo/fabricator_test.go runs this step's script against
# every Dockerfile in the repository.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
# The order's own pins, beside the estate's. Read as lines of
# NAME=value and nothing else: the file is never executed.
if [ -n "${ORDER_PINS:-}" ] && [ -f "$ORDER_PINS" ]; then
	while IFS='=' read -r name value; do
		if [[ $name =~ ^[A-Z][A-Z0-9_]*$ ]]; then
			export "${name}=${value}"
		fi
	done <"$ORDER_PINS"
fi
args=""
while IFS= read -r name; do
	# BuildKit fills these itself from the platform being built for.
	case "$name" in
	TARGETPLATFORM | TARGETOS | TARGETARCH | TARGETVARIANT | BUILDPLATFORM | BUILDOS | BUILDARCH | BUILDVARIANT) continue ;;
	esac
	value="$(printenv "$name" || true)"
	if [ -z "$value" ]; then
		echo "::error file=${CONTEXT}/Dockerfile::ARG ${name} has no default, and neither scripts/versions.env nor the order's own pins file pins ${name}. Pin it; the fabricator will pass it."
		exit 1
	fi
	args="${args} --build-arg ${name}=${value}"
done < <(sed -n 's/^ARG[[:space:]]\{1,\}\([A-Za-z_][A-Za-z0-9_]*\)[[:space:]]*$/\1/p' "${CONTEXT}/Dockerfile" | sort -u)
echo "args=${args# }" >>"$GITHUB_OUTPUT"
