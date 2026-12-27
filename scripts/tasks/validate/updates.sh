#!/usr/bin/env bash
#
# task validate:updates: Renovate can move every version in this repository,
# and each is locked to a fingerprint where its format has one (#1098).
#
# Renovate reads the checkout twice, with no network and no token: once with
# nothing held back, which finds every version there is, and once as
# .github/renovate.json has it. A version in the first and not in the second
# is one that falls behind with nothing said. There is no list of versions to
# let off: one that cannot be moved yet is a check that fails.
#
# What Renovate cannot see at all is found by its fingerprint, in every file
# git tracks but these: a lock, which the tool that wrote it moves; a file a
# program renders, as .gitattributes marks it, held to its source by the
# guard on that program; the documents; and made-up ones in tests. This
# estate's own releases are moved by what builds them (epoch 06), and the
# runners' image runs by `latest`, which main signs (epoch 18).
#
# And each has somewhere its vulnerabilities are announced, or it is one to
# replace: before every run Renovate is told which have a fix.
set -euo pipefail

# The one version of Renovate there is, so what is read here is what a run
# reads.
image="$(sed -n 's/^image="\(.*\)"$/\1/p' scripts/tasks/update/versions.sh)"
[[ $image == *@sha256:* ]] || {
	echo "::error::scripts/tasks/update/versions.sh names no image of Renovate's by its digest"
	exit 1
}

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
# The image has a user of its own, which is not the one running this.
chmod 0755 "$work"
# shellcheck source=scripts/tasks/update/read.sh
source scripts/tasks/update/read.sh
echo "Pulling Renovate, ${image%%@*}"
docker pull --quiet "$image" >/dev/null
# Renovate says that GitHub refused a commit in its debug log alone, so a run
# looks for those words. In other words it would be missed, and the run green.
refusal="$(sed -n 's/^refusal="\(.*\)"$/\1/p' scripts/tasks/update/versions.sh)"
if [ -z "$refusal" ] || ! docker run --rm --network none --entrypoint grep "$image" \
	-rqF --include=*.js -- "$refusal" /usr/local/renovate/dist/modules/platform/github; then
	echo "::error title=A refused commit would be missed::This Renovate does not say \"${refusal}\" when GitHub refuses its commit. Find what it says now in lib/modules/platform/github/index.ts (pushFiles), and put that in scripts/tasks/update/versions.sh as refusal."
	exit 1
fi
reads_everything everything &
first=$!
reads moved
wait "$first"

git ls-files -z | git check-attr -z --stdin linguist-vendored linguist-generated |
	jq -Rrs 'split("\u0000")[:-1] | [_nwise(3)] | map(select(.[2] == "set") | .[0]) | unique | .[]' >"$work/rendered"
git grep -nIiE "sha(256)?[\"']?[:= ]+[\"']?(sha256:)?[0-9a-f]{64}" -- . ':!docs' ':!tests/mutations' ':!scripts/**/*_test.go' \
	':!*.lock' ':!*.lock.hcl' ':!pnpm-lock.yaml' ':!management/versions.json' |
	awk -F: 'NR == FNR { rendered[$0]; next } !($1 in rendered)' "$work/rendered" - >"$work/fingerprints"

go run -C scripts/security . guard-updates \
	-everything "$work/everything/report.json" -moved "$work/moved/report.json" -fingerprints "$work/fingerprints"
