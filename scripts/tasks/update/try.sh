#!/usr/bin/env bash
#
# task update:try: run one of a pull request's checks on this checkout, which
# holds one update alone (take.sh).
#
# It says what the check made of the update, as a notice GitHub shows on the
# run and set-aside.sh reads back, and passes either way: a refusal is what a
# trial is run to find. It fails only when the check could not be run, or
# before it is reached, so a trial that broke blames no update.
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
code=0
# exec, because which task it is is known only here: the tests that follow a
# script into each task it names have no name to follow.
(exec task "$CHECK") || code=$?
# What task exits with when a command of the task it ran failed. Anything
# else is its own trouble: no such task, or a taskfile it cannot read.
readonly REFUSED=201
case "$code" in
0) echo "::notice title=Trial::passed" ;;
"$REFUSED") echo "::notice title=Trial::refused" ;;
*) exit "$code" ;;
esac
