package phases

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
	"homelab/details/hypervisorapi"
)

// keepNothing stands in for the vault while a converge runs here.
func keepNothing(t *testing.T) {
	t.Helper()
	keepInVault = func(string, string, map[string]string) ([]string, error) { return nil, nil }
}

// replaced is every -replace a converge's applies carried, by the step's
// targets.
func replaced(tofu []call) map[string][]string {
	out := map[string][]string{}
	for _, c := range tofu {
		if !strings.HasPrefix(c.args, "apply ") {
			continue
		}
		var targets, replaces []string
		for _, arg := range strings.Fields(c.args) {
			if t, ok := strings.CutPrefix(arg, "-target="); ok {
				targets = append(targets, t)
			}
			if r, ok := strings.CutPrefix(arg, "-replace="); ok {
				replaces = append(replaces, r)
			}
		}
		if len(replaces) > 0 {
			key := strings.Join(targets, " ")
			out[key] = append(out[key], replaces...)
		}
	}
	return out
}

// A converge asked to replace a worker builds its machine again where the
// workers are built, and sends its configuration again where theirs is sent,
// and replaces nothing else: the step that sends the configuration does not
// see the machine being made again, so without both the new machine would
// wait unconfigured.
func TestAConvergeReplacingAWorkerReplacesItsMachineAndItsConfigurationAndNothingElse(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	f.ctx.ReplaceWorker = "200"
	keepNothing(t)
	f.run(t, "take-over", "compute", "cluster", "sterilize")
	tofu, _ := f.calls(t)
	got := replaced(tofu)
	machine := steps.Workers + `["200"]`
	configuration := steps.WorkerConfig + `["200"]`
	if r := got[steps.Workers]; len(r) != 1 || r[0] != machine {
		t.Errorf("the workers' step replaced %v, want %s", r, machine)
	}
	if r := got[steps.WorkerConfig]; len(r) != 1 || r[0] != configuration {
		t.Errorf("the workers' configuration step replaced %v, want %s", r, configuration)
	}
	for targets, r := range got {
		if targets == steps.Workers || targets == steps.WorkerConfig {
			continue
		}
		for _, addr := range r {
			if strings.Contains(addr, "worker") && !strings.Contains(addr, steps.ZoneConfig) {
				t.Errorf("the step for %q replaced a worker's %s as well", targets, addr)
			}
		}
	}
}

// Asked to replace a worker the site does not have, a converge refuses
// before anything is applied.
func TestAConvergeAskedToReplaceAWorkerTheSiteHasNotIsRefusedBeforeAnythingIsApplied(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	f.ctx.ReplaceWorker = "250"
	keepNothing(t)
	f.run(t, "take-over")
	err := Run(f.ctx, "compute")
	if err == nil || !strings.Contains(err.Error(), "names no worker") {
		t.Fatalf("a worker the site has not was not refused as that: %v", err)
	}
	tofu, _ := f.calls(t)
	for _, c := range tofu {
		if strings.HasPrefix(c.args, "apply ") {
			t.Fatalf("something was applied before the refusal: %s", c.args)
		}
	}
}

// A converge hands the roll the workers still behind their pool, as the
// cluster root says, once it has applied.
func TestAConvergeWritesTheWorkersBehindTheirPool(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	f.ctx.BehindOut = filepath.Join(t.TempDir(), "behind.json")
	keepNothing(t)
	f.run(t, "take-over", "compute", "cluster", "sterilize")
	body, err := os.ReadFile(f.ctx.BehindOut)
	if err != nil {
		t.Fatalf("nothing was written: %v", err)
	}
	if got := strings.TrimSpace(string(body)); got != `["201"]` {
		t.Errorf("wrote %s, want the cluster root's [\"201\"]", got)
	}
}

// Without -behind-out nothing is written, and without -replace nothing is
// replaced: what the roll asks for is all a converge does.
func TestAConvergeAskedForNeitherReplacesNothingAndWritesNothing(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	keepNothing(t)
	f.run(t, "take-over", "compute", "cluster", "sterilize")
	tofu, _ := f.calls(t)
	for targets, r := range replaced(tofu) {
		for _, addr := range r {
			if strings.Contains(addr, steps.Workers) || strings.Contains(addr, steps.WorkerConfig) {
				t.Errorf("the step for %q replaced %s unasked", targets, addr)
			}
		}
	}
	for _, c := range tofu {
		if strings.Contains(c.args, "workers_behind_their_pool") {
			t.Errorf("the workers behind their pool were read unasked: %s", c.args)
		}
	}
}

func TestWorkersBehindIsRefusedWhenTheOutputIsNotAList(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.BehindOut = filepath.Join(t.TempDir(), "behind.json")
	dir := f.ctx.In(f.ctx.Cluster).Dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	notAList := filepath.Join(f.dir, "tofu")
	if err := os.WriteFile(notAList, []byte("#!/bin/sh\nprintf '{\"a\": 1}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeWorkersBehind(f.ctx); err == nil || !strings.Contains(err.Error(), "not a list of keys") {
		t.Errorf("an output that is not a list was written as one: %v", err)
	}
	if _, err := os.Stat(f.ctx.BehindOut); err == nil {
		t.Error("a file was written from an output that is not a list")
	}
}

// leaving makes the state hold a worker the config no longer has (209), and
// the cluster run it or not, by wrapping the fixture's tofu and kubectl.
func leaving(t *testing.T, f *verbFixture, stillRunning bool) {
	t.Helper()
	wrap := func(name, script string) {
		t.Helper()
		path := filepath.Join(f.dir, name)
		if err := os.Rename(path, path+".fixture"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wrap("tofu", `#!/bin/sh
if [ "$1 $2" = "state list" ] && [ -n "$3" ]; then
  printf '%s["200"]\n%s["209"]\n' "$3" "$3"; exit 0
fi
exec "$0.fixture" "$@"
`)
	nodes := `{"items": [{"status": {"addresses": [{"type": "InternalIP", "address": "10.10.10.200"}]}}]}`
	if stillRunning {
		nodes = `{"items": [{"status": {"addresses": [{"type": "InternalIP", "address": "10.10.10.200"}]}}, {"status": {"addresses": [{"type": "InternalIP", "address": "10.10.10.209"}]}}]}`
	}
	wrap("kubectl", `#!/bin/sh
case "$*" in *"get nodes -o json"*) echo '`+nodes+`'; exit 0 ;; esac
exec "$0.fixture" "$@"
`)
}

// A converge does not delete a worker the cluster still runs: the roll
// drains it and removes its node first, and the converge refuses until it
// has, before anything is applied.
func TestAConvergeRefusesToDeleteAWorkerTheClusterStillRuns(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	keepNothing(t)
	leaving(t, f, true)
	f.run(t, "take-over")
	err := Run(f.ctx, "compute")
	if err == nil || !strings.Contains(err.Error(), "worker(s) 209, and the cluster still runs them") {
		t.Fatalf("a converge deleting a worker still running was not refused as that: %v", err)
	}
	tofu, _ := f.calls(t)
	for _, c := range tofu {
		if strings.HasPrefix(c.args, "apply ") {
			t.Fatalf("something was applied before the refusal: %s", c.args)
		}
	}
}

// Once the roll has drained it and its node is gone, the converge goes on.
func TestAConvergeDeletesAWorkerTheRollHasDrained(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	keepNothing(t)
	leaving(t, f, false)
	f.run(t, "take-over", "compute")
}

// A converge that makes a worker again at a new size leaves the cluster root
// holding the hypervisor as the converge left it, so the record taken straight
// after it is not refused for its own hardware (#1000). The hypervisor says
// the worker's old size until the machines are built and its new size after;
// the apply that finishes the cluster root is the one the state keeps, and it
// must be handed the new.
func TestAConvergeReplacingAWorkerRecordsTheHypervisorAsItLeftIt(t *testing.T) {
	f := newVerbFixture(t)
	f.ctx.Converge = true
	f.ctx.ReplaceWorker = "200"
	keepNothing(t)
	const before, after = 8 << 30, 10 << 30
	asked(t, func(ctx *run.Context) (map[string]hypervisorapi.Host, *config.SiteNetwork, error) {
		hosts, site, err := aSiteWithOneHost(ctx)
		size := int64(before)
		if built(t, f) {
			size = after
		}
		host := hosts["node0"]
		host.Machines = append(host.Machines, hypervisorapi.Machine{ID: 10200, MemoryBytes: size, Cores: 2})
		hosts["node0"] = host
		return hosts, site, err
	})
	f.run(t, "take-over", "compute", "cluster", "sterilize")

	whole := finishing(t, f)
	if len(whole) == 0 {
		t.Fatal("the cluster root was never applied whole, so nothing it was handed is kept")
	}
	var handed struct {
		Nodes map[string]hypervisorapi.Host `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(whole[len(whole)-1]), &handed); err != nil {
		t.Fatalf("the apply that finishes the cluster root was handed no hardware it can take: %v", err)
	}
	for _, m := range handed.Nodes["node0"].Machines {
		if m.ID == 10200 && m.MemoryBytes != after {
			t.Errorf("the apply that finishes the cluster root recorded the replaced worker at %d GiB, its size before the converge made it again; the hypervisor holds it at %d GiB, so the record taken next is refused for change output.hardware",
				m.MemoryBytes>>30, after>>30)
		}
	}
}

// A converge that deletes a machine leaves the cluster root holding the
// hypervisor without it (#1224). The deletion is the apply that finishes the
// root, which was handed the reading from before it, so that apply is made
// again with the one from after - and only when there is something to say.
func TestAConvergeThatDeletesAMachineRecordsTheHypervisorWithoutIt(t *testing.T) {
	for name, deletes := range map[string]bool{"a machine is deleted": true, "nothing is deleted": false} {
		t.Run(name, func(t *testing.T) {
			f := newVerbFixture(t)
			f.ctx.Converge = true
			keepNothing(t)
			asked(t, func(ctx *run.Context) (map[string]hypervisorapi.Host, *config.SiteNetwork, error) {
				hosts, site, err := aSiteWithOneHost(ctx)
				if !deletes || len(finishing(t, f)) == 0 {
					host := hosts["node0"]
					host.Machines = append(host.Machines, hypervisorapi.Machine{ID: 10300, MemoryBytes: 8 << 30, Cores: 2})
					hosts["node0"] = host
				}
				return hosts, site, err
			})
			f.run(t, "take-over", "compute", "cluster", "sterilize")

			whole := finishing(t, f)
			want := 1
			if deletes {
				want = 2
			}
			if len(whole) != want {
				t.Fatalf("the cluster root was applied whole %d time(s), and %s, so it is applied %d:\n%s", len(whole), name, want, strings.Join(whole, "\n"))
			}
			if kept := whole[len(whole)-1]; strings.Contains(kept, `"id":10300`) == deletes {
				t.Errorf("%s, and the cluster root was left holding %s", name, kept)
			}
		})
	}
}

// finishing is the hardware handed to each whole apply of the cluster root so
// far, in order.
func finishing(t *testing.T, f *verbFixture) []string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(f.dir, "handed"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		parts := strings.SplitN(line, "|", 3)
		if parts[0] == filepath.Base(f.ctx.Cluster.Dir) && !strings.Contains(parts[1], "-target=") {
			out = append(out, parts[2])
		}
	}
	return out
}

// built says whether the converge has applied the workers' machines yet.
func built(t *testing.T, f *verbFixture) bool {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(f.dir, "handed"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Contains(string(body), "-target="+steps.Workers)
}
