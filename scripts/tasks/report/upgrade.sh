#!/usr/bin/env bash
#
# task report:upgrade: a machine roll that stopped, said where somebody will
# see it, and nothing retried.
#
# A roll that refused before its first machine changed nothing: an issue
# says why, and the next window asks again. One that stopped part-way left
# that machine cordoned, or gave it its work back: an issue says which, and
# links the revert of the bump when one was offered. Across a minor version
# there is no revert: Talos goes forward only.
#
# Reads TOUCHED, MACHINE and CORDONED from the roll; VERSION from the plan;
# REVERT, the revert's url when one was opened; RUN_URL; GH_TOKEN, which may
# open issues; and the roll's masked log as logs/roll-<site>.log, for its
# own words where it stopped.
set -eo pipefail
: "${RUN_URL:?}"

# The play's own words where it stopped. What the play prints is structure:
# machines, versions, checks.
why="The roll stopped before its play started: see the run's failed step."
for f in logs/roll-*.log; do
	[ -f "$f" ] || continue
	why="$(grep -m1 '^fatal:' "$f" | sed 's/^[^{]*//' | jq -r '.msg // "The roll stopped without saying why."' 2>/dev/null || echo "The roll stopped without saying why.")"
	[ -n "$why" ] || why="The roll stopped without saying why."
	break
done

if [ "$TOUCHED" = true ]; then
	title="The machine roll to Talos $VERSION stopped on $MACHINE"
	# No machine: the roll stopped between machines or after its
	# last one, at the checks that follow them, and none is mid-roll
	# (#1001).
	if [ -z "$MACHINE" ]; then
		title="The machine roll to Talos $VERSION stopped after its machines"
		what="**No machine is mid-roll.** The roll stopped at the checks that follow the machines it moved - the site's health or the integration tier - and nothing is retried. The machines it moved are on $VERSION."
	elif [ "$CORDONED" = false ]; then
		what="**$MACHINE was given its work back**: the roll was refused before it changed anything on it, for the reason below. Nothing is retried; the next window asks again. The machines before it are on $VERSION."
	else
		what="**$MACHINE is left cordoned**, deliberately: nothing is retried, and a machine that will not come back is replaced rather than repaired. The machines before it are on $VERSION."
	fi
	if [ -n "$REVERT" ]; then
		what="$what A revert of the bump is open, unmerged: $REVERT"
	else
		what="$what There is no revert: the bump crosses a minor version, and Talos goes forward only. Fix forward."
	fi
	labels="severity:high,reach:site,priority:P1,epoch:05"
	should="The roll finishes, or the site is back on one version. Nothing does either on its own."
	done="- [ ] Every machine of the site runs one version, and none is cordoned."
else
	title="The machine roll to Talos $VERSION has not started"
	what="**Nothing was touched.** The roll refused before its first machine, and asks again in the next window."
	labels="severity:medium,reach:site,priority:P2,epoch:05"
	should="The roll starts in a window. What it refused on is said above; fix that, and the next window asks again."
	done="- [ ] The roll to Talos $VERSION has started."
fi
found="$(printf '%s\n' "$what" "" "The roll's own words, where it stopped:" "" '```' "$why" '```' "" "Run: $RUN_URL")"
# One issue for a roll that will not start, not one an hour: the
# same refusal tomorrow is a comment on today's.
existing=$(gh issue list --state open --search "in:title \"$title\"" --json number --jq '.[0].number // empty')
if [ -n "$existing" ]; then
	gh issue comment "$existing" --body "$found"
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
