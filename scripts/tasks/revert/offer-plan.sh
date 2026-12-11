#!/usr/bin/env bash
#
# task revert:offer:plan: whether to offer the revert of the commit a run on
# main failed after. Holds no token: task revert:offer, which makes and
# opens it, runs only when this says offer=true.
#
# Nothing is reverted by itself: a merge that broke main is taken back by the
# operator merging the offer, and one that failed by chance is left, and
# withdrawn when the run passes again (task revert:withdraw).
#
# Needs the whole history checked out, so origin/main is main as it is now.
# Reads FAILED, WHAT and GH_TOKEN. Writes offer= to $GITHUB_OUTPUT when it is
# set, else to stdout.
set -euo pipefail
# shellcheck source=scripts/tasks/revert/context.sh
source "$(dirname "$0")/context.sh"

subject="$(git log -1 --format=%s "$SHA")"
# A revert that leaves main failing says the cause is not the merge before
# it, and reverting the revert would put back what was taken out. Nothing is
# offered; the run needs reading.
case "$subject" in
revert:*)
	echo "::error::${short} is itself a revert and ${WHAT} still fails, so the cause is not the merge it took back. Nothing is offered: read this run."
	exit 1
	;;
esac
if gh api "repos/${REPO}/git/ref/heads/${branch}" --silent 2>/dev/null; then
	echo "::notice::the revert of ${short} is already offered on ${branch}"
	echo "offer=false" >>"$GITHUB_OUTPUT"
	exit 0
fi
# Whether it still reverts onto main, which may have moved on: asked of git
# without touching the checkout. Reverting a commit is merging its parent
# into main with the commit as the base.
if ! git merge-tree --write-tree --merge-base="$SHA" origin/main "${SHA}^" >/dev/null; then
	echo "::error::${short} no longer reverts cleanly onto main, which has moved on since. Nothing is offered: revert it by hand, or fix forward."
	exit 1
fi
echo "offer=true" >>"$GITHUB_OUTPUT"
