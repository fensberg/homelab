#!/usr/bin/env bash
#
# task roll SITE=<site>: each worker behind its pool replaced, one at a time
# (management/roll/roll.yml). Most runs find none and are over in a minute.
#
# The workers to replace are the converge's list, behind/<site>.json. With none
# there, nothing is replaced.
#
# The play reads the Talos client configuration the converge keeps in the
# site's vault, through op run, for the length of the run and no longer.
set -euo pipefail
: "${SITE:?SITE names the site whose workers are replaced}"

# The contractor, which task roll builds first, replaces a worker (-replace).
workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
# One stream, because op crashes when it hides values in two at the same moment
# (.github/workflows/masked/action.yml).
printf 'TALOS_ACCESS=op://%s/talos/talosconfig\n' "$SITE" >"$workdir/vault.env"
CONTRACTOR="$PWD/toolshed/contractor" \
	ROLL_REPLACE_WORKERS="$(cat "behind/$SITE.json" 2>/dev/null || echo '[]')" \
	ROLL_WORKDIR="$workdir" op run --env-file "$workdir/vault.env" -- \
	bash -c 'exec "$@" 2>&1' one-stream ansible-playbook management/roll/roll.yml
