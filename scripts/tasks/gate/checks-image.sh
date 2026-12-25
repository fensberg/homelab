#!/usr/bin/env bash
#
# The image a commit's checks run in, by its digest: the one main's
# fabricator built from exactly the files that commit builds it from, and
# signed as made from them (#1159). Nothing names it in a file, so nothing
# has to move when a tool does: a change to one is a new fingerprint, main
# builds that image when it merges, and every check after finds it.
#
# Until main has built it, which is so for the pull request that makes the
# change and for some minutes after it merges, it is the newest one main
# signed, and the offline action installs over it each tool the commit orders
# differently (.github/workflows/offline). Never one main did not sign: a
# workflow on any branch can push to the registry (#286). Not being able to
# tell is a failure, not an answer.
#
# Read from git, so a gate asks it of main and of the change alike without
# checking either out. Its programs are the ones beside it, wherever it runs:
# a job runs main's.
#
# Usage: checks-image.sh REV
set -euo pipefail
rev="${1:?checks-image.sh REV}"
tasks="$(cd "$(dirname "$0")/.." && pwd)"
# The work order that builds it (scripts/work-orders.json).
name=pull-request-runner
repository="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
image="ghcr.io/${repository,,}-${name}"

if ! order="$(git show "$rev:scripts/work-orders.json" | jq -ce --arg name "$name" '[.orders[] | select(.name == $name)] | if length == 1 then .[0] else empty end')"; then
	echo "::error::$rev has not one work order named $name, which builds the image the checks run in" >&2
	exit 1
fi
CONTEXT="$(jq -r .context <<<"$order")"
READS="$(jq -c .reads <<<"$order")"

# The pins the fabricator would hand the build, out of the commit's own
# versions, by the script that hands them. Read as data: a name and a plain
# value, and nothing else of the caller's environment.
at="$(mktemp -d)"
trap 'rm -rf "$at"' EXIT
git archive "$rev" "$CONTEXT" scripts/versions.env | tar -x -C "$at"
mapfile -t versions < <(grep -E '^[A-Z][A-Z0-9_]*=[A-Za-z0-9][A-Za-z0-9._+-]*$' "$at/scripts/versions.env")
if ! PINS="$(cd "$at" && env -i PATH="$PATH" CONTEXT="$CONTEXT" GITHUB_OUTPUT="$at/pins" "${versions[@]}" bash "$tasks/build/pins.sh" >&2 && sed -n 's/^args=//p' "$at/pins")"; then
	echo "::error::$rev does not pin all its checks image is built from" >&2
	exit 1
fi
fingerprint="$(REV="$rev" CONTEXT="$CONTEXT" READS="$READS" PINS="$PINS" bash "$tasks/build/fingerprint.sh")"

code=0
digest="$(SUBJECT="$image:$fingerprint" MADE_FROM="$fingerprint" bash "$tasks/signature/verify.sh")" || code=$?
if [ "$code" -eq 1 ]; then
	echo "::notice::main has not built the checks image of $fingerprint yet, so this runs in the newest one it signed" >&2
	code=0
	digest="$(SUBJECT="$image:latest" bash "$tasks/signature/verify.sh")" || code=$?
fi
if [ "$code" -ne 0 ]; then
	echo "::error::no image main signed was found for the checks of $rev to run in, or it could not be told" >&2
	exit 1
fi
echo "$image@$digest"
