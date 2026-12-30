package repo

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"homelab/details/capacity"
	"homelab/details/deliveries"

	corev1 "k8s.io/api/core/v1"
)

// The provisioner's helper pod as provisioner-localpv v4.6.0 builds it
// (launchPod): its own account, one privileged container, a host directory,
// and no memory request or priority class.
const volumeHelper = `{"apiVersion": "v1", "kind": "Pod",
	"metadata": {"name": "init-pvc-0", "namespace": "openebs"},
	"spec": {"restartPolicy": "Never", "serviceAccountName": "openebs-localpv-provisioner",
		"containers": [{"name": "local-path-pvc-0", "image": "registry.invalid/linux-utils:0",
			"command": ["mkdir", "-m", "0777", "-p", "/data/pvc-0"],
			"securityContext": {"privileged": true},
			"volumeMounts": [{"name": "data", "mountPath": "/data/"}]}],
		"volumes": [{"name": "data", "hostPath": {"path": "/var/mnt/storage"}}]}}`

// volumeProvisioner is the account the provisioner makes its helpers as.
const volumeProvisioner = "system:serviceaccount:openebs:openebs-localpv-provisioner"

const volumeHelpersAreHeavy = "starts an API server and offers it pods"

// offersToATrialCluster starts an API server that lives for this test, and is
// how to offer it an object, by kubectl's word for what to do with one: what
// kubectl said, and whether it was let in.
func offersToATrialCluster(t *testing.T) func(verb string, object any, as ...string) (string, error) {
	t.Helper()
	for _, program := range []string{capacity.TrialStarter, capacity.TrialStore, capacity.APIServer, rollAsker} {
		if _, err := exec.LookPath(program); err != nil {
			t.Fatalf("%s is not on PATH; take delivery of it with scripts/take-delivery.sh", program)
		}
	}
	trial, err := capacity.StartTrial(capacity.APIServer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(trial.Stop)
	ask := func(args ...string) (string, error) {
		cmd := exec.Command(rollAsker, args...)
		cmd.Env = append(os.Environ(), trial.Env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	return func(verb string, object any, as ...string) (string, error) {
		body, err := json.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.CreateTemp(trial.Dir, "object-*.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(body); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		return ask(append([]string{verb, "-f", f.Name()}, as...)...)
	}
}

// A new volume needs the provisioner's helper pod admitted, and that pod
// reserves no memory and names no class. The cluster fills both in for the
// provisioner's own account, so the pod is counted, and for no one else, so
// the same pod from anyone else is still refused. Without the first, no new
// volume can be made (2026-12-04); without the second, the filling-in is a
// way round uncounted-pods.
func TestTheVolumeProvisionersHelperIsCountedAndNoOneElsesPodIs(t *testing.T) {
	heavy(t, volumeHelpersAreHeavy)
	t.Parallel()
	offered := offersToATrialCluster(t)

	for _, found := range []struct{ kind, name string }{
		{capacity.KindPriorityClass, "critical"},
		{deliveries.AdmissionPolicyKind, "uncounted-pods"},
		{"MutatingAdmissionPolicy", "volume-helpers-are-counted"},
	} {
		path, docs := fluxObject(t, found.kind, found.name)
		for _, doc := range docs {
			if out, err := offered("create", doc); err != nil {
				t.Fatalf("%s: %v\n%s", path, err, out)
			}
		}
	}
	setup := `[{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "openebs"}},
		{"apiVersion": "v1", "kind": "ServiceAccount", "metadata": {"name": "openebs-localpv-provisioner", "namespace": "openebs"}},
		{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "Role", "metadata": {"name": "makes-pods", "namespace": "openebs"},
			"rules": [{"apiGroups": [""], "resources": ["pods"], "verbs": ["create"]}]},
		{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "RoleBinding", "metadata": {"name": "makes-pods", "namespace": "openebs"},
			"roleRef": {"apiGroup": "rbac.authorization.k8s.io", "kind": "Role", "name": "makes-pods"},
			"subjects": [{"kind": "ServiceAccount", "name": "openebs-localpv-provisioner", "namespace": "openebs"}]}]`
	var objects []any
	if err := json.Unmarshal([]byte(setup), &objects); err != nil {
		t.Fatal(err)
	}
	for _, o := range objects {
		if out, err := offered("create", o); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	var helper any
	if err := json.Unmarshal([]byte(volumeHelper), &helper); err != nil {
		t.Fatal(err)
	}
	offer := func(as ...string) (string, error) {
		return offered("create", helper, append([]string{capacity.DryRunOnServer, "-o", "json"}, as...)...)
	}

	// A policy is enforced a moment after it is made, and until both are, a
	// pod is admitted just as it was offered. So the provisioner's pod is
	// offered until it comes back filled in: admitted as offered is the
	// policies not yet in force, and says nothing either way.
	var (
		said     string
		err      error
		admitted corev1.Pod
	)
	deadline := time.Now().Add(60 * time.Second)
	for {
		said, err = offer("--as=" + volumeProvisioner)
		if err == nil {
			if err := json.Unmarshal([]byte(said), &admitted); err != nil {
				t.Fatalf("reading the admitted pod: %v\n%s", err, said)
			}
			if admitted.Spec.PriorityClassName != "" {
				break
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		t.Fatalf("the provisioner's helper pod was refused, so no volume can be made: %v\n%s", err, said)
	}
	if admitted.Spec.PriorityClassName != "critical" {
		t.Errorf("the helper pod was admitted in class %q, not critical", admitted.Spec.PriorityClassName)
	}
	for _, c := range admitted.Spec.Containers {
		if _, reserves := c.Resources.Requests[corev1.ResourceMemory]; !reserves {
			t.Errorf("a container of the admitted helper pod reserves no memory")
		}
	}

	// And the same pod from anyone else, until it is refused: the refusing
	// policy may come into force after the filling-in one.
	deadline = time.Now().Add(60 * time.Second)
	said, err = offer()
	for err == nil && time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		said, err = offer()
	}
	if err == nil {
		t.Errorf("the same pod made by someone other than the provisioner was admitted, so filling it in is a way round uncounted-pods:\n%s", said)
	} else if !strings.Contains(said, "reserves no memory") {
		t.Errorf("the same pod made by someone else was refused, and not for reserving nothing: %s", said)
	}
}
