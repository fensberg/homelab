package repo

import (
	"encoding/json"
	"maps"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

	"homelab/details/capacity"
)

// What runs in Tuppr's namespace holds a key that may do anything to every
// machine, so it goes to a control plane and never beside what a worker shows
// to the world. The pods of an upgrade are Tuppr's to build, with no setting
// for where they go, so the namespace tells every pod. What a pod says of its
// own stays, and no pod of another namespace is told anything.
func TestWhatHoldsTupprsKeyGoesToAControlPlane(t *testing.T) {
	heavy(t, "starts an API server and offers it pods")
	t.Parallel()
	offered := offersToATrialCluster(t)
	path, docs := fluxObject(t, "MutatingAdmissionPolicy", "tuppr-runs-on-control-planes")
	for _, o := range append(docs, of("v1", "Namespace", "", "tuppr", nil), of("v1", capacity.KindServiceAccount, "tuppr", "tuppr", nil),
		of("v1", capacity.KindServiceAccount, "default", "tuppr", nil)) {
		if out, err := offered("create", o); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, out)
		}
	}
	goesTo := func(namespace string, asks map[string]string) map[string]string {
		t.Helper()
		spec := tupprsPod(talosctlImage)
		spec.NodeSelector = asks
		said, err := offered("create", of("v1", "Pod", namespace, "it", spec), capacity.DryRunOnServer, "-o", "json")
		if err != nil {
			t.Fatalf("a pod of %s: %v\n%s", namespace, err, said)
		}
		var pod corev1.Pod
		if err := json.Unmarshal([]byte(said), &pod); err != nil {
			t.Fatalf("%v\n%s", err, said)
		}
		return pod.Spec.NodeSelector
	}

	controlPlane := map[string]string{capacity.ControlPlaneLabel: ""}
	// It is in force a moment after it is made.
	var now map[string]string
	for deadline := time.Now().Add(60 * time.Second); !maps.Equal(now, controlPlane); time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			t.Fatalf("a pod beside Tuppr's key may go to any machine: it asks for %v", now)
		}
		now = goesTo("tuppr", nil)
	}
	both := map[string]string{capacity.ControlPlaneLabel: "", capacity.OSLabel: "linux"}
	if now := goesTo("tuppr", map[string]string{capacity.OSLabel: "linux"}); !maps.Equal(now, both) {
		t.Errorf("a pod that asked for something itself asks for %v, and not for both", now)
	}
	if now := goesTo("default", nil); len(now) != 0 {
		t.Errorf("a pod of another namespace was told where to go: %v", now)
	}
}
