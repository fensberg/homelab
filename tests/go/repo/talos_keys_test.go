package repo

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"homelab/details/capacity"
	"homelab/details/deliveries"
)

// A request to Talos for a key to its API, as Talos defines one
// (TalosServiceAccountCRDTemplate, v1.14.9).
const talosKeyDefinition = `{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
	"metadata": {"name": "serviceaccounts.talos.dev"},
	"spec": {"group": "talos.dev", "scope": "Namespaced",
		"names": {"kind": "ServiceAccount", "listKind": "ServiceAccountList", "plural": "serviceaccounts", "singular": "serviceaccount", "shortNames": ["tsa"]},
		"versions": [{"name": "v1alpha1", "served": true, "storage": true, "schema": {"openAPIV3Schema": {"type": "object",
			"properties": {
				"spec": {"type": "object", "properties": {"roles": {"type": "array", "items": {"type": "string"}}}},
				"status": {"type": "object", "properties": {"failureReason": {"type": "string"}}}}}}}]}}`

// talosKey is a request for a key: whose, where, and with which roles.
func talosKey(namespace, name string, roles ...string) map[string]any {
	spec := map[string]any{}
	if roles != nil {
		spec["roles"] = roles
	}
	return map[string]any{
		"apiVersion": "talos.dev/v1alpha1", "kind": capacity.KindServiceAccount,
		"metadata": map[string]any{"name": name, "namespace": namespace},
		"spec":     spec,
	}
}

// Whoever makes a talos.dev ServiceAccount is handed a key to the machines,
// so the cluster admits the ones main declares and no other. Asked of a real
// API server as the one identity that may do everything, which is what a
// stolen one would be.
func TestTalosGivesAKeyOnlyToWhatMainDeclares(t *testing.T) {
	heavy(t, "starts an API server and asks it for keys")
	t.Parallel()

	var declared []map[string]any
	tree := repository(t)
	applied := appliedByFlux(t)
	for _, rel := range tree.Files(t) {
		if !strings.HasSuffix(rel, ".yaml") && !strings.HasSuffix(rel, ".yml") ||
			!strings.HasPrefix(rel, "modules/") && !applied(rel) {
			continue
		}
		for _, doc := range tree.YAMLDocuments(t, rel) {
			object, _ := doc.(map[string]any)
			version, _ := object["apiVersion"].(string)
			if strings.HasPrefix(version, "talos.dev/") && object["kind"] == capacity.KindServiceAccount {
				declared = append(declared, object)
			}
		}
	}
	if len(declared) == 0 {
		t.Fatal("no key to the machines is declared, and the approver of their certificates needs one: this reads the wrong files")
	}

	offered := offersToATrialCluster(t)
	var definition any
	if err := json.Unmarshal([]byte(talosKeyDefinition), &definition); err != nil {
		t.Fatal(err)
	}
	if out, err := offered("create", definition); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	path, docs := fluxObject(t, deliveries.AdmissionPolicyKind, "undeclared-talos-keys")
	for _, doc := range docs {
		if out, err := offered("create", doc); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, out)
		}
	}

	// The rule is in force a moment after it is made, and the definition is
	// served a moment after it is. Until both are, an answer says nothing.
	const why = "main declares no such key"
	nobodys := talosKey("default", "nobodys", "os:reader")
	var said string
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(2 * time.Second) {
		said, _ = offered("create", nobodys, capacity.DryRunOnServer)
		if strings.Contains(said, why) || time.Now().After(deadline) {
			break
		}
	}
	if !strings.Contains(said, why) {
		t.Fatalf("a key that main does not declare was not refused:\n%s", said)
	}

	for _, key := range declared {
		if out, err := offered("create", key); err != nil {
			t.Fatalf("a key that main declares was refused, so the program it is for cannot start: %v\n%s", err, out)
		}
	}

	// Tuppr's is made for the length of an upgrade, so no file declares one.
	// It may do anything to a machine, so only main's own jobs, which hold
	// Talos's admin identity, and the operator may ask for it. What Talos
	// writes back into it is an update, by whoever Talos is.
	const tupprs = "tuppr-talosconfig"
	program := []string{"--as=system:serviceaccount:flux-system:kustomize-controller", "--as-group=computers"}
	for _, object := range []map[string]any{
		{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": "tuppr"}},
		{
			"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRoleBinding", "metadata": map[string]any{"name": "computers"},
			"roleRef":  map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "cluster-admin"},
			"subjects": []any{map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "Group", "name": "computers"}},
		},
	} {
		if out, err := offered("create", object); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	if out, err := offered("create", talosKey("tuppr", tupprs, "os:admin"), append(program, capacity.DryRunOnServer)...); err == nil {
		t.Errorf("Tuppr's key was given to a program that may do everything:\n%s", out)
	} else if !strings.Contains(out, "undeclared-talos-keys") {
		t.Errorf("Tuppr's key was refused to a program, and not by the rule: %s", out)
	}
	if out, err := offered("create", talosKey("tuppr", tupprs, "os:admin")); err != nil {
		t.Fatalf("Tuppr's key was refused to main's own job, so nothing can be upgraded: %v\n%s", err, out)
	}
	answered := talosKey("tuppr", tupprs, "os:admin")
	answered["status"] = map[string]any{"failureReason": "none"}
	if out, err := offered("replace", answered, program...); err != nil {
		t.Errorf("Talos may not write its answer into a request for Tuppr's key: %v\n%s", err, out)
	}

	const approvers = "kubelet-certificate-approver-talos-secrets"
	for name, tc := range map[string]struct {
		verb string
		key  map[string]any
	}{
		"everything, beside the approver":      {"create", talosKey("kube-system", "somebody", "os:admin")},
		"the approver's role, for another":     {"create", talosKey("kube-system", "somebody", "os:reader")},
		"the approver's name, elsewhere":       {"create", talosKey("default", approvers, "os:reader")},
		"no role named":                        {"create", talosKey("default", approvers)},
		"the approver's own, made wider":       {"replace", talosKey("kube-system", approvers, "os:admin")},
		"the approver's own, with one more":    {"replace", talosKey("kube-system", approvers, "os:reader", "os:admin")},
		"the approver's own, with none at all": {"replace", talosKey("kube-system", approvers)},
		"Tuppr's role, where the approver is":  {"create", talosKey("kube-system", tupprs, "os:admin")},
		"Tuppr's role, for another":            {"create", talosKey("tuppr", "somebody", "os:admin")},
		"Tuppr's own, with one more":           {"replace", talosKey("tuppr", tupprs, "os:admin", "os:reader")},
	} {
		out, err := offered(tc.verb, tc.key, capacity.DryRunOnServer)
		if err == nil {
			t.Errorf("%s: a key that main does not declare was given:\n%s", name, out)
		} else if !strings.Contains(out, "undeclared-talos-keys") {
			t.Errorf("%s: it was refused, and not by the rule: %s", name, out)
		}
	}
}
