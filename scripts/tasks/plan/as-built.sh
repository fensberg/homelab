#!/usr/bin/env bash
#
# task plan:as-built SITE=<site>: plan a change against the site's as-built
# record (#554), not the estate. The record is the state as last converged
# with every real value replaced, published by the converge and the nightly
# from main. So this holds no credential of the estate's and reaches nothing
# of it; it cannot see drift since the record was taken, and the nightly's
# real plan reports that.
#
# Writes plan-comment.md, structure only and never a value, and puts it on
# the run's summary, which is world-readable. A refusal still writes it,
# leading with why, so it is written before this exits with the refusal.
# It is the summary and not a comment because a job a pull request runs
# holds no token that writes (policy/conftest/rules/pull_request_keys).
#
# BASE names the branch to bring the change onto, on a pull request. Unset
# (the merge queue, or a person's own run), the checkout is planned as it is.
set -eo pipefail
: "${SITE:?SITE names the site to plan}"
: "${GH_TOKEN:?GH_TOKEN reads the record}"
REPO="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
REPO_ID="${GITHUB_REPOSITORY_ID:-$(gh repo view --json id --jq .id)}"
api="https://api.github.com/repos/${REPO}"

# A run's checkout is the base as it stood when the run began, and a job can
# wait a long time for a runner. The record is the newest, so planning the
# old base against it reads whatever merged in between as this change
# undoing it: #850's plan destroyed what #849 had just made. After this the
# commit is the change merged into the current main, and the one before it is
# main, which the engineer reads to say what it adds.
if [ -n "${BASE:-}" ]; then
	change="$(git rev-parse HEAD^2)"
	git fetch --no-tags origin "${BASE}"
	git checkout --quiet --detach FETCH_HEAD
	if ! git -c user.name=plan -c user.email=plan@invalid merge --quiet --no-edit "${change}"; then
		echo "::error::this change no longer merges with ${BASE}, so there is nothing to plan" >&2
		exit 1
	fi
fi

# Built from the change as it now stands, merged: they are the pull
# request's own code, which is why this holds nothing that can write.
go build -C scripts/contractor -o ../../toolshed/contractor .
go build -C scripts/engineer -o ../../toolshed/engineer .

# The newest record of this site that main published. Only main: a record
# is what a plan is trusted to compare with, so one a pull request uploaded -
# from its own branch, or a fork's branch that happens to be called main - is
# never taken. Asked with curl: GitHub's command-line client is not in the
# pools' image.
artifact="$(curl -fsSL --proto '=https' -H "Authorization: Bearer ${GH_TOKEN}" -H "Accept: application/vnd.github+json" \
	"${api}/actions/artifacts?name=as-built-${SITE}&per_page=100" | jq -r "
	[.artifacts[]
	  | select(.expired | not)
	  | select(.workflow_run.head_branch == \"main\" and .workflow_run.head_repository_id == ${REPO_ID})]
	| sort_by(.created_at) | last | .id // empty")"
if [ -z "${artifact}" ]; then
	echo "::error::no as-built record of ${SITE} has been published from main yet. The next converge or nightly takes one." >&2
	exit 1
fi
rm -rf as-built-record
mkdir as-built-record
# The download redirects to a signed storage address, and curl drops the
# token on the way: it goes only to GitHub's API.
curl -fsSL --proto '=https' -H "Authorization: Bearer ${GH_TOKEN}" \
	-o as-built-record.zip "${api}/actions/artifacts/${artifact}/zip"
unzip -q as-built-record.zip -d as-built-record
rm -f as-built-record.zip

# The release the site's line names, by its digest, and read after the merge
# above: a change that moves the site is planned with what it moves it to.
# Pulled here because the plan itself fetches nothing (#1055), and with no
# token, which oras needs none of for a public package. It is one zip of the
# repository's files at their own paths (scripts/tasks/package/publish.sh).
digest="$(jq -r --arg site "${SITE}" '.[$site].platform // "" | split("@") | last // ""' management/versions.json)"
if [[ ! ${digest} =~ ^sha256:[0-9a-f]{64}$ ]]; then
	echo "::error::management/versions.json names no release of ${SITE} by its digest, so there is nothing to plan it with" >&2
	exit 1
fi
bash scripts/take-delivery.sh oras >/dev/null
export PATH="${HOME}/.local/bin:${PATH}"
pulled="$(mktemp -d)"
trap 'rm -rf "${pulled}"' EXIT
if ! env -u GH_TOKEN -u GITHUB_TOKEN oras pull --no-tty -o "${pulled}/package" "ghcr.io/${REPO,,}-platform-release@${digest}"; then
	echo "::error::the release ${SITE} is pinned to, ${digest}, could not be pulled" >&2
	exit 1
fi
unzip -q "${pulled}/package/package.zip" -d "${pulled}/release"
plan=0
./toolshed/contractor plan-as-built -site "$SITE" -record as-built-record -release "${pulled}/release" -comment-out plan-comment.md || plan=$?
if [ "${plan}" != "0" ] && [ ! -s plan-comment.md ]; then
	echo "::error::the plan failed before it had anything to report" >&2
	exit "${plan}"
fi

# What the change adds to what the site must hold, against what the site can
# hold: the engineer's, and its answer joins the plan's in the same comment.
# Said on the pull request only when it is refused. A change that fits is the
# ordinary case, and the engineer says nothing of it.
stamp=0
./toolshed/engineer stamp -site "$SITE" -record as-built-record -base 'HEAD^1' >stamp.txt 2>&1 || stamp=$?
cat stamp.txt
if [ "${stamp}" != "0" ]; then
	{
		echo
		echo "### ${SITE} cannot hold this change"
		echo
		echo '```text'
		cat stamp.txt
		echo '```'
	} >>plan-comment.md
fi
rm -f stamp.txt
cat plan-comment.md >>"${GITHUB_STEP_SUMMARY:-/dev/null}"

if [ "${plan}" != "0" ]; then
	echo "::error::the plan refused this change; its reasons lead the plan in this run's summary" >&2
	exit "${plan}"
fi
if [ "${stamp}" != "0" ]; then
	echo "::error::the engineer did not stamp this change; its reasons are in this run's summary and above" >&2
	exit "${stamp}"
fi
