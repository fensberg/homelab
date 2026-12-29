#!/usr/bin/env bash
#
# How to tell that cert-manager works: it gives a certificate, and goes on
# giving those a version before it gave. Asked by scripts/tasks/mock-up.sh at
# each step it takes: "before", of the version the site runs, "after", of the
# update, and "back" and "again", of the site's once more.
#
# Asked for the way a site's are (infrastructure/configs/private-access.yaml),
# of an issuer that is this cluster itself. The one a site uses is on the
# internet and needs a key.
set -euo pipefail
step="$1"

# It answers once it has given itself the certificate it is asked with.
kubectl wait validatingwebhookconfiguration/cert-manager-webhook \
	--for=jsonpath='{.webhooks[0].clientConfig.caBundle}' --timeout=2m

kubectl create namespace "asked-$step"
kubectl -n "asked-$step" apply -f - <<'ASKED'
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
kubectl -n "asked-$step" wait certificate/asked-for --for=condition=Ready --timeout=2m

if [ "$step" != before ]; then
	# What was asked of the first is this one's to renew.
	kubectl -n asked-before delete secret/asked-for
	kubectl -n asked-before wait secret/asked-for --for=create --timeout=2m
fi
