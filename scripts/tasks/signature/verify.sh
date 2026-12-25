#!/usr/bin/env bash
#
# task verify-signature SUBJECT=<image or package> [SIGNER=<workflow file>]:
# refuse what main did not publish (epoch 16, piece 13; #286).
#
# A digest says which bytes, and a tag says whatever was last pushed under
# it: a workflow on any branch can write to this repository's packages. The
# signature names the workflow that published it and the branch it ran on,
# as GitHub said them to the authority that signed, so one made on another
# branch names that branch and is refused here.
#
# Prints the digest it checked, which is what a caller goes on with: asked
# by a tag, the tag may be moved to something else straight after.
#
# Exits 1 for something main did not sign, or that is not there, and 2 when that could not be
# told - the registry or the list of authorities did not answer - which is
# not the same, and is never taken for an answer.
#
# SIGNER is the workflow that publishes it: the fabricator unless given.
set -euo pipefail
: "${SUBJECT:?name what to check: task verify-signature SUBJECT=ghcr.io/<owner>/<name>@sha256:<digest>}"
SIGNER="${SIGNER:-fabricator.yml}"
# What main signed last year it still signed. Whoever knows what the thing is
# to have been made from says so, and an older one under its tag is refused.
made=()
[ -z "${MADE_FROM:-}" ] || made=(--annotations "made-from=${MADE_FROM}")
repository="${GITHUB_REPOSITORY:-$(gh repo view --json nameWithOwner --jq .nameWithOwner)}"

if ! command -v cosign >/dev/null; then
	# As the lock beside this script orders it, wherever it is run from.
	(cd "$(dirname "$0")/../../.." && bash scripts/take-delivery.sh cosign >&2)
	export PATH="${HOME}/.local/bin:${PATH}"
fi

# Against Sigstore's list of authorities as kept here (procurement order
# writes it), so nothing but the registry is asked: a change or a rebuild does
# not wait for Sigstore to be up. A list too old for a new signature refuses
# it, and task sign, which checks each one it makes, is the first to say so.
said="$(mktemp)"
trap 'rm -f "$said"' EXIT
code=0
checked="$(cosign verify "$SUBJECT" \
	--certificate-identity "https://github.com/${repository}/.github/workflows/${SIGNER}@refs/heads/main" \
	--certificate-oidc-issuer https://token.actions.githubusercontent.com \
	--trusted-root "$(dirname "$0")/trusted-root.json" \
	"${made[@]}" --output json 2>"$said")" || code=$?
if [ "$code" -ne 0 ]; then
	# cosign answers 10 for no signature at all. For one by somebody else
	# it answers 1, as it does for anything that went wrong, so that is
	# told by its words.
	if [ "$code" -eq 10 ] || grep -qE '^Error: no matching (attestations|signatures)' "$said"; then
		echo "::notice::${SUBJECT} is not signed by ${SIGNER} on main" >&2
		exit 1
	fi
	# The registry's own word that nothing is under that name.
	if grep -q 'MANIFEST_UNKNOWN' "$said"; then
		echo "::notice::there is no ${SUBJECT}" >&2
		exit 1
	fi
	echo "::error::could not tell whether main signed ${SUBJECT}:" >&2
	cat "$said" >&2
	exit 2
fi
digest="$(jq -r '[.[].critical.image."docker-manifest-digest"] | unique | if length == 1 then .[0] else empty end' <<<"$checked")"
if [[ ! $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
	echo "::error::cosign accepted ${SUBJECT} and did not say which one digest it checked" >&2
	exit 2
fi
echo "$digest"
