#!/usr/bin/env bash
#
# task revert:withdraw: close the revert offered for this commit, once what
# failed after it passed when run again: it was not broken, and an offer left
# open is one somebody could merge by mistake. Only the offer for the same
# kind of failure: main's checks passing again never withdraws the offer a
# failed converge still needs.
#
# Reads FAILED, WHAT, NUMBER (task revert:withdraw:plan's answer) and
# GH_TOKEN, an App token with contents and pull-requests write.
set -euo pipefail
: "${NUMBER:?the offer to withdraw, as task revert:withdraw:plan names it}"
# shellcheck source=scripts/tasks/revert/context.sh
source "$(dirname "$0")/context.sh"

gh pr close "$NUMBER" --repo "$REPO" --delete-branch \
	--comment "${WHAT} passed when run again (${RUN_URL}), so main was not broken and nothing needs taking back."
echo "${WHAT} passed when run again; the revert offered as #${NUMBER} is withdrawn" >>"$GITHUB_STEP_SUMMARY"
