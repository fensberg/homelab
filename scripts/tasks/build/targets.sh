#!/usr/bin/env bash
#
# task build:targets: every work order, the estate's own and one for each
# application with an image. Writes orders=, images= and packages= to
# $GITHUB_OUTPUT when it is set, else to stdout.
#
# The estate's own orders, then one for each application that has an
# image: named for its directory, built from image/ inside it, pinned by
# the pins.env beside its declaration, and released as its
# declaration says. homelab/details/workorders composes the same list
# for the programs that read it, and tests/go/repo/fabricator_test.go
# holds the two to each other.
set -eo pipefail
# Outside a workflow, its outputs go to stdout and its summary to stderr.
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
orders="$(jq -c '.orders' scripts/work-orders.json)"
for declaration in modules/applications/*/application.json; do
	[ -e "$declaration" ] || continue
	dir="$(dirname "$declaration")"
	[ -f "${dir}/image/Dockerfile" ] || continue
	orders="$(jq -c --arg name "$(basename "$dir")" --arg dir "$dir" --slurpfile declared "$declaration" \
		'. + [{name: $name, context: ($dir + "/image"), pins: ($dir + "/pins.env")}
          + (if $declared[0].release then {release: ($declared[0].release + {module: $dir})} else {} end)]' \
		<<<"$orders")"
done
# An order builds an image or publishes a package, and each kind
# has its own job.
{
	echo "orders=${orders}"
	echo "images=$(jq -c '[.[] | select(.context)]' <<<"$orders")"
	echo "packages=$(jq -c '[.[] | select(.package)]' <<<"$orders")"
} >>"$GITHUB_OUTPUT"
jq -r '.[] | "- \(.name): \(.context // .package)"' <<<"$orders" >>"$GITHUB_STEP_SUMMARY"
