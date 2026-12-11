# shellcheck shell=bash
#
# What every revert task reads, sourced by each: what failed, as one
# lower-case word for the branch (main for main's checks, estate for the
# estate's converge) and as the offer says it; the commit it failed after;
# and the branch an offer for it is made on. Each kind of failure has its own
# branch, revert/<failed>-failed-<commit>, so one passing again never
# withdraws the offer another still needs.
: "${FAILED:?FAILED names what failed: main, or estate}" "${WHAT:?WHAT says what failed}"
case "$FAILED" in
*[!a-z]* | "")
	echo "::error::FAILED is '${FAILED}', and is one lower-case word naming what failed" >&2
	exit 1
	;;
esac
REPO="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
SHA="${GITHUB_SHA:-$(git rev-parse HEAD)}"
RUN_URL="${GITHUB_SERVER_URL:-https://github.com}/${REPO}/actions/runs/${GITHUB_RUN_ID:-}"
short="${SHA::8}"
branch="revert/${FAILED}-failed-${short}"
export REPO SHA RUN_URL short branch
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"
