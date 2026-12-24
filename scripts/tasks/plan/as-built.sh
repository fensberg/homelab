#!/usr/bin/env bash
#
# task plan:as-built SITE=<site>: plan a change against the site's as-built
# record (#554), not the estate. The record is the state as last converged
# with every real value replaced, published by the converge from main. So this holds no credential of the estate's and reaches nothing
# of it; it cannot see drift since the record was taken, and the nightly's
# real plan reports that.
#
# Writes plan-comment.md, structure only and never a value, and puts it on
# the run's summary, which is world-readable. A refusal still writes it,
# leading with why, so it is written before this exits with the refusal.
# It is the summary and not a comment because a job a pull request runs
# holds no token that writes (policy/conftest/rules/pull_request_keys).
#
# On a pull request it runs with no network (.github/workflows/offline),
# which brought the change onto the current main and fetched the record and
# the release before it: DELIVERED_RECORD and DELIVERED_RELEASE name where.
# Run by a person they are unset, and it fetches the same two itself. The
# checkout is planned as it is.
set -eo pipefail
: "${SITE:?SITE names the site to plan}"

go build -C scripts/contractor -o ../../toolshed/contractor .
go build -C scripts/engineer -o ../../toolshed/engineer .

# Both are packages anybody may read, so they are pulled with no token. The
# record is tagged by its site (scripts/tasks/record/publish.sh); the release
# is the one the site's line names, by its digest
# (scripts/tasks/package/publish.sh). A workflow on a branch can push either,
# so each is taken only as main signed it, and the record by the digest that
# was checked (#286).
if [ -z "${DELIVERED_RECORD:-}" ] || [ -z "${DELIVERED_RELEASE:-}" ]; then
	digest="$(jq -r --arg site "${SITE}" '.[$site].platform // "" | split("@") | last // ""' management/versions.json)"
	if [[ ! ${digest} =~ ^sha256:[0-9a-f]{64}$ ]]; then
		echo "::error::management/versions.json names no release of ${SITE} by its digest, so there is nothing to plan it with" >&2
		exit 1
	fi
	bash scripts/take-delivery.sh oras >/dev/null
	export PATH="${HOME}/.local/bin:${PATH}"
	repository="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"
	record="$(SUBJECT="ghcr.io/${repository,,}-as-built:${SITE}" SIGNER=deploy-infrastructure.yml bash scripts/tasks/signature/verify.sh)" || {
		echo "::error::main did not sign the as-built record of ${SITE}, or it could not be told, so nothing is planned against it" >&2
		exit 1
	}
	SUBJECT="ghcr.io/${repository,,}-platform-release@${digest}" bash scripts/tasks/signature/verify.sh >/dev/null || {
		echo "::error::main did not sign the release ${SITE} is pinned to, ${digest}, or it could not be told, so nothing is planned with it" >&2
		exit 1
	}
	pulled="$(mktemp -d)"
	trap 'rm -rf "${pulled}"' EXIT
	if ! oras pull --no-tty -o "${pulled}" "ghcr.io/${repository,,}-as-built@${record}"; then
		echo "::error::the as-built record of ${SITE} could not be pulled. A converge from main publishes one." >&2
		exit 1
	fi
	if ! oras pull --no-tty -o "${pulled}" "ghcr.io/${repository,,}-platform-release@${digest}"; then
		echo "::error::the release ${SITE} is pinned to, ${digest}, could not be pulled" >&2
		exit 1
	fi
	DELIVERED_RECORD="${pulled}/record"
	DELIVERED_RELEASE="${pulled}/release"
	mkdir "${DELIVERED_RECORD}"
	tar -C "${DELIVERED_RECORD}" -xf "${pulled}/record.tar"
	unzip -q "${pulled}/package.zip" -d "${DELIVERED_RELEASE}"
fi

plan=0
./toolshed/contractor plan-as-built -site "$SITE" -record "${DELIVERED_RECORD}" -release "${DELIVERED_RELEASE}" -base 'HEAD^1' -comment-out plan-comment.md || plan=$?
if [ "${plan}" != "0" ] && [ ! -s plan-comment.md ]; then
	echo "::error::the plan failed before it had anything to report" >&2
	exit "${plan}"
fi

# What the change adds to what the site must hold, against what the site can
# hold: the engineer's, and its answer joins the plan's in the same comment.
# Said on the pull request only when it is refused. A change that fits is the
# ordinary case, and the engineer says nothing of it.
stamp=0
./toolshed/engineer stamp -site "$SITE" -record "${DELIVERED_RECORD}" -base 'HEAD^1' >stamp.txt 2>&1 || stamp=$?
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
