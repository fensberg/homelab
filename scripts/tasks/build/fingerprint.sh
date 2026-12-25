#!/usr/bin/env bash
#
# What an image is made from, as one word: every tracked file in the build
# context, every file the order says the build reads from outside it, and
# every pin passed to it. The same word is the same inputs, so an image under
# it need not be built again (reuse.sh), and is the one a commit's checks run
# in (scripts/tasks/gate/checks-image.sh).
#
# Reads CONTEXT, READS (a JSON list, or null) and PINS, and REV, the commit
# whose files they are: HEAD unless given.
set -euo pipefail
: "${CONTEXT:?}"
# An order that reads nothing adds nothing here, so its fingerprint
# is what it was before an order could read anything.
mapfile -t reads < <(jq -r '.[]?' <<<"${READS:-null}")
files="$(git ls-tree -r "${REV:-HEAD}" -- "$CONTEXT" "${reads[@]}")"
if [ -z "$files" ]; then
	echo "::error::${REV:-HEAD} holds no file of ${CONTEXT}, so there is no image to name" >&2
	exit 1
fi
echo "fp-$(printf '%s\n' "$files" "${PINS:-}" | sha256sum | cut -c1-16)"
