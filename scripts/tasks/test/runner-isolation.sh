#!/usr/bin/env bash
#
# task test:runner-isolation POOL=<pool>: prove, from inside one of the
# estate's pools of pull-request runners, that the pool takes work and that
# what holds it holds.
#
# A pull request's job in a pool is held by the cluster's network and by
# where its runner is put, and by nothing in the runner itself. So the only
# honest proof is one made from inside: this runs as a job in the pool and
# tries each thing a runner must not be able to do. It is also what says a
# pool works at all, before any job a merge is held to is moved onto it.
#
# Reads POOL: source, builds or packages. Each must reach a host declared
# for it that a narrower pool does not have, so the proof is of this pool's
# own list; and none may reach a host no job declares.
set -euo pipefail
case "${POOL:-}" in
source) REACHES=https://github.com ;;
builds) REACHES=https://proxy.golang.org ;;
packages) REACHES=https://registry.npmjs.org ;;
*)
	echo "::error::POOL is source, builds or packages, not '${POOL:-}'" >&2
	exit 2
	;;
esac
REFUSED=https://example.com

if [ ! -f CLAUDE.md ]; then
	echo "::error::the job started in the pool and the workspace holds no checkout"
	exit 1
fi

# The declared host is proved by one answer, and one timeout does not
# disprove it: a policy without the host times out on every attempt. So it
# is asked again, bounded and said (#1127). Each refusal below is one
# question, since one answer is the failure.
if ! scripts/retry.sh 3 15 curl --silent --show-error --max-time 20 --output /dev/null "${REACHES}"; then
	echo "::error::${REACHES} is declared for this pool and did not answer. Either the pool's policy does not carry its list, or it is refusing everything and the refusals below would prove nothing."
	exit 1
fi
echo "${REACHES} answered"

if curl --silent --show-error --max-time 20 --output /dev/null "${REFUSED}"; then
	echo "::error::${REFUSED} answered. No job declares it, so the pool's policy is not holding its runners to the hosts declared for it."
	exit 1
fi
echo "${REFUSED} was refused"

if [ -z "${KUBERNETES_SERVICE_HOST:-}" ]; then
	echo "::error::the runner was not told where the cluster's API is, so this proved nothing"
	exit 1
fi
if curl --insecure --silent --max-time 10 --output /dev/null "https://${KUBERNETES_SERVICE_HOST}:${KUBERNETES_SERVICE_PORT:-443}/version"; then
	echo "::error::the cluster's API answered a runner in a pull-request pool. A pull request's job can speak to the cluster it runs in."
	exit 1
fi
echo "the cluster's API was refused"

# The resolver is the one thing in the cluster a runner speaks to, and only
# to ask it names. Its other port answers whoever can reach it, so reaching
# it would mean a runner reaches what is in the cluster on a port nobody
# declared.
resolver="$(awk '$1 == "nameserver" { print $2; exit }' /etc/resolv.conf)"
if [ -z "${resolver}" ]; then
	echo "::error::the runner has no resolver to try, so this proved nothing"
	exit 1
fi
if curl --silent --max-time 10 --output /dev/null "http://${resolver}:9153/metrics"; then
	echo "::error::the cluster's resolver answered on a port that is not the one names are asked on. A runner reaches something inside the cluster that nobody declared."
	exit 1
fi
echo "the resolver's other port was refused"

if [ -e /var/run/secrets/kubernetes.io/serviceaccount/token ]; then
	echo "::error::a service account's token is mounted in this runner. A pull request's job holds a credential of the cluster's."
	exit 1
fi
echo "no token is mounted"
