#!/usr/bin/env bash
#
# task revert:withdraw:plan: the open offer of a revert for this commit and
# this kind of failure, if there is one. Holds no token: task
# revert:withdraw runs only when this names one.
#
# Reads FAILED, WHAT and GH_TOKEN. Writes number= to $GITHUB_OUTPUT when it is
# set, else to stdout.
set -euo pipefail
# shellcheck source=scripts/tasks/revert/context.sh
source "$(dirname "$0")/context.sh"

number="$(gh pr list --repo "$REPO" --head "$branch" --state open --json number --jq '.[0].number // empty')"
echo "number=${number}" >>"$GITHUB_OUTPUT"
