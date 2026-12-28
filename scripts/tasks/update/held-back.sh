#!/usr/bin/env bash
#
# What stands in the way of newer versions, one issue for each thing that does
# (epoch 18). Run by versions.sh, after Renovate.
#
# A version that needs a newer Python than ours waits until somebody moves
# Python, and so does everything else that does. One issue says all of it:
# what holds them, and each that waits. A serious flaw nobody has mended keeps
# one too. A run rewrites the list when it changes, and closes the issue when
# nothing waits any more, so nobody closes it by hand. The week every version
# waits is not said here.
#
# An issue is known by the mark in it, and only one a run of ours opened: this
# repository is public, and anybody can write the same mark.
#
# Reads HELD, the list as versions.sh makes it, RUN_URL, and GH_TOKEN, which
# may open, edit and close issues.
set -euo pipefail
: "${HELD:?}" "${RUN_URL:?}"

# How GitHub writes the ends of lines is not how they were sent.
open="$(gh issue list --state open --limit 1000 --json number,title,body,author |
	jq -c '[.[] | select(.author.login == "app/github-actions") | .body |= (. // "" | gsub("\r"; "") | rtrimstr("\n"))
		| .mark = (.body | capture("<!-- held back by: (?<it>[^\n]*) -->$").it // null) | select(.mark)]')"

issues="$(jq -c '
	def section($name): "### \($name)\n\n\(.)";
	.[] | if .by == "" then (.waits[0] | split(" ")[0]) as $of | {
		mark: "a flaw in \($of)", title: "No fix is out for a serious flaw in \($of)", labels: "severity:medium,reach:nobody-yet,priority:P3",
		happens: "\(.waits[0]). Its project has announced the flaw, and no version that mends it. Nothing safe to go back to was found either.",
		should: "A version without the flaw is proposed as soon as there is one, or the tool is replaced.",
		done: "- [ ] We run nothing with this flaw. The next run that finds so closes this issue."
	} else {
		mark: .by, title: "\(.by) is holding back newer versions", labels: "severity:low,reach:nobody-yet,priority:P3",
		happens: "We run \(.by) \(.at), and each of these needs a newer one. They are not proposed until it has moved:\n\n\(.waits | map("- \(.)") | join("\n"))",
		should: "\(.by) moves to a version they can use. Each is then proposed by itself.",
		done: "- [ ] Nothing waits for \(.by). The next run that finds so closes this issue."
	} end
	| {mark, title, labels, body: (([(.happens | section("What happens")), (.should | section("What should happen")), (.done | section("When is it resolved"))] | join("\n\n---\n\n"))
		+ "\n\n<!-- held back by: \(.mark) -->")}' <<<"$HELD")"

while read -r issue; do
	[ -n "$issue" ] || continue
	had="$(jq -c --argjson issue "$issue" '[.[] | select(.mark == $issue.mark)][0] // empty' <<<"$open")"
	title="$(jq -r .title <<<"$issue")" body="$(jq -r .body <<<"$issue")"
	if [ -z "$had" ]; then
		url="$(gh issue create --title "$title" --label "$(jq -r .labels <<<"$issue")" --body "$body")"
		echo "$url"
		gh issue edit "$url" --type "Tech debt" >/dev/null ||
			echo "::warning::the issue is open, and its type could not be set: ${url}"
	elif [ "$(jq -r .body <<<"$had")" != "$body" ]; then
		gh issue edit "$(jq -r .number <<<"$had")" --body "$body" >/dev/null
		echo "#$(jq -r .number <<<"$had") says what waits now: $title"
	fi
done <<<"$issues"

jq -r --argjson now "$(jq -cs 'map(.mark)' <<<"$issues")" '.[] | select(.mark as $mark | $now | index($mark) | not) | .number' <<<"$open" |
	while read -r number; do
		gh issue close "$number" --comment "Nothing waits for this any more, so this closes: ${RUN_URL}" </dev/null
	done
