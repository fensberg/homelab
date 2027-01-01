#!/usr/bin/env bash
#
# task scale-down SITE=<site>: each worker the config no longer has is
# drained, shut down and its node removed, one at a time, so the converge
# after it deletes machines already empty; the converge refuses to delete one
# the cluster still runs (epoch 05, decision 5).
#
# The machine roll's play, told to retire and do nothing else. It reads the
# Talos client configuration the converge keeps in the site's vault, through
# op run, for the length of the run and no longer: op run hands it to the
# play and masks it in the log.
set -euo pipefail
: "${SITE:?SITE names the site whose workers are retired}"

workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
# One stream, because op crashes when it hides values in two at the same moment
# (.github/workflows/masked/action.yml).
printf 'TALOS_ACCESS=op://%s/talos/talosconfig\n' "$SITE" >"$workdir/vault.env"
ROLL_RETIRE_ONLY=true \
	ROLL_WORKDIR="$workdir" op run --env-file "$workdir/vault.env" -- \
	bash -c 'exec "$@" 2>&1' one-stream ansible-playbook management/roll/talos-upgrade.yml
