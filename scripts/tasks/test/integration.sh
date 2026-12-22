#!/usr/bin/env bash
#
# task test:integration SITE=<site> [TIER=integration|api|both]: the tiers
# that need a real estate, against one site. Read-only: it creates nothing and
# destroys nothing - see tests/README.md for the tier boundaries.
#
# Renders the config from 1Password (so it needs a session, or the service
# account token the masked runner gives it); runs the API contract tests when
# asked; and for the integration tier takes a fresh backup, runs the tests
# with a kubeconfig that lasts as long as they do, and takes the as-built
# record, to prove one can be taken: it saves nothing, since the one plans
# read is the converge's. The workspace is sterilized on every exit.
set -euo pipefail
: "${SITE:?SITE names the site to test}"
tier="${TIER:-integration}"
case "$tier" in integration | api | both) ;; *)
	echo "::error::TIER is integration, api or both, not '${tier}'" >&2
	exit 2
	;;
esac

trap './toolshed/contractor build-site -site "$SITE" -phase sterilize' EXIT
./toolshed/contractor build-site -site "$SITE" -phase render -keep-on-failure

if [ "$tier" = api ] || [ "$tier" = both ]; then
	HOMELAB_TEST_SITE="$SITE" go test -C tests/go -tags=api -timeout 10m -v ./api/...
fi
if [ "$tier" = integration ] || [ "$tier" = both ]; then
	./toolshed/contractor build-site -site "$SITE" -phase backup -keep-on-failure
	HOMELAB_TEST_SITE="$SITE" ./toolshed/contractor kubeconfig -site "$SITE" -- \
		go test -C tests/go -tags=integration -timeout 20m -v ./integration/...
	./toolshed/contractor record-as-built -site "$SITE"
fi
