#!/usr/bin/env bash
#
# How to tell that Traefik works: asked over HTTPS for a name, it answers with
# that name's certificate and with what is behind it, and goes on answering
# for a name it was given before it moved. Asked by scripts/tasks/mock-up.sh
# at each step it takes: "before", of the version the site runs, "after", of
# the update, and "back", of the site's once more.
#
# Told the way a site's is (infrastructure/configs/private-access.yaml): a
# Gateway with one listener for one name, and a route beside what it leads to.
# What it leads to is what the cluster's own names server says of itself,
# because that runs here already. It is reached as something of monitoring's,
# where the site's route is: Traefik looks there and beside itself, and nowhere
# else.
set -euo pipefail
step="$1"
name="$step.example.com"

keys="$(mktemp -d)"
forward=
finish() {
	[ -z "$forward" ] || kill "$forward" || true
	rm -rf "$keys"
}
trap finish EXIT

openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
	-subj "/CN=$name" -addext "subjectAltName=DNS:$name" \
	-keyout "$keys/key.pem" -out "$keys/certificate.pem"
kubectl -n traefik create secret tls "asked-$step" --cert "$keys/certificate.pem" --key "$keys/key.pem"
behind="$(kubectl -n kube-system get pods -l k8s-app=kube-dns -o json |
	jq -ce '[.items[] | {addresses: [.status.podIP // empty], conditions: {ready: true}} | select(.addresses != [])] | select(. != [])')"
kubectl apply -f - <<ASKED
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: asked-$step
  namespace: traefik
spec:
  gatewayClassName: traefik
  listeners:
    - name: asked
      hostname: $name
      port: 8443
      protocol: HTTPS
      tls:
        mode: Terminate
        certificateRefs:
          - name: asked-$step
      allowedRoutes:
        namespaces:
          from: Selector
          selector:
            matchLabels:
              kubernetes.io/metadata.name: monitoring
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: asked-$step
  namespace: monitoring
spec:
  parentRefs:
    - name: asked-$step
      namespace: traefik
  hostnames:
    - $name
  rules:
    - backendRefs:
        - name: asked-$step
          port: 9153
---
apiVersion: v1
kind: Service
metadata:
  name: asked-$step
  namespace: monitoring
spec:
  ports:
    - port: 9153
---
apiVersion: discovery.k8s.io/v1
kind: EndpointSlice
metadata:
  name: asked-$step
  namespace: monitoring
  labels:
    kubernetes.io/service-name: asked-$step
addressType: IPv4
endpoints: $behind
ports:
  - port: 9153
ASKED

# The pod of the version it is at now. Another may still be on its way out, and
# would answer for it. That one can be the younger: taken back, Kubernetes goes
# back to the pods it had.
now="$(kubectl -n traefik get replicasets -l app.kubernetes.io/name=traefik -o json |
	jq -er '.items | max_by(.metadata.annotations["deployment.kubernetes.io/revision"] | tonumber)
		| .metadata.labels["pod-template-hash"]')"
pod="$(kubectl -n traefik get pods -l "pod-template-hash=$now" -o name)"
kubectl -n traefik port-forward "$pod" 8443:8443 >/dev/null &
forward=$!

# ask NAME: what it answers for that name. It is given a minute to take up
# what it was told, and only that name's certificate will do.
ask() {
	kubectl -n traefik get secret "asked-${1%%.*}" -o jsonpath='{.data.tls\.crt}' | base64 -d >"$keys/$1"
	curl -fsS --retry 60 --retry-delay 1 --retry-max-time 60 --retry-all-errors \
		--cacert "$keys/$1" --resolve "$1:8443:127.0.0.1" -o "$keys/answer" "https://$1:8443/metrics"
	if ! grep -q '^coredns_build_info' "$keys/answer"; then
		echo "::error::Traefik answers for $1 with something else than what is behind it" >&2
		exit 1
	fi
}
ask "$name"
# What was asked of the first is this one's to answer.
[ "$step" = before ] || ask before.example.com
