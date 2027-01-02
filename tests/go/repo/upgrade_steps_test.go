package repo

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/details/flux"
)

// An upgrade goes one step at a time, as the site's Flux applies it.
//
// A step is a layer that says it is part of an upgrade. What makes it a step
// and not one more layer is that it is done only when its order is, that the
// next one waits for it, and that nothing else does. Each is a line in a
// manifest, and without it everything still applies: every machine is then
// moved at once, or a converge waits for what comes after itself.
func TestAnUpgradeGoesOneStepAtATime(t *testing.T) {
	light(t)
	tree := repository(t)
	sites := 0
	for _, rel := range tracked(t, func(rel string) bool {
		return strings.HasPrefix(rel, "clusters/") && strings.HasSuffix(rel, "/upgrades.yaml")
	}) {
		sites++
		orders := map[string][]map[string]any{}
		layers := siteLayers(t, rel[:strings.LastIndex(rel, "/")])
		for _, l := range layers {
			if l.step() {
				orders[l.Metadata.Name] = mappings(t, tree, strings.TrimPrefix(l.Spec.Path, "./")+"/order.yaml")
			}
		}
		for _, problem := range stepProblems(layers, orders) {
			t.Errorf("%s: %s", rel, problem)
		}
	}
	if sites == 0 {
		t.Error("no site has an upgrade written down, so no step was read")
	}
}

// What a step has to say of its order before the next one begins.
const orderIsDone = "has(status.phase) && status.phase == 'Completed'"

// The word that what ran the site's tests leaves, for the version they passed on.
const testsPassed = "tests-passed-${TALOS_VERSION}"

// What a step has to say of the one before it. Flux itself asks only that it is
// done and that its definition is the one that was applied. New versions arrive
// as values, so an upgrade before this one would do, and Kubernetes moved before
// the machines in the trial (#1520). So each step holds its versions in its
// definition, and the one before it is done only with the same ones.
const doneWithTheSame = "has(dep.status.observedGeneration) && dep.status.observedGeneration == dep.metadata.generation" +
	" && has(dep.status.conditions) && dep.status.conditions.exists(c, c.type == 'Ready' && c.status == 'True')" +
	" && dep.spec.postBuild.substitute == self.spec.postBuild.substitute"

type checked struct{ Kind, Name, Current string }

type fluxLayer struct {
	Kind     string
	Metadata struct {
		Name   string
		Labels map[string]string
	}
	Spec struct {
		Path      string
		Wait      bool
		Suspend   bool
		DependsOn []struct {
			Name  string
			Ready string `yaml:"readyExpr"`
		} `yaml:"dependsOn"`
		PostBuild struct {
			Substitute     map[string]string
			SubstituteFrom []any `yaml:"substituteFrom"`
		} `yaml:"postBuild"`
		Checks []checked `yaml:"healthChecks"`
		Exprs  []checked `yaml:"healthCheckExprs"`
	}
}

func (l fluxLayer) step() bool { return l.Metadata.Labels[flux.PartOf] == flux.Upgrades }

// siteLayers is every layer a site's entry declares.
func siteLayers(t *testing.T, site string) []fluxLayer {
	t.Helper()
	tree := repository(t)
	var out []fluxLayer
	for _, rel := range tracked(t, func(rel string) bool {
		return strings.HasPrefix(rel, site+"/") && strings.HasSuffix(rel, ".yaml")
	}) {
		for _, doc := range mappings(t, tree, rel) {
			var l fluxLayer
			if doc["kind"] != flux.Kustomization || !strings.HasPrefix(fmt.Sprint(doc["apiVersion"]), flux.KustomizeAPI) {
				continue
			}
			if err := as(doc, &l); err != nil {
				t.Fatalf("%s: %v", rel, err)
			}
			out = append(out, l)
		}
	}
	return out
}

func stepProblems(layers []fluxLayer, orders map[string][]map[string]any) []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	steps := map[string]bool{}
	for _, l := range layers {
		steps[l.Metadata.Name] = l.step()
	}
	var first []string
	followed := map[string]string{}
	for _, l := range layers {
		name := l.Metadata.Name
		var after []string
		for _, d := range l.Spec.DependsOn {
			if steps[d.Name] {
				after = append(after, d.Name)
				if l.step() && d.Ready != doneWithTheSame {
					say("%s takes %s for done as it was before the versions changed, so it may go before its turn", name, d.Name)
				}
			}
		}
		if !l.step() {
			if len(after) > 0 {
				say("%s waits for %s, which is not done until after a converge, and a converge waits for it", name, strings.Join(after, ", "))
			}
			continue
		}
		if l.Spec.Suspend {
			say("%s is held, so Flux gives no order and no machine is ever upgraded", name)
		}
		if len(l.Spec.PostBuild.SubstituteFrom) > 0 {
			say("%s reads values that are not in its definition, and the step after it cannot tell that they changed", name)
		}
		for _, v := range []string{deliveries.TalosVersion, "TALOSCTL_TAG", deliveries.KubernetesVersion} {
			if got := l.Spec.PostBuild.Substitute[v]; got != "${"+v+"}" {
				say("%s holds %q as its %s, and not what the site's release declares", name, got, v)
			}
		}
		switch len(after) {
		case 0:
			first = append(first, name)
			if !slices.ContainsFunc(l.Spec.Checks, func(c checked) bool { return c.Kind == "ConfigMap" && c.Name == testsPassed }) {
				say("%s is done before the site's tests have passed (%s), so the machines after it move whatever the first one broke", name, testsPassed)
			}
		case 1:
			if other := followed[after[0]]; other != "" {
				say("%s and %s both begin when %s is done", other, name, after[0])
			}
			followed[after[0]] = name
		default:
			say("%s waits for %d steps, and they go one after another", name, len(after))
		}
		if len(orders[name]) != 1 {
			say("%s gives %d orders, and a step is one", name, len(orders[name]))
			continue
		}
		order := orders[name][0]
		metadata, _ := order["metadata"].(map[string]any)
		kind, called := fmt.Sprint(order["kind"]), fmt.Sprint(metadata["name"])
		if !l.Spec.Wait && !slices.ContainsFunc(l.Spec.Checks, func(c checked) bool { return c.Kind == kind && c.Name == called }) {
			say("%s does not wait for its order %s, so the next step begins at once", name, called)
		}
		if !slices.ContainsFunc(l.Spec.Exprs, func(c checked) bool { return c.Kind == kind && c.Current == orderIsDone }) {
			say("%s does not say when a %s is done, so one that has only begun would do", name, kind)
		}
	}
	if len(first) != 1 {
		say("%d steps wait for no other (%s), and one machine goes first", len(first), strings.Join(first, ", "))
	}
	return out
}

// The site's tests are run with one machine moved, so no other order may pick
// that machine: Tuppr takes a machine to the version its order names, up or
// down, and the order after it names the old one until the tests have passed.
// And no order says a version itself: a site is upgraded by its release.
func TestNoUpgradeOrderUndoesAnother(t *testing.T) {
	light(t)
	picked := map[string]map[string]any{}
	for _, doc := range fluxDocuments(t) {
		kind := fmt.Sprint(doc["kind"])
		if kind != "TalosUpgrade" && kind != "KubernetesUpgrade" {
			continue
		}
		spec := within(doc, []string{"spec"})
		name := fmt.Sprint(within(doc, []string{"metadata"})["name"])
		want, of := "${TALOS_VERSION}", "talos"
		if kind == "KubernetesUpgrade" {
			want, of = "v${KUBERNETES_VERSION}", "kubernetes"
		} else {
			picked[name] = within(spec, []string{capacity.NodeSelectorKey})
		}
		if got := within(spec, []string{of})["version"]; got != want {
			t.Errorf("the order %s is for %v, and not for what the site's release declares (%s)", name, got, want)
		}
		if got := within(spec, []string{"talosctl", "image"})["tag"]; got != "${TALOSCTL_TAG}" {
			t.Errorf("the order %s runs talosctl at %v, and not the one of the site's release", name, got)
		}
	}
	const machine = capacity.HostnameLabel
	if got := fmt.Sprint(picked["first-machine"]); got != fmt.Sprint(map[string]any{"matchLabels": map[string]any{machine: "${UPGRADED_FIRST}"}}) {
		t.Errorf("the first order picks %s, and not the one machine the site's release names", got)
	}
	others := fmt.Sprint(picked["other-machines"][capacity.MatchExpressionsKey])
	for what, rule := range map[string]map[string]any{
		"the machine that went first, and would take it back": {"key": machine, "operator": "NotIn", "values": []any{"${UPGRADED_FIRST}"}},
		"an untrusted zone's machines, which are built again": {"key": "${UNTRUSTED_ZONE}", "operator": capacity.HasNoLabel},
	} {
		if !strings.Contains(others, fmt.Sprint(rule)) {
			t.Errorf("the order for the other machines picks %s", what)
		}
	}
	if len(picked) != 2 {
		t.Errorf("%d orders move machines, and two were looked at", len(picked))
	}
}

// A step of an upgrade is unfinished while one is due, so the roll's look at the
// site and the alert on a layer leave the steps out, by the one label there is.
// The converge and the integration tests read that label from where it is
// written (flux.Upgrades); a playbook and a query each write it again.
func TestWhatWaitsForEveryLayerLeavesOutAnUpgrade(t *testing.T) {
	light(t)
	without := flux.PartOf + "!=" + flux.Upgrades
	looked := 0
	const health = "management/roll/tasks/health.yml"
	for _, doc := range repository(t).YAMLDocuments(t, health) {
		tasks, _ := doc.([]any)
		for _, one := range tasks {
			task, _ := one.(map[string]any)
			if !strings.Contains(fmt.Sprint(task["loop"]), flux.KustomizeAPI) {
				continue
			}
			looked++
			if got := fmt.Sprint(within(task, []string{"kubernetes.core.k8s_info"})["label_selectors"]); got != "["+without+"]" {
				t.Errorf("%s: the site's health waits for layers by %s, and not %s: it would wait for an upgrade that comes after it", health, got, without)
			}
		}
	}
	for _, doc := range fluxDocuments(t) {
		groups, _ := within(doc, []string{"spec"})["groups"].([]any)
		for _, g := range groups {
			group, _ := g.(map[string]any)
			rules, _ := group["rules"].([]any)
			for _, r := range rules {
				rule, _ := r.(map[string]any)
				expr := fmt.Sprint(rule["expr"])
				if !strings.Contains(expr, `flux_object_info{customresource_kind="`+flux.Kustomization+`"`) {
					continue
				}
				looked++
				if !strings.Contains(expr, `part_of!="`+flux.Upgrades+`"`) && !strings.Contains(expr, `part_of="`+flux.Upgrades+`"`) {
					t.Errorf("the alert %v does not say whether it is of an upgrade's steps, and would fire whenever one is due", rule["alert"])
				}
			}
		}
	}
	if looked != 3 {
		t.Errorf("%d things that look at every layer were read, and there are three", looked)
	}
}
