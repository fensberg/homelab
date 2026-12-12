#!/usr/bin/env bash
#
# task changes: whether a change touches what a site is built from, as
# touched=true|false. The change is BASE..HEAD, and BASE defaults to the
# commit's first parent: a pull request's merge commit, or the queue's own,
# whose first parent is what it would land on.
#
# These prefixes were the plan workflow's own path filter. They are asked
# here so the workflow can answer for a change that touches none of them.
# clusters/ and modules/applications/ are what Flux deploys: a change there
# plans as no change to any root and is planned all the same, because the
# plan is where a change is held to what the site can hold, and these are
# the changes that add to it.
set -euo pipefail
base="${BASE:-HEAD^1}"
files="$(git diff --name-only "${base}" HEAD)"
touched=false
if grep -qE '^(environments/[^/]+/infrastructure/|modules/infrastructure/|management/|config/management\.tpl\.json$|clusters/|infrastructure/|modules/applications/)' <<<"${files}"; then
	touched=true
fi
echo "touched=${touched}" >>"${GITHUB_OUTPUT:-/dev/stdout}"
echo "touches what a site is built from: ${touched}" >&2
