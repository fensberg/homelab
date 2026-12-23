#!/usr/bin/env bash
#
# task update:try: run one of a pull request's checks on this checkout, which
# holds one update alone (take.sh). It fails when the check refuses it.
#
# Reads CHECK, the check's own task, and SHARD, which part of it, when it has
# parts.
set -euo pipefail
: "${CHECK:?name the check, as task update:trials lists it}"
if [[ ! $CHECK =~ ^(lint|scan|test|validate):[a-z-]+$ ]]; then
	echo "::error::'${CHECK}' is not a check's task"
	exit 1
fi
[ -n "${SHARD:-}" ] || unset SHARD
# What a check that compares a change with its base is told: the update is
# the one commit on top of main.
PROOFS_CHANGED_SINCE="$(git rev-parse HEAD^)"
export PROOFS_CHANGED_SINCE
exec task "$CHECK"
