#!/usr/bin/env bash
#
# task report:converge: after a converge failed and was not reverted, say
# so where somebody will see it. An issue each time, because none of these
# clears itself: the merge is on main and has not been converged.
#
# Reads EXACT, what task rollback:converge:plan decided:
#   workstation  the converge has a template to build, which needs the
#                workstation; the change is good and waits for a person
#   waiting      the cluster was not at rest, and nothing was applied
#   false        something may have been written, so nothing was reverted:
#                the loud case
# and anything else says nothing here. Also SHA, RUN_URL, DETAIL and WHY,
# and GH_TOKEN, which may open issues.
#
# Each issue has the sections and labels its form asks for
# (.github/ISSUE_TEMPLATE): the forms bind the web page only (#991).
set -euo pipefail
: "${SHA:?SHA is the merge whose converge failed}" "${RUN_URL:?}"

# An issue under the form for Correctness. The type is set after the issue is
# open, and a refusal of it is only said: the alarm matters more than its type.
open_issue() {
	local url
	url="$(gh issue create --title "$1" --label "$2" --body "$3")"
	echo "$url"
	gh issue edit "$url" --type Correctness >/dev/null ||
		echo "::warning::the issue is open, and its type could not be set: ${url}"
}

why="${WHY:-The converge left no account of why it halted. Read the failed run.}"

case "${EXACT:-}" in
workstation)
	open_issue "A converge is waiting to be run from the workstation (${SHA::8})" \
		"severity:high,reach:delivery,priority:P2,epoch:05" \
		"$(
			cat <<-EOF
				### What happens

				The converge for \`${SHA::8}\` stopped before its first change: it has a template to build, which needs SSH to the hypervisor, and that does not answer from inside the cluster. **Nothing was reverted, deliberately**: nothing is wrong with the change, and \`main\` says what the site is about to be.

				The converge's own words, from where it halted:

				\`\`\`
				${why}
				\`\`\`

				Per site:
				$DETAIL

				Run: ${RUN_URL}

				---

				### What should happen

				The converge is run from the workstation, as the words above say.

				---

				### When is it resolved

				- [ ] The converge for \`${SHA::8}\`, or a later one, has finished from the workstation.
			EOF
		)"
	;;
# Lower than the alarm below, because what the estate holds is known: it
# is as it was.
waiting)
	open_issue "A converge gave up waiting for the cluster, and applied nothing (${SHA::8})" \
		"severity:high,reach:delivery,priority:P2,epoch:01" \
		"$(
			cat <<-EOF
				### What happens

				The converge for \`${SHA::8}\` stopped before its first change, because the cluster was not at rest. **Nothing was reverted, deliberately**: returning \`management/\` cannot bring a cluster to rest. The estate is as it was before the merge.

				The converge's own words, from where it halted:

				\`\`\`
				${why}
				\`\`\`

				Per site:
				$DETAIL

				Failed run: $RUN_URL

				---

				### What should happen

				The cluster comes to rest, and the converge runs. Find what the cluster is waiting on - \`task kubectl SITE=<site> -- kubectl get kustomizations -n flux-system\` says which layer Flux has not applied and why - fix that, and run the converge again.

				---

				### When is it resolved

				- [ ] What the cluster was waiting on is found and fixed.
				- [ ] A converge of \`${SHA::8}\`, or a later one, has finished.
			EOF
		)"
	;;
# Not knowing is the loud case. No revert: something may have been
# written, so returning the config would make main wrong in the other
# direction.
false)
	open_issue "A converge failed after it may have applied something (${SHA::8})" \
		"severity:high,reach:site,priority:P1,epoch:01" \
		"$(
			cat <<-EOF
				### What happens

				\`main\` says one thing and the estate may say another. This was **not** reverted, deliberately.

				Per site:
				$DETAIL

				A converge that failed partway through applying leaves reality somewhere between the old config and the new one. Reverting would make \`main\` wrong in the other direction, and the next converge would compute a diff from a baseline nobody checked - which is how an automated revert becomes a machine that destroys infrastructure in response to a flaky failure.

				Failed run: $RUN_URL

				---

				### What should happen

				The estate and \`main\` say the same. Run \`task plan SITE=<site>\` to see what is actually there, then either converge again or correct the config to match. This issue does not close itself.

				---

				### When is it resolved

				- [ ] A converge has finished since, and a plan of each site above shows no change.
			EOF
		)"
	;;
esac
