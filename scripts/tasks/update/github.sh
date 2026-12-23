# shellcheck shell=bash
#
# What the update tasks ask GitHub, sourced by each. Reads GITHUB_TOKEN,
# which only reads, and GITHUB_REPOSITORY.
: "${GITHUB_TOKEN:?}" "${GITHUB_REPOSITORY:?}"

# The branch Renovate keeps every routine update on: its own name for the
# group .github/renovate.json takes from its preset.
shared=renovate/all-minor-patch
export shared

# ask PATH: what GitHub answers, as JSON. curl, as the gates ask it: gh is
# not on every machine that runs a task.
ask() {
	curl --proto '=https' -fsS -H "Authorization: Bearer ${GITHUB_TOKEN}" -H 'Accept: application/vnd.github+json' \
		"https://api.github.com/repos/${GITHUB_REPOSITORY}/$1"
}

# jobs_of RUN: a run's jobs and how each ended. One page, and refused when
# there are more, since a job left out would read as one that said nothing.
jobs_of() {
	ask "actions/runs/$1/jobs?filter=latest&per_page=100" |
		jq -e 'if .total_count > (.jobs | length) then error("the run has more jobs than were read") else . end'
}
