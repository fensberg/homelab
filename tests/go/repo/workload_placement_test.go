package repo

import (
	"fmt"
	"homelab/contractor/config"
	"homelab/details/capacity"
	"sort"
	"strings"
	"testing"
)

// What a pod has to say about where it runs and how much it matters. The pods
// the charts make are read off the charts themselves: chart_pods_test.go.

// The canonical way this estate says "not on a machine holding quorum".
//
// Expressed as the absence of the control-plane role rather than the presence
// of a worker label, because Kubernetes sets the control-plane label itself
// and a label we invented would be one more thing that can go missing - and a
// selector on a missing label fails closed in the wrong direction, silently
// unschedulable rather than obviously wrong.
//
// These two synthetic nodes are what the affinity is evaluated against. A
// string comparison against the expected YAML would pass for a rule that had
// been rewritten into something equivalent-looking and wrong; running the
// selector cannot.
var (
	aControlPlaneNode = map[string]string{
		capacity.OSLabel:         "linux",
		config.ControlPlaneLabel: "",
	}
	aWorkerNode = map[string]string{capacity.OSLabel: "linux"}
)

func requestsAreComplete(t *testing.T, resources any) error {
	t.Helper()
	m, ok := resources.(map[string]any)
	if !ok {
		return fmt.Errorf("resources is not a mapping")
	}
	requests, ok := m["requests"].(map[string]any)
	if !ok {
		return fmt.Errorf("resources declares no requests")
	}
	var missing []string
	for _, want := range []string{"cpu", "memory"} {
		if v, ok := requests[want]; !ok || v == nil || v == "" {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("requests no %s", strings.Join(missing, " and no "))
	}
	return nil
}

// requiredNodeSelectorTerms digs the hard node affinity out of a pod-spec-ish
// mapping, or returns nil if there is not one.
func requiredNodeSelectorTerms(t *testing.T, podSpec map[string]any) []any {
	t.Helper()
	affinity, ok := podSpec["affinity"].(map[string]any)
	if !ok {
		return nil
	}
	nodeAffinity, ok := affinity[capacity.NodeAffinityKey].(map[string]any)
	if !ok {
		return nil
	}
	required, ok := nodeAffinity[capacity.RequiredKey].(map[string]any)
	if !ok {
		return nil
	}
	terms, _ := required[capacity.SelectorTermsKey].([]any)
	return terms
}

// declaredPriorityClasses is every priority class this repository creates.
func declaredPriorityClasses(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	// Found by a class it declares; every class in that file is read.
	_, classes := fluxObject(t, capacity.KindPriorityClass, "critical")
	for _, d := range classes {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		if err := as(d, &doc); err != nil {
			t.Fatalf("reading a priority class: %v", err)
		}
		if doc.Kind == capacity.KindPriorityClass {
			out[doc.Metadata.Name] = true
		}
	}
	if len(out) == 0 {
		t.Fatal("no PriorityClass is declared, so every priorityClassName in this repository points at nothing")
	}
	return out
}

// --- Flux's own controllers -------------------------------------------------

// Flux is not a HelmRelease and never was BestEffort, so it is checked apart
// from the charts' pods. Its generated manifest already carries requests and
// limits; what it does not carry is placement, and three of its four
// controllers - not four - carry a priority class.
//
// It reads the Deployments as they are deployed: Flux's install is rendered
// with this estate's patches already in it (`task render-flux-digests`, #963),
// and the one file is what Flux reconciles and what Talos creates at a build.
// So a patch that builds perfectly and covers three controllers, or none,
// because a Flux upgrade renamed one or added a fifth, is caught here on the
// objects themselves rather than inferred from the patches.
func TestEveryFluxControllerIsPlacedAndGivenAPriority(t *testing.T) {
	light(t)
	declared := declaredPriorityClasses(t)
	install, components := fluxObject(t, fluxInstallKind, fluxInstallName)

	// The install as it is deployed.
	type deployment struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Name string `yaml:"name"`
		} `yaml:"metadata"`
		Spec struct {
			Template struct {
				Spec map[string]any `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	deployments := map[string]map[string]any{}
	for _, d := range components {
		var doc deployment
		if err := as(d, &doc); err != nil {
			t.Fatalf("reading Flux's install: %v", err)
		}
		if doc.Kind == "Deployment" {
			deployments[doc.Metadata.Name] = doc.Spec.Template.Spec
		}
	}
	if len(deployments) == 0 {
		t.Fatalf("%s declares no Deployment, so this check is asserting nothing about Flux", install)
	}

	for _, name := range sortedKeys(deployments) {
		spec := deployments[name]

		priority, _ := spec[capacity.PriorityClassKey].(string)
		switch {
		case priority == "":
			t.Errorf(`the Flux controller %q ends up with no priority class.

Unclassified is priority zero, below every class declared here. Flux's own
manifest gives three of its controllers system-cluster-critical and leaves
notification-controller unclassified; %s is not covered by either that or a
patch in the render's inputs, from which %s is rendered.`, name, name, install)
		case strings.HasPrefix(priority, "system-"):
			// Upstream's own class on upstream's own components. Left alone
			// deliberately - see the overlay's comment.
		case !declared[priority]:
			t.Errorf("the Flux controller %q names the priority class %q, which no manifest here declares - so the pod would be refused admission rather than defaulted.", name, priority)
		}

		terms := requiredNodeSelectorTerms(t, spec)
		if terms == nil {
			t.Errorf(`the Flux controller %q in %s has no required node affinity.

A patch in the render's inputs is what puts Flux on the workers. A Flux
upgrade that renames a controller, or adds one, slips out from under a patch
without changing anything that fails a build.`, name, install)
			continue
		}
		if nodeAffinityAdmits(t, terms, aControlPlaneNode) {
			t.Errorf("the Flux controller %q would schedule onto a control-plane node.", name)
		}
		if !nodeAffinityAdmits(t, terms, aWorkerNode) {
			t.Errorf("the Flux controller %q would not schedule onto a worker either, which would leave the estate with nothing reconciling it.", name)
		}
	}
}

// Generic, so that it serves a map of any value type: one helper rather than
// two that sort the same way.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// dropsAllCapabilities accepts the two spellings a manifest actually uses -
// a block sequence and an inline list - and nothing else. "ALL" is compared
// exactly, because Kubernetes does not accept "all".
func dropsAllCapabilities(sc map[string]any) bool {
	caps, ok := sc["capabilities"].(map[string]any)
	if !ok {
		return false
	}
	drop, ok := caps["drop"].([]any)
	if !ok {
		return false
	}
	for _, c := range drop {
		if s, ok := c.(string); ok && s == "ALL" {
			return true
		}
	}
	return false
}
