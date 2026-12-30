#!/usr/bin/env bash
#
# How to tell that the monitoring works: it takes a rule and a target written
# the way ours are (infrastructure/configs), and Grafana shows what came of
# both. Asked by scripts/tasks/mock-up.sh at each step it takes: "before", of
# the version the site runs, "after", of the update, and "back" and "again", of
# the site's once more.
#
# It asks what an update could break of ours: the settings, which it has to
# start with, and what is written for it. How good a version is, its publisher
# has tested.
set -euo pipefail
step="$1"
since="$(date +%s)"

# Its operator replaces these two, and says nothing to Helm of when. Until it
# has, the version before still answers.
for one in prometheus alertmanager; do
	if ! kubectl -n monitoring wait "$one/kube-prometheus-stack-$one" --for=condition=Reconciled --timeout=5m; then
		echo "::error::the operator makes no $one: $(kubectl -n monitoring get "$one/kube-prometheus-stack-$one" \
			-o jsonpath='{.status.conditions[?(@.type=="Reconciled")].message}')" >&2
		exit 1
	fi
	kubectl -n monitoring rollout status "statefulset/$one-kube-prometheus-stack-$one" --timeout=5m
done

# The target is what the cluster's own names server says of itself, because
# that runs here already.
kubectl apply -f - <<ASKED
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: asked-$step
  namespace: monitoring
spec:
  groups:
    - name: asked-$step.recorded
      interval: 15s
      rules:
        - record: asked:$step
          expr: up{job="asked-$step"}
---
apiVersion: monitoring.coreos.com/v1alpha1
kind: ScrapeConfig
metadata:
  name: asked-$step
  namespace: monitoring
spec:
  jobName: asked-$step
  scrapeInterval: 15s
  scrapeTimeout: 10s
  metricsPath: /metrics
  staticConfigs:
    - targets:
        - kube-dns.kube-system.svc:9153
ASKED

# ask STEP: whether Grafana shows what the rule made of the target. Only what
# was made since this step began: what the version before it made is still on
# the disk.
ask() {
	local query shown
	query="$(jq -rn --arg query "asked:$1 == 1 and timestamp(asked:$1) > $since" '$query | @uri')"
	# It is given five minutes to take up what it was told.
	for _ in {1..60}; do
		shown="$(kubectl get --raw "/api/v1/namespaces/monitoring/services/http:kube-prometheus-stack-grafana:80/proxy/api/datasources/proxy/uid/prometheus/api/v1/query?query=$query" || true)"
		if jq -e '.data.result | length > 0' <<<"$shown" >/dev/null; then
			echo "Grafana shows what a rule and a target of \"$1\" come to"
			return
		fi
		sleep 5
	done
	echo "::error::Grafana does not show what a rule and a target of $1 come to. Its last answer: ${shown:-none}" >&2
	exit 1
}
ask "$step"
# What the first was told is this one's to go on with.
[ "$step" = before ] || ask before
