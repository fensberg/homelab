#!/usr/bin/env bash
#
# task rollback:converge:plan: after a converge failed, decide whether
# returning main is exact, and say so for the jobs that act on it.
#
# Exact, or not at all. A blind revert is a machine that deletes
# infrastructure in response to a flaky failure: fail while creating the
# fourth of five machines and reality is four, so reverting the config to
# three makes main wrong in the other direction and the next converge plans
# a destroy. So reverting needs every site to have reported 2 - provably
# untouched. Anything else, including a missing verdict, is "not known" and
# gets an alarm instead. Not knowing and nothing being wrong must not look
# the same, which is this estate's standing rule about checks that can be
# off.
#
# Reads SITES, the sites as a JSON list; each site's verdict as
# verdicts/<site>, the exit code its converge wrote (task converge); and each
# site's masked log as logs/converge-<site>.log, for why it halted.
#
# Prints, for $GITHUB_OUTPUT when it is set and to the terminal otherwise:
#   exact   true, false, none, waiting or workstation
#   detail  one line per site
#   why     each site's own words, from where it halted
set -euo pipefail
: "${SITES:?SITES is the sites, as a JSON list}"
out="${GITHUB_OUTPUT:-/dev/stdout}"

exact=true
superseded=false
waiting=false
elsewhere=false
detail=""
for site in $(echo "$SITES" | tr -d '[]"' | tr ',' ' '); do
	f="verdicts/$site"
	if [ ! -f "$f" ]; then
		exact=false
		detail="${detail}- ${site}: no verdict recorded, so the job died before it could say\n"
		continue
	fi
	code=$(tr -d '[:space:]' <"$f")
	case "$code" in
	0) detail="${detail}- ${site}: converged\n" ;;
	2) detail="${detail}- ${site}: failed before anything was applied\n" ;;
	# Superseded: main moved on before this converge ran. Nothing
	# was applied and nothing failed; the newer commit converges on
	# its own, so there is nothing to revert or report (#557).
	3)
		superseded=true
		detail="${detail}- ${site}: superseded - main had moved on, so it did not run\n"
		;;
	# The cluster was not at rest and the converge gave up waiting,
	# having applied nothing. Nothing under management/ is known to
	# be at fault, and returning it cannot bring a cluster to rest:
	# the first of these was answered with a revert of two files the
	# converge does not apply, which told the operator to merge it
	# (#713). So it is neither a revert nor "not known".
	4)
		waiting=true
		detail="${detail}- ${site}: the cluster was not ready, and nothing was applied\n"
		;;
	# A converge for the workstation: it has a template to build,
	# which needs SSH to the hypervisor, and that does not answer
	# from inside the cluster. Nothing was applied and the change
	# is not at fault, so it is neither a revert nor "not known"
	# (#741).
	5)
		elsewhere=true
		detail="${detail}- ${site}: a converge for the workstation, and nothing was applied\n"
		;;
	*)
		exact=false
		detail="${detail}- ${site}: failed with exit ${code} - something may have been written\n"
		;;
	esac
done
# A superseded site means main already carries something newer, and
# reverting this commit would undo part of what the newer converge
# applies. Unless something is unknown, there is nothing to do.
if [ "$exact" = true ] && [ "$superseded" = true ]; then
	exact=none
fi
# One site waiting is enough to hold a revert back: whatever the
# others did, the cluster is the first thing to look at.
if [ "$exact" = true ] && [ "$waiting" = true ]; then
	exact=waiting
fi
# And one site whose converge is the workstation's holds a revert
# back the same way: the change is good and is waiting for a person.
if [ "$exact" = true ] && [ "$elsewhere" = true ]; then
	exact=workstation
fi
# Why, in the converge's own words: from where it halted to its end, for
# each site that left a log. A revert that is opened leads with this, so
# whoever is asked to merge it reads what failed before being told what to
# do (#713). It is what the log already says and nothing more.
why=""
for f in logs/converge-*.log; do
	[ -f "$f" ] || continue
	said="$(sed -n '/HALTED:/,$p' "$f" | sed "s/\x1b\[[0-9;]*m//g" | head -30 || true)"
	[ -n "$said" ] || continue
	site="$(basename "$f" .log)"
	why="${why}${site#converge-}:\n${said}\n\n"
done
echo "exact=$exact" >>"$out"
{
	echo "detail<<VERDICT_EOF"
	printf '%b' "$detail"
	echo "VERDICT_EOF"
	echo "why<<WHY_EOF"
	printf '%b' "$why"
	echo "WHY_EOF"
} >>"$out"
