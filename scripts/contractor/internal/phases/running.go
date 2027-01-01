package phases

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
	"homelab/details/capacity"
	"homelab/details/hypervisorapi"
)

// runningInput is the cluster root's variable that carries what the site's
// machines run. Output again unchanged, as hardwareInput is, so the record
// holds it.
//
// Which Kubernetes a machine runs is a line of its configuration, and Talos
// acts on that line at once. A converge writes the configuration of every
// machine, so written from the release a new version reached all of them
// together, past everything an upgrade is held to. One thing upgrades a site,
// and it is Tuppr (#1520): a converge writes back what each machine has.
const runningInput = "running"

// siteRuns is what the cluster module takes as `running`: the oldest Talos
// and the oldest Kubernetes on the site, which a new machine starts at, and
// each machine's own images by the kind of the document that names them.
type siteRuns struct {
	Talos      string                       `json:"talos"`
	Kubernetes string                       `json:"kubernetes"`
	Images     map[string]map[string]string `json:"images"`
}

// What a machine is asked, as Talos names it. Each holds the image its
// configuration names, and nothing else of the answer is read or printed:
// Talos counts some of these as sensitive.
const talosVersion = "Versions.runtime.talos.dev"

type namedImage struct{ document, resource, id string }

var (
	everyMachineNames = []namedImage{
		{"KubeletConfig", "KubeletConfigs.kubernetes.talos.dev", "kubelet"},
	}
	aControlPlaneNames = []namedImage{
		{"KubeAPIServerConfig", "APIServerConfigs.kubernetes.talos.dev", capacity.APIServer},
		{"KubeControllerManagerConfig", "ControllerManagerConfigs.kubernetes.talos.dev", capacity.ControllerManager},
		{"KubeSchedulerConfig", "SchedulerConfigs.kubernetes.talos.dev", capacity.Scheduler},
	}
)

// handOverRunning puts what the site's machines run where every tofu run in
// the cluster root will find it.
//
// Only a converge asks the machines, because only a converge writes to them.
// Anything else compares the site with what was last recorded, and is handed
// that: asked afresh, an upgrade since the last converge would read as a
// change nobody made.
//
// A machine that stands and does not answer stops the converge. Left out, it
// would be written the version the others run, which may move it.
func handOverRunning(ctx *run.Context, hosts map[string]hypervisorapi.Host, site *config.SiteNetwork) error {
	if err := os.Unsetenv("TF_VAR_" + runningInput); err != nil {
		return err
	}
	if !ctx.Converge {
		recorded, err := run.CmdOutputQuiet(ctx.Cluster.Dir, "tofu", "output", "-no-color", "-json", runningInput)
		// A site recorded before this was read has no such output.
		if err != nil || recorded == "null" || !json.Valid([]byte(recorded)) {
			return nil
		}
		return os.Setenv("TF_VAR_"+runningInput, recorded)
	}
	runs, err := readRunning(ctx, hosts, site)
	if err != nil {
		return fmt.Errorf(`could not read which versions the site's machines run, and a converge that does not know could move one: %w

Nothing has been changed`, err)
	}
	if runs == nil {
		return nil
	}
	run.Info(fmt.Sprintf("the site runs Talos %s and Kubernetes %s, and this leaves every machine at what it has", runs.Talos, runs.Kubernetes))
	facts, err := json.Marshal(runs)
	if err != nil {
		return err
	}
	return os.Setenv("TF_VAR_"+runningInput, string(facts))
}

// readRunning asks every machine that stands what it runs. Nil where none
// does.
func readRunning(ctx *run.Context, hosts map[string]hypervisorapi.Host, site *config.SiteNetwork) (*siteRuns, error) {
	standing, err := machinesThatStand(ctx, hosts, site)
	if err != nil || len(standing) == 0 {
		return nil, err
	}
	talosconfig, cleanup, err := writeAccess(ctx.In(ctx.Cluster), "talosconfig")
	if err != nil {
		return nil, err
	}
	defer cleanup()

	var planes []config.PlannedMachine
	for _, m := range standing {
		if m.Role == config.ControlPlane {
			planes = append(planes, m)
		}
	}
	runs := &siteRuns{Images: map[string]map[string]string{}}
	versions, err := askMachines(ctx, talosconfig, standing, talosVersion, "version")
	if err != nil {
		return nil, err
	}
	var talos, kubernetes [][3]int
	for key, answer := range versions {
		v, ok := versionNamed(answer.Version)
		if !ok {
			return nil, fmt.Errorf("machine %s does not say which Talos it runs", key)
		}
		talos = append(talos, v)
		runs.Images[key] = map[string]string{}
	}
	for _, of := range []struct {
		machines []config.PlannedMachine
		names    []namedImage
	}{{standing, everyMachineNames}, {planes, aControlPlaneNames}} {
		if len(of.machines) == 0 {
			continue
		}
		for _, named := range of.names {
			answers, err := askMachines(ctx, talosconfig, of.machines, named.resource, named.id)
			if err != nil {
				return nil, err
			}
			for key, answer := range answers {
				v, ok := versionNamed(answer.Image)
				if !ok {
					return nil, fmt.Errorf("machine %s does not say which version its %s names", key, named.document)
				}
				kubernetes = append(kubernetes, v)
				runs.Images[key][named.document] = answer.Image
			}
		}
	}
	runs.Talos, runs.Kubernetes = "v"+oldest(talos), oldest(kubernetes)
	return runs, nil
}

// machinesThatStand is each planned machine that has been given a
// configuration and is still on its hypervisor. One that is gone is built
// again, as a converge always did, and starts at what the others run.
func machinesThatStand(ctx *run.Context, hosts map[string]hypervisorapi.Host, site *config.SiteNetwork) ([]config.PlannedMachine, error) {
	listed, err := run.CmdOutput(ctx.Cluster.Dir, "tofu", "state", "list")
	if err != nil {
		return nil, fmt.Errorf("listing the machines the state holds: %w", err)
	}
	configured := strings.Fields(listed)
	there := map[int]bool{}
	for _, host := range hosts {
		for _, m := range host.Machines {
			there[m.ID] = true
		}
	}
	configOf := map[config.MachineRole]string{
		config.ControlPlane: steps.ControlPlaneConfig,
		config.Worker:       steps.WorkerConfig,
		config.Untrusted:    steps.ZoneConfig,
	}
	var standing []config.PlannedMachine
	for _, m := range site.Machines {
		if !slices.Contains(configured, fmt.Sprintf("%s[%q]", configOf[m.Role], m.Key)) {
			continue
		}
		if !there[m.VMID] {
			run.Info("machine " + m.Key + " is gone from its hypervisor, so it is built again at what the others run")
			continue
		}
		standing = append(standing, m)
	}
	return standing, nil
}

// answer is what is read of a machine's reply: the version of its Talos, or
// the image a document names.
type answer struct{ Version, Image string }

// askMachines asks each machine for one of Talos's resources and returns the
// answers by the machine's key. Every machine answers or none is believed.
func askMachines(ctx *run.Context, talosconfig string, machines []config.PlannedMachine, resource, id string) (map[string]answer, error) {
	keys := map[string]string{}
	var ips []string
	for _, m := range machines {
		keys[m.IP] = m.Key
		ips = append(ips, m.IP)
	}
	out, err := run.CmdOutputEnv(ctx.Dir, []string{"TALOSCONFIG=" + talosconfig},
		"talosctl", "--nodes", strings.Join(ips, ","), "get", resource, id, "-o", "json")
	if err != nil {
		return nil, fmt.Errorf("asking the machines for %s: %w", resource, err)
	}
	answers := map[string]answer{}
	for replies := json.NewDecoder(strings.NewReader(out)); ; {
		var reply struct {
			Node string `json:"node"`
			Spec answer `json:"spec"`
		}
		if err := replies.Decode(&reply); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("the machines' answer for %s is not the JSON talosctl writes", resource)
		}
		if key, ok := keys[reply.Node]; ok {
			answers[key] = reply.Spec
		}
	}
	for _, m := range machines {
		if _, ok := answers[m.Key]; !ok {
			return nil, fmt.Errorf("machine %s did not answer for %s", m.Key, resource)
		}
	}
	return answers, nil
}

// aVersion is a release's version, alone or as the tag of an image that may
// be held to its contents as well.
var aVersion = regexp.MustCompile(`^(?:.+:)?v(\d+)\.(\d+)\.(\d+)(?:@.+)?$`)

func versionNamed(name string) (v [3]int, ok bool) {
	parts := aVersion.FindStringSubmatch(name)
	if parts == nil {
		return v, false
	}
	for i := range v {
		n, err := strconv.Atoi(parts[i+1])
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func oldest(versions [][3]int) string {
	least := slices.MinFunc(versions, func(a, b [3]int) int { return slices.Compare(a[:], b[:]) })
	return fmt.Sprintf("%d.%d.%d", least[0], least[1], least[2])
}
