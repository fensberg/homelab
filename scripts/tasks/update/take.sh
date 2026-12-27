#!/usr/bin/env bash
#
# take.sh UPDATE: bring one update of the shared pull request onto this
# checkout, and nothing else that pull request moves. UPDATE is a pin's name
# in scripts/versions.env, a directory, npm for the Node packages, or none for
# the checkout as it is.
#
# Run by .github/workflows/offline before it fetches anything, so what is
# fetched is what the one update orders. Read as data: a line of the pins,
# its sections of the lock, or a directory's difference. Committed, so
# what compares a change with its base finds the update and only it.
set -euo pipefail
update="${1:?name the update}"
branch=renovate/all-minor-patch
pins=scripts/versions.env
lock=scripts/deliveries.lock

git fetch --quiet --no-tags origin "refs/heads/${branch}"
if [ "$update" = none ]; then
	echo "main as it is, with no update"
elif [[ $update =~ ^[A-Z][A-Z0-9_]*$ ]]; then
	line="$(git show "FETCH_HEAD:${pins}" | grep -E "^${update}=" || true)"
	if [ -z "$line" ] || ! grep -qE "^${update}=" "$pins"; then
		echo "::error::${branch} and main do not both pin ${update}, so there is no update to try"
		exit 1
	fi
	work="$(mktemp -d)"
	trap 'rm -rf "$work"' EXIT
	git show "FETCH_HEAD:${lock}" >"$work/theirs"
	LINE="$line" awk -v key="${update}=" 'index($0, key) == 1 { print ENVIRON["LINE"]; next } { print }' "$pins" >"$work/pins"
	# Each section ordered at this pin, by its kind and name, as they have it.
	awk -v key="${update}=" '
		/^# \[[a-z]+: / { id = $2 " " $3; ours = index($4, key) == 1 }
		NR == FNR { if (ours) theirs[id] = theirs[id] $0 "\n" }
		NR != FNR && ours && (id in theirs) { printf "%s", theirs[id]; delete theirs[id]; taken[id] = 1 }
		NR != FNR && !(ours && (id in taken)) { print }
		/^# \[end\]$/ { ours = 0 }
	' "$work/theirs" "$lock" >"$work/lock"
	cat "$work/pins" >"$pins"
	cat "$work/lock" >"$lock"
elif [ "$update" = npm ]; then
	git diff --binary HEAD...FETCH_HEAD -- package.json pnpm-lock.yaml pnpm-workspace.yaml | git apply --index -
elif [[ $update =~ ^[.]?[a-z0-9_-]+(/[a-z0-9_-]+)*$ ]]; then
	git diff --binary HEAD...FETCH_HEAD -- "$update" | git apply --index -
else
	echo "::error::'${update}' is no pin of ${pins}, no directory and not none"
	exit 1
fi
git -c user.name=trial -c user.email=trial@invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null \
	commit --quiet --all --allow-empty -m "try ${update}"
git show --stat --format=%s HEAD
