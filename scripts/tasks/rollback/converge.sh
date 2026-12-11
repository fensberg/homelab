#!/usr/bin/env bash
#
# task rollback:converge: return management/ to the last converged state, as
# a signed pull request, after a converge that provably applied nothing.
# Run only when task rollback:converge:plan said the revert is exact.
#
# A pull request rather than a push. It keeps the change visible and
# re-mergeable once the cause is fixed, and it puts no automated commit on
# main. Bounded, signed, and it does not pretend to reopen anything; three
# defects, all found the first time this ever executed (#198):
#
# SCOPE. It ran `git revert` on the whole merge commit, so a converge failing
# because a binary was missing from a runner would have removed 83 files.
# Only management/ drives the estate; nothing else should move because a
# converge failed. A targeted action is enumerated by address, so it cannot
# become unbounded.
#
# SIGNATURE. Plain git makes unsigned commits, and required_signatures
# applies to every branch here. The commit is built through the Git Data API
# with an installation token, and comes back signed with GitHub's own key.
#
# REOPENING. GitHub cannot reopen a merged pull request. The revert carries
# the link instead, and reverting it restores the change.
#
# Reads GH_TOKEN, the procurement App's token: GitHub refuses to let Actions
# open a pull request here, and one opened with GITHUB_TOKEN would run no
# checks and never merge (#380). And SHA, the merge whose converge failed;
# REPO; RUN_URL; DETAIL and WHY, from the plan.
set -euo pipefail
: "${SHA:?SHA is the merge whose converge failed}" "${REPO:?}" "${RUN_URL:?}"

# A revert returns main to the LAST CONVERGED STATE. If this merge
# was itself that revert, main already holds it - so there is nothing
# to return to, and reverting again would move main AWAY from the
# estate rather than toward it. Provable from where things are,
# rather than assumed about why they failed.
#
# Qualified on the source branch, not on the failure. Two converges
# failing is not evidence that they failed for the same reason, and a
# message claiming it was would be asserting something nobody
# measured (#212).
#
# Checked two ways because either can be unavailable. The API answers
# what branch the merge came from; the commit subject carries the
# revert pull request's title through a squash, and needs no network.
# Not knowing and nothing being wrong must not look the same, so a
# lookup that fails falls back rather than silently proceeding.
source=$(gh pr list --state merged --search "$SHA" --limit 1 --json headRefName --jq '.[0].headRefName // empty' || true)
subject=$(git log -1 --format=%s "$SHA")
case "$source$subject" in
revert/converge-failed-* | *"failed before it applied anything"*)
	echo "::notice::this merge was itself a converge-failure revert, so main already describes the last converged state - there is nothing to return to, and this converge needs looking at on its own terms"
	exit 0
	;;
esac

# Nothing a site's converge applies changed, so there is nothing to
# return. management/estate/ is the lawyer's: it is converged by
# hand and never by this job, so a change there cannot be what a
# site's converge failed at, and returning it would undo something
# that was never the question (#713).
if git diff --quiet "$SHA^" "$SHA" -- management/ ':(exclude)management/estate'; then
	echo "::notice::the failed converge changed nothing under management/ that a site's converge applies, so main already describes the estate"
	exit 0
fi

before=$(git rev-parse "$SHA^:management")
estate=$(git rev-parse "$SHA:management/estate")
root=$(git rev-parse "$SHA^{tree}")

# base_tree is the current tree with one subtree swapped back. Every
# object referenced already exists on the server, reachable from the
# parent commit, so nothing has to be uploaded.
tree=$(gh api "repos/$REPO/git/trees" \
	-f base_tree="$root" \
	-f "tree[][path]=management" \
	-f "tree[][mode]=040000" \
	-f "tree[][type]=tree" \
	-f "tree[][sha]=$before" \
	--jq .sha)
# And the estate's own directory put back as the merge left it, in
# a second step because one request cannot name a directory and
# something inside it.
tree=$(gh api "repos/$REPO/git/trees" \
	-f base_tree="$tree" \
	-f "tree[][path]=management/estate" \
	-f "tree[][mode]=040000" \
	-f "tree[][type]=tree" \
	-f "tree[][sha]=$estate" \
	--jq .sha)

# No author, committer or signature field is sent, deliberately:
# GitHub then signs on the installation's behalf and attributes it
# correctly, which is the same reasoning scripts/signedpush documents.
message=$(printf '%s\n' \
	"revert: return management/ to the last converged state" \
	"" \
	"The converge for ${SHA::8} failed before it applied anything, so" \
	"main described an estate that does not exist. Only management/ is" \
	"returned; nothing else here is applied by a converge.")

commit=$(gh api "repos/$REPO/git/commits" \
	-f message="$message" \
	-f tree="$tree" \
	-f "parents[]=$SHA" \
	--jq .sha)

branch="revert/converge-failed-${SHA::8}"
gh api "repos/$REPO/git/refs" \
	-f ref="refs/heads/$branch" \
	-f sha="$commit" >/dev/null

# The pull request this merge came from, so the trail survives.
origin=$(gh pr list --state merged --search "$SHA" --limit 1 --json number --jq '.[0].number // empty')
trail="The original pull request could not be identified from the merge commit."
if [ -n "$origin" ]; then
	trail="Original: #${origin}. GitHub cannot reopen a merged pull request, so that one stays closed - reverting THIS pull request restores the change once the cause is fixed."
fi

revert_url=$(gh pr create --base main --head "$branch" \
	--title "revert: the converge for ${SHA::8} failed before it applied anything" \
	--body "$(printf '%s\n' \
		"## What failed" \
		"" \
		"The converge's own words, from where it halted:" \
		"" \
		'```' \
		"${WHY:-The converge left no account of why it halted. Read the failed run before deciding.}" \
		'```' \
		"" \
		"## What you need to do" \
		"" \
		'Read the above first. **Merge this if what failed is something the change did under `management/`.** It then makes the repository true again.' \
		"" \
		"**Do not merge it if the failure is about something else** - a runner, a vendor, the cluster. This returns what a site's converge applies under \`management/\` and nothing more, and cannot fix what it did not change." \
		"" \
		"## Why this was opened" \
		"" \
		"The converge that should have applied ${SHA::8} failed, and \`main\` now describes an estate that does not exist." \
		"" \
		"Per site:" \
		"$DETAIL" \
		'Every site failed **before anything was applied**, so the estate is provably untouched and returning `main` is exact rather than a guess. That is the only case this is opened automatically for.' \
		"" \
		"## Scope" \
		"" \
		'**Only `management/`, and not `management/estate/`**, which is converged by hand and never by this job. That is what a converge applies. Nothing else in the original change is touched - the first version of this reverted the whole merge commit, which would have removed 83 files including the guards (#198).' \
		"" \
		"$trail" \
		"" \
		"Failed run: $RUN_URL")")

# Only now, with a revert that exists to point at. The first
# version said "has been returned" before opening anything, and
# said it every time the opening failed (#380).
if [ -n "$origin" ]; then
	gh pr comment "$origin" --body "The converge for \`${SHA::8}\` failed before applying anything. The revert that returns \`management/\` to its previous state is ${revert_url}, awaiting approval. Failed run: $RUN_URL"
fi
