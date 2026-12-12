# shellcheck shell=bash
#
# What every revert task reads, sourced by each: what failed, as one word for
# the offer's title (main for main's checks, estate for the estate's
# converge) and as the offer says it; the commit it failed after; and how an
# offer for it is found. GitHub names a revert's branch itself, so an offer
# is found by its title, which ends "broke <failed> (<commit>)": one kind of
# failure passing again never withdraws the offer another still needs.
: "${FAILED:?FAILED names what failed: main, or estate}" "${WHAT:?WHAT says what failed}"
REPO="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
SHA="${GITHUB_SHA:-$(git rev-parse HEAD)}"
RUN_URL="${GITHUB_SERVER_URL:-https://github.com}/${REPO}/actions/runs/${GITHUB_RUN_ID:-}"
short="${SHA::8}"
broke="broke ${FAILED} (${short})"
export REPO SHA RUN_URL short broke
: "${GITHUB_OUTPUT:=/dev/stdout}" "${GITHUB_STEP_SUMMARY:=/dev/stderr}"

# The number of the open offer of this commit's revert for this kind of
# failure, or nothing.
open_offer() {
	gh pr list --repo "$REPO" --state open --limit 1000 --json number,title \
		--jq "[.[] | select((.title | startswith(\"revert: \")) and (.title | endswith(\" ${broke}\")))][0].number // empty"
}
