#!/usr/bin/env bash
#
# task sign: sign what this run published (epoch 16, piece 13; #286).
#
# Reads published/, where each task that publishes writes what it pushed,
# one a line: <name>@<digest>, as the registry answered its own push, and
# what it was made from, a fingerprint of its inputs or the commit, and for
# an image, latest, or for a site's record, the site. Signs each by its digest, with what it was made from under
# the signature, and checks the signature the way whatever uses it will. Only
# then is it the newest under that tag: whoever asks for an image's latest or
# a site's record is given one main signed, however long a run takes between
# the push and here.
#
# For a job of its own, which builds nothing and is handed only digests:
# whoever can sign is what the signature is worth. It holds no key. GitHub
# says which workflow and branch the run is, and the signature carries that,
# so it is good for nothing unless the run is main's.
#
# Reads GH_TOKEN, which needs packages: write; the job needs id-token: write.
set -euo pipefail
: "${GH_TOKEN:?the signature is kept in the registry, which is written with GH_TOKEN}" "${GITHUB_REPOSITORY:?}"
if [ -z "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" ]; then
	echo "::error::nothing here says which workflow this is, so there is nothing to sign with: task sign runs in a job with id-token: write" >&2
	exit 1
fi
shopt -s nullglob
files=(published/*)
if [ "${#files[@]}" -eq 0 ]; then
	echo "this run published nothing, so there is nothing to sign"
	exit 0
fi
# Every line, before the first is signed.
mapfile -t lines < <(cat "${files[@]}")
for line in "${lines[@]}"; do
	if [[ ! $line =~ ^ghcr\.io/([a-z0-9._/-]+)@sha256:[0-9a-f]{64}" "(fp-[0-9a-f]{16}|[0-9a-f]{40})(" "([a-z0-9][a-z0-9-]*))?$ ]] || [[ ${BASH_REMATCH[1]} != "${GITHUB_REPOSITORY,,}"-* ]] ||
		[[ ${BASH_REMATCH[4]:-latest} != latest && ${BASH_REMATCH[1]} != "${GITHUB_REPOSITORY,,}-as-built" ]]; then
		echo "::error::'${line}' is not one of this repository's packages by its digest and what it was made from, so it is not signed" >&2
		exit 1
	fi
done
for tool in cosign oras; do
	command -v "$tool" >/dev/null || {
		bash scripts/take-delivery.sh "$tool" >&2
		export PATH="${HOME}/.local/bin:${PATH}"
	}
done
cosign login ghcr.io -u "${GITHUB_ACTOR:-x-access-token}" --password-stdin <<<"$GH_TOKEN"
# The workflow file, out of owner/name/.github/workflows/<file>@<ref>.
signer="${GITHUB_WORKFLOW_REF%%@*}"
for line in "${lines[@]}"; do
	read -r subject made_from newest <<<"$line"
	cosign sign --yes --annotations "made-from=${made_from}" "$subject"
	SUBJECT="$subject" MADE_FROM="$made_from" SIGNER="${signer##*/}" bash scripts/tasks/signature/verify.sh >/dev/null
	[ -z "$newest" ] || oras tag "$subject" "$newest"
	echo "signed ${subject}"
	echo "- signed \`${subject}\`" >>"${GITHUB_STEP_SUMMARY:-/dev/null}"
done
