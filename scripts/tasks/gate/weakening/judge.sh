#!/usr/bin/env bash
#
# What a change weakens, judged by main's rule (#1067).
#
# Reads every file the change touches as it was before and as it is after,
# each by the standard tool that reads its kind, and hands the lot to
# policy/conftest/rules/weakening as one document:
#
#   - a Go test file: Semgrep, with the reader beside this script
#     (go-tests.yml) - each test by name, and its assertions;
#   - a rule (.rego): OPA's parser - its package, and its rules by name;
#   - OpenTofu (.tf, .tftest.hcl), YAML, TOML, JSON and scripts/versions.env:
#     Conftest's parsers, and uv.lock, which is TOML.
#
# The same document says which versions the change moves, so the rule that a
# site takes none that nothing has run is judged from it as well
# (policy/conftest/rules/site_updates_are_run, #1409), and the rule that a
# major version does not arrive unseen in a lock
# (policy/conftest/rules/majors_are_named, #1439).
#
# Everything else is handed over unparsed. Which files are which kind, and
# what counts as a weakening, is the rule's to say and nobody else's.
#
# BEFORE is where the change left main (three dots: main's later work is not
# the change's). A change that only reverts one commit is read from before
# that commit, so returning to what was approved weakens nothing.
#
# With ASK it judges nothing and prints a JSON list, by the same rule from the
# same reading. ASK=updates is the charts the change moves that a mock-up of a
# site can try (task gate:updates-to-try). ASK=refused is each update the rule
# refuses, by what Renovate moves it as (task update:trials, #1446).
#
# RULES_FROM is the commit whose rule and reader judge: main's, so a change
# cannot loosen the judge that reads it. task gate:weakening sets it.
#
# Reads BASE and HEAD (the change's two commits) and RULES_FROM. Needs git,
# jq, semgrep, opa and conftest; runs nothing of the change's.
set -euo pipefail
: "${BASE:?}" "${HEAD:?}" "${RULES_FROM:?}"
case "${ASK:-}" in
"") asked="" ;;
updates) asked=to_try ;;
refused) asked=refused ;;
*)
	echo "ASK is updates, refused or nothing, and not '$ASK'" >&2
	exit 1
	;;
esac
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

if ! fork="$(git merge-base "$BASE" "$HEAD")"; then
	echo "no commit is behind both $BASE and $HEAD here, so where the change left main cannot be read: is the checkout shallow? (#1145)" >&2
	exit 1
fi

# A revert, by what git revert writes: every commit of the change says it
# reverts a commit, and all of them the same one.
before="$fork"
mapfile -t commits < <(git rev-list --no-merges "$fork..$HEAD")
says_reverts() {
	git log -1 --format=%B "$1" | sed -n 's/^This reverts commit \([0-9a-f]\{7,40\}\)\.$/\1/p' | head -n 1
}
reverted=""
for commit in "${commits[@]}"; do
	named="$(says_reverts "$commit")"
	full="$(git rev-parse --verify --quiet "${named:-none}^{commit}" || true)"
	if [ -z "$full" ] || { [ -n "$reverted" ] && [ "$full" != "$reverted" ]; }; then
		reverted=""
		break
	fi
	reverted="$full"
done
if [ -n "$reverted" ]; then
	before="$reverted^"
	echo "a revert of $reverted: read against the commit before it" >&2
fi

# The judge, as RULES_FROM has it.
mkdir -p "$scratch/judge"
git archive "$RULES_FROM" policy/conftest scripts/tasks/gate/weakening | tar -x -C "$scratch/judge"

# side REV PATH DIR: the file as REV has it, under DIR, or nothing.
side() {
	if git cat-file -e "$1:$2" 2>/dev/null; then
		mkdir -p "$3/$(dirname "$2")"
		git show "$1:$2" >"$3/$2"
	fi
}

# Each file the change touches, with what git says happened to it. A rename
# is its old path going (R) and its new one arriving (A): a guard moved has
# not gone, and the rule nets the two.
: >"$scratch/files.tsv"
while IFS=$'\t' read -r status from to; do
	case "$status" in
	R*)
		printf 'R\t%s\n' "$from" >>"$scratch/files.tsv"
		printf 'A\t%s\n' "$to" >>"$scratch/files.tsv"
		;;
	*) printf '%s\t%s\n' "${status:0:1}" "$from" >>"$scratch/files.tsv" ;;
	esac
done < <(git diff --name-status -M "$fork" "$HEAD")

while IFS=$'\t' read -r status path; do
	side "$before" "$path" "$scratch/before"
	if [ "$status" != R ]; then
		side "$HEAD" "$path" "$scratch/after"
	fi
done <"$scratch/files.tsv"

# Go tests, a side at a time, by the reader as the judge has it. Semgrep
# leaves out tests/ and *_test.go by default; here they are the point.
go_tests() {
	if [ ! -d "$1" ]; then
		echo '{}'
		return
	fi
	(cd "$1" && semgrep scan --config "$scratch/judge/scripts/tasks/gate/weakening/go-tests.yml" \
		--json --quiet --metrics=off --disable-version-check --no-git-ignore \
		--x-ignore-semgrepignore-files --include='*_test.go' . 2>"$scratch/semgrep.log") |
		jq '[.results[] | {path: (.path | ltrimstr("./")), rule: (.check_id | split(".") | last), name: .extra.message}]
			| group_by(.path)
			| map({key: .[0].path, value: {tests: (
				(map(select(.rule == "test")) | map({key: .name, value: 0}) | from_entries)
				+ (map(select(.rule == "assertion")) | group_by(.name) | map({key: .[0].name, value: length}) | from_entries)
			)}})
			| from_entries'
}
go_tests "$scratch/before" >"$scratch/go-before.json"
go_tests "$scratch/after" >"$scratch/go-after.json"

# parse WHICH PATH: one side of one file, as JSON, or null.
# --combine is said here and not left to conftest.toml: that one is the
# change's own, and without it every file parses to a shape read as nothing.
parse() {
	local file="$scratch/$1/$2"
	if [ ! -f "$file" ]; then
		echo null
		return
	fi
	case "$2" in
	*_test.go) jq --arg p "$2" '.[$p] // {tests: {}}' "$scratch/go-$1.json" ;;
	*.rego)
		opa parse --v1-compatible --format json "$file" 2>/dev/null |
			jq '{package: (.package.path | map(.value) | .[1:] | join(".")),
				rules: ([.rules[].head | (.name // .ref[0].value)] | group_by(.) | map({key: .[0], value: length}) | from_entries)}' ||
			echo null
		;;
	*.tf | *.hcl) conftest parse --combine --parser hcl2 "$file" 2>/dev/null | jq '.[0].contents' || echo null ;;
	# What a site is given: every object in the file, and not the first alone,
	# which for a chart is the namespace it goes in.
	clusters/*.yaml | clusters/*.yml | infrastructure/*.yaml | infrastructure/*.yml | modules/*.yaml | modules/*.yml)
		conftest parse --combine "$file" 2>/dev/null | jq '[.[].contents]' || echo null
		;;
	scripts/versions.env) conftest parse --combine --parser dotenv "$file" 2>/dev/null | jq '.[0].contents' || echo null ;;
	uv.lock | */uv.lock) conftest parse --combine --parser toml "$file" 2>/dev/null | jq '.[0].contents' || echo null ;;
	*.yaml | *.yml | *.toml | *.json) conftest parse --combine "$file" 2>/dev/null | jq '.[0].contents' || echo null ;;
	*) echo null ;;
	esac
}

# How many lines each file gains. A file that gains none only loses, and a
# change whose every other file only loses is a retirement: a guard going with
# what it guarded (#1135). Read with renames split, so a file moved gains its
# whole self at its new path; a binary file is read as gaining. A file this
# does not find is handed over gaining nothing known, which the rule reads
# as gaining.
git diff --numstat --no-renames "$fork" "$HEAD" |
	jq -R 'split("\t") | {key: .[2], value: (if .[0] == "-" then 1 else (.[0] | tonumber) end)}' |
	jq -s 'from_entries' >"$scratch/added.json"

# Each side through a file: a parsed schema is more than an argument holds.
while IFS=$'\t' read -r status path; do
	parse before "$path" >"$scratch/side-before.json"
	parse after "$path" >"$scratch/side-after.json"
	jq -n --arg path "$path" --arg status "$status" \
		--slurpfile before "$scratch/side-before.json" --slurpfile after "$scratch/side-after.json" \
		--slurpfile added "$scratch/added.json" \
		'{path: $path, status: $status, before: $before[0], after: $after[0], added: $added[0][$path]}'
done <"$scratch/files.tsv" | jq -s . >"$scratch/files.json"

# Why each proof removed is removed, as the change's commits say it.
git log --format='%(trailers:key=Removes-proof,valueonly,separator=%x0A)' "$fork..$HEAD" |
	sed -n 's/^\([^:[:space:]]*\):[[:space:]]*\(.*[^[:space:]]\)[[:space:]]*$/\1\t\2/p' |
	jq -R 'split("\t") | {key: .[0], value: .[1]}' | jq -s 'from_entries' >"$scratch/reasons.json"

# The charts something says how to tell they work, as RULES_FROM has it.
git ls-tree --name-only "$RULES_FROM" scripts/tasks/mock-up/works/ |
	jq -R 'split("/") | last | rtrimstr(".sh")' | jq -s . >"$scratch/tried.json"

jq -n --slurpfile files "$scratch/files.json" --slurpfile reasons "$scratch/reasons.json" --slurpfile tried "$scratch/tried.json" \
	'{weakening: {files: $files[0], proof_reasons: $reasons[0], tried: $tried[0]}}' >"$scratch/change.json"

if [ -n "$asked" ]; then
	jq '[{path: "change.json", contents: .}]' "$scratch/change.json" >"$scratch/asked.json"
	opa eval --v1-compatible --format raw --data "$scratch/judge/policy/conftest/lib/lib.rego" \
		--data "$scratch/judge/policy/conftest/rules/site_updates_are_run/site_updates_are_run.rego" \
		--input "$scratch/asked.json" "data.rules.site_updates_are_run.$asked"
	exit 0
fi

echo "read $(jq length "$scratch/files.json") file(s), from ${before} to ${HEAD}, judged by ${RULES_FROM}"
conftest test --no-color --combine --namespace rules.weakening --namespace rules.site_updates_are_run --namespace rules.majors_are_named \
	--policy "$scratch/judge/policy/conftest" "$scratch/change.json"
