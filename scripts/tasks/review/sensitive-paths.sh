#!/usr/bin/env bash
#
# task review:sensitive-paths: what a pull request asks a person to look at.
#
# Three questions, each answered by a program of the estate's own with a test
# for every branch, and none decided here:
#
#   1. Is a change the procurement App made within its standing order
#      (superintendent enforce-standing-order)? Judged here so a person
#      reading the pull request sees the verdict; expedite.yml judges it again
#      against the exact commit it merges, and that is the one that binds.
#   2. Which sensitive paths did it touch (.github/scripts/sensitive-paths.sh),
#      and has somebody other than its author acknowledged exactly that part
#      of the diff (attestation)? The digest covers only the sensitive files,
#      so a push that reformats something unrelated does not invalidate a
#      review somebody already did, and a push that changes one of them does.
#   3. Which keys did it hand to something that did not hold them before
#      (security challenge-keys), and is each one meant? Asked under its own
#      topic, so the two conversations stay two. Narrowing lists nothing; it
#      asks, and the answer is a person's.
#
# Always from where the branch left main, and not from main's tip: three
# dots. Two counted everything main gained since as the pull request's own
# (#693).
#
# Reads BASE and HEAD (the pull request's commits), PR, PR_AUTHOR,
# PROCUREMENT_BOT_LOGIN, REPO and GITHUB_TOKEN, which may write to the pull
# request's conversations.
set -euo pipefail
: "${BASE:?}" "${HEAD:?}" "${PR:?}" "${REPO:?}"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

# `go run -C <dir> .`: there is no module at the root, so a ./scripts/...
# path has no main module to resolve against.
go run -C scripts/superintendent . enforce-standing-order -base "$BASE" -head "$HEAD"

# value KEY FILE: what a key=value (or key<<END heredoc) output says.
value() {
	awk -v key="$1" '
		$0 ~ "^" key "<<" { end = substr($0, length(key) + 3); inside = 1; next }
		inside && $0 == end { exit }
		inside { print; next }
		index($0, key "=") == 1 { print substr($0, length(key) + 2); exit }
	' "$2"
}

git diff --name-only "$BASE...$HEAD" | .github/scripts/sensitive-paths.sh >"$scratch/sensor"
if [ "$(value tripped "$scratch/sensor")" = true ]; then
	mapfile -t paths < <(value files "$scratch/sensor")
	digest="$(git diff "$BASE...$HEAD" -- "${paths[@]}" | sha256sum | cut -c1-12)"
	value report "$scratch/sensor" >"$scratch/sensitive-report.md"
	go run -C scripts/attestation . \
		-repo "$REPO" \
		-pr "$PR" \
		-digest "$digest" \
		-anchor "${paths[0]}" \
		-head "$HEAD" \
		-report "$scratch/sensitive-report.md"
fi

go run -C scripts/security . challenge-keys -base "$BASE" -head "$HEAD" >"$scratch/keys"
if [ "$(value asked "$scratch/keys")" = true ]; then
	value report "$scratch/keys" >"$scratch/keys-report.md"
	go run -C scripts/attestation . \
		-topic keys \
		-repo "$REPO" \
		-pr "$PR" \
		-digest "$(value digest "$scratch/keys")" \
		-anchor "$(value anchor "$scratch/keys")" \
		-head "$HEAD" \
		-report "$scratch/keys-report.md"
fi
