#!/usr/bin/env bash
#
# task update:check: has any supplier published a build? The doorbell, one
# HTTPS call per application to Steam's news API.
#
# Every application that declares an upstream: where to ask, and the one
# line of its own pins file the answer moves. Listed once here and handed to
# the jobs after this one, so none of them reads a declaration itself.
#
# The doorbell's run at 3am on the first site's clock is the daily
# authoritative pass, and so is a dispatch by hand: both skip the doorbell and
# go straight to the authority, so a post nobody saw cannot strand a server
# for longer than a day.
#
# Reads DISPATCHED (true when a person started the run). Writes upstreams=
# and look= to $GITHUB_OUTPUT when it is set, else to stdout.
set -euo pipefail
out="${GITHUB_OUTPUT:-/dev/stdout}"
summary="${GITHUB_STEP_SUMMARY:-/dev/stderr}"

upstreams="$(go run -C scripts/procurement . expedite-upstreams)"
echo "upstreams=${upstreams}" >>"$out"
jq -r '.[] | "- \(.name): \(.pin) in \(.pins)"' <<<"$upstreams" >>"$summary"

zone="$(jq -r '.sites | to_entries | sort_by(.key) | .[0].value.timezone // empty' config/management.tpl.json)"
daily="$(go run -C scripts/procurement . expedite-release-due -zone "$zone" -hour 3)"
AUTHORITATIVE=false
if [ "${DISPATCHED:-false}" = true ] || [ "$daily" = due ]; then
	AUTHORITATIVE=true
fi
UPSTREAMS="$upstreams"

if [ "$(jq 'length' <<<"$UPSTREAMS")" -eq 0 ]; then
	echo "no application declares an upstream, so there is nothing to expedite" >>"$summary"
	echo "look=false" >>"$out"
	exit 0
fi
if [ "$AUTHORITATIVE" = "true" ]; then
	echo "taking the authoritative route: SteamCMD decides, not the news feed"
	echo "look=true" >>"$out"
	exit 0
fi
# One doorbell per application, and any of them ringing is a reason
# to look at them all: SteamCMD is installed once either way. A
# window longer than the gap between checks, so a post made just
# after one run is still fresh at the next.
look=false
while IFS= read -r news; do
	verdict="$(go run -C scripts/procurement . expedite-check -appid "$news" -within 90m)"
	if [ "$verdict" = look ]; then
		look=true
	fi
done < <(jq -r '.[].news' <<<"$UPSTREAMS")
echo "look=${look}" >>"$out"
