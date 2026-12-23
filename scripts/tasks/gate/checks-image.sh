#!/usr/bin/env bash
#
# The image the checks run in, as a commit pins it: one image, by digest, in
# the file beside the offline action. Printed; anything but exactly one is
# refused. Read from git, so a gate asks it of main and of the change alike
# without checking either out.
#
# Usage: checks-image.sh REV
set -euo pipefail
rev="${1:?checks-image.sh REV}"
pin=.github/workflows/offline/image.yml
if ! body="$(git show "$rev:$pin")"; then
	echo "::error::$rev has no $pin, which pins the image the checks run in. A branch from before that file needs main merged into it." >&2
	exit 1
fi
mapfile -t images < <(sed -n 's/^image:[[:space:]]*\(ghcr\.io\/[a-z0-9./-]*@sha256:[0-9a-f]\{64\}\)[[:space:]]*$/\1/p' <<<"$body")
if [ "${#images[@]}" -ne 1 ]; then
	echo "::error::$rev pins ${#images[@]} image(s) in $pin where the checks need exactly one: ${images[*]:-none}" >&2
	exit 1
fi
echo "${images[0]}"
