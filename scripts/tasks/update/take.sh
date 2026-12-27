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
project=scripts/python/pyproject.toml
packages=scripts/python/uv.lock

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
	# A Python tool is in the two files uv keeps as well: its own line, and each
	# package its section names, as they have them.
	tool="$(awk -v key="${update}=" '/^# \[(pypi|library): / && index($4, key) == 1 { print $3 }' "$lock")"
	if [ -n "$tool" ]; then
		git show "FETCH_HEAD:${project}" >"$work/their-project"
		git show "FETCH_HEAD:${packages}" >"$work/their-packages"
		LINE="$(grep -E "^${tool} = \[" "$work/their-project")" awk -v tool="$tool = [" \
			'index($0, tool) == 1 { print ENVIRON["LINE"]; next } { print }' "$project" >"$work/project"
		awk -v key="${update}=" '
			/^# \[/ { on = index($4, key) == 1 }
			on && /==/ { sub(/==.*/, ""); print }
		' "$lock" >"$work/named"
		# uv separates its packages by an empty line, one paragraph each.
		awk -v RS= '
			FILENAME == ARGV[1] { n = split($0, names, "\n"); for (i = 1; i <= n; i++) named["name = \"" names[i] "\""] = 1; next }
			{ split($0, line, "\n"); ours = line[1] == "[[package]]" && line[2] in named }
			FILENAME == ARGV[2] { if (ours) theirs[line[2]] = $0; next }
			ours && line[2] in theirs { $0 = theirs[line[2]]; delete theirs[line[2]] }
			{ printf "%s%s", between, $0; between = "\n\n" }
			END { for (name in theirs) printf "%s%s", between, theirs[name]; print "" }
		' "$work/named" "$work/their-packages" "$packages" >"$work/packages"
		cat "$work/project" >"$project"
		cat "$work/packages" >"$packages"
	fi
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
