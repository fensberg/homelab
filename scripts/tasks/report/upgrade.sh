#!/usr/bin/env bash
#
# task report:upgrade: an upgrade that stopped, said where somebody will see it.
#
# One that was refused before Tuppr was switched on changed nothing, and the
# next run asks again. One that began may have moved some machines and left one
# closed to new work, and Tuppr is off again: an issue says so.
#
# Reads TOUCHED and CORDONED, the names of the machines that take no new work,
# from the upgrade; RUN_URL; GH_TOKEN, which may open issues; and the upgrade's
# masked log as logs/upgrade-<site>*.log, for its own words where it stopped.
set -eo pipefail
: "${RUN_URL:?}"

# The play's own words, the first of them: what comes after is the same again.
why=""
for f in logs/upgrade-*.log; do
	[ -f "$f" ] || continue
	why="$(grep -m1 '^fatal:' "$f" | sed 's/^[^{]*//' | jq -r '.msg // empty' 2>/dev/null || true)"
	[ -z "$why" ] || break
done
[ -n "$why" ] || why="The upgrade stopped without saying why: see the run's failed step."

if [ "${TOUCHED:-}" = true ]; then
	title="An upgrade of the site's machines stopped part-way"
	what="The upgrade began and did not finish. Tuppr is switched off again, and the machines go on running what each runs now. **No machine is closed to new work.**"
	if [ -n "${CORDONED:-}" ]; then
		what="The upgrade began and did not finish. Tuppr is switched off again. **Closed to new work: $CORDONED.** It stays so until an upgrade goes on with it, or it is opened by hand with \`kubectl uncordon\` when nothing is wrong with it."
	fi
	labels="severity:high,reach:site,priority:P1,epoch:05"
	should="Every machine runs the Talos and the Kubernetes the site's release declares. What Tuppr gave up on, or the tests failed on, is not tried again by itself: the next run says what to delete to have it tried again. Anything else is tried again by the next run."
	done="- [ ] Every machine runs what the site's release declares, and none is closed to new work."
else
	title="An upgrade of the site's machines has not started"
	what="**Nothing was touched.** The upgrade was refused before Tuppr was switched on."
	labels="severity:medium,reach:site,priority:P2,epoch:05"
	should="The upgrade starts. What it was refused on is said above; with that fixed, the next run goes ahead by itself."
	done="- [ ] The upgrade has started."
fi
found="$(printf '%s\n' "$what" "" "The upgrade's own words, where it stopped:" "" '```' "$why" '```' "" "Run: $RUN_URL")"
# One issue for an upgrade that will not start, and one comment for each reason:
# it is asked every hour, and the same answer again is not news.
existing=$(gh issue list --state open --search "in:title \"$title\"" --json number --jq '.[0].number // empty')
if [ -n "$existing" ]; then
	said="$(gh issue view "$existing" --json body,comments --jq '.body, .comments[].body')"
	if grep -qF -- "$(tail -n 1 <<<"$why")" <<<"$said"; then
		echo "issue $existing says so already"
	else
		gh issue comment "$existing" --body "$found"
	fi
else
	# The sections and labels the form asks for (.github/ISSUE_TEMPLATE,
	# #991). The type is set once the issue is open, and a refusal of it is
	# only said: the alarm matters more than its type.
	body="$(printf '%s\n' "### What happens" "" "$found" "" "---" "" \
		"### What should happen" "" "$should" "" "---" "" \
		"### When is it resolved" "" "$done")"
	url="$(gh issue create --title "$title" --label "$labels" --body "$body")"
	echo "$url"
	gh issue edit "$url" --type Correctness >/dev/null ||
		echo "::warning::the issue is open, and its type could not be set: $url"
fi
