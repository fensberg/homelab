package repo

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/details/flux"
	supplierslist "homelab/details/suppliers"
	"homelab/tests/parsed"
)

// What each chart makes of our settings, read off the pods themselves.
//
// A CHART TAKES A SETTING IT DOES NOT READ WITHOUT A WORD. No error, no
// warning and no event: the manifest says the pod has requests, and the pod
// has none. So our settings cannot be read to tell. A list of where each
// chart read each one had to be read again by a person at every version, and
// no chart's update could pass without one (#1409).
//
// The chart is asked instead. Its package is kept in the repository, brought
// by what moves it (scripts/procurement/chart-packages.go), and rendered here
// with our settings as they stand and no network. What a person still says is
// which pods are apart from a rule, and why.

// The rules every pod is held to, by the name an exception gives.
const (
	isSized             = "asks for processor and memory in every container"
	hasPriority         = "has a priority class declared here"
	leavesControlPlanes = "stays off the control planes and can run on a worker"
	isNotRoot           = "refuses to run as root"
	cannotRise          = "refuses privilege escalation"
	dropsAll            = "drops every capability"
)

var podRules = []string{isSized, hasPriority, leavesControlPlanes, isNotRoot, cannotRise, dropsAll}

// podsOf is each kind of object a chart here makes, with where in it a pod is
// described. None says the kind makes no pod. A kind that is not here is
// refused: nothing else would say whether it hides one.
var podsOf = map[string][][]string{
	"DaemonSet":   {{"spec", "template", "spec"}},
	"Deployment":  {{"spec", "template", "spec"}},
	"Job":         {{"spec", "template", "spec"}},
	"StatefulSet": {{"spec", "template", "spec"}},
	// The runners' controller makes two of one: the runner, and the listener
	// that asks GitHub for work.
	"AutoscalingRunnerSet": {{"spec", "template", "spec"}, {"spec", "listenerTemplate", "spec"}},
	// The Prometheus Operator makes these pods, and writes each container
	// itself: what is said here of the pod is all we can say.
	"Alertmanager": {{"spec"}},
	"Prometheus":   {{"spec"}},

	"CSIDriver":                      nil,
	"ClusterRole":                    nil,
	"ClusterRoleBinding":             nil,
	"ConfigMap":                      nil,
	deliveries.DefinitionKind:        nil,
	"Endpoints":                      nil,
	"GatewayClass":                   nil,
	"MutatingWebhookConfiguration":   nil,
	"PodMonitor":                     nil,
	"PrometheusRule":                 nil,
	"Role":                           nil,
	"RoleBinding":                    nil,
	"Secret":                         nil,
	"Service":                        nil,
	capacity.KindServiceAccount:      nil,
	"ServiceMonitor":                 nil,
	capacity.KindStorageClass:        nil,
	"ValidatingWebhookConfiguration": nil,
}

// thePod is what breaks a rule that is asked of a pod and not of a container.
const thePod = "the pod"

// excuse is why what it names, containers or the pod, does not keep a rule.
type excuse struct {
	Of  []string
	Why string
}

const (
	theOperators = "the Prometheus Operator writes the containers, and the chart has no setting that reaches one"
	theDriver    = "it mounts disks on the machine, which takes root and a privileged container"
	theChart     = "the chart reads no setting for its container (#315)"
)

// apart is each pod that does not keep a rule, with what of it does not and
// why. It covers that and nothing else, and one that keeps the rule after all
// is refused, so no excuse hides another thing or outlives its reason.
var apart = map[string]map[string]excuse{
	"kube-prometheus-stack DaemonSet/kube-prometheus-stack-prometheus-node-exporter": {
		leavesControlPlanes: {[]string{thePod}, "it measures every machine, and the control planes are the tightest of them"},
	},
	"kube-prometheus-stack Alertmanager/kube-prometheus-stack-alertmanager": {
		cannotRise: {[]string{thePod}, theOperators},
		dropsAll:   {[]string{thePod}, theOperators},
	},
	"kube-prometheus-stack Prometheus/kube-prometheus-stack-prometheus": {
		cannotRise: {[]string{thePod}, theOperators},
		dropsAll:   {[]string{thePod}, theOperators},
	},
	"openebs Deployment/openebs-localpv-provisioner": {
		isNotRoot:  {[]string{"openebs-localpv-provisioner"}, "its image names no user and runs as root, so it would not start (#315)"},
		cannotRise: {[]string{"openebs-localpv-provisioner"}, theChart},
		dropsAll:   {[]string{"openebs-localpv-provisioner"}, theChart},
	},
	"storage-driver DaemonSet/storage-driver-node": {
		hasPriority: {[]string{thePod}, "the chart gives it Kubernetes' own class for what a machine cannot do without"},
		isNotRoot:   {[]string{"storage-driver-node", "csi-node-driver-registrar", "liveness-probe"}, theDriver},
		cannotRise:  {[]string{"storage-driver-node"}, theDriver},
	},
	"tuppr Deployment/tuppr": {
		leavesControlPlanes: {[]string{thePod}, "it holds a key to every machine, as the control planes do and the workers must not, and its namespace sends it there (TestWhatHoldsTupprsKeyGoesToAControlPlane)"},
	},
}

// chartRelease is a HelmRelease as Flux applies it, with what it installs.
type chartRelease struct {
	Name, Namespace string
	Chart           flux.Chart
	Values          map[string]any
	// Tests is whether Flux runs the chart's own tests, which are pods too.
	Tests bool
}

// chartReleases is every HelmRelease Flux applies, with a stand-in for each
// value Flux fills in at a site.
func chartReleases(t *testing.T) []chartRelease {
	t.Helper()
	tree := repository(t)
	docs := fluxDocuments(t)
	given := settingsOf(t, tree, flux.StandInsPath)
	var out []chartRelease
	for _, doc := range docs {
		if doc["kind"] != flux.HelmRelease {
			continue
		}
		written, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var release struct {
			Metadata struct{ Name, Namespace string }
			Spec     struct{ Values map[string]any }
		}
		if err := yaml.Unmarshal([]byte(flux.StoodIn(string(written), given)), &release); err != nil {
			t.Fatal(err)
		}
		out = append(out, chartRelease{release.Metadata.Name, release.Metadata.Namespace, flux.ChartOf(doc, docs), release.Spec.Values, flux.RunsTests(doc)})
	}
	if len(out) == 0 {
		t.Fatal("Flux applies no HelmRelease, so this found nothing to ask")
	}
	return out
}

// settingsOf is a file of KEY=value lines.
func settingsOf(t *testing.T, tree *parsed.Tree, rel string) map[string]string {
	t.Helper()
	var out map[string]string
	if err := as(tree.Conftest(t, rel, "dotenv"), &out); err != nil {
		t.Fatalf("%s is not settings: %v", rel, err)
	}
	return out
}

// Each chart we install is here as its publisher packed it, at the version
// installed. Without that the test below reads the pods of another version,
// and is green on an update it never looked at. One no release installs is
// refused too: nothing would ever move it.
func TestEveryChartWeInstallIsKeptAtItsVersion(t *testing.T) {
	light(t)
	tree := repository(t)
	installed := map[string]bool{}
	for _, r := range chartReleases(t) {
		file := r.Chart.Package()
		installed[file] = true
		if !tree.Exists(file) {
			t.Errorf("%s installs the chart %s, and %s is not here.\n\nBring it with `task render-image-digests -- <the file that installs it>`.", r.Name, r.Chart.Name, file)
			continue
		}
		said, errs, err := tree.Invoke(parsed.Run{}, "helm", "show", "chart", parsed.Here(file))
		if err != nil {
			t.Errorf("%s is not a chart: %v\n%s", file, err, errs)
			continue
		}
		var packed struct{ Name, Version string }
		if err := yaml.Unmarshal(said, &packed); err != nil {
			t.Fatal(err)
		}
		if packed.Name != r.Chart.Name || packed.Version != r.Chart.Version {
			t.Errorf("%s installs %s %s, and %s is %s %s.\n\nWhat the chart makes would be read from another version. Bring the one installed with `task render-image-digests -- <the file that installs it>`.",
				r.Name, r.Chart.Name, r.Chart.Version, file, packed.Name, packed.Version)
		}
	}
	for _, file := range tracked(t, func(rel string) bool { return path.Dir(rel) == flux.ChartsPath }) {
		if !installed[file] {
			t.Errorf("%s is a chart no HelmRelease installs, so nothing moves it and nothing reads it. Take it out.", file)
		}
	}
}

// Every pod a chart makes of our settings is sized, placed, given a priority
// and held to run as little as it needs, or says why not.
func TestEveryPodAChartMakesKeepsOurRules(t *testing.T) {
	light(t)
	tree := repository(t)
	priorities := declaredPriorityClasses(t)
	kubernetes := settingsOf(t, tree, versionPins)[deliveries.KubernetesVersion]
	releases := chartReleases(t)

	seen := map[string]bool{}
	for _, r := range releases {
		pods := 0
		for _, doc := range rendered(t, tree, r, kubernetes) {
			kind, _ := doc["kind"].(string)
			paths, known := podsOf[kind]
			if !known {
				t.Errorf("%s makes a %s, and nothing here says whether that makes a pod. Say it in podsOf, with where the pod is described.", r.Name, kind)
			}
			metadata, _ := doc["metadata"].(map[string]any)
			for _, at := range paths {
				pods++
				pod, what := within(doc, at), fmt.Sprintf("%s %s/%s", r.Name, kind, metadata["name"])
				seen[what] = true
				broken := brokenRules(t, pod, priorities)
				for _, rule := range podRules {
					excused := apart[what][rule]
					for _, of := range slices.Sorted(maps.Keys(broken[rule])) {
						if !slices.Contains(excused.Of, of) {
							t.Errorf("%s does not keep the rule that a pod %s: %s %s.\n\nIt is described at %s of what the chart makes. A chart takes a setting it does not read without a word, so ours may be at a path this version does not read.",
								what, rule, of, broken[rule][of], strings.Join(at, "."))
						}
					}
					for _, of := range excused.Of {
						if broken[rule][of] == "" {
							t.Errorf("%s: %s is excused from the rule that a pod %s, because %s, and keeps it. Take the excuse out.", what, of, rule, excused.Why)
						}
					}
				}
			}
		}
		if pods == 0 {
			t.Errorf("%s makes no pod, so nothing it installs was looked at", r.Name)
		}
	}
	for _, what := range slices.Sorted(maps.Keys(apart)) {
		if !seen[what] {
			t.Errorf("%s is excused from a rule and no chart makes it. Take the excuse out.", what)
		}
	}
}

// Every image a chart runs has somewhere its flaws are announced.
//
// A chart brings programs nobody chose, and an update can bring a new one.
// The night looks each up, and one with nowhere to look fails it, which is
// after the merge that brought it (2026-12-31). So the pull request is asked
// first: replace the program, or say whose project speaks for it.
func TestEveryImageAChartRunsHasSomewhereItsFlawsAreAnnounced(t *testing.T) {
	light(t)
	tree := repository(t)
	entries := tree.Announcements(t)
	kubernetes := settingsOf(t, tree, versionPins)[deliveries.KubernetesVersion]
	for _, r := range chartReleases(t) {
		images := flux.ImagesRunBy(madeOf(t, tree, r, kubernetes))
		if len(images) == 0 {
			t.Errorf("%s runs no image that could be read, so none was asked about", r.Name)
		}
		for _, image := range images {
			if _, known := supplierslist.PlaceOf("docker", image.Name, entries); !known {
				t.Errorf("%s runs %s %s, and nowhere its vulnerabilities are announced is known.\n\nReplace it, or name its project under advisories: in %s.",
					r.Name, image.Name, image.Tag, supplierslist.Path)
			}
		}
	}
}

// rendered is what a release's chart makes of our settings, each object by
// itself.
func rendered(t *testing.T, tree *parsed.Tree, r chartRelease, kubernetes string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, doc := range fixtureDocuments(t, madeOf(t, tree, r, kubernetes)) {
		if m, ok := doc.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// madeOf is what a release's chart makes of our settings, as Helm writes it.
func madeOf(t *testing.T, tree *parsed.Tree, r chartRelease, kubernetes string) string {
	t.Helper()
	settings, err := yaml.Marshal(flux.Answered(r.Chart.Name, r.Values))
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"template", r.Name, parsed.Here(r.Chart.Package()), "--namespace", r.Namespace, "--values", "-",
		flux.KubernetesFlag, kubernetes, "--api-versions", "monitoring.coreos.com/v1"}
	if !r.Tests {
		args = append(args, flux.SkipTestsFlag)
	}
	made, errs, err := tree.Invoke(parsed.Run{Stdin: string(settings)}, "helm", args...)
	if err != nil {
		t.Errorf("%s does not render with our settings: %v\n%s", r.Name, err, errs)
		return ""
	}
	return string(made)
}

func within(doc map[string]any, at []string) map[string]any {
	for _, key := range at {
		doc, _ = doc[key].(map[string]any)
	}
	return doc
}

// brokenRules is what of a pod does not keep each rule, and how.
func brokenRules(t *testing.T, pod map[string]any, priorities map[string]bool) map[string]map[string]string {
	t.Helper()
	broken := map[string]map[string]string{}
	says := func(rule, of, how string) {
		if broken[rule] == nil {
			broken[rule] = map[string]string{}
		}
		broken[rule][of] = how
	}
	if priority, _ := pod[capacity.PriorityClassKey].(string); !priorities[priority] {
		says(hasPriority, thePod, fmt.Sprintf("has the class %q", priority))
	}
	switch terms := requiredNodeSelectorTerms(t, pod); {
	case terms == nil:
		says(leavesControlPlanes, thePod, "has no required node affinity")
	case nodeAffinityAdmits(t, terms, aControlPlaneNode):
		says(leavesControlPlanes, thePod, "may run on a control plane")
	case !nodeAffinityAdmits(t, terms, aWorkerNode):
		says(leavesControlPlanes, thePod, "cannot run on a worker")
	}

	var containers []any
	for _, key := range []string{"containers", capacity.InitContainersKey} {
		some, _ := pod[key].([]any)
		containers = append(containers, some...)
	}
	if len(containers) == 0 {
		// An operator's: it is sized as a whole, and has no container to ask.
		containers = []any{map[string]any{"name": thePod, "resources": pod["resources"]}}
	}
	whole, _ := pod["securityContext"].(map[string]any)
	for _, c := range containers {
		container, _ := c.(map[string]any)
		name, _ := container["name"].(string)
		own, _ := container["securityContext"].(map[string]any)
		if unsized := requestsAreComplete(t, container["resources"]); unsized != nil {
			says(isSized, name, unsized.Error())
		}
		refuses, said := own["runAsNonRoot"]
		if !said {
			refuses = whole["runAsNonRoot"]
		}
		if refuses != true {
			says(isNotRoot, name, "may run as root")
		}
		if own["allowPrivilegeEscalation"] != false {
			says(cannotRise, name, "may escalate")
		}
		if !dropsAllCapabilities(own) {
			says(dropsAll, name, "keeps some")
		}
	}
	return broken
}
