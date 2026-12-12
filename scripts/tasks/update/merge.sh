#!/usr/bin/env bash
#
# task update:merge: in the release window, merge what the procurement App
# opened under its standing order, wait for the fabricator to deliver the
# release built from it, and merge each delivery whose only change is the
# supplier's build. Run only when task update:due said the window is now.
#
# Reads GH_TOKEN, the procurement App's token; RUNS_TOKEN, the job's own
# token, which can read Actions runs and the App's cannot; HOLDER, the App's
# login; REPO.
set -euo pipefail
: "${REPO:?}" "${RUNS_TOKEN:?}"
HOLDER="${HOLDER:-}"
summary="${GITHUB_STEP_SUMMARY:-/dev/stderr}"

# Only what the holder itself opened, from this repository. A branch name is
# not an identity: anyone who can push an expedite/ or deliver/ branch could
# otherwise put their pull request in front of the bypass. With no holder
# configured there is no standing order and nothing is taken.
if [ -z "$HOLDER" ]; then
	echo "no standing order is configured (PROCUREMENT_BOT_LOGIN is unset), so nothing is released" >>"$summary"
	exit 0
fi

# The oldest open delivery, so two waiting are taken in the order they were
# submitted rather than newest first.
pr="$(gh api "repos/${REPO}/pulls?state=open&per_page=100" \
	--jq '[.[] | select(.user.login == env.HOLDER and .head.repo.full_name == env.REPO and (.head.ref | startswith("expedite/")))] | sort_by(.number) | .[0].number // empty')"
if [ -z "$pr" ]; then
	echo "nothing ${HOLDER} opened is waiting to be released" >>"$summary"
else
	gh pr view "$pr" --repo "$REPO" --json title --jq '"releasing #'"$pr"': \(.title)"'
fi

# Every required check.
if [ -n "$pr" ]; then
	PR="$pr"
	# Checks register a few seconds after a pull request opens, and asking
	# before then is answered "no checks reported". gh answers 0 when
	# every check has passed and 8 while any is still pending; either
	# means they are registered.
	for _ in $(seq 1 20); do
		rc=0
		gh pr checks "$PR" --repo "$REPO" --required >/dev/null 2>&1 || rc=$?
		if [ "$rc" -eq 0 ] || [ "$rc" -eq 8 ]; then break; fi
		sleep 15
	done
	if ! timeout 25m gh pr checks "$PR" --repo "$REPO" --required --watch --interval 30 --fail-fast; then
		gh pr comment "$PR" --repo "$REPO" --body "A required check did not pass, so expediting is leaving this for a person. If it was the Super-Linter hang (#365), re-running that job is usually enough; merging is then an ordinary review."
		exit 1
	fi

	# Merge under the standing order.
	# The bypass skips the whole "protected branches" ruleset - review
	# and required checks alike, because they are one ruleset. So the
	# order is judged here, at the point of use, against the exact commit
	# about to merge, rather than trusted from a check that ran earlier
	# with whatever PROCUREMENT_BOT_LOGIN said then.
	read -r author head target <<<"$(gh api "repos/${REPO}/pulls/${PR}" --jq '"\(.user.login) \(.head.sha) \(.base.ref)"')"
	if [ -z "$HOLDER" ] || [ "$author" != "$HOLDER" ]; then
		echo "::error::#${PR} was opened by ${author}, and the standing order is held by '${HOLDER}'. Nothing is merged under the bypass for anyone else."
		exit 1
	fi
	base="$(gh api "repos/${REPO}/compare/${target}...${head}" --jq .merge_base_commit.sha)"
	git fetch --no-tags --depth=1 origin "$base" "$head"
	# -bypass: this merge skips review, so only what the order covers
	# passes - a delivery of a release never does.
	if ! go run -C scripts/superintendent . enforce-standing-order -bypass -author "$author" -base "$base" -head "$head"; then
		gh pr comment "$PR" --repo "$REPO" --body "Refused under the standing order at merge time: this changes more than the build its supplier published. It waits for a review."
		exit 1
	fi
	title="$(gh pr view "$PR" --repo "$REPO" --json title --jq .title)"
	# --admin is how a ruleset bypass actor merges: without it gh refuses
	# on its own side ("the base branch policy prohibits the merge") and
	# never asks. --match-head-commit makes GitHub refuse if anything was
	# pushed after the commit judged above.
	#
	# An explicit message, kept inside commitlint's line limits, rather
	# than whatever the repository's squash default assembles from the
	# pull request body - which carries a table and long lines.
	if ! gh pr merge "$PR" --repo "$REPO" --squash --admin --match-head-commit "$head" \
		--subject "${title} (#${PR})" \
		--body "Merged by expediting under its standing order, in the 4am release window, after every required check passed."; then
		gh pr comment "$PR" --repo "$REPO" --body 'Every required check passed and the change is within the standing order, but GitHub refused the merge. The procurement App is probably not a bypass actor on the "protected branches" ruleset; until it is, this waits for a review.'
		exit 1
	fi
	echo "merged #${PR}: ${title}" >>"$summary"
	SHA=$(gh pr view "$PR" --repo "$REPO" --json mergeCommit --jq .mergeCommit.oid)

	# The pull request just merged only changes what the fabricator builds.
	# Production moves when the release built from it is delivered, so the
	# window waits for that delivery rather than leaving it for tomorrow's:
	# players' clients update the day Valve ships and refuse an older server.
	run=""
	for _ in $(seq 1 20); do
		run="$(GH_TOKEN="$RUNS_TOKEN" gh run list --repo "$REPO" --workflow fabricator.yml --commit "$SHA" --json databaseId --jq '.[0].databaseId // empty')"
		[ -n "$run" ] && break
		sleep 15
	done
	if [ -z "$run" ]; then
		echo "::error::the fabricator never started for ${SHA}, so there is no release to take"
		exit 1
	fi
	if ! timeout 60m env GH_TOKEN="$RUNS_TOKEN" gh run watch "$run" --repo "$REPO" --exit-status --interval 30 >/dev/null; then
		echo "::error::the fabricator's run ${run} did not succeed, so its release is left for a person"
		exit 1
	fi
	echo "the fabricator finished run ${run}" >>"$summary"
fi

# Every delivery the holder opened is taken if the release changes nothing
# but the Steam build - judged against the commits its releases were built
# from, which the registry records. Anything else waits for a review,
# however it arrived.
prs="$(gh api "repos/${REPO}/pulls?state=open&per_page=100" \
	--jq '[.[] | select(.user.login == env.HOLDER and .head.repo.full_name == env.REPO and (.head.ref | startswith("deliver/")))] | sort_by(.number) | .[].number')"
if [ -z "$prs" ]; then
	echo "no delivery is waiting" >>"$summary"
	exit 0
fi
for pr in $prs; do
	for _ in $(seq 1 20); do
		rc=0
		gh pr checks "$pr" --repo "$REPO" --required >/dev/null 2>&1 || rc=$?
		if [ "$rc" -eq 0 ] || [ "$rc" -eq 8 ]; then break; fi
		sleep 15
	done
	if ! timeout 20m gh pr checks "$pr" --repo "$REPO" --required --watch --interval 30 --fail-fast >/dev/null; then
		echo "#${pr}: a required check did not pass, so it is left for a person" >>"$summary"
		continue
	fi
	read -r author head target <<<"$(gh api "repos/${REPO}/pulls/${pr}" --jq '"\(.user.login) \(.head.sha) \(.base.ref)"')"
	base="$(gh api "repos/${REPO}/compare/${target}...${head}" --jq .merge_base_commit.sha)"
	git fetch --no-tags --depth=1 origin "$base" "$head"
	if ! go run -C scripts/superintendent . enforce-standing-order -bypass -author "$author" -base "$base" -head "$head"; then
		echo "#${pr}: the release changes more than the supplier's build, so it waits for a review" >>"$summary"
		continue
	fi
	title="$(gh pr view "$pr" --repo "$REPO" --json title --jq .title)"
	if ! gh pr merge "$pr" --repo "$REPO" --squash --admin --match-head-commit "$head" \
		--subject "${title} (#${pr})" \
		--body "Merged under the standing order in the 4am window: the release changes nothing but the supplier's build."; then
		gh pr comment "$pr" --repo "$REPO" --body "The release changes nothing but the supplier's build and every required check passed, but GitHub refused the merge. It waits for a review."
		continue
	fi
	echo "merged #${pr}: ${title}" >>"$summary"
done
