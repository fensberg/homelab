# shellcheck shell=bash
set -euo pipefail

# ruleid: nothing-reads-tmpdir
steamcmd +quit >"$TMPDIR/steamcmd.out"
# ruleid: nothing-reads-tmpdir
scratch="${TMPDIR:-/tmp}"
# ok: nothing-reads-tmpdir
# $RUNNER_TEMP, never $TMPDIR (#440)
# ok: nothing-reads-tmpdir
scratch="${RUNNER_TEMP:-$(mktemp -d)}"
# ok: nothing-reads-tmpdir
unset TMPDIR
# ok: nothing-reads-tmpdir
echo "$scratch"
