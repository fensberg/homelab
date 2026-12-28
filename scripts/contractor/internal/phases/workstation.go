package phases

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
	"homelab/details/asbuilt"
	"homelab/details/tcp"
	"homelab/details/tofustate"
)

// NotFromHereError is a converge that cannot be done from where it is being
// run, having applied nothing.
//
// Building a template is the one step of a converge that needs SSH to the
// hypervisor, to bring the disk image into the machine. A converge started
// by a merge runs inside the cluster, where the hypervisor's SSH does not
// answer; one run from the workstation is on the hypervisor's own network,
// where it does. The first converge that had a template to build from a
// merge found that out by downloading the image, making a machine and then
// failing, which left a machine where a template should be and a state that
// had been written (#741).
//
// It is a failure of its own kind for what it does not say: the change is
// not at fault and returning the repository to the commit before would help
// nothing. It is a converge for somebody at the workstation.
type NotFromHereError struct {
	Site string
	// Templates is what there is to build, by the step's own label.
	Templates []string
}

func (e *NotFromHereError) Error() string {
	return fmt.Sprintf(`this converge has a template to build (%s), and it cannot be built from here.

Building a template needs SSH to the hypervisor, which does not answer from
this machine. A converge started by a merge runs inside the cluster, where
it never does. Run it from the workstation, which is on the hypervisor's own
network:

    task converge SITE=%s

Nothing has been changed`, strings.Join(e.Templates, ", "), e.Site)
}

// templatesCanBeBuiltFromHere refuses a converge that would build a template
// when the hypervisors' SSH does not answer from this machine.
//
// Where it answers there is nothing to find out. Where it does not, the
// templates are planned, in a copy of the state, and one the plan makes is
// one that cannot be made from here: a site's own, or an untrusted zone's.
//
// Planned, and not looked up in the state. It used to ask only whether the
// state held each template, which says nothing of one about to be replaced:
// the first change of the Talos release found its template there, was let
// through, and deleted it before failing to build the next (#1407).
//
// A template that stands is cloned from over the hypervisor's API, which
// needs no SSH, so any other converge runs from anywhere.
//
// It goes when a template is built without SSH, and so does everything else
// here: #741 lists it.
func templatesCanBeBuiltFromHere(ctx *run.Context, cfg *config.Config, zones bool) (err error) {
	unreachable := false
	for _, node := range cfg.Sites[ctx.Site].Hypervisor.Nodes {
		if !awaitTCP(tcp.Addr(node.IP, 22), 5*time.Second, time.Second) {
			unreachable = true
			break
		}
	}
	if !unreachable {
		return nil
	}

	whose := map[string]string{steps.Template: "the site's"}
	targets := []string{steps.Template}
	if zones {
		whose[steps.ZoneTemplate] = "an untrusted zone's"
		targets = append(targets, steps.ZoneTemplate)
	}
	run.Info("the hypervisor's SSH does not answer from here, so asking whether there is a template to build")
	defer func() {
		if rmErr := run.RemoveTreeIfExists(ctx.AsBuiltDir); rmErr != nil && err == nil {
			err = rmErr
		}
	}()
	dir, err := copyToPlanIn(ctx, asbuilt.Exec, pushState)
	if err != nil {
		return err
	}
	raw, err := asbuilt.PlanStepAlone(asbuilt.StepsInputs{
		Dir: dir, Sequence: []asbuilt.PlanStep{{Label: "compute: template", Targets: targets}}, Refresh: true, Say: run.Info,
	}, asbuilt.Exec)
	if err != nil {
		return err
	}
	plan, err := tofustate.ParsePlan(raw)
	run.Wipe(raw)
	if err != nil {
		return err
	}
	var toBuild []string
	for address, of := range whose {
		if slices.ContainsFunc(plan.ResourceChanges, func(c tofustate.ResourceChange) bool {
			return strings.HasPrefix(c.Address, address+"[") && slices.Contains(c.Change.Actions, "create")
		}) {
			toBuild = append(toBuild, of)
		}
	}
	if len(toBuild) == 0 {
		return nil
	}
	sort.Strings(toBuild)
	return &NotFromHereError{Site: ctx.Site, Templates: toBuild}
}
