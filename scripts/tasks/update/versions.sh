#!/usr/bin/env bash
#
# task update:versions: Renovate looks at what .github/renovate.json names,
# and opens or adds to the pull request that moves it to a newer version.
#
# Reads RENOVATE_TOKEN, a token of Renovate's own App, GITHUB_REPOSITORY, and
# what set-aside.sh, beside this, reads. GITHUB_TOKEN is what the publishers'
# advisories on GitHub are asked with. It only reads, but for the issues that
# say what is held back, and Renovate is not handed it.
#
# Fails when Renovate had any problem at all. It says one in its log and
# carries on, and a version nobody could look up is one that stops moving
# with nothing said. A lock pnpm will not write because a package is younger
# than the week we hold every version back is no problem but the wait itself,
# so it is said, unless the package is one main's lock holds already. After
# the week the next run makes the lock again; a pull request already open
# without its lock is built again by the next run (rebuild.sh). A fix for a
# vulnerability in what the lock holds waits a day and not the week. Release
# notes that could not be read are missing from a pull request and hold
# nothing up, so that is said as well.
set -euo pipefail
: "${RENOVATE_TOKEN:?}" "${GITHUB_REPOSITORY:?}"

# From the project's own registry (scripts/approved-suppliers.yml). The full
# image, because ordering the tools' lock starts a Python.
image="ghcr.io/renovatebot/renovate:45.51.4-full@sha256:f6e4e7b4726fa6bcd4ee38abd9f942bd72761eb79f690639c043d7385e3d8417"

work="$(mktemp -d)"
# What Renovate keeps between its two runs belongs to its image's user, and
# part of it is read-only, so the image takes it away again. rm could not, and
# failed a run that had no problem (2026-12-29).
clear_away() {
	[ -z "$(ls -A "$work/cache" 2>/dev/null)" ] ||
		docker run --rm --network none --user root --entrypoint find --volume "$work/cache:/cache" "$image" /cache -mindepth 1 -delete
	rm -rf "$work"
}
trap clear_away EXIT
mkdir "$work/bin" "$work/cache"
chmod 0755 "$work" "$work/bin"
# Renovate's user in its image is not the one running this.
chmod 0777 "$work/cache"

# Built here, from this checkout, and mounted read-only: a branch Renovate is
# working on cannot change the one program it may run. Static, because it runs
# in an image this did not build it for.
#
# The checkout is mounted too, read-only and where it is here: the program
# reads YAML through scripts/drafter, which it runs from the source it was
# built beside. With only the program there, every order failed (2026-12-23).
CGO_ENABLED=0 go build -C scripts/procurement -o "$work/bin/procurement" .

# The week is for what is new. pnpm holds the whole lock to it, so what main
# holds already, such as a fix merged the day it came out, had every other
# update refused, and moved back when the lock was made again (#1317). So the
# pnpm Renovate runs is told each version main's lock holds, and no other: read
# in every run, and kept nowhere. As flags, because Renovate gives it flags of
# its own, and pnpm then reads no setting that says the same.
held="$(go run -C scripts/drafter . draw -root "$PWD" pnpm-lock.yaml |
	jq -c '[.["pnpm-lock.yaml"][] | .packages // {} | keys[]]')"
if [ "$(jq length <<<"$held")" -eq 0 ]; then
	echo "::error::pnpm-lock.yaml holds no package, so it was not read as it is written now."
	exit 1
fi
# And each version that mends a flaw announced in one of them (#1233): a
# package only the lock names is moved by making it again, which would wait.
# Not looked up is a failure at the end, and holds up nothing meanwhile.
unasked=0
mends="$(go run -C scripts/procurement . locked-fixes -held "$held")" || unasked=1
held="$(jq -cs add <<<"${held}${mends:-[]}")"
# Found before the image's own pnpm, which it runs: the image looks for a
# program in this directory first.
{
	cat <<'PNPM'
#!/bin/bash
PATH="${PATH//"$(dirname "$0")":/}"
exec pnpm "$@" \
PNPM
	jq -j '.[] | " " + ("--config.minimum-release-age-exclude=\(.)" | @sh)' <<<"$held"
	echo
} >"$work/bin/pnpm"
chmod 0755 "$work/bin/pnpm"

# The same for uv, which locks what the Python tools bring (#1034). It takes a
# day and no version, so each package main holds that is under a week old is
# let past to the day it came out, and one that mends a flaw to its own. The
# uv is ours, by its hash: which one the image holds is not ours to say.
bash scripts/take-delivery.sh uv
cp "$HOME/.local/bin/uv" "$work/bin/uv"
past="$(go run -C scripts/procurement . python-let-past)" || unasked=1
[ -n "$past" ] || {
	echo "::error::scripts/python/uv.lock was not read, so uv would move back what it holds."
	exit 1
}
{
	cat <<'UV'
#!/bin/bash
[ "${1:-}" = lock ] || exec /procurement/uv "$@"
exec /procurement/uv "$@" \
UV
	jq -j '.[] | " --exclude-newer-package " + @sh' <<<"$past"
	echo
} >"$work/bin/uv-told"
chmod 0755 "$work/bin/uv" "$work/bin/uv-told"

# Handed in as rules and never as RENOVATE_FORCE: a list of rules there takes
# the place of every rule in .github/renovate.json, and what those hold back
# is proposed (tried on 2026-12-23).
aside="$(bash "$(dirname "$0")/set-aside.sh")"

# The fix of every vulnerability announced in a version here, which does not
# wait out the week. Before those, which versions are left out and which tool
# goes back to an older one (#1299). A place that could not be asked fails this
# run at its end, and holds up nothing meanwhile. After the rest, so that these
# win.
# shellcheck source=scripts/tasks/update/read.sh
source "$(dirname "$0")/read.sh"
reads_everything everything
needs="$(reads_a_need)" || {
	echo "::error::Which needs Renovate reads was not found in its code. task validate:updates says where to look."
	exit 1
}
fixes="$(go run -C scripts/procurement . vulnerabilities \
	-versions "$work/everything/report.json" -built "ghcr.io/${GITHUB_REPOSITORY%%/*}/" -reads "$needs" -held "$work/held.json")" || unasked=$?
[ -n "$fixes" ] || {
	echo "::error::No vulnerability was looked up, so no fix would be proposed."
	exit 1
}
# A lock made again names no version, so it has no date, and Renovate says of
# its pull request that it waits, for ever. pnpm holds each package in it to
# the week, and Renovate goes by that once it knows which pnpm runs: the
# image's own, so the image is asked. A pnpm that does not hold to it is known
# to Renovate, and still waits.
pnpm="$(docker run --rm --network none "$image" pnpm --version)" || pnpm=""
if ! [[ $pnpm =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	echo "::error::Renovate's image did not say which pnpm it has, so whether that holds a lock to the week is unknown."
	exit 1
fi
locks="$(jq -cn --arg pnpm "$pnpm" '[{description: "The pnpm that makes the lock again",
	matchManagers: ["npm"], matchUpdateTypes: ["lockFileMaintenance"], constraints: {pnpm: $pnpm}}]')"
RENOVATE_PACKAGE_RULES="$(jq -cs add <<<"${locks}${aside}${fixes}")"
export RENOVATE_PACKAGE_RULES
echo "On top of its settings: ${RENOVATE_PACKAGE_RULES}"

# A pull request left without its lock. What could not be asked fails this run
# at its end, and holds up nothing meanwhile.
unbuilt=0
bash "$(dirname "$0")/rebuild.sh" || unbuilt=1

# What went wrong, in the words of whoever said so. Renovate puts its whole
# configuration beside some errors, and that hid the cause: 36 of them were
# 139,000 lines and read as nothing but settings (2026-12-26).
cause="$(
	cat <<'JQ'
def cause: [((.artifactErrors // []) + (.errors // []))[] | objects | .stderr // .message // empty]
	+ [(.warnings // [])[] | strings] + [.err // empty | .. | objects | .message? | strings]
	| map(gsub("\\s+"; " ")) | unique | join("; ") | .[0:500];
def told: "\(.msg)\(if .branch then " (\(.branch))" else "" end)"
	+ (cause as $why | if $why != "" then ": \($why)" else "" end);
JQ
)"

# The token is named and not written, so it is in no command line. Nothing
# else of this environment is handed in: not the means to ask GitHub for
# another token above all. One line is shown for each thing it says, and all of
# it is in its log.
#
# proposes INTO [DOCKER ARGS...]: leaves $work/INTO/report.json, and its log.
# What one looked up is there for the next.
proposes() {
	local into="$1"
	shift
	mkdir "$work/$into"
	# The image has a user of its own, which is not the one running this.
	chmod 0777 "$work/$into"
	docker run --rm \
		--env RENOVATE_TOKEN \
		--env RENOVATE_PACKAGE_RULES \
		--env RENOVATE_PLATFORM=github \
		--env RENOVATE_REPOSITORIES="$GITHUB_REPOSITORY" \
		--env RENOVATE_ONBOARDING=false \
		--env RENOVATE_REQUIRE_CONFIG=required \
		--env RENOVATE_BINARY_SOURCE=global \
		--env RENOVATE_ALLOWED_COMMANDS='["^/procurement/procurement order$","^/procurement/procurement render-image-digests infrastructure/[a-z0-9/-]+[.]yaml$"]' \
		--env RENOVATE_REPORT_TYPE=file \
		--env RENOVATE_REPORT_PATH=/out/report.json \
		--env LOG_FILE=/out/log.json \
		--env LOG_FORMAT=json \
		--volume "$work/bin:/procurement:ro" \
		--volume "$work/bin/pnpm:/home/ubuntu/bin/pnpm:ro" \
		--volume "$work/bin/uv-told:/home/ubuntu/bin/uv:ro" \
		--volume "$PWD:$PWD:ro" \
		--env RENOVATE_CACHE_DIR=/cache \
		--volume "$work/cache:/cache" \
		--volume "$work/$into:/out" \
		"$@" "$image" | jq --unbuffered -rR "$cause"' . as $line | (fromjson? | objects | "\(.time // "" | .[11:19]) \(told)") // $line' || return "${PIPESTATUS[0]}"
}
# Decided first, with nothing written: which update goes in which pull request.
# One that holds an update it is not meant to is then built from main, and not
# from what is on its branch, so what left it cannot stay in it (#1398). Without
# knowing that, nothing is written at all.
proposes decided --env RENOVATE_DRY_RUN=lookup || true
if [ ! -s "$work/decided/report.json" ]; then
	echo "::error::Renovate wrote no report of what it would propose, so nothing was written."
	exit 1
fi
afresh="$(bash "$(dirname "$0")/left-behind.sh" "$work/decided/report.json")" || {
	echo "::error::What the open pull requests hold could not be asked, so nothing was written."
	exit 1
}
status=0
proposes out --env RENOVATE_CHECKED_BRANCHES="$afresh" || status=$?
report="$work/out/report.json"

# And looked at once more as it was written, which nothing should come of.
unparted=0
if [ -s "$report" ]; then
	still="$(bash "$(dirname "$0")/left-behind.sh" "$report")" && [ "$still" = '[]' ] || unparted=1
fi

# What each pull request was to be labelled, whatever else went wrong. A
# failure here is one at the end too.
unlabelled=0
bash "$(dirname "$0")/labels.sh" || unlabelled=1

if [ ! -s "$report" ]; then
	echo "::error::Renovate exited $status and wrote no report, so nothing says what it looked at."
	exit 1
fi
# A version it looked for and did not find is a problem too, and Renovate keeps
# those beside the version instead (2026-12-24: an image nobody could look up,
# in a report that said nothing was wrong).
# Said only of a problem every part of which is the wait: a lock that failed
# for anything else besides is still a failure, and so is one refused for what
# main holds, which pnpm was then not told.
waits="def held: ${held};
$(
	cat <<'JQ'
def waits: ((.artifactErrors // []) + (.errors // [])) | length > 0 and all(.[]; .stderr // ""
	| contains("Error: ERR_PNPM_NO_MATURE_MATCHING_VERSION")
	and (. as $said | any(held[]; . as $one | $said | contains(" \($one) was published")) | not));
JQ
)"
jq -r "$waits"' [.problems[]?, .repositories[]?.problems[]?] | .[] | select(waits)
	| "::notice title=Waiting out the week::\(.branch): \((.artifactErrors // []) + (.errors // []) | map(.stderr | split("\n")[0]) | join("; "))"' "$report"
# Renovate's own words for release notes it could not read, in the pinned image
# (lib/workers/repository/update/pr/changelog/index.ts).
count='group_by(.) | .[] | "\(.[0])\(if length > 1 then " (\(length) times)" else "" end)"'
notes='def notes: .msg == "getChangeLogJSON error";'
# And its words for a lock made again, which has no date (.github/renovate.json;
# lib/workers/repository/update/branch/status-checks.ts). Of a lock alone: any
# other update let by without its date is a problem.
undated='def undated: (.msg // "" | contains("minimumReleaseAgeBehaviour=timestamp-optional, proceeding"))
	and (.branch // "" | startswith("renovate/lock-file-maintenance"));'
jq -r "$cause$notes"' [.problems[]?, .repositories[]?.problems[]? | select(notes) | "::notice title=Release notes missing::\(told)"] | '"$count" "$report"
problems="$(jq -r "$cause$notes$undated$waits"' [.problems[]?, .repositories[]?.problems[]? | select((waits or notes or undated) | not) | told] | '"$count" "$report")"
unfound="$(jq -r '.repositories[]?.packageFiles[]?[]? | .packageFile as $file | .deps[]? | .depName as $name | .warnings[]? | "\($file): \($name): \(.message)"' "$report" | sort -u)"
problems="${problems}${problems:+${unfound:+$'\n'}}${unfound}"
if [ -n "$problems" ]; then
	while IFS= read -r problem; do
		echo "::error::Renovate: ${problem}"
	done <<<"$problems"
	exit 1
fi
# A commit GitHub would not take is no problem to Renovate: it says so in its
# debug log alone, and its report calls the run done. That is how every update
# to an open pull request was lost on 2026-12-23. The words are the pinned
# image's own (lib/modules/platform/github/index.ts, pushFiles), and
# task validate:updates refuses an image that no longer has them.
refusal="Platform-native commit: unknown error"
if [ ! -s "$work/out/log.json" ]; then
	echo "::error::Renovate wrote no debug log, so nothing says whether GitHub took what it pushed."
	exit 1
fi
unpushed="$(jq -r --arg refusal "$refusal" 'select(.msg == $refusal) | "\(.branchName): \(.err.message // "no reason given" | .[0:300])"' "$work/out/log.json")"
if [ -n "$unpushed" ]; then
	while IFS= read -r branch; do
		echo "::error::GitHub did not take Renovate's commit on ${branch}"
	done <<<"$unpushed"
	exit 1
fi
# What Renovate left out because it needs more than we run, of what is newer
# than ours. It says so in its debug log alone, in the pinned image's own words
# (lib/modules/datasource/common.ts), which task validate:updates looks for.
unfit="due to constraintsFiltering=strict: "
left="$(jq -cn --arg unfit "$unfit" --slurpfile report "$report" '
	def parts: ltrimstr("v") | split(".") | map(tonumber? // 0);
	[$report[0].repositories[]?.packageFiles[]?[]?.deps[]? | {(.packageName // .depName // ""): {at: (.currentVersion // "0"), datasource}}] | add as $ours
	| [inputs | select(.msg | strings | contains($unfit)) | .packageName as $name
		| [.msg | split($unfit)[1] | split(", ")[] | select(test("^v?[0-9.]+$")) | select(parts > ($ours[$name].at // "0" | parts))]
		| select(length > 0) | {name: $name, versions: ., newest: max_by(parts), of: $ours[$name].datasource}] | unique' "$work/out/log.json")"
jq -r 'if length > 0 then "Left out for needing more than we run: \(map("\(.name) \(.versions | join(", "))") | join("; "))"
	else "Of what Renovate reads a need of, nothing newer than ours needs more than we run." end' <<<"$left"
# All that waits for something of ours, by what it waits for, and the one issue
# each of those keeps. Not by a run that could not ask everybody: it would
# close an issue for what it missed. A failure here is one at the end too.
unkept=0
if [ "$unasked" -eq 0 ]; then
	HELD="$(jq -c --argjson left "$left" '
		{pypi: "Python", npm: "Node", go: "Go"} as $called | .ours as $ours
		| .held + [$left[] | {by: $called[.of], what: "\(.name) \(.newest | ltrimstr("v"))"} | select(.by)]
		| (map(select(.by == "")) | map({by, at: "", waits: [.what]}))
			+ (map(select(.by != "")) | group_by(.by) | map({by: .[0].by, at: $ours[.[0].by], waits: (map(.what) | unique)}))' "$work/held.json")" \
		RUN_URL="https://github.com/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID:?}" GH_TOKEN="$GITHUB_TOKEN" \
		bash "$(dirname "$0")/held-back.sh" || unkept=1
fi
# A configuration that matches no file finds nothing out of date, and passes.
read_in="$(jq '[.repositories[]?.packageFiles[]?[]?.deps[]?] | length' "$report")"
if [ "$read_in" -eq 0 ]; then
	echo "::error::Renovate read no dependency at all, so it can propose nothing. Look at .github/renovate.json."
	exit 1
fi
# A fix it was told of and did not propose is one nobody hears of, and so is a
# way back. The version is matched as Renovate itself was told to.
missed="$(jq -r --argjson fixes "$fixes" '[.repositories[]?.packageFiles[]?[]?.deps[]?] as $read | $fixes[]
	| select(.isVulnerabilityAlert or .force.rollbackPrs)
	| .matchDepNames[0] as $name | (.force | .allowedVersions // .extractVersion | ltrimstr("/") | rtrimstr("/")) as $to
	| select(any($read[] | select(.depName == $name) | .updates[]?; (.newVersion // .newValue // "") | test($to)) | not)
	| "\($name): \(.description), and that is not among what it found: \($to)"' "$report")"
if [ -n "$missed" ]; then
	while IFS= read -r one; do
		echo "::error::Renovate did not propose what it was told to for ${one}"
	done <<<"$missed"
	exit 1
fi
[ "$status" -eq 0 ] || exit "$status"
if [ "$unbuilt" -ne 0 ]; then
	echo "::error::Not every pull request could be asked whether its lock was written, as said above, so one may be left without."
	exit 1
fi
if [ "$unkept" -ne 0 ]; then
	echo "::error::Not every issue about what is held back could be kept, as said above, so one may say what is no longer so."
	exit 1
fi
if [ "$unlabelled" -ne 0 ]; then
	echo "::error::Not every pull request could be given the label it was to have, as said above, so a critical one may look like any other."
	exit 1
fi
if [ "$unparted" -ne 0 ]; then
	echo "::error::Not every pull request holds only what it names, as said above, so approving one could let in an update nobody was told of."
	exit 1
fi
if [ "$unasked" -ne 0 ]; then
	echo "::error::Not every place a vulnerability is announced could be asked, as said above, so a fix may be missing."
	exit 1
fi
echo "Renovate read ${read_in} dependencies and had no problem."
