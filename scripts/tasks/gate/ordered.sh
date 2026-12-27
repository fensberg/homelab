#!/usr/bin/env bash
#
# Whether every version in scripts/versions.env has been ordered. Run first by
# task gate:main-failing, which every lane of pr-validation.yml waits for, so
# a pull request without its lock is told so by one short job. Renovate opens
# one when an order fails, and ten of them had every lane run on them for
# nothing (2026-12-26).
#
# Reads the change's own two files from git, as text: a gate runs as main has
# it. It is early and not thorough. Whether the lock is a good one is
# `security guard-deliveries`' to say, in the lanes, so what cannot be read
# here is left to them.
set -euo pipefail
pins=scripts/versions.env
lock=scripts/deliveries.lock

if ! git cat-file -e "HEAD:${pins}" || ! git cat-file -e "HEAD:${lock}"; then
	echo "::notice::${pins} and ${lock} are not both in this change, so the lanes say whether it is ordered"
	exit 0
fi
behind="$(awk '
	NR == FNR { if (match($0, /^[A-Z][A-Z0-9_]*=/)) pin[substr($0, 1, RLENGTH - 1)] = substr($0, RLENGTH + 1); next }
	/^# \[[a-z]+: [^ ]+ [A-Z][A-Z0-9_]*=[^ ]+\]$/ {
		key = $4; sub(/=.*/, "", key)
		at = $4; sub(/^[^=]*=/, "", at); sub(/\]$/, "", at)
		if (key in pin && pin[key] != at && !(key in said)) { print key " is now " pin[key] ", but its lock and checksums are still for " at "."; said[key] = 1 }
	}
' <(git show "HEAD:${pins}") <(git show "HEAD:${lock}"))"
[ -z "$behind" ] || {
	why="${behind}
The other checks would fail or prove nothing, so they were not started.
On a Renovate pull request, its next run fixes this. If it does not, tick the rebase box in the description.
On any other pull request, run: task order-deliveries"
	echo "::error title=This should not continue::${why//$'\n'/%0A}"
	exit 1
}
