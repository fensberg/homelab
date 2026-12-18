#!/usr/bin/env bash
#
# task scan:workflows: zizmor over the workflows, the part of the repository
# holding a token.
#
# In a job this is scan / workflows (offline): the change's own zizmor, with
# no network. It also says what it found, as zizmor's JSON, in workflows=
# in GITHUB_OUTPUT, and scan / workflows (online) holds main's zizmor to
# agreeing with it (scripts/tasks/gate/workflows.sh; #1104). What it says is
# the offline audits whatever the lane's network, as main's zizmor compares
# them.
set -euo pipefail

status=0
zizmor .github/workflows || status=$?

if [ -n "${GITHUB_OUTPUT:-}" ]; then
	said=0
	found="$(zizmor --offline --format json .github/workflows)" || said=$?
	if [ "$said" -ne 0 ] && [ "$said" -lt 10 ]; then
		echo "::error::zizmor did not read the workflows (it ended $said), so the scan says nothing"
		exit "$said"
	fi
	printf 'workflows=%s\n' "$(jq -c . <<<"$found")" >>"$GITHUB_OUTPUT"
fi
exit "$status"
