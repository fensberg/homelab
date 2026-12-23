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
# estate's own images and releases are moved by what builds them (epoch 06).
#
# Reads GITHUB_REPOSITORY, or origin's address where there is none.
set -euo pipefail

# The one version of Renovate there is, so what is read here is what a run
# reads.
image="$(sed -n 's/^image="\(.*\)"$/\1/p' scripts/tasks/update/versions.sh)"
[[ $image == *@sha256:* ]] || {
	echo "::error::scripts/tasks/update/versions.sh names no image of Renovate's by its digest"
	exit 1
}
repository="${GITHUB_REPOSITORY:-$(git remote get-url origin | sed -E 's#(\.git)?$##; s#^.*[:/]([^/]+/[^/]+)$#\1#')}"
owner="${repository%%/*}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir "$work/everything" "$work/moved"
# The image has a user of its own, which is not the one running this.
chmod 0755 "$work"
chmod 0777 "$work/everything" "$work/moved"

reads() {
	local into="$1"
	shift
	docker run --rm --network none \
		--env RENOVATE_REPORT_TYPE=file \
		--env RENOVATE_REPORT_PATH=/out/report.json \
		--env LOG_LEVEL=error \
		"$@" \
		--volume "$PWD:/repository:ro" \
		--volume "$work/$into:/out" \
		--workdir /repository \
		"$image" renovate --platform=local --dry-run=extract
}

echo "Pulling Renovate, ${image%%@*}"
docker pull --quiet "$image" >/dev/null
# Every kind of file, every path, and no rule. pre-commit's is the one kind
# that is off unless it is asked for.
reads everything --env RENOVATE_FORCE='{"enabledManagers":[],"includePaths":[],"ignorePaths":[],"packageRules":[],"pre-commit":{"enabled":true,"managerFilePatterns":["**/.pre-commit-config.yaml"]}}' &
first=$!
reads moved
wait "$first"

git ls-files -z | git check-attr -z --stdin linguist-vendored linguist-generated |
	jq -Rrs 'split("\u0000")[:-1] | [_nwise(3)] | map(select(.[2] == "set") | .[0]) | unique | .[]' >"$work/rendered"
git grep -nIiE "sha(256)?[\"']?[:= ]+[\"']?(sha256:)?[0-9a-f]{64}" -- . ':!docs' ':!tests/mutations' ':!scripts/**/*_test.go' \
	':!*.lock' ':!*.lock.hcl' ':!pnpm-lock.yaml' ':!management/versions.json' |
	awk -F: 'NR == FNR { rendered[$0]; next } !($1 in rendered)' "$work/rendered" - |
	grep -vF "ghcr.io/${owner}/" >"$work/fingerprints"

go run -C scripts/security . guard-updates \
	-everything "$work/everything/report.json" -moved "$work/moved/report.json" -fingerprints "$work/fingerprints" \
	-built "ghcr.io/${owner}/"
