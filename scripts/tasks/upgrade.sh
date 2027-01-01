#!/usr/bin/env bash
#
# task upgrade SITE=<site>: the machine roll. Every machine moved to the Talos
# the cluster says it should run, one at a time, in the site's night window
# (management/roll), and each worker behind its pool replaced. Most runs find
# the window shut or nothing behind and are over in a minute.
#
# The workers to replace are the converge's list, behind/<site>.json, when a
# converge came before; with none, nothing is replaced, as on the timer.
#
# The play reads the Talos client configuration the converge keeps in the
# site's vault, through op run, for the length of the run and no longer.
set -euo pipefail
: "${SITE:?SITE names the site whose machines roll}"

# The contractor, which task upgrade builds first, replaces a worker
# (-replace).
workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
# One stream, because op crashes when it hides values in two at the same moment
# (.github/workflows/masked/action.yml).
printf 'TALOS_ACCESS=op://%s/talos/talosconfig\n' "$SITE" >"$workdir/vault.env"
CONTRACTOR="$PWD/toolshed/contractor" \
	ROLL_REPLACE_WORKERS="$(cat "behind/$SITE.json" 2>/dev/null || echo '[]')" \
	ROLL_WORKDIR="$workdir" op run --env-file "$workdir/vault.env" -- \
	bash -c 'exec "$@" 2>&1' one-stream ansible-playbook management/roll/talos-upgrade.yml
