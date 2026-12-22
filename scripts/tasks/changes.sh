#!/usr/bin/env bash
#
# task changes: whether a change touches what a site is built from, as
# touched=true|false: whether the gate that says which sites to plan
# (scripts/tasks/gate/sites-to-plan.sh) names any. The plan's workflow asks
# this until it asks the gate itself (#1171), and then this goes.
set -euo pipefail
sites="$(GITHUB_OUTPUT=/dev/stdout bash scripts/tasks/gate/sites-to-plan.sh)"
touched=true
if [ "${sites}" = "sites=[]" ]; then
	touched=false
fi
echo "touched=${touched}" >>"${GITHUB_OUTPUT:-/dev/stdout}"
