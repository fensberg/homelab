#!/usr/bin/env bash
#
# task gate:sites-to-plan: which sites a change is planned for, as
# sites=<JSON list>, for the plan's matrix. Every site the change's config
# declares when it touches what a site is built from, and [] when it touches
# none of it, which is what lets the required check pass with nothing planned.
#
# A gate, so it runs as main has it and never as the change does
# (.github/workflows/main-gate): a change that could say what is planned
# could say nothing is (#1171). The files it reads are the change's, the
# config among them, so a site a change adds is planned with it.
#
# The change is BASE..HEAD, and BASE defaults to the commit's first parent:
# a pull request's merge commit, or the queue's own, whose first parent is
# what it would land on.
set -euo pipefail

# clusters/ and modules/applications/ are what Flux deploys: a change there
# plans as no change to any root and is planned all the same, because the
# plan is where a change is held to what the site can hold, and these are
# the changes that add to it.
built_from=(
	':(glob)environments/*/infrastructure/**'
	modules/infrastructure/
	modules/applications/
	management/
	config/management.tpl.json
	clusters/
	infrastructure/
)

# And what the modules read from outside their own directory: the versions the
# machines run (scripts/versions.env) and the facts in config/ among them. The
# platform's manifest names each, and scripts/details/platform holds it to the
# modules' own code, so none is listed here: a new Kubernetes was once green
# with nothing planned, because the list above does not have its file (#1402).
# The manifest is itself under modules/, so a change to it is planned. In it,
# * stands for one name, as it does in git's glob.
manifest=modules/infrastructure/release.json
read_too="$(jq -er '.holds[] | ":(glob)" + .' "${manifest}")" || {
	echo "::error::${manifest} does not say what the modules read, so it is not known whether this change needs a plan" >&2
	exit 1
}
mapfile -t -O "${#built_from[@]}" built_from <<<"${read_too}"

# Asked of git by path, rather than of the names it prints: a file moved out
# of one of these is printed only by its new name, and an unusual name is
# printed quoted. 0 is no difference, 1 is some, and anything else is a
# question git could not answer, which is not "nothing to plan".
code=0
git diff --quiet "${BASE:-HEAD^1}" HEAD -- "${built_from[@]}" || code=$?
case "${code}" in
0) sites="[]" ;;
1)
	sites="$(jq -c '.sites | keys' config/management.tpl.json)"
	if [ "${sites}" = "[]" ]; then
		echo "::error::the config declares no site, so there is nothing to plan this change against" >&2
		exit 1
	fi
	;;
*)
	echo "::error::git could not say what this change touches, so it is not known whether it needs a plan" >&2
	exit 1
	;;
esac
echo "sites=${sites}" >>"${GITHUB_OUTPUT:-/dev/stdout}"
echo "sites to plan: ${sites}" >&2
