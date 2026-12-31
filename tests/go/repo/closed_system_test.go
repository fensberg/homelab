package repo

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/details/flux"
)

// Flux may do everything in the cluster, and Kubernetes' own controllers make a
// pod for whoever may ask. So nobody becomes one of them, whatever rights they
// hold, and nobody has Flux do what main did not declare. What the cluster
// needs to start and mend itself is let in, because a rule that is wrong here
// stops the site. Asked of a real API server, which is what will answer.
func TestNobodyBecomesFluxOrAControllerOfKubernetes(t *testing.T) {
	heavy(t, "starts an API server and asks it as each of those who could try")
	t.Parallel()
	const group = "helm.toolkit.fluxcd.io"
	offered, made := aClusterOfComputers(t, group, "Namespaced", flux.HelmRelease)
	made(of("v1", "Namespace", "", "flux-system", nil))
	for _, name := range []string{"flux-system", "kube-system", "default"} {
		made(of("v1", capacity.KindServiceAccount, name, "it", nil))
	}
	const dry = capacity.DryRunOnServer

	labels := map[string]any{"app": "it"}
	says := func(image string) corev1.PodSpec {
		return corev1.PodSpec{ServiceAccountName: "it", AutomountServiceAccountToken: new(false), RestartPolicy: corev1.RestartPolicyAlways,
			Containers: []corev1.Container{{Name: "it", Image: image}}}
	}
	pod := func(namespace, name, image string) map[string]any {
		return of("v1", capacity.KindPod, namespace, name, says(image))
	}
	runs := func(kind, namespace, name, image string) map[string]any {
		return of("apps/v1", kind, namespace, name, map[string]any{"selector": map[string]any{"matchLabels": labels},
			"template": map[string]any{"metadata": map[string]any{"labels": labels}, "spec": says(image)}})
	}
	noted := func(o map[string]any) map[string]any {
		o["metadata"].(map[string]any)["annotations"] = map[string]any{"seen": "yes"}
		return o
	}
	// A release, and what it says of the account it is installed as.
	release := func(namespace, account string) map[string]any {
		return of(group+"/v1alpha1", flux.HelmRelease, namespace, "it", json.RawMessage(`{"interval": "1h"`+account+`}`))
	}
	const itself, namesNone, namesEmpty = `, "serviceAccountName": "it"`, ``, `, "serviceAccountName": ""`
	const standing = "standing"
	for _, namespace := range []string{"flux-system", "kube-system"} {
		made(pod(namespace, standing, "it:1"))
		made(runs("Deployment", namespace, standing, "it:1"))
		made(of("v1", "ConfigMap", namespace, "cilium-config", nil))
	}

	path, docs := fluxObject(t, deliveries.AdmissionPolicyKind, "closed-system")
	for _, doc := range docs {
		if out, err := offered("create", doc); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, out)
		}
	}
	once := says("any:1")
	once.RestartPolicy = corev1.RestartPolicyNever
	const starts, asFlux = "only what main declares starts there", "with rights that are everything"
	untilRefused(t, offered, map[string]map[string]any{
		starts: pod("flux-system", "it", "it:1"),
		asFlux: release("flux-system", itself),
	})

	token := func(namespace, account string) []string {
		return []string{"--raw", "/api/v1/namespaces/" + namespace + "/serviceaccounts/" + account + "/token"}
	}
	aToken := of("authentication.k8s.io/v1", "TokenRequest", "", "", map[string]any{"audiences": nil})
	for _, account := range []string{"replicaset-controller", "node-controller"} {
		made(of("v1", capacity.KindServiceAccount, "kube-system", account, nil))
	}
	made(of("v1", capacity.KindServiceAccount, "flux-system", "kustomize-controller", nil))
	into := func(namespace, how string) []string {
		return []string{"--raw", "/api/v1/namespaces/" + namespace + "/pods/" + standing + how}
	}
	lasting := with(of("v1", "Secret", "flux-system", "lasting", nil), "type", "kubernetes.io/service-account-token")
	lasting["metadata"].(map[string]any)["annotations"] = map[string]any{"kubernetes.io/service-account.name": "kustomize-controller"}
	put := says("it:1")
	put.EphemeralContainers = []corev1.EphemeralContainer{{EphemeralContainerCommon: corev1.EphemeralContainerCommon{Name: "added", Image: "any:1"}}}
	const operatorsOnly = "Only the operator goes into a pod"
	const programs = "Whoever holds this account's token is the program"

	cases := map[string]asked{
		"a machine asks for Flux's token, for its pod": {"create", aToken, append([]string{"--as=system:node:wk-1", "--as-group=system:nodes", "--as-group=computers"}, token("flux-system", "kustomize-controller")...), nobody},
		"Kubernetes asks for its controller's token":   {"create", aToken, by("system:kube-controller-manager", token("kube-system", "replicaset-controller")...), nobody},
		"a cloud controller asks for its worker's":     {"create", aToken, by(kubernetesOwn+"cloud-controller", token("kube-system", "node-controller")...), nobody},
		"Cilium's operator keeps its settings":         {"replace", with(of("v1", "ConfigMap", "kube-system", "cilium-config", nil), "data", map[string]any{"it": "is"}), by(kubernetesOwn+"cilium-operator", dry), nobody},
		"another setting for Cilium's operator":        {"create", of("v1", "ConfigMap", "kube-system", "it", nil), by(kubernetesOwn+"cilium-operator", dry), starts},
		"a stranger's Secret elsewhere":                {"create", of("v1", "Secret", "default", "it", nil), by(aComputer, dry), nobody},
		"a token elsewhere":                            {"create", aToken, by(aComputer, token("default", "it")...), nobody},
		"Flux declares a release":                      {"create", release("default", namesNone), by(fluxOwn+"kustomize-controller", dry), nobody},
		"Flux notes how far a release is":              {"create", release("flux-system", namesNone), by(fluxOwn+"helm-controller", dry), nobody},
		"an application's release as its own account":  {"create", release("default", itself), by(fluxOwn+"application-it", dry), nobody},
		"the operator's release":                       {"create", release("flux-system", namesNone), append([]string{dry}, operator...), nobody},
		"a stranger's pod elsewhere":                   {"create", pod("default", "it", "any:1"), by(aComputer, dry), nobody},
		"a stranger's Deployment elsewhere":            {"create", runs("Deployment", "default", "it", "any:1"), by(aComputer, dry), nobody},

		"Flux's token for a cloud controller":               {"create", aToken, by(kubernetesOwn+"cloud-controller", token("flux-system", "kustomize-controller")...), programs},
		"a controller's token for a cloud controller":       {"create", aToken, by(kubernetesOwn+"cloud-controller", token("kube-system", "replicaset-controller")...), programs},
		"Flux's token for another part of Flux":             {"create", aToken, by(fluxOwn+"notification-controller", token("flux-system", "kustomize-controller")...), programs},
		"a token of Flux's that never ends":                 {"create", lasting, by(aComputer, dry), starts},
		"an application's release that names no account":    {"create", release("default", namesNone), by(fluxOwn+"application-it", dry), asFlux},
		"an application's release in Flux's own namespace":  {"create", release("flux-system", itself), by(fluxOwn+"application-it", dry), asFlux},
		"an application's release that names an empty one":  {"create", release("default", namesEmpty), by(fluxOwn+"application-it", dry), asFlux},
		"a pod of an application's in Flux's own namespace": {"create", pod("flux-system", "it", "any:1"), by(fluxOwn+"application-it", dry), starts},
	}
	for _, namespace := range []string{"flux-system", "kube-system"} {
		for what, tc := range map[string]asked{
			"Flux updates a Deployment":           {"replace", runs("Deployment", namespace, standing, "it:2"), by(fluxOwn+"kustomize-controller", dry), nobody},
			"Kubernetes makes a ReplicaSet":       {"create", runs("ReplicaSet", namespace, "it", "it:1"), by(kubernetesOwn+"deployment-controller", dry), nobody},
			"Kubernetes makes a ReplicaSet's pod": {"create", pod(namespace, "it", "it:1"), by(kubernetesOwn+"replicaset-controller", dry), nobody},
			"Kubernetes makes a DaemonSet's pod":  {"create", pod(namespace, "it", "it:1"), by(kubernetesOwn+"daemon-set-controller", dry), nobody},
			"Kubernetes keeps a DaemonSet's past": {"create", with(with(of("apps/v1", "ControllerRevision", namespace, "it", nil), "revision", 1), "data", map[string]any{}), by(kubernetesOwn+"daemon-set-controller", dry), nobody},
			"a machine shows what it runs":        {"create", pod(namespace, "it", "it:1"), []string{dry, "--as=system:node:wk-1", "--as-group=system:nodes", "--as-group=computers"}, nobody},
			"Talos makes a Deployment":            {"create", runs("Deployment", namespace, "it", "it:1"), []string{dry, "--as=talos:admin", "--as-group=system:masters"}, nobody},
			"the operator makes a pod":            {"create", pod(namespace, "it", "it:1"), append([]string{dry}, operator...), nobody},
			"a note on a pod":                     {"replace", noted(pod(namespace, standing, "it:1")), by(aComputer, dry), nobody},
			"Flux writes a Secret":                {"create", of("v1", "Secret", namespace, "it", nil), by(fluxOwn+"kustomize-controller", dry), nobody},
			"Kubernetes writes its authority":     {"create", of("v1", "ConfigMap", namespace, "it", nil), by(kubernetesOwn+"root-ca-cert-publisher", dry), nobody},
			"a stranger's Secret":                 {"create", of("v1", "Secret", namespace, "it", nil), by(aComputer, dry), starts},
			"a stranger's ConfigMap":              {"create", of("v1", "ConfigMap", namespace, "it", nil), by(aComputer, dry), starts},
			"a setting changed":                   {"replace", with(of("v1", "ConfigMap", namespace, "cilium-config", nil), "data", map[string]any{"enable-policy": "never"}), by(aComputer, dry), starts},

			"a stranger's pod":                   {"create", pod(namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a pod given another image":          {"replace", pod(namespace, standing, "any:1"), by(aComputer, dry), starts},
			"a stranger's Deployment":            {"create", runs("Deployment", namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a Deployment given another image":   {"replace", runs("Deployment", namespace, standing, "any:1"), by(aComputer, dry), starts},
			"a stranger's ReplicaSet":            {"create", runs("ReplicaSet", namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a stranger's DaemonSet":             {"create", runs("DaemonSet", namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a stranger's StatefulSet":           {"create", runs("StatefulSet", namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a stranger's Job":                   {"create", of("batch/v1", "Job", namespace, "it", map[string]any{"template": map[string]any{"spec": once}}), by(aComputer, dry), starts},
			"a shell":                            {"create", map[string]any{}, by(aComputer, into(namespace, "/exec?command=sh")...), operatorsOnly},
			"attaching":                          {"create", map[string]any{}, by(aComputer, into(namespace, "/attach")...), operatorsOnly},
			"a container added to one that runs": {"replace", of("v1", capacity.KindPod, namespace, standing, put), by(aComputer, into(namespace, "/ephemeralcontainers")...), operatorsOnly},
		} {
			cases[what+", in "+namespace] = tc
		}
	}
	answers(t, offered, cases)
}
