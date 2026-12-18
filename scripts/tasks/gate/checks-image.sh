#!/usr/bin/env bash
#
# The image the checks run in, as a commit pins it for the builds pool: one
# image, by digest, in the file declaring that pool. Printed; anything but
# exactly one is refused. Read from git, so a gate asks it of main and of the
# change alike without checking either out.
#
# Usage: checks-image.sh REV
set -euo pipefail
rev="${1:?checks-image.sh REV}"
mapfile -t declaring < <(git grep -l -e 'name: pull-requests-builds' "$rev" -- 'infrastructure/*.yaml' 'clusters/*.yaml' | sed "s|^$rev:||")
mapfile -t images < <(for f in "${declaring[@]}"; do git show "$rev:$f"; done |
	sed -n 's/^[[:space:]]*image:[[:space:]]*\(ghcr\.io\/[a-z0-9./-]*@sha256:[0-9a-f]\{64\}\)[[:space:]]*$/\1/p' | sort -u)
if [ "${#images[@]}" -ne 1 ]; then
	echo "::error::$rev pins ${#images[@]} image(s) for the builds pool where the checks need exactly one: ${images[*]:-none}" >&2
	exit 1
fi
echo "${images[0]}"
