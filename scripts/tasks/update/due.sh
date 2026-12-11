#!/usr/bin/env bash
#
# task update:due: is it the release window? 4am on the first site's clock,
# decided by the program rather than by the timer, so the hour is right on
# both sides of a clock change. A dispatch by hand is always due.
#
# Reads DISPATCHED. Writes due= to $GITHUB_OUTPUT when it is set, else to
# stdout.
set -euo pipefail
out="${GITHUB_OUTPUT:-/dev/stdout}"
if [ "${DISPATCHED:-false}" = "true" ]; then
	echo "dispatched by hand: releasing now rather than waiting for the window"
	echo "due=true" >>"$out"
	exit 0
fi
zone="$(jq -r '.sites | to_entries | sort_by(.key) | .[0].value.timezone // empty' config/management.tpl.json)"
verdict="$(go run -C scripts/procurement . expedite-release-due -zone "$zone")"
echo "due=$([ "$verdict" = due ] && echo true || echo false)" >>"$out"
