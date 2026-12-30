#!/usr/bin/env bash
#
# How to tell that OpenEBS works: asked for a disk the way ours is
# (infrastructure/configs/state-database.yaml), it gives one where our settings
# say, that a program which is not root can write on, and takes away one that a
# version before it gave. Asked by scripts/tasks/mock-up.sh at each step it
# takes: "before", of the version the site runs, "after", of the update, and
# "back" and "again", of the site's once more.
set -euo pipefail
step="$1"

# The program is a shell in the image OpenEBS makes its own disks with, because
# that is here already.
image="$(kubectl -n openebs get deployment openebs-localpv-provisioner -o \
	jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="OPENEBS_IO_HELPER_IMAGE")].value}')"
[ "$step" != before ] || kubectl create namespace asked-disks
kubectl -n asked-disks apply -f - <<ASKED
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: $step
spec:
  storageClassName: openebs-hostpath
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 1Gi
---
apiVersion: v1
kind: Pod
metadata:
  name: $step
spec:
  restartPolicy: Never
  priorityClassName: batch
  securityContext:
    runAsNonRoot: true
    runAsUser: 26
    runAsGroup: 26
    seccompProfile:
      type: RuntimeDefault
  containers:
    - name: writes
      image: $image
      command:
        - sh
        - -c
        - echo asked >/disk/asked && grep asked /disk/asked
      securityContext:
        allowPrivilegeEscalation: false
        capabilities:
          drop:
            - ALL
      resources:
        requests:
          cpu: 10m
          memory: 16Mi
      volumeMounts:
        - name: disk
          mountPath: /disk
  volumes:
    - name: disk
      persistentVolumeClaim:
        claimName: $step
ASKED
kubectl -n asked-disks wait "pod/$step" --for=jsonpath='{.status.phase}'=Succeeded --timeout=5m

disk_of() { kubectl -n asked-disks get persistentvolumeclaims "$1" -o jsonpath='{.spec.volumeName}'; }
at="$(kubectl get persistentvolume "$(disk_of "$step")" -o jsonpath='{.spec.local.path}{.spec.hostPath.path}')"
case "$at" in
/var/mnt/storage/*) ;;
*)
	echo "::error::the disk is at ${at:-no place it says}, and our settings put it under /var/mnt/storage" >&2
	exit 1
	;;
esac

# What the step before this one was given is this one's to take away.
if [ "$step" != before ]; then
	read -r earlier < <(kubectl -n asked-disks get persistentvolumeclaims -o name | grep -v "/$step\$")
	disk="$(disk_of "${earlier##*/}")"
	kubectl -n asked-disks delete "pod/${earlier##*/}" "$earlier"
	kubectl wait "persistentvolume/$disk" --for=delete --timeout=3m
fi
