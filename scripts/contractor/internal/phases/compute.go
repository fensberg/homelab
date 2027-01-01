package phases

import (
	"fmt"
	"homelab/details/tcp"
	"time"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
)

// Compute creates the Talos VMs, then waits for them to answer.
func Compute(ctx *run.Context) error {
	run.WritePhase("Compute", "Create the Talos VMs, then wait for them to answer.")

	// Every root, here: this is the first phase of every verb that applies
	// anything, and a build started from it skips Overlay. The platform root
	// is not applied until the Cluster phase, and a root that was never
	// initialised fails there, after the machines are built.
	for _, root := range ctx.Roots() {
		run.Info("tofu init (" + root.Name + ")")
		if err := run.TofuInit(ctx.In(root)); err != nil {
			return err
		}
	}

	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		return err
	}
	net, err := config.ResolveSiteNetwork(cfg, ctx.Site)
	if err != nil {
		return err
	}
	// A worker asked to be replaced is one the site has, refused before
	// anything is written, on the hypervisor or in the state.
	if err := refuseAWorkerTheSiteHasNot(ctx, net); err != nil {
		return err
	}
	// And a worker the config no longer has is deleted only once the roll
	// has drained it.
	if ctx.TakenOverOK {
		if err := refuseAnUndrainedWorkerDeletion(ctx, net); err != nil {
			return err
		}
	}

	// Before the first targeted apply, and this is the only place it can go.
	//
	// OpenTofu refuses to build a targeted plan while a `moved` block is
	// pending, so one rename anywhere in the configuration stops the converge
	// at the very next line and everything after it - see run/moved.go. It
	// belongs here rather than in TakeOver because TakeOver is shared with
	// `contractor plan`, which must change nothing, and settling a move writes
	// state.
	//
	// Gated on TakenOverOK so it runs on a converge and not on an ignition,
	// which starts from an empty state where there is nothing to rename.
	//
	// And the hardware is held against the site, and what its machines run is
	// read, BEFORE it: settling writes
	// state, and a site its hypervisor cannot hold is refused having changed
	// nothing. Asked after, the refusal was true and the converge's own
	// verdict said otherwise - "it had already written to the estate's
	// state" - because the settling had moved the state's serial. So no
	// revert was offered for a merge that could never be built.
	if err := handOverReadings(ctx); err != nil {
		return err
	}
	if ctx.TakenOverOK {
		if err := forgetReadsAndMeasureFromHere(ctx); err != nil {
			return err
		}
		if err := run.SettleMoves(ctx); err != nil {
			return err
		}
	}

	// The applies are declared in homelab/contractor/steps, which the plans
	// walk as well, so what a plan checks is what this does (#497).
	if err := applySteps(ctx, "compute", siteHas{workers: len(net.WorkerIPs) > 0, zones: len(net.DMZIPs) > 0}); err != nil {
		return err
	}
	run.Ok("VMs created")
	if err := handOverHardwareAsBuilt(ctx); err != nil {
		return err
	}

	// The provider returns as soon as Proxmox defines the VM. Talos still
	// has to boot. Poll its API port rather than guessing at a sleep.
	for _, node := range net.AllMachineIPs() {
		run.Info(fmt.Sprintf("waiting for the Talos API on %s:50000 ...", node))
		if !awaitTCP(tcp.Addr(node, 50000), 5*time.Minute, 10*time.Second) {
			return fmt.Errorf(`Talos on %s never came up within 5 minutes.

Open that VM's console in the Proxmox web UI. Talos prints its IP on the
maintenance-mode banner:

  - No IP shown    -> the SDN bridge is down or absent (see the Verify phase).
  - A different IP -> cloud-init did not apply your static address.
  - The correct IP -> the VM is fine and this is a routing problem.`, node)
		}
		// Not that it is in maintenance mode: a machine that is configured and
		// running answers here as well, and every converge said so of all of
		// them (#1116).
		run.Ok(node + " answers on the Talos API")
	}
	return nil
}
