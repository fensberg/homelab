#!/usr/bin/env bash
#
# task gate:updates-to-try: which charts a change moves, for a mock-up of each
# site to try (scripts/tasks/mock-up.sh). updates=<JSON list> of charts, and
# sites=<JSON list> of the sites to copy. Both are [] when there is nothing to
# try, which is what lets the required check pass with no mock-up built.
#
# What an update is comes from the rule that refuses one nothing has run
# (policy/conftest/rules/site_updates_are_run), asked of the same reading of
# the change, so the two cannot disagree. No list here names a chart.
#
# A change to the mock-up itself has it tried too, on every chart it can try,
# or it would be the next update that finds it broken. A change to how one chart
# is told to work (mock-up/works/<chart>.sh) has that chart tried and no other,
# because no other is asked by it.
#
# A gate, so it runs as main has it and never as the change does
# (.github/workflows/main-gate). The change is BASE..HEAD, and BASE defaults
# to the commit's first parent, as for sites-to-plan.sh.
set -euo pipefail
base="${BASE:-HEAD^1}"
here="$(dirname "$0")"

# touches PATH...: 0 when the change does, 1 when not. Anything else is a
# question git could not answer, which is not "nothing to try".
touches() {
	local code=0
	git diff --quiet "$base" HEAD -- "$@" || code=$?
	case "$code" in
	0) return 1 ;;
	1) return 0 ;;
	esac
	echo "::error::git could not say what this change touches, so it is not known whether it has an update to try" >&2
	exit 1
}

updates="[]"
if touches scripts/tasks/mock-up.sh scripts/tasks/mock-up/; then
	works=scripts/tasks/mock-up/works/
	tests="$(git diff --name-only --diff-filter=d "$base" HEAD -- "$works")"
	if touches scripts/tasks/mock-up.sh scripts/tasks/mock-up/ ":(exclude)$works"; then
		tests="$(git ls-tree --name-only HEAD "$works")"
	fi
	updates="$(jq -cn --arg tests "$tests" '$tests | split("\n") | map(select(. != "") | split("/") | last | rtrimstr(".sh"))')"
fi
# What Flux and a converge apply, and the versions that reach a site by their
# pin alone, which is where the rule looks. Asked first because reading the
# change takes a minute, and few changes touch any of it.
if touches scripts/versions.env clusters/ infrastructure/ modules/applications/ modules/infrastructure/; then
	moved="$(ASK=updates BASE="$(git rev-parse "$base")" HEAD="$(git rev-parse HEAD)" bash "$here/weakening.sh")"
	updates="$(jq -ce --argjson moved "$moved" '. + $moved | unique' <<<"$updates")"
fi

sites="[]"
if [ "$updates" != "[]" ]; then
	sites="$(jq -c '.sites | keys' config/management.tpl.json)"
	if [ "$sites" = "[]" ]; then
		echo "::error::the config declares no site, so there is none to try this change's updates on" >&2
		exit 1
	fi
fi
printf '%s\n' "updates=$updates" "sites=$sites" >>"${GITHUB_OUTPUT:-/dev/stdout}"
echo "to try: $updates, on a mock-up of: $sites" >&2
