package repo

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"homelab/details/asbuilt"
	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/details/flux"
)

// An upgrade, run for real against a cluster that holds no machines.
//
// WHY. The play holds what Tuppr does not: that the site is fit before anything
// moves, that our tests pass with one machine moved before the others are, and
// that the key to every machine is gone when it ends, however it ends. A run
// that went well shows none of them missing.
//
// HOW. As the roll's (machine_roll_test.go), with one more stand-in: what Flux
// and Tuppr would do of it. Flux fills the versions into the steps when it is
// asked to look, and gives the order of a step when the one before is done.
// Tuppr moves one machine at a time while it is switched on and has its key,
// and waits at the machine the job runs on, as a disruption budget has it wait.
//
// covers: ansible:management/roll/upgrade.yml

const (
	tupprKey      = "tuppr-talosconfig"
	tupprSpace    = "tuppr"
	upgradeTo     = "v1.13.11"
	kubernetesTo  = "1.36.4"
	kubernetesWas = "1.36.3"
)

// dueUpgrade is the roll's site with both versions moved: every machine is at
// the ones before, and the job runs on none of those that move.
func dueUpgrade() rollCase {
	c := baseRollCase()
	for i := range c.machines {
		c.machines[i].version = "v1.13.9"
	}
	c.want["kubernetes_version"] = kubernetesTo
	c.runner = "dmz-100"
	return c
}

var upgradeSteps = []struct{ step, kind, order string }{
	{"upgrade-first-machine", "talosupgrade", "first-machine"},
	{"upgrade-other-machines", "talosupgrade", "other-machines"},
	{"upgrade-kubernetes", "kubernetesupgrade", "kubernetes"},
}

// objectSeen is as much of any object as the stand-in reads.
type objectSeen struct {
	Kind     string
	Metadata struct {
		Name        string
		Generation  int
		Annotations map[string]string
		Labels      map[string]string
	}
	Spec struct {
		Replicas      int
		Unschedulable bool
		Talos         struct{ Version string }
		Kubernetes    struct{ Version string }
		PostBuild     struct{ Substitute map[string]string } `json:"postBuild"`
	}
	Status struct {
		Phase              string
		ObservedGeneration int `json:"observedGeneration"`
		NodeInfo           struct {
			OSImage        string `json:"osImage"`
			KubeletVersion string `json:"kubeletVersion"`
		} `json:"nodeInfo"`
	}
}

// prepareUpgrade builds the site, with Tuppr installed and switched off, and its
// steps done with the versions the machines run.
func (s *rollSite) prepareUpgrade(t *testing.T, c rollCase) {
	t.Helper()
	s.prepare(t, c)
	for _, ns := range []string{tupprSpace, "flux-system"} {
		if strings.TrimSpace(s.kubectl(t, "get", "namespace", ns, "--ignore-not-found", "-o", "name")) == "" {
			s.kubectl(t, "create", "namespace", ns)
		}
	}
	s.kubectl(t, "delete", "talosupgrades,kubernetesupgrades,"+resourceOf(flux.KustomizeAPI[:strings.Index(flux.KustomizeAPI, "/")], flux.Kustomization), "--all", "-A")
	s.kubectl(t, "delete", "deployments,configmaps,secrets,serviceaccounts.talos.dev", "--all", "-n", tupprSpace)
	s.apply(t, `{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"name": "tuppr", "namespace": "tuppr"}, "spec": {"replicas": 0,
		"selector": {"matchLabels": {"app": "tuppr"}}, "template": {"metadata": {"labels": {"app": "tuppr"}}, "spec": {"containers": [{"name": "c", "image": "example.invalid/c"}]}}}}`)
	s.apply(t, `{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization", "metadata": {"name": "flux-system", "namespace": "flux-system"}, "spec": {}}`)
	s.say(t, "-n flux-system kustomizations.kustomize.toolkit.fluxcd.io/flux-system", `{"conditions": [{"type": "Ready", "status": "True"}], "observedGeneration": 1}`)
	was := c.machines[0].version
	for _, step := range upgradeSteps {
		s.apply(t, fmt.Sprintf(`{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization",
			"metadata": {"name": "%s", "namespace": "flux-system", "labels": {"%s": "%s"}},
			"spec": {"postBuild": {"substitute": {"%s": "%s", "%s": "%s"}}}}`, step.step, flux.PartOf, flux.Upgrades,
			deliveries.TalosVersion, was, deliveries.KubernetesVersion, kubernetesWas))
		s.say(t, "-n flux-system kustomizations.kustomize.toolkit.fluxcd.io/"+step.step, `{"conditions": [{"type": "Ready", "status": "True"}], "observedGeneration": 1}`)
	}
	for _, o := range []string{
		`"kind": "TalosUpgrade", "metadata": {"name": "first-machine"}, "spec": {"talos": {"version": "` + was + `"}, "nodeSelector": {"matchLabels": {"kubernetes.io/hostname": "wk-200"}}}`,
		`"kind": "TalosUpgrade", "metadata": {"name": "other-machines"}, "spec": {"talos": {"version": "` + was + `"}}`,
		`"kind": "KubernetesUpgrade", "metadata": {"name": "kubernetes"}, "spec": {"kubernetes": {"version": "v` + kubernetesWas + `"}}`,
	} {
		s.apply(t, `{"apiVersion": "tuppr.home-operations.com/v1alpha1", `+o+`}`)
	}
	for _, step := range upgradeSteps {
		s.say(t, step.kind+"/"+step.order, `{"phase": "Completed", "observedGeneration": 1}`)
	}
}

// say sets what an object says of itself. WHAT is kubectl's own words for it.
func (s *rollSite) say(t *testing.T, what, status string) {
	t.Helper()
	s.kubectl(t, append([]string{"patch", "--subresource=status", "--type=merge", "-p", `{"status": ` + status + `}`}, strings.Fields(what)...)...)
}

// fluxAndTuppr carries the upgrade out until the test ends. What they cannot
// see they look at again, and not having seen it in the end fails the test.
func (s *rollSite) fluxAndTuppr(t *testing.T, c rollCase, world *rollWorld) (stop func()) {
	t.Helper()
	done, ended := make(chan struct{}), make(chan struct{})
	h := &hands{s: s, c: c, world: world}
	var unseen error
	go func() {
		defer close(ended)
		for {
			select {
			case <-done:
				return
			case <-time.After(200 * time.Millisecond):
				var all []objectSeen
				if all, unseen = h.see(); unseen == nil {
					h.act(all)
				}
			}
		}
	}()
	return func() {
		t.Helper()
		close(done)
		<-ended
		if unseen != nil {
			t.Errorf("Flux and Tuppr could not see the site at the end: %v", unseen)
		}
	}
}

type hands struct {
	s     *rollSite
	c     rollCase
	world *rollWorld
	was   bool // switched on, when last looked at
}

func (h *hands) note(what string) {
	h.world.mu.Lock()
	defer h.world.mu.Unlock()
	h.world.said = append(h.world.said, what)
}

func (h *hands) patch(what, how string, subresource ...string) {
	_, _ = h.s.try(append(append([]string{"patch", "--type=merge", "-p", how}, subresource...), strings.Fields(what)...)...)
}

// see is everything they go by.
func (h *hands) see() ([]objectSeen, error) {
	out, err := h.s.try("get", "deployments.apps,configmaps,secrets,serviceaccounts.talos.dev,kustomizations.kustomize.toolkit.fluxcd.io,talosupgrades,kubernetesupgrades,nodes", "-A", "-o", "json")
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, out)
	}
	var all struct{ Items []objectSeen }
	err = json.Unmarshal([]byte(out), &all)
	return all.Items, err
}

// act does the next thing there is to do, if any.
func (h *hands) act(all []objectSeen) {
	at := map[string]objectSeen{}
	var nodes []objectSeen
	for _, o := range all {
		at[o.Kind+"/"+o.Metadata.Name] = o
		if o.Kind == "Node" {
			nodes = append(nodes, o)
		}
	}
	slices.SortFunc(nodes, func(a, b objectSeen) int { return strings.Compare(a.Metadata.Name, b.Metadata.Name) })

	// Kubernetes and Talos, of the switch.
	tuppr := at["Deployment/tuppr"]
	on := tuppr.Spec.Replicas == 1
	if on != h.was {
		h.was = on
		h.note(map[bool]string{true: "on", false: "off"}[on])
	}
	if tuppr.Status.ObservedGeneration != tuppr.Metadata.Generation {
		n := tuppr.Spec.Replicas
		h.patch("-n tuppr deployment/tuppr", fmt.Sprintf(`{"status": {"observedGeneration": %d, "replicas": %d, "updatedReplicas": %d, "readyReplicas": %d, "availableReplicas": %d}}`,
			tuppr.Metadata.Generation, n, n, n, n), "--subresource=status")
	}
	_, asked := at["ServiceAccount/"+tupprKey]
	_, given := at["Secret/"+tupprKey]
	if asked && !given {
		_, _ = h.s.try("create", "secret", "generic", tupprKey, "-n", tupprSpace)
	}
	if given && !asked {
		_, _ = h.s.try("delete", "secret", tupprKey, "-n", tupprSpace)
	}

	// Flux: the versions first, and then an order once the step before is done.
	talos, kubernetes := h.c.want[asbuilt.TalosVersionKey], h.c.want["kubernetes_version"]
	if at["Kustomization/flux-system"].Metadata.Annotations["reconcile.fluxcd.io/requestedAt"] == "" {
		return
	}
	ready := true
	_, passed := at["ConfigMap/tests-passed-"+talos]
	for i, step := range upgradeSteps {
		kind := map[string]string{"talosupgrade": "TalosUpgrade", "kubernetesupgrade": "KubernetesUpgrade"}[step.kind]
		k, o := at["Kustomization/"+step.step], at[kind+"/"+step.order]
		layer := "-n flux-system kustomizations.kustomize.toolkit.fluxcd.io/" + step.step
		if k.Spec.PostBuild.Substitute[deliveries.TalosVersion] != talos || k.Spec.PostBuild.Substitute[deliveries.KubernetesVersion] != kubernetes {
			h.patch(layer, fmt.Sprintf(`{"spec": {"postBuild": {"substitute": {"%s": "%s", "%s": "%s"}}}}`, deliveries.TalosVersion, talos, deliveries.KubernetesVersion, kubernetes))
			return
		}
		if !ready {
			continue
		}
		if kind == "TalosUpgrade" && o.Spec.Talos.Version != talos {
			h.patch("talosupgrade/"+step.order, `{"spec": {"talos": {"version": "`+talos+`"}}}`)
			return
		}
		if kind == "KubernetesUpgrade" && o.Spec.Kubernetes.Version != "v"+kubernetes {
			h.patch("kubernetesupgrade/"+step.order, `{"spec": {"kubernetes": {"version": "v`+kubernetes+`"}}}`)
			return
		}
		ready = o.Status.Phase == "Completed" && o.Status.ObservedGeneration == o.Metadata.Generation && (i > 0 || passed)
		if ready && k.Status.ObservedGeneration != k.Metadata.Generation {
			h.patch(layer, fmt.Sprintf(`{"status": {"conditions": [{"type": "Ready", "status": "True"}], "observedGeneration": %d}}`, k.Metadata.Generation), "--subresource=status")
		}
	}

	// Tuppr.
	if !on || !given {
		return
	}
	for _, step := range upgradeSteps {
		kind := map[string]string{"talosupgrade": "TalosUpgrade", "kubernetesupgrade": "KubernetesUpgrade"}[step.kind]
		o := at[kind+"/"+step.order]
		if _, held := o.Metadata.Annotations["tuppr.home-operations.com/suspend"]; held {
			return
		}
		if o.Status.ObservedGeneration == o.Metadata.Generation {
			if o.Status.Phase == "Failed" {
				return
			}
			continue
		}
		says := func(phase string) {
			h.patch(step.kind+"/"+step.order, fmt.Sprintf(`{"status": {"phase": "%s", "message": "as the test has it", "observedGeneration": %d}}`, phase, o.Metadata.Generation), "--subresource=status")
		}
		for _, n := range nodes {
			name := n.Metadata.Name
			_, zone := n.Metadata.Labels[capacity.UntrustedZone]
			if zone || (step.order == "first-machine") != (name == "wk-200") && kind == "TalosUpgrade" {
				continue
			}
			if kind == "KubernetesUpgrade" {
				if n.Status.NodeInfo.KubeletVersion != "v"+kubernetes {
					h.patch("node/"+name, `{"status": {"nodeInfo": {"kubeletVersion": "v`+kubernetes+`"}}}`, "--subresource=status")
					h.note("kubernetes on " + name)
					return
				}
				continue
			}
			if strings.Contains(n.Status.NodeInfo.OSImage, "("+talos+")") {
				if n.Spec.Unschedulable {
					_, _ = h.s.try("uncordon", name)
					return
				}
				continue
			}
			if !n.Spec.Unschedulable {
				_, _ = h.s.try("cordon", name)
				return
			}
			h.world.mu.Lock()
			runner := h.world.c.runner
			h.world.mu.Unlock()
			if name == runner {
				return // The budget over the job's pod holds the drain up.
			}
			if h.c.tuppr == "gives-up" {
				says("Failed")
				return
			}
			h.patch("node/"+name, `{"status": {"nodeInfo": {"osImage": "Talos (`+talos+`)"}}}`, "--subresource=status")
			h.note(name)
			return
		}
		says("Completed")
		return
	}
}

// upgrade runs the play with both stand-ins beside it. What the run did not do
// by itself is stopped with it.
func (s *rollSite) upgrade(t *testing.T, c rollCase, world *rollWorld) rollResult {
	t.Helper()
	stop := s.fluxAndTuppr(t, c, world)
	defer stop()
	return s.play(t, c, world, "upgrade.yml")
}

// keyless fails the test when Tuppr is on, or has its key.
func (s *rollSite) keyless(t *testing.T) {
	t.Helper()
	if got := s.kubectl(t, "get", "deployment/tuppr", "-n", tupprSpace, "-o", "jsonpath={.spec.replicas}"); got != "0" {
		t.Errorf("Tuppr was left switched on, at %s", got)
	}
	if got := s.kubectl(t, "get", "serviceaccounts.talos.dev,secrets", "-n", tupprSpace, "-o", "name"); strings.TrimSpace(got) != "" {
		t.Errorf("the key to every machine was left there: %s", got)
	}
}

// moved is the machines Tuppr moved, in order.
func moved(world *rollWorld) []string {
	var out []string
	for _, what := range world.said {
		if strings.HasPrefix(what, "wk-") || strings.HasPrefix(what, "cp-") {
			out = append(out, what)
		}
	}
	return out
}

const upgradeIsHeavy = "starts a cluster and runs ansible-playbook against it"

func TestAnUpgradeTestsTheSiteWithOneMachineMovedAndLeavesTupprOff(t *testing.T) {
	extraHeavy(t, upgradeIsHeavy)
	s := startRollSite(t)
	c := dueUpgrade()
	s.prepareUpgrade(t, c)
	world := &rollWorld{c: c}
	r := s.upgrade(t, c, world)
	if r.err != nil {
		t.Fatalf("the upgrade failed on a site fit for it: %v\n%s", r.err, r.out)
	}
	want := "on, wk-200, tests, cp-100, wk-201, wk-202, kubernetes on cp-100, kubernetes on wk-200, kubernetes on wk-201, kubernetes on wk-202, off"
	if got := strings.Join(world.said, ", "); got != want && got+", off" != want {
		t.Errorf("it went\n  %s\nand was to go\n  %s", got, want)
	}
	s.keyless(t)
	for name, state := range s.nodeState(t) {
		want := "Talos (" + upgradeTo + ")/"
		if name == "dmz-100" {
			want = "Talos (v1.13.9)/"
		}
		if state != want {
			t.Errorf("%s ended as %q, want %q", name, state, want)
		}
	}
	if world.silenced != 8 || len(world.silences) != 0 {
		t.Errorf("%d silences were made and %d still hold, want two for each of four machines, all lifted", world.silenced, len(world.silences))
	}
	var defragged []string
	for _, call := range r.talos {
		if strings.HasSuffix(call, " etcd defrag") {
			defragged = append(defragged, strings.Fields(call)[3])
		}
	}
	if strings.Join(defragged, " ") != "10.0.0.100" {
		t.Errorf("etcd was defragmented on %v, want the control plane", defragged)
	}
}

// A machine that only takes another Kubernetes is not restarted, so there is
// nothing to test and no alert to silence.
func TestAnUpgradeOfKubernetesAloneRunsNoTests(t *testing.T) {
	heavy(t, upgradeIsHeavy)
	s := startRollSite(t)
	c := dueUpgrade()
	for i := range c.machines {
		c.machines[i].version = upgradeTo
	}
	s.prepareUpgrade(t, c)
	world := &rollWorld{c: c}
	r := s.upgrade(t, c, world)
	if r.err != nil {
		t.Fatalf("the upgrade failed: %v\n%s", r.err, r.out)
	}
	if world.dispatched != 0 || world.silenced != 0 || len(moved(world)) != 0 {
		t.Errorf("no machine was to move, and %v did, with %d runs of the tests and %d silences", moved(world), world.dispatched, world.silenced)
	}
	if !strings.Contains(strings.Join(world.said, ", "), "kubernetes on cp-100") {
		t.Errorf("Kubernetes did not move: %v", world.said)
	}
	s.keyless(t)
}

// Tuppr comes to the machine the job runs on. The job leaves Tuppr on and ends,
// and the next one, on another machine, sees it through.
func TestAnUpgradeIsHandedToTheNextJobWhenItsOwnMachineIsNext(t *testing.T) {
	extraHeavy(t, upgradeIsHeavy)
	s := startRollSite(t)
	c := dueUpgrade()
	c.runner = "wk-201"
	s.prepareUpgrade(t, c)
	world := &rollWorld{c: c}
	r := s.upgrade(t, c, world)
	if r.err != nil {
		t.Fatalf("the first job failed: %v\n%s", r.err, r.out)
	}
	if outputValue(r.output, "handed_over") != "true" {
		t.Fatalf("the job did not say it handed over, so no other goes on from there: %q\n%s", r.output, r.out)
	}
	if got := strings.Join(moved(world), " "); got != "wk-200 cp-100" {
		t.Errorf("%s moved before it handed over, want wk-200 cp-100", got)
	}
	if got := s.kubectl(t, "get", "deployment/tuppr", "-n", tupprSpace, "-o", "jsonpath={.spec.replicas}"); got != "1" {
		t.Errorf("Tuppr was switched off half way through a machine")
	}
	if len(world.silences) == 0 {
		t.Error("the silences were lifted with machines still to go down")
	}
	c.runner = "wk-200"
	world.c = c
	r = s.upgrade(t, c, world)
	if r.err != nil {
		t.Fatalf("the second job failed: %v\n%s", r.err, r.out)
	}
	if outputValue(r.output, "handed_over") == "true" || world.dispatched != 1 {
		t.Errorf("the second job was to finish it, without the tests again (%d runs): %q", world.dispatched, r.output)
	}
	if got := strings.Join(moved(world), " "); got != "wk-200 cp-100 wk-201 wk-202" {
		t.Errorf("%s moved, want each machine once", got)
	}
	if len(world.silences) != 0 {
		t.Errorf("%d silences still hold", len(world.silences))
	}
	s.keyless(t)
}

// What fails stops there, leaves no key behind, and is not tried again by
// itself: every hour would take the same machine down for the same answer.
func TestAnUpgradeThatFailsGoesNoFurtherAndIsNotTriedAgain(t *testing.T) {
	extraHeavy(t, upgradeIsHeavy)
	s := startRollSite(t)
	for name, tc := range map[string]struct {
		change          func(*rollCase)
		says, moved     string
		cordoned, again string
	}{
		"our tests": {func(c *rollCase) { c.tierFails = true }, "did not pass against the site", "wk-200", "", "configmap/tests-failed-" + upgradeTo},
		"Tuppr":     {func(c *rollCase) { c.tuppr = "gives-up" }, "Tuppr gave up", "", "wk-200", "talosupgrade/first-machine"},
	} {
		t.Run(name, func(t *testing.T) {
			c := dueUpgrade()
			tc.change(&c)
			s.prepareUpgrade(t, c)
			world := &rollWorld{c: c}
			r := s.upgrade(t, c, world)
			if r.err == nil || !strings.Contains(r.out, tc.says) {
				t.Fatalf("it was not stopped as that: %v\n%s", r.err, r.out)
			}
			if got := strings.Join(moved(world), " "); got != tc.moved {
				t.Errorf("%q moved, want %q", got, tc.moved)
			}
			if outputValue(r.output, "touched") != "true" || outputValue(r.output, "cordoned") != tc.cordoned {
				t.Errorf("the run said %q, and was to say that it began and that %q is closed to new work", r.output, tc.cordoned)
			}
			if len(world.silences) != 0 {
				t.Errorf("%d silences still hold", len(world.silences))
			}
			s.keyless(t)
			before := len(world.said)
			r = s.upgrade(t, c, world)
			if r.err != nil || slices.Contains(world.said[before:], "on") {
				t.Errorf("the next run tried it again: %v %v\n%s", r.err, world.said[before:], r.out)
			}
			if !strings.Contains(r.out, "delete "+tc.again) {
				t.Errorf("the next run does not say that %s is what stops it:\n%s", tc.again, r.out)
			}
		})
	}
}

// A site that is not fit for an upgrade is refused before Tuppr is switched on.
func TestAnUpgradeOfAnUnfitSiteDoesNotBegin(t *testing.T) {
	heavy(t, upgradeIsHeavy)
	refusedUpgrades(t, false, map[string]refusedUpgrade{
		"a node not Ready": {func(c *rollCase) { c.machines[2].ready = false }, "Not Ready: wk-201"},
		"Sigstore is down": {func(c *rollCase) { c.sigstoreDown = true }, "Sigstore does not answer"},
	})
}

// Tuppr is asked whether it takes the versions, and a machine is emptied only
// when it does. An answer that nobody gave is not taken for one.
func TestAnUpgradeThatTupprDoesNotTakeMovesNothing(t *testing.T) {
	heavy(t, upgradeIsHeavy)
	refusedUpgrades(t, true, map[string]refusedUpgrade{
		"Tuppr refuses it":             {func(c *rollCase) { c.tuppr = "refuses" }, "unsupported upgrade"},
		"Tuppr is not asked of orders": {func(c *rollCase) { c.tuppr = "deaf" }, "Kubernetes does not ask it"},
	})
}

type refusedUpgrade struct {
	change func(*rollCase)
	says   string
}

// refusedUpgrades runs each case, which is to be refused with no machine moved
// and, as `began` has it, with Tuppr switched on before or not.
func refusedUpgrades(t *testing.T, began bool, cases map[string]refusedUpgrade) {
	t.Helper()
	s := startRollSite(t)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := dueUpgrade()
			tc.change(&c)
			s.prepareUpgrade(t, c)
			world := &rollWorld{c: c}
			r := s.upgrade(t, c, world)
			if r.err == nil || !strings.Contains(r.out, tc.says) {
				t.Fatalf("it was not refused as that: %v\n%s", r.err, r.out)
			}
			if got := moved(world); len(got) > 0 {
				t.Errorf("%v moved", got)
			}
			if got := outputValue(r.output, "touched") == "true"; got != began {
				t.Errorf("the run said that Tuppr was switched on: %v, want %v", got, began)
			}
			s.keyless(t)
		})
	}
}

// A run with nothing due changes nothing. But one that was cut short may have
// left Tuppr on, and then the next one switches it off.
func TestAnUpgradeThatIsNotDueOnlySwitchesOffWhatWasLeftOn(t *testing.T) {
	heavy(t, upgradeIsHeavy)
	s := startRollSite(t)
	c := dueUpgrade()
	for i := range c.machines {
		// A zone's machine behind is the converge's to build again.
		if !c.machines[i].untrusted {
			c.machines[i].version = upgradeTo
		}
	}
	c.want["kubernetes_version"] = kubernetesWas
	s.prepareUpgrade(t, c)
	world := &rollWorld{c: c}
	r := s.upgrade(t, c, world)
	if r.err != nil || len(world.said) != 0 || world.silenced != 0 {
		t.Errorf("with nothing due it failed (%v) or did something (%v):\n%s", r.err, world.said, r.out)
	}
	s.kubectl(t, "scale", "deployment/tuppr", "-n", tupprSpace, "--replicas=1")
	s.apply(t, `{"apiVersion": "talos.dev/v1alpha1", "kind": "ServiceAccount", "metadata": {"name": "`+tupprKey+`", "namespace": "`+tupprSpace+`"}, "spec": {"roles": ["os:admin"]}}`)
	if r = s.upgrade(t, c, world); r.err != nil {
		t.Errorf("it failed: %v\n%s", r.err, r.out)
	}
	s.keyless(t)
}
