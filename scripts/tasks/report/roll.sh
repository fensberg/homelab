#!/usr/bin/env bash
#
# task report:roll: a roll that stopped, said where somebody will see it, and
# nothing retried.
#
# A roll that refused before its first machine changed nothing: an issue says
# why, and the next converge asks again. One that stopped part-way left that
# machine cordoned, or gave it its work back: an issue says which.
#
# Reads TOUCHED, MACHINE and CORDONED from the roll; RUN_URL; GH_TOKEN, which
# may open issues; and the roll's masked log as logs/roll-<site>.log, for its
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
	title="The roll stopped on $MACHINE"
	# No machine: the roll stopped between machines or after its
	# last one, at the checks that follow them, and none is mid-roll
	# (#1001).
	if [ -z "$MACHINE" ]; then
		title="The roll stopped after its machines"
		what="**No machine is mid-roll.** The roll stopped at the checks that follow the machines it took down - the site's health or the integration tier - and nothing is retried."
	elif [ "$CORDONED" = false ]; then
		what="**$MACHINE was given its work back**: the roll was refused before it changed anything on it, for the reason below. Nothing is retried; the next converge asks again."
	else
		what="**$MACHINE is left cordoned**, deliberately: nothing is retried, and a machine that will not come back is replaced rather than repaired."
	fi
	labels="severity:high,reach:site,priority:P1,epoch:05"
	should="Every worker behind its pool is replaced, and every worker the config no longer has is gone. Nothing does either on its own."
	done="- [ ] Every worker is at its pool's size, and none is cordoned."
else
	title="The roll has not started"
	what="**Nothing was touched.** The roll refused before its first machine, and the next converge asks again."
	labels="severity:medium,reach:site,priority:P2,epoch:05"
	should="The roll starts. What it refused on is said above; fix that, and the next converge asks again."
	done="- [ ] The roll has started."
fi
found="$(printf '%s\n' "$what" "" "The roll's own words, where it stopped:" "" '```' "$why" '```' "" "Run: $RUN_URL")"
# One issue for a roll that will not start, not one a converge: the
# same refusal later is a comment on today's.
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
