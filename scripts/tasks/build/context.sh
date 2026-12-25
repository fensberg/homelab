# shellcheck shell=bash
#
# What every fabricator task reads from GitHub's context, sourced by each.
# In a workflow it is the run's own; at a workstation it is the checkout's
# repository and the signed-in account, so a person runs the same command.
#
# Also: order NAME, which prints the work order named NAME, and step, which
# runs one of a task's steps and keeps what it writes to $GITHUB_OUTPUT; ours
# REF FINGERPRINT, whether main's fabricator signed it as made from that; and
# published NAME REF FINGERPRINT [latest], which leaves what this run pushed for the
# job that signs.
REPO="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
OWNER="${REPO%%/*}"
REPO_NAME="${REPO#*/}"
SHA="$(git rev-parse HEAD)"
SOURCE="${GITHUB_SERVER_URL:-https://github.com}/${REPO}"
ACTOR="${GITHUB_ACTOR:-$(gh api user --jq .login)}"
TOKEN="${GH_TOKEN:?the registry is written with GH_TOKEN}"
export REPO OWNER REPO_NAME SHA SOURCE ACTOR TOKEN GH_TOKEN
export RUNNER_TEMP="${RUNNER_TEMP:-$(mktemp -d)}"
outputs="$(mktemp -d)"
tasks="$(dirname "${BASH_SOURCE[0]}")/.."

# order NAME: the work order of that name, as task build:targets lists it.
order() {
	local listed
	listed="$(GITHUB_OUTPUT=/dev/stdout GITHUB_STEP_SUMMARY=/dev/null bash "${tasks}/build/targets.sh" | sed -n 's/^orders=//p')"
	jq -ce --arg name "$1" '.[] | select(.name == $name)' <<<"$listed" || {
		echo "::error::no work order is named '$1'; task build:targets lists them" >&2
		return 1
	}
}

# step DIR/NAME: run scripts/tasks/DIR/NAME.sh, keeping its outputs.
step() {
	GITHUB_OUTPUT="${outputs}/${1//\//-}" bash "${tasks}/$1.sh"
}

# output DIR/NAME KEY: what that step wrote as KEY=, or nothing.
output() {
	sed -n "s/^$2=//p" "${outputs}/${1//\//-}" 2>/dev/null | tail -n 1
}

# ours REF FINGERPRINT: the digest of an image or a package main's fabricator
# signed as made from the inputs of that fingerprint, and nothing for any
# other, which is as good as not there: whatever is under a tag here may have
# been put there by a workflow on a branch, an older one main did sign
# included (#286). Fails when it cannot be told.
ours() {
	local code=0
	SUBJECT="$1" MADE_FROM="${2:?what it is to have been made from}" bash "${tasks}/signature/verify.sh" || code=$?
	[ "$code" -le 1 ]
}

# published NAME REF FINGERPRINT [latest]: write down what this run pushed, by
# its digest, what it was made from, and whether it is to be the newest of its
# name once it is signed, for task sign, which a job of its own runs.
published() {
	mkdir -p published
	echo "$2 ${3:?what it was made from}${4:+ $4}" >"published/$1"
}
