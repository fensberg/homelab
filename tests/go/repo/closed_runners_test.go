package repo

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/details/facts"
)

// A converge runs in a runner's pod, with the vault's token and the cluster's
// own admin credential. So a pod starts there only for a job GitHub hands out,
// nobody goes into one, and nobody has the runners' controller start another.
// Asked of a real API server, which is what will answer.
func TestNobodyStartsAnythingBesideAConverge(t *testing.T) {
	heavy(t, "starts an API server and asks it as each of those who could try")
	t.Parallel()
	const (
		group            = "actions.github.com"
		runners, system  = facts.RunnerNamespacesRunners, facts.RunnerNamespacesSystem
		systems          = "system:serviceaccount:" + system + ":"
		controller       = systems + "gha-runner-scale-set-controller-gha-rs-controller"
		listener         = systems + "homelab-listener"
		dry              = capacity.DryRunOnServer
		standing         = "standing"
		starts, goesInto = "only a job that GitHub hands out", "Only the operator goes into a pod"
		tokens, lastings = "Only the machine that runs a pod", "No lasting token"
	)
	offered, made := aClusterOfComputers(t, group, "Namespaced", "AutoscalingRunnerSet", "AutoscalingListener", "EphemeralRunnerSet", capacity.OneJob)
	for _, namespace := range []string{runners, system} {
		made(of("v1", "Namespace", "", namespace, nil))
	}
	for _, namespace := range []string{runners, system, "default"} {
		made(of("v1", capacity.KindServiceAccount, namespace, "it", nil))
	}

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
	order := func(kind, namespace, name string, many int) map[string]any {
		return of(group+"/v1alpha1", kind, namespace, name, map[string]any{"replicas": many})
	}
	noted := func(o map[string]any) map[string]any {
		o["metadata"].(map[string]any)["annotations"] = map[string]any{"seen": "yes"}
		return o
	}
	once := says("any:1")
	once.RestartPolicy = corev1.RestartPolicyNever
	job := func(namespace string) map[string]any {
		return of("batch/v1", "Job", namespace, "it", map[string]any{"template": map[string]any{"spec": once}})
	}
	for _, namespace := range []string{runners, system} {
		made(pod(namespace, standing, "it:1"))
		made(runs("Deployment", namespace, standing, "it:1"))
	}
	made(order("EphemeralRunnerSet", runners, standing, 1))

	path, docs := fluxObject(t, deliveries.AdmissionPolicyKind, "closed-runners")
	for _, doc := range docs {
		if out, err := offered("create", doc); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, out)
		}
	}
	untilRefused(t, offered, map[string]map[string]any{starts: pod(system, "it", "any:1")})

	aToken := of("authentication.k8s.io/v1", "TokenRequest", "", "", map[string]any{"audiences": nil})
	put := says("it:1")
	put.EphemeralContainers = []corev1.EphemeralContainer{{EphemeralContainerCommon: corev1.EphemeralContainerCommon{Name: "added", Image: "any:1"}}}

	cases := map[string]asked{
		"the controller makes a runner's pod":       {"create", pod(runners, "it", "it:1"), by(controller, dry), nobody},
		"the controller makes the listener's pod":   {"create", pod(system, "it", "it:1"), by(controller, dry), nobody},
		"Flux makes the controller's Deployment":    {"create", runs("Deployment", system, "it", "it:1"), by(fluxOwn+"helm-controller", dry), nobody},
		"Kubernetes makes its ReplicaSet":           {"create", runs("ReplicaSet", system, "it", "it:1"), by(kubernetesOwn+"deployment-controller", dry), nobody},
		"Kubernetes makes the controller's pod":     {"create", pod(system, "it", "it:1"), by(kubernetesOwn+"replicaset-controller", dry), nobody},
		"Flux declares a set of runners":            {"create", order("AutoscalingRunnerSet", runners, "it", 1), by(fluxOwn+"helm-controller", dry), nobody},
		"the controller asks for a listener":        {"create", order("AutoscalingListener", system, "it", 1), by(controller, dry), nobody},
		"the listener asks for one runner more":     {"replace", order("EphemeralRunnerSet", runners, standing, 2), by(listener, dry), nobody},
		"the runner's own Secret":                   {"create", of("v1", "Secret", runners, "it", nil), by(controller, dry), nobody},
		"a stranger's pod elsewhere":                {"create", pod("default", "it", "any:1"), by(aComputer, dry), nobody},
		"a stranger's Job elsewhere":                {"create", job("default"), by(aComputer, dry), nobody},
		"a token elsewhere":                         {"create", aToken, by(aComputer, "--raw", "/api/v1/namespaces/default/serviceaccounts/it/token"), nobody},
		"a stranger's order for runners":            {"create", order("AutoscalingRunnerSet", runners, "it", 1), by(aComputer, dry), starts},
		"a stranger's order from its own namespace": {"create", order("AutoscalingRunnerSet", "default", "it", 1), by(aComputer, dry), starts},
		"a stranger's order for one runner":         {"create", order(capacity.OneJob, runners, "it", 1), by(aComputer, dry), starts},
		"a stranger's order for a listener":         {"create", order("AutoscalingListener", system, "it", 1), by(aComputer, dry), starts},
		"an order changed":                          {"replace", order("EphemeralRunnerSet", runners, standing, 9), by(aComputer, dry), starts},
		"a pod of a runner's":                       {"create", pod(runners, "it", "any:1"), by("system:serviceaccount:"+runners+":it", dry), starts},
		"a runner's pod by the listener":            {"create", pod(runners, "it", "any:1"), by(listener, dry), starts},
		"Kubernetes makes a pod beside a converge":  {"create", pod(runners, "it", "any:1"), by(kubernetesOwn+"replicaset-controller", dry), starts},
	}
	for _, namespace := range []string{runners, system} {
		into := func(how string) []string {
			return []string{"--raw", "/api/v1/namespaces/" + namespace + "/pods/" + standing + how}
		}
		token := []string{"--raw", "/api/v1/namespaces/" + namespace + "/serviceaccounts/it/token"}
		lasting := with(of("v1", "Secret", namespace, "lasting", nil), "type", "kubernetes.io/service-account-token")
		lasting["metadata"].(map[string]any)["annotations"] = map[string]any{"kubernetes.io/service-account.name": "it"}
		for what, tc := range map[string]asked{
			"a machine asks for its pod's token": {"create", aToken, append([]string{"--as=system:node:wk-1", "--as-group=system:nodes", "--as-group=computers"}, token...), nobody},
			"the operator makes a pod":           {"create", pod(namespace, "it", "it:1"), append([]string{dry}, operator...), nobody},
			"a note on a pod":                    {"replace", noted(pod(namespace, standing, "it:1")), by(aComputer, dry), nobody},

			"a stranger's pod":                   {"create", pod(namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a pod given another image":          {"replace", pod(namespace, standing, "any:1"), by(aComputer, dry), starts},
			"a stranger's Deployment":            {"create", runs("Deployment", namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a Deployment given another image":   {"replace", runs("Deployment", namespace, standing, "any:1"), by(aComputer, dry), starts},
			"a stranger's DaemonSet":             {"create", runs("DaemonSet", namespace, "it", "any:1"), by(aComputer, dry), starts},
			"a stranger's Job":                   {"create", job(namespace), by(aComputer, dry), starts},
			"a shell":                            {"create", map[string]any{}, by(aComputer, into("/exec?command=sh")...), goesInto},
			"a shell for the controller":         {"create", map[string]any{}, by(controller, into("/exec?command=sh")...), goesInto},
			"attaching":                          {"create", map[string]any{}, by(aComputer, into("/attach")...), goesInto},
			"a container added to one that runs": {"replace", of("v1", capacity.KindPod, namespace, standing, put), by(aComputer, into("/ephemeralcontainers")...), goesInto},
			"a stranger's token":                 {"create", aToken, by(aComputer, token...), tokens},
			"a token that never ends":            {"create", lasting, by(aComputer, dry), lastings},
		} {
			cases[what+", in "+namespace] = tc
		}
	}
	answers(t, offered, cases)
}
