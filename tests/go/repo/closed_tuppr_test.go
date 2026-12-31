package repo

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

	"homelab/details/capacity"
	"homelab/details/deliveries"
)

// Who asks, as the API server names them. Each is of the group computers,
// which may do everything in this cluster, so a refusal is the rule's and never
// for want of a right.
const (
	kubernetesOwn = "system:serviceaccount:kube-system:"
	fluxOwn       = "system:serviceaccount:flux-system:"
	tuppr         = "system:serviceaccount:tuppr:tuppr"
	aComputer     = "system:serviceaccount:default:anybody"
)

const (
	tupprImage    = "ghcr.io/home-operations/tuppr@sha256:0037c93ce51f72b6f91674ab58ff51cc04eb21802544acfc18b37d19d7969c83"
	talosctlImage = "ghcr.io/siderolabs/talosctl:v1.14.9@sha256:0037c93ce51f72b6f91674ab58ff51cc04eb21802544acfc18b37d19d7969c83"
)

// tupprsPod is what a pod says of itself, held to the strictest rules
// Kubernetes has, as Tuppr's are.
func tupprsPod(image string) corev1.PodSpec {
	return corev1.PodSpec{
		ServiceAccountName: "tuppr", AutomountServiceAccountToken: new(false), RestartPolicy: corev1.RestartPolicyAlways,
		SecurityContext: &corev1.PodSecurityContext{
			RunAsNonRoot: new(true), RunAsUser: new(int64(65532)),
			SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		Containers: []corev1.Container{confined("it", image)},
	}
}

func confined(name, image string) corev1.Container {
	return corev1.Container{Name: name, Image: image, SecurityContext: &corev1.SecurityContext{
		AllowPrivilegeEscalation: new(false), Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}}}
}

// of is an object of a kind, in a namespace, with what it says.
func of(version, kind, namespace, name string, spec any) map[string]any {
	metadata := map[string]any{"name": name}
	if namespace != "" {
		metadata["namespace"] = namespace
	}
	o := map[string]any{"apiVersion": version, "kind": kind, "metadata": metadata}
	if spec != nil {
		o["spec"] = spec
	}
	return o
}

func with(o map[string]any, key string, value any) map[string]any {
	o[key] = value
	return o
}

// Tuppr's namespace holds a key that may do anything to every machine. So only
// what main declares starts there, and what Tuppr makes of it, whatever rights
// anybody else holds; and only main and the operator order an upgrade. Asked of
// a real API server, which is what will answer.
func TestNobodyButMainStartsAnythingBesideTupprsKey(t *testing.T) {
	heavy(t, "starts an API server and asks it as each of those who could try")
	t.Parallel()
	offered := offersToATrialCluster(t)
	made := func(o any) {
		t.Helper()
		if out, err := offered("create", o); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	made(map[string]any{"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRoleBinding", "metadata": map[string]any{"name": "computers"},
		"roleRef":  map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": "cluster-admin"},
		"subjects": []any{map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "Group", "name": "computers"}}})
	for _, order := range []string{"talosupgrade", "kubernetesupgrade"} {
		var definition any
		if err := json.Unmarshal([]byte(strings.ReplaceAll(`{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
			"metadata": {"name": "ORDERs.tuppr.home-operations.com"},
			"spec": {"group": "tuppr.home-operations.com", "scope": "Cluster", "names": {"kind": "ORDER", "plural": "ORDERs", "singular": "ORDER"},
				"versions": [{"name": "v1alpha1", "served": true, "storage": true,
					"schema": {"openAPIV3Schema": {"type": "object", "x-kubernetes-preserve-unknown-fields": true}}}]}}`, "ORDER", order)), &definition); err != nil {
			t.Fatal(err)
		}
		made(definition)
	}
	// The namespace and both rules are in the one file.
	path, docs := fluxObject(t, deliveries.AdmissionPolicyKind, "closed-tuppr")
	for _, doc := range docs {
		if out, err := offered("create", doc); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, out)
		}
	}
	made(of("v1", capacity.KindServiceAccount, "tuppr", "tuppr", nil))
	made(of("v1", capacity.KindServiceAccount, "default", "anybody", nil))
	// The same pod is offered there, and is to be let in.
	made(of("v1", capacity.KindServiceAccount, "default", "tuppr", nil))

	labels := map[string]any{"app": "tuppr"}
	template := func(image string) map[string]any {
		return map[string]any{"metadata": map[string]any{"labels": labels}, "spec": tupprsPod(image)}
	}
	once := tupprsPod(talosctlImage)
	once.RestartPolicy = corev1.RestartPolicyNever
	jobs := with(template(talosctlImage), "spec", once)
	pod := func(namespace, image string) map[string]any {
		return of("v1", capacity.KindPod, namespace, "it", tupprsPod(image))
	}
	runs := func(kind, namespace, image string) map[string]any {
		return of("apps/v1", kind, namespace, "it", map[string]any{"selector": map[string]any{"matchLabels": labels}, "template": template(image)})
	}
	job := of("batch/v1", "Job", "tuppr", "it", map[string]any{"template": jobs})
	cron := of("batch/v1", "CronJob", "tuppr", "it", map[string]any{"schedule": "0 0 * * *", "jobTemplate": map[string]any{"spec": map[string]any{"template": jobs}}})
	order := func(kind string, more map[string]any) map[string]any {
		spec := map[string]any{"talos": map[string]any{"version": "v1.15.0"}}
		for k, v := range more {
			spec[k] = v
		}
		return of("tuppr.home-operations.com/v1alpha1", kind, "", "site", spec)
	}
	machine := func(note string) map[string]any {
		m := of("v1", "Node", "", "wk-1", nil)
		if note != "" {
			m["metadata"].(map[string]any)["annotations"] = map[string]any{note: "v1.0.0"}
		}
		return m
	}
	const pods = "/api/v1/namespaces/tuppr/pods/standing"
	const token = "/api/v1/namespaces/tuppr/serviceaccounts/tuppr/token"
	aToken := of("authentication.k8s.io/v1", "TokenRequest", "", "", map[string]any{"audiences": nil})
	lasting := with(of("v1", "Secret", "tuppr", "lasting", nil), "type", "kubernetes.io/service-account-token")
	lasting["metadata"].(map[string]any)["annotations"] = map[string]any{"kubernetes.io/service-account.name": "tuppr"}

	as := func(who string, more ...string) []string {
		return append([]string{"--as=" + who, "--as-group=computers"}, more...)
	}
	operator := []string{"--as=admin", "--as-group=system:masters"}

	// In force a moment after they are made, each by itself.
	for why, one := range map[string]map[string]any{
		"only what main declares may start": pod("tuppr", tupprImage),
		"orders an upgrade that main does":  order("talosupgrade", nil),
	} {
		said := ""
		for deadline := time.Now().Add(60 * time.Second); !strings.Contains(oneLine(said), why); time.Sleep(2 * time.Second) {
			if time.Now().After(deadline) {
				t.Fatalf("a stranger was not refused with %q:\n%s", why, said)
			}
			said, _ = offered("create", one, as(aComputer, capacity.DryRunOnServer)...)
		}
	}

	// What a case below changes or goes into, made by who may.
	standing := of("v1", capacity.KindPod, "tuppr", "standing", tupprsPod(tupprImage))
	for who, o := range map[string]map[string]any{
		kubernetesOwn + "replicaset-controller": standing,
		fluxOwn + "helm-controller":             with(runs("Deployment", "tuppr", tupprImage), "metadata", map[string]any{"name": "standing", "namespace": "tuppr"}),
		fluxOwn + "kustomize-controller":        with(order("talosupgrade", nil), "metadata", map[string]any{"name": "standing"}),
	} {
		if out, err := offered("create", o, as(who)...); err != nil {
			t.Fatalf("%s cannot make what main declares: %v\n%s", who, err, out)
		}
	}
	made(with(machine(""), "metadata", map[string]any{"name": "standing"}))
	named := func(o map[string]any) map[string]any {
		o["metadata"].(map[string]any)["name"] = "standing"
		return o
	}
	noted := func(o map[string]any) map[string]any {
		o["metadata"].(map[string]any)["annotations"] = map[string]any{"seen": "yes"}
		return o
	}
	const nobody = ""
	const dry = capacity.DryRunOnServer

	for name, tc := range map[string]struct {
		verb    string
		what    any
		as      []string
		refused string
	}{
		// What an upgrade needs.
		"Flux makes the Deployment":             {"create", runs("Deployment", "tuppr", tupprImage), as(fluxOwn+"helm-controller", dry), nobody},
		"Kubernetes notes its turn on it":       {"replace", noted(named(runs("Deployment", "tuppr", tupprImage))), as(kubernetesOwn+"deployment-controller", dry), nobody},
		"Kubernetes makes the ReplicaSet":       {"create", runs("ReplicaSet", "tuppr", tupprImage), as(kubernetesOwn+"deployment-controller", dry), nobody},
		"Kubernetes makes the ReplicaSet's pod": {"create", pod("tuppr", tupprImage), as(kubernetesOwn+"replicaset-controller", dry), nobody},
		"Tuppr makes the Job":                   {"create", job, as(tuppr, dry), nobody},
		"Kubernetes makes the Job's pod":        {"create", pod("tuppr", talosctlImage), as(kubernetesOwn+"job-controller", dry), nobody},
		"Kubernetes tidies up after an owner":   {"replace", noted(named(pod("tuppr", tupprImage))), as(kubernetesOwn+"generic-garbage-collector", dry), nobody},
		"a machine asks for its pod's token":    {"create", aToken, []string{"--as=system:node:wk-1", "--as-group=system:nodes", "--as-group=computers", "--raw", token}, nobody},
		"Flux orders":                           {"create", order("kubernetesupgrade", nil), as(fluxOwn+"kustomize-controller", dry), nobody},
		"the operator orders":                   {"create", order("talosupgrade", nil), append([]string{dry}, operator...), nobody},
		"the operator makes a pod":              {"create", pod("tuppr", tupprImage), append([]string{dry}, operator...), nobody},
		"Tuppr notes how far it is":             {"replace", noted(named(order("talosupgrade", nil))), as(tuppr, dry), nobody},
		"a machine keeps its other notes":       {"replace", noted(named(machine(""))), as(aComputer, dry), nobody},
		"a stranger's pod in its own namespace": {"create", pod("default", "example.com/any:1"), as(aComputer, dry), nobody},
		"a token elsewhere":                     {"create", aToken, as(aComputer, "--raw", strings.ReplaceAll(strings.ReplaceAll(token, "/tuppr/s", "/default/s"), "ts/tuppr/", "ts/anybody/")), nobody},
		"a stranger's Deployment elsewhere":     {"create", runs("Deployment", "default", "example.com/any:1"), as(aComputer, dry), nobody},
		"Tuppr's own certificate, a Secret":     {"create", of("v1", "Secret", "tuppr", "certificate", nil), as(fluxOwn+"helm-controller", dry), nobody},

		// What starts something.
		"a stranger's pod":                       {"create", pod("tuppr", tupprImage), as(aComputer, dry), "only what main declares"},
		"a pod of Flux's":                        {"create", pod("tuppr", tupprImage), as(fluxOwn+"helm-controller", dry), "only what main declares"},
		"a pod of Tuppr's own":                   {"create", pod("tuppr", tupprImage), as(tuppr, dry), "only what main declares"},
		"a pod given another image":              {"replace", named(pod("tuppr", talosctlImage)), as(aComputer, dry), "only what main declares"},
		"tidying up that gives another image":    {"replace", named(pod("tuppr", talosctlImage)), as(kubernetesOwn+"generic-garbage-collector", dry), "only what main declares"},
		"a stranger's Deployment":                {"create", runs("Deployment", "tuppr", tupprImage), as(aComputer, dry), "only what main declares"},
		"the Deployment changed":                 {"replace", noted(named(runs("Deployment", "tuppr", tupprImage))), as(aComputer, dry), "only what main declares"},
		"the Deployment brought back":            {"replace", with(of("autoscaling/v1", "Scale", "tuppr", "standing", map[string]any{"replicas": 2}), "status", map[string]any{"replicas": 0}), as(aComputer, "--raw", "/apis/apps/v1/namespaces/tuppr/deployments/standing/scale"), "only what main declares"},
		"a stranger's ReplicaSet":                {"create", runs("ReplicaSet", "tuppr", tupprImage), as(aComputer, dry), "only what main declares"},
		"a stranger's Job":                       {"create", job, as(aComputer, dry), "only what main declares"},
		"a Job of Flux's":                        {"create", job, as(fluxOwn+"helm-controller", dry), "only what main declares"},
		"a CronJob":                              {"create", cron, as(aComputer, dry), "only what main declares"},
		"a DaemonSet of Flux's":                  {"create", runs("DaemonSet", "tuppr", tupprImage), as(fluxOwn+"helm-controller", dry), "only what main declares"},
		"the older ReplicationController":        {"create", of("v1", "ReplicationController", "tuppr", "it", map[string]any{"selector": labels, "template": template(tupprImage)}), as(aComputer, dry), "only what main declares"},
		"another program, by Kubernetes itself":  {"create", pod("tuppr", "example.com/any@sha256:"+strings.Repeat("0", 64)), as(kubernetesOwn+"replicaset-controller", dry), "Only Tuppr and Talos's own command"},
		"another program that ends like Tuppr's": {"create", pod("tuppr", "example.com/"+tupprImage), as(kubernetesOwn+"replicaset-controller", dry), "Only Tuppr and Talos's own command"},
		"Talos's command by its tag alone":       {"create", pod("tuppr", "ghcr.io/siderolabs/talosctl:v1.14.9"), as(kubernetesOwn+"job-controller", dry), "Only Tuppr and Talos's own command"},
		"a program that runs before it":          {"create", first(pod("tuppr", tupprImage)), as(kubernetesOwn+"replicaset-controller", dry), "Only Tuppr and Talos's own command"},

		// What gets into something that runs, or becomes it.
		"a shell":                             {"create", map[string]any{}, as(aComputer, "--raw", pods+"/exec?command=sh"), "Nobody goes into a pod"},
		"a shell for the operator":            {"create", map[string]any{}, append([]string{"--raw", pods + "/exec?command=sh"}, operator...), "Nobody goes into a pod"},
		"attaching":                           {"create", map[string]any{}, as(aComputer, "--raw", pods+"/attach"), "Nobody goes into a pod"},
		"a container added to one that runs":  {"replace", added(standing), as(aComputer, "--raw", pods+"/ephemeralcontainers"), "Nobody goes into a pod"},
		"a token for a stranger":              {"create", aToken, as(aComputer, "--raw", token), "Only the machine that runs a pod"},
		"a token that never ends":             {"create", lasting, as(aComputer, dry), "No lasting token"},
		"a stranger's order":                  {"create", order("talosupgrade", nil), as(aComputer, dry), "main does not declare"},
		"a stranger's order of the other":     {"create", order("kubernetesupgrade", nil), as(aComputer, dry), "main does not declare"},
		"an order of Tuppr's own":             {"create", order("talosupgrade", nil), as(tuppr, dry), "main does not declare"},
		"an order changed":                    {"replace", named(order("talosupgrade", map[string]any{"force": true})), as(aComputer, dry), "main does not declare"},
		"an order changed by Tuppr":           {"replace", named(order("talosupgrade", map[string]any{"force": true})), as(tuppr, dry), "main does not declare"},
		"an order that brings programs":       {"create", order("talosupgrade", map[string]any{"hooks": map[string]any{"pre": []any{}}}), as(fluxOwn+"kustomize-controller", dry), "names programs to run"},
		"a machine told another version":      {"replace", named(machine("tuppr.home-operations.com/version")), as(aComputer, dry), "something other than what main"},
		"a machine told another image":        {"replace", named(machine("tuppr.home-operations.com/schematic")), as(aComputer, dry), "something other than what main"},
		"a machine told another place for it": {"create", machine("tuppr.home-operations.com/factory-url"), as(aComputer, dry), "something other than what main"},
	} {
		out, err := offered(tc.verb, tc.what, tc.as...)
		switch {
		case tc.refused == nobody && err != nil:
			t.Errorf("%s: it was refused, and an upgrade or the cluster needs it: %s", name, out)
		case tc.refused != nobody && err == nil:
			t.Errorf("%s: it was let in:\n%s", name, out)
		case tc.refused != nobody && !strings.Contains(oneLine(out), tc.refused):
			t.Errorf("%s: it was refused, and not with %q: %s", name, tc.refused, out)
		}
	}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// first is a pod with another program ahead of its own.
func first(pod map[string]any) map[string]any {
	spec := tupprsPod(tupprImage)
	spec.InitContainers = []corev1.Container{confined("before", "example.com/any:1")}
	return with(pod, "spec", spec)
}

// added is a pod that runs, with a container put into it.
func added(pod map[string]any) map[string]any {
	spec := tupprsPod(tupprImage)
	put := confined("added", "example.com/any:1")
	spec.EphemeralContainers = []corev1.EphemeralContainer{{EphemeralContainerCommon: corev1.EphemeralContainerCommon{
		Name: put.Name, Image: put.Image, SecurityContext: put.SecurityContext}}}
	return with(maps.Clone(pod), "spec", spec)
}
