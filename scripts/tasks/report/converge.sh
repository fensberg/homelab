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
set -euo pipefail
: "${SHA:?SHA is the merge whose converge failed}" "${RUN_URL:?}"

case "${EXACT:-}" in
workstation)
	gh issue create \
		--title "A converge is waiting to be run from the workstation (${SHA::8})" \
		--label "priority:P2,type:correctness,epoch:05" \
		--body "$(printf '%s\n' \
			"The converge for \`${SHA::8}\` stopped before its first change: it has a template to build, which needs SSH to the hypervisor, and that does not answer from inside the cluster. **Nothing was reverted, deliberately**: nothing is wrong with the change, and \`main\` says what the site is about to be." \
			"" \
			"The converge's own words, from where it halted:" \
			"" \
			'```' \
			"${WHY:-The converge left no account of why it halted. Read the failed run.}" \
			'```' \
			"" \
			"Per site:" \
			"$DETAIL" \
			"**What to do:** run the converge from the workstation, as the words above say, and close this when it has finished." \
			"" \
			"Run: ${RUN_URL}")"
	;;
# Lower than the alarm below, because what the estate holds is known: it
# is as it was.
waiting)
	gh issue create \
		--title "A converge gave up waiting for the cluster, and applied nothing (${SHA::8})" \
		--label "priority:P2,type:correctness,epoch:01" \
		--body "$(printf '%s\n' \
			"The converge for \`${SHA::8}\` stopped before its first change, because the cluster was not at rest. **Nothing was reverted, deliberately**: returning \`management/\` cannot bring a cluster to rest." \
			"" \
			"The converge's own words, from where it halted:" \
			"" \
			'```' \
			"${WHY:-The converge left no account of why it halted. Read the failed run.}" \
			'```' \
			"" \
			"Per site:" \
			"$DETAIL" \
			'**What to do:** find what the cluster is waiting on - `task kubectl SITE=<site> -- kubectl get kustomizations -n flux-system` says which layer Flux has not applied and why - fix that, and run the converge again. The estate is as it was before the merge.' \
			"" \
			"Failed run: $RUN_URL")"
	;;
# Not knowing is the loud case. No revert: something may have been
# written, so returning the config would make main wrong in the other
# direction.
false)
	gh issue create \
		--title "A converge failed after it may have applied something (${SHA::8})" \
		--label "priority:P1,type:correctness,epoch:01" \
		--body "$(printf '%s\n' \
			'`main` says one thing and the estate may say another. This was **not** reverted, deliberately.' \
			"" \
			"Per site:" \
			"$DETAIL" \
			'A converge that failed partway through applying leaves reality somewhere between the old config and the new one. Reverting would make `main` wrong in the other direction, and the next converge would compute a diff from a baseline nobody checked - which is how an automated revert becomes a machine that destroys infrastructure in response to a flaky failure.' \
			"" \
			'**What to do:** run `task plan SITE=<site>` to see what is actually there, then either converge again or correct the config to match. This issue does not close itself.' \
			"" \
			"Failed run: $RUN_URL")"
	;;
esac
