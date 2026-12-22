#!/usr/bin/env bash
#
# task report:estate-drift: what the night found about the estate, kept in
# one issue (#535, #894).
#
# A night the estate is not as it is declared opens the issue, or comments on
# the one already open. A night it is closes it, so nobody closes it by hand.
# A night that could not look says so in the same place: nobody looking is
# how the last drift went ten days unseen.
#
# Nothing is put back. What differs may have been changed on purpose, so
# whether the code or the setting is right is a person's to say.
#
# Reads RESULT (the check's result), DRIFT (what it found, a JSON list of
# names and never of values; empty when it did not get as far as looking),
# RUN_URL, and GH_TOKEN, which may open, comment on and close issues.
set -euo pipefail
: "${RESULT:?RESULT is how the check finished}" "${RUN_URL:?}"

title="The estate is not as it is declared"
existing="$(gh issue list --state open --search "in:title \"${title}\"" --json number --jq '.[0].number // empty')"

case "${RESULT}" in
success)
	if [ -n "${existing}" ]; then
		gh issue close "${existing}" --comment "The estate is as it is declared tonight, so this closes: ${RUN_URL}"
	fi
	exit 0
	;;
failure) ;;
*)
	echo "the estate's check finished as ${RESULT}, which says nothing about the estate"
	exit 0
	;;
esac

list="$(jq -r '.[] | "- `" + . + "`"' <<<"${DRIFT:-[]}")"
if [ -n "${list}" ]; then
	found="$(printf '%s\n' \
		"The nightly check found these in the estate not as they are declared. Each is named, and never its value:" \
		"" "${list}" "" "Nothing was changed. Run: ${RUN_URL}")"
else
	found="$(printf '%s\n' \
		"The nightly check of the estate could not finish, so whether the estate is as it is declared is not known. The run says where it stopped." \
		"" "Run: ${RUN_URL}")"
fi

if [ -n "${existing}" ]; then
	gh issue comment "${existing}" --body "${found}"
	exit 0
fi

declared="management/estate/"
by_hand="scripts/lawyer/kept.go"
converge="task converge:estate"

# The sections and labels the form asks for (.github/ISSUE_TEMPLATE, #991).
# The type is set once the issue is open, and a refusal of it is only said:
# the alarm matters more than its type.
body="$(printf '%s\n' \
	"### What happens" "" "${found}" "" "---" "" \
	"### What should happen" "" \
	"The estate is what \`${declared}\` declares, and what \`${by_hand}\` says of the settings kept by hand." "" \
	"If the declaration is right, run \`${converge}\`, or for a setting kept by hand, set it back at GitHub. If the change was meant, change the declaration." "" "---" "" \
	"### When is it resolved" "" \
	"- [ ] A night finds nothing. This issue closes itself on the first that does.")"
url="$(gh issue create --title "${title}" --label "severity:medium,reach:estate,priority:P2,epoch:09" --body "${body}")"
echo "${url}"
gh issue edit "${url}" --type Correctness >/dev/null ||
	echo "::warning::the issue is open, and its type could not be set: ${url}"
