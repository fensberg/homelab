package phases

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
)

// Replacing one worker that is behind its pool (epoch 05, "Replacing a worker
// that is behind its pool"). The roll drains it and then runs a converge with
// -replace: this is the bridge that hands OpenTofu its own -replace until the
// roots are ordered by Terragrunt (epoch 06, criterion 8), when the roll asks
// for it there and this goes.

// workersBehindOutput is the cluster root's output naming each worker still at
// a size its pool no longer says, by key.
const workersBehindOutput = "workers_behind_their_pool"

// refuseAWorkerTheSiteHasNot refuses -replace naming a worker the site does
// not have, before anything is written: a key that matches no machine would
// otherwise replace nothing and say it had.
func refuseAWorkerTheSiteHasNot(ctx *run.Context, net *config.SiteNetwork) error {
	if ctx.ReplaceWorker == "" {
		return nil
	}
	for _, ip := range net.WorkerIPs {
		if strings.HasSuffix(ip, "."+ctx.ReplaceWorker) {
			return nil
		}
	}
	return fmt.Errorf("-replace %s names no worker of %s: a worker is replaced by its key, the last number of its address. Nothing has been changed", ctx.ReplaceWorker, ctx.Site)
}

// replacing is what a step builds again when the converge was asked to
// replace a worker: its machine where the workers are built, and its
// configuration where theirs is sent. Both, because the steps are applied one
// at a time: the step that sends the configuration does not see the machine
// it is for being made again, so it would plan the configuration as already
// sent and the new machine would wait unconfigured.
func replacing(ctx *run.Context, st steps.Step) []string {
	if ctx.ReplaceWorker == "" {
		return nil
	}
	var out []string
	for _, of := range []string{steps.Workers, steps.WorkerConfig} {
		if slices.Contains(st.Targets, of) {
			out = append(out, fmt.Sprintf("%s[%q]", of, ctx.ReplaceWorker))
		}
	}
	return out
}

// writeWorkersBehind writes the workers still behind their pool, for the
// roll, once the cluster root is applied. A list of keys and nothing else:
// no secret is in it, and the workflow hands it on as it is.
func writeWorkersBehind(ctx *run.Context) error {
	if ctx.BehindOut == "" {
		return nil
	}
	out, err := run.CmdOutput(ctx.In(ctx.Cluster).Dir, "tofu", "output", "-no-color", "-json", workersBehindOutput)
	if err != nil {
		return fmt.Errorf("reading which workers are behind their pool: %w", err)
	}
	var keys []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &keys); err != nil {
		return fmt.Errorf("the cluster root's %s is not a list of keys: %w", workersBehindOutput, err)
	}
	if keys == nil {
		keys = []string{}
	}
	body, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	return os.WriteFile(ctx.BehindOut, append(body, '\n'), 0o644)
}

// refuseAnUndrainedWorkerDeletion refuses a converge that would delete a
// worker still registered with the cluster: a worker the config no longer
// has is drained and its node removed by the roll first, and the converge
// deletes only what that left empty (epoch 05, decision 5). Asked before
// anything is applied, of the workers the cluster root's state holds and the
// address plan no longer names.
func refuseAnUndrainedWorkerDeletion(ctx *run.Context, net *config.SiteNetwork) error {
	listed, err := run.CmdOutputQuiet(ctx.In(ctx.Cluster).Dir, "tofu", "state", "list", steps.Workers)
	if err != nil {
		return fmt.Errorf("listing the workers the state holds: %w", err)
	}
	var leaving []string
	for _, address := range strings.Fields(listed) {
		key, ok := strings.CutPrefix(address, steps.Workers+`["`)
		if !ok {
			continue
		}
		key = strings.TrimSuffix(key, `"]`)
		kept := false
		for _, ip := range net.WorkerIPs {
			kept = kept || strings.HasSuffix(ip, "."+key)
		}
		if !kept {
			leaving = append(leaving, key)
		}
	}
	if len(leaving) == 0 {
		return nil
	}
	kubeconfig, cleanup, err := writeKubeconfig(ctx.In(ctx.Cluster))
	if err != nil {
		return err
	}
	defer cleanup()
	out, err := kubectl(ctx, kubeconfig, "get", "nodes", "-o", "json")
	if err != nil {
		return err
	}
	var nodes struct {
		Items []struct {
			Status struct {
				Addresses []struct {
					Type, Address string
				} `json:"addresses"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &nodes); err != nil {
		return fmt.Errorf("the cluster's nodes could not be read: %w", err)
	}
	var registered []string
	for _, key := range leaving {
		for _, n := range nodes.Items {
			for _, a := range n.Status.Addresses {
				if a.Type == "InternalIP" && strings.HasSuffix(a.Address, "."+key) {
					registered = append(registered, key)
				}
			}
		}
	}
	if len(registered) > 0 {
		return fmt.Errorf("the config no longer has worker(s) %s, and the cluster still runs them. A worker is drained and its node removed by the roll before the converge deletes it, so its work is not lost with it. Nothing has been changed", strings.Join(registered, ", "))
	}
	return nil
}
