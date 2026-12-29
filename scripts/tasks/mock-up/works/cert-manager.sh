#!/usr/bin/env bash
#
# How to tell that cert-manager works: it gives a certificate, and goes on
# giving those a version before it gave. Asked by scripts/tasks/mock-up.sh with
# "before", of the version the site runs, and with "after", of the update.
#
# Asked for the way a site's are (infrastructure/configs/private-access.yaml),
# of an issuer that is this cluster itself. The one a site uses is on the
# internet and needs a key.
set -euo pipefail
side="$1"

# It answers once it has given itself the certificate it is asked with.
kubectl wait validatingwebhookconfiguration/cert-manager-webhook \
	--for=jsonpath='{.webhooks[0].clientConfig.caBundle}' --timeout=2m

kubectl create namespace "asked-$side"
kubectl -n "asked-$side" apply -f - <<'ASKED'
apiVersion: cert-manager.io/v1
kind: Issuer
metadata:
  name: itself
spec:
  selfSigned: {}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: asked-for
spec:
  secretName: asked-for
  dnsNames:
    - asked-for.example.com
  privateKey:
    algorithm: ECDSA
    size: 256
    rotationPolicy: Always
  issuerRef:
    kind: Issuer
    name: itself
ASKED
kubectl -n "asked-$side" wait certificate/asked-for --for=condition=Ready --timeout=2m

if [ "$side" = after ]; then
	# What was asked of the version before is this one's to renew.
	kubectl -n asked-before delete secret/asked-for
	kubectl -n asked-before wait secret/asked-for --for=create --timeout=2m
fi
