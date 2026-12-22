#!/usr/bin/env bash
#
# task converge SITE=<site>: apply the config to a site that already exists.
#
# It renders, attaches to the state already in the cluster, and applies - the
# same phases as ignition minus hypervisor and migrate, plus take-over in
# front. Safe to run through task, unlike start: an interrupted converge
# leaves a running estate and a state that still describes it, and never
# destroys on failure or interrupt.
#
# Besides applying, it leaves three things the converge's aftermath reads:
#
#   as-built/<site>       the as-built record, taken once the estate matched
#                         main and held nothing real (#554): what every pull
#                         request's plan is compared with. In a workflow it
#                         is also published, where a pull request's plan
#                         pulls it with no token (#1055)
#   behind/<site>.json    the workers still at a size their pool no longer
#                         says, which the roll replaces straight after
#   verdict/<site>        the contractor's exit code
#
# The verdict, not just the failure. The contractor exits 2 when the estate
# is provably untouched and 1 when something was written or it could not tell
# (reportPreexistingFailure in main.go). The aftermath can be exact about a
# revert only if it knows which, and an exit code is the only channel that
# survives without parsing prose out of a log. Written even on success, so a
# missing file means the job died rather than that everything was fine.
set -euo pipefail
# SITE may be left out only while the config declares one site, as
# everywhere else here (config.ResolveSite); the files below are named for it.
if [ -z "${SITE:-}" ]; then
	SITE="$(jq -r '.sites | keys | if length == 1 then .[0] else empty end' config/management.tpl.json)"
	[ -n "$SITE" ] || {
		echo "the config declares more than one site: say which, with SITE=<site>" >&2
		exit 2
	}
fi

# toolshed/contractor, which task converge builds first: one program, one
# build output, whoever builds it (#215).
mkdir -p behind verdict
set +e
./toolshed/contractor converge-site -site "$SITE" -record-out "as-built/$SITE" -behind-out "behind/$SITE.json"
code=$?
set -e
echo "$code" >"verdict/$SITE"
# The record, published from main's converge and from no workstation's: one
# run from a workstation is of whatever was checked out there, and a person's
# token cannot push to the package. A publish that fails does not fail the
# converge, which has already applied; the plans read the record before, and
# the next converge publishes again.
if [ "$code" = 0 ] && [ -n "${GITHUB_ACTIONS:-}" ]; then
	SITE="$SITE" bash scripts/tasks/record/publish.sh ||
		echo "::error::the record of $SITE was taken and not published, so pull requests' plans read the one before until the next converge publishes"
fi
# 3 is a converge main had already moved past: nothing applied and nothing
# failed, so the run is not red. The verdict still says so, for the
# aftermath of a matrix where another site did fail (#557).
if [ "$code" = 3 ]; then
	exit 0
fi
exit "$code"
