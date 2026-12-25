#!/usr/bin/env bash
#
# task gate:workflows: scan / workflows (online), zizmor as main has it over
# the change's workflows (#1104, decided 2026-12-18).
#
# zizmor runs twice on a pull request. scan / workflows (offline) is the
# change's own zizmor, the one its lock orders, with no network (task
# scan:workflows). This is main's: the zizmor in the image main's checks run in,
# reading the change's workflows as data, with the job's read-only token and
# a network, for the audits that ask GitHub about the world rather than the
# files: whether a pinned commit is the action's own, and which actions are
# known to be vulnerable. Nothing of the change's runs here.
#
# Then main's zizmor runs again with no network, and what it finds is held
# to what the offline lane said it found (OFFLINE_FINDINGS, zizmor's JSON).
# When the change orders the zizmor that image holds, the two are one program
# reading the same files, so they agree, and a difference means the offline
# lane did not say what its zizmor found: the scan fails. When it orders
# another, the difference is what the new zizmor finds and no longer finds:
# said, and passed, for the review of the pull request moving it.
#
# At a terminal it is zizmor on PATH, with whatever token the shell holds.
set -euo pipefail
main="${MAIN:-main}"

if [ "${GITHUB_ACTIONS:-}" != true ]; then
	exec zizmor .github/workflows
fi
: "${GH_TOKEN:?the online audits ask GitHub, with the token of the job}"

git fetch --no-tags --quiet origin "+refs/heads/$main:refs/remotes/origin/$main"
ours="$(bash scripts/tasks/gate/checks-image.sh "origin/$main")"
docker pull --quiet "$ours" >/dev/null
# Which zizmor each is, as scripts/take-delivery.sh tells one from another: by
# the hash of the lock's lines for it, which the image recorded as it took it.
# From git, because the lock in the checkout is main's while a gate runs.
# The home is the image's own.
held="$(docker run --rm --network none "$ours" bash -c "cat ~/.local/share/deliveries/taken/zizmor")"
ordered="$(git show HEAD:scripts/deliveries.lock | awk '/^# \[/ { on = ($3 == "zizmor"); next } on' | sha256sum)"
zizmor=(-v "$PWD:$PWD:ro" -w "$PWD" -e HOME=/tmp "$ours" zizmor)

# zizmor ends 0 when it finds nothing and 10 or more when it finds
# something; anything else is zizmor not having read the workflows.
read_them() { [ "$1" -eq 0 ] || [ "$1" -ge 10 ]; }

failed=0
online=0
docker run --rm -e GH_TOKEN "${zizmor[@]}" .github/workflows || online=$?
if ! read_them "$online"; then
	echo "::error::main's zizmor did not read the workflows online (it ended $online)"
	exit 1
fi
[ "$online" -eq 0 ] || failed=1

offline=0
mains="$(docker run --rm --network none "${zizmor[@]}" --offline --format json .github/workflows)" || offline=$?
if ! read_them "$offline"; then
	echo "::error::main's zizmor did not read the workflows offline (it ended $offline)"
	exit 1
fi

# Each finding zizmor does not ignore, by what it is and where: the audit,
# and the file and line of its primary location.
findings() {
	jq -r '.[] | select(.ignored | not) | .ident as $ident | .locations[] | select(.symbolic.kind == "Primary")
		| "\($ident) \(.symbolic.key.Local.verbatim_path // (.symbolic.key | tojson)):\(.concrete.location.start_point.row + 1)"' | sort -u
}
if ! jq -e 'type == "array"' >/dev/null 2>&1 <<<"${OFFLINE_FINDINGS:-}"; then
	echo "::error::the offline lane said nothing that is zizmor's findings, so there is nothing to hold it to: it did not finish, or did not say them"
	exit 1
fi
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
findings <<<"$OFFLINE_FINDINGS" >"$scratch/theirs"
findings <<<"$mains" >"$scratch/ours"
found="$(comm -13 "$scratch/ours" "$scratch/theirs")"
lost="$(comm -23 "$scratch/ours" "$scratch/theirs")"

if [ "$held" = "$ordered" ]; then
	if [ -n "$found$lost" ]; then
		echo "::error::the offline lane ran the zizmor main runs, in $ours, and did not say what it finds"
		[ -z "$lost" ] || printf 'main finds, and the offline lane did not say:\n%s\n' "$lost"
		[ -z "$found" ] || printf 'the offline lane said, and main does not find:\n%s\n' "$found"
		exit 1
	fi
	echo "the offline lane said what main's zizmor finds"
else
	echo "::notice::the change orders a zizmor that is not the one in $ours, so its zizmor is not main's"
	printf 'what the new zizmor finds, where main'"'"'s does not:\n%s\n' "${found:-  nothing}"
	printf 'what the new zizmor no longer finds:\n%s\n' "${lost:-  nothing}"
fi
exit "$failed"
