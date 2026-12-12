#!/usr/bin/env bash
#
# task update:plan: ask SteamCMD, the authority, which build each supplier
# publishes, and say which applications are behind it. Run only when
# task update:check said to look, because it installs a 32-bit library and
# SteamCMD to answer.
#
# Reads UPSTREAMS, as task update:check wrote it. Writes deliver= and
# deliveries= to $GITHUB_OUTPUT when it is set, else to stdout.
set -euo pipefail
: "${UPSTREAMS:?}"
out="${GITHUB_OUTPUT:-/dev/stdout}"
summary="${GITHUB_STEP_SUMMARY:-/dev/stderr}"
scratch="${RUNNER_TEMP:-$(mktemp -d)}"

# SteamCMD is a 32-bit binary, the same reason the Dockerfile
# installs this library.
sudo apt-get update -qq
sudo apt-get install -y -qq lib32gcc-s1 >/dev/null

steam="$scratch/steamcmd"
mkdir -p "$steam"
curl -fsSL -o "$steam/steamcmd.tar.gz" https://media.steampowered.com/client/steamcmd_linux.tar.gz
tar -xzf "$steam/steamcmd.tar.gz" -C "$steam"
# It updates itself on first run and a request in that same run can
# fail; the Dockerfile learned the same thing.
"$steam/steamcmd.sh" +quit >/dev/null 2>&1 || true

# Through scripts/retry.sh rather than a loop of its own.
#
# This was a hand-rolled `for attempt in 1 2 3`, and it was the second
# implementation of one policy - bounded attempts, never a verdict,
# every attempt reported. Two is two places for that to drift and the
# third would have been written by somebody who knew about neither.
#
# The helper refuses anything not on its declared list, so a caller
# cannot quietly start retrying a check. steamcmd is on that list
# because Valve's app_info lookup reports no public build under load,
# which has nothing to do with the change being tested.
# $RUNNER_TEMP, never $TMPDIR (#440). GitHub-hosted runners do not
# set TMPDIR, and under `set -u` the redirect below failed with
# "TMPDIR: unbound variable" - so SteamCMD never ran, the parser read
# nothing, and every pass from 17 September reported "no public
# build". It arrived with #400 on 16 September. Printing the output
# on failure is what found it, on its first run; the guess made
# before that evidence existed was wrong, and is not carried here.
deliveries="[]"
while IFS= read -r upstream; do
	name="$(jq -r '.name' <<<"$upstream")"
	app="$(jq -r '.app' <<<"$upstream")"
	pin="$(jq -r '.pin' <<<"$upstream")"
	pins="$(jq -r '.pins' <<<"$upstream")"

	info=""
	if scripts/retry.sh 3 15 "$steam/steamcmd.sh" +login anonymous \
		+app_info_update 1 +app_info_print "$app" +quit >"$scratch/steam.out" 2>&1; then
		info="$(cat "$scratch/steam.out")"
	fi
	build="$(awk '/"branches"/ {b=1} b && /"public"/ {p=1} p && /"buildid"/ {gsub(/[^0-9]/, ""); print; exit}' <<<"$info")"
	if [ -z "$build" ]; then
		# Keep the evidence (#440). This step used to fail with one line
		# and the output that would have explained it discarded, and that
		# is how a week of failures produced nothing anybody could read.
		# SteamCMD logs in anonymously, so there is no credential in it.
		echo "::group::What SteamCMD printed (last 80 lines)"
		tail -n 80 "$scratch/steam.out" 2>/dev/null || echo "(no output was captured)"
		echo "::endgroup::"
		echo "::error::Steam reported no public build for app ${app} (${name}), so there is nothing to compare. SteamCMD's own output is in the group above."
		exit 1
	fi

	recorded="$(sed -n "s/^${pin}=\([0-9]*\)\$/\1/p" "$pins" | head -n 1)"
	echo "${name}: Steam's public build is ${build}; pinned in ${pins}: ${recorded:-nothing}"

	if [ "$build" = "$recorded" ]; then
		echo "${name}: no delivery, it is already built from ${build}" >>"$summary"
		continue
	fi
	echo "${name}: delivery of Steam build ${build}, replacing ${recorded:-nothing}" >>"$summary"
	deliveries="$(jq -c --arg build "$build" --arg recorded "$recorded" '. + [$upstream + {build: $build, recorded: $recorded}]' --argjson upstream "$upstream" <<<"$deliveries")"
done < <(jq -c '.[]' <<<"$UPSTREAMS")

{
	echo "deliver=$([ "$(jq 'length' <<<"$deliveries")" -gt 0 ] && echo true || echo false)"
	echo "deliveries=${deliveries}"
} >>"$out"
