#!/usr/bin/env bash
#
# task upgrade SITE=<site>: the site's machines brought to the Talos and the
# Kubernetes its release declares (management/roll/upgrade.yml). Tuppr moves
# them, and is switched on for as long as that takes. Most runs find nothing
# due and are over in a minute.
#
# The play reads the Talos client configuration the converge keeps in the
# site's vault, through op run, for the length of the run and no longer.
set -euo pipefail
: "${SITE:?SITE names the site whose machines are upgraded}"

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
# One stream, because op crashes when it hides values in two at the same moment
# (.github/workflows/masked/action.yml).
printf 'TALOS_ACCESS=op://%s/talos/talosconfig\n' "$SITE" >"$workdir/vault.env"
ROLL_WORKDIR="$workdir" op run --env-file "$workdir/vault.env" -- \
	bash -c 'exec "$@" 2>&1' one-stream ansible-playbook management/roll/upgrade.yml
