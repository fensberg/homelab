#!/usr/bin/env bash
#
# task report:mutation-night: what the night's mutation tests found, kept in
# one issue (epoch 16, decision 20).
#
# A night a mutant survives opens the issue, or comments on the one already
# open, naming the merges since the last night that killed every mutant. A
# night that kills every one closes it, so nobody closes it by hand. A night
# that did not finish says nothing about a mutant: the patrol watches that
# the nights still succeed.
#
# Nothing is held: a pull request whose change selects the surviving mutant
# fails on its own, and every other one lands.
#
# Reads RESULT (the mutation job's result), RUN_URL, and GH_TOKEN, which may
# read runs and open, comment on and close issues. Run in a checkout of the
# commit the night tested, with its history.
set -euo pipefail
: "${RESULT:?RESULT is how the mutation job of the night finished}" "${RUN_URL:?}"

title="A mutant survives the night's mutation tests"
existing="$(gh issue list --state open --search "in:title \"${title}\"" --json number --jq '.[0].number // empty')"

case "${RESULT}" in
success)
	if [ -n "${existing}" ]; then
		gh issue close "${existing}" --comment "Every mutant was killed tonight, so this closes: ${RUN_URL}"
	fi
	;;
failure)
	# The commit the last green night tested. This run is not finished, so
	# it is not among them.
	since="$(gh run list --workflow mutation-tests.yml --status success --limit 1 --json headSha --jq '.[0].headSha // empty')"
	if [ -z "${since}" ]; then
		merges="No night has killed every mutant yet, so every merge is a candidate."
	else
		merges="$(git log --format='- %h %s' "${since}..HEAD")"
		[ -n "${merges}" ] || merges="Nothing has merged since the last night that killed every mutant, so look at what the tests run on: the image, the tools, the runner."
	fi
	found="$(printf '%s\n' \
		"A mutant survived: the policy test it names no longer catches the break it was written for. The run says which, under the words still passes with, or why it failed for another reason." \
		"" \
		"Merged since the last night that killed every mutant:" \
		"${merges}" \
		"" \
		"Run: ${RUN_URL}")"
	if [ -n "${existing}" ]; then
		gh issue comment "${existing}" --body "${found}"
	else
		# The sections and labels the form asks for (.github/ISSUE_TEMPLATE,
		# #991). The type is set once the issue is open, and a refusal of it
		# is only said: the alarm matters more than its type.
		body="$(printf '%s\n' \
			"### What happens" "" "${found}" "" "---" "" \
			"### What should happen" "" \
			"Every mutant is killed. Nothing is held meanwhile. A pull request whose change selects this mutant fails until it is fixed; fix the policy test, not the mutant." "" "---" "" \
			"### When is it resolved" "" \
			"- [ ] A night kills every mutant. This issue closes itself on the first that does.")"
		url="$(gh issue create --title "${title}" --label "severity:medium,reach:delivery,priority:P3,epoch:16" --body "${body}")"
		echo "${url}"
		gh issue edit "${url}" --type Correctness >/dev/null ||
			echo "::warning::the issue is open, and its type could not be set: ${url}"
	fi
	;;
*)
	echo "the night's mutation tests finished as ${RESULT}, which says nothing about a mutant; the patrol watches that the nights succeed"
	;;
esac
