package phases

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
	"homelab/details/hypervisorapi"
)

// standingSite is a site with one control plane and one worker, both built
// and on their hypervisor, in the middle of a move to another Kubernetes: the
// control plane's API server has moved and nothing else has.
type standingSite struct {
	ctx   *run.Context
	dir   string
	hosts map[string]hypervisorapi.Host
	site  *config.SiteNetwork
}

func newStandingSite(t *testing.T) *standingSite {
	t.Helper()
	t.Setenv("TF_VAR_"+runningInput, "")
	s := &standingSite{
		ctx: run.NewContext(t.TempDir(), "site0"),
		dir: t.TempDir(),
		hosts: map[string]hypervisorapi.Host{"node0": {Machines: []hypervisorapi.Machine{
			{ID: 10100}, {ID: 10200},
		}}},
		site: &config.SiteNetwork{Machines: []config.PlannedMachine{
			{Role: config.ControlPlane, Key: "100", IP: "192.0.2.100", VMID: 10100},
			{Role: config.Worker, Key: "200", IP: "192.0.2.200", VMID: 10200},
		}},
	}
	s.ctx.Converge = true
	if err := os.MkdirAll(s.ctx.Cluster.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s.holds(t, steps.ControlPlaneConfig+`["100"]`, steps.WorkerConfig+`["200"]`)
	for _, ip := range []string{"192.0.2.100", "192.0.2.200"} {
		s.answers(t, talosVersion, ip, `{"version": "v1.14.9"}`)
		s.answers(t, "KubeletConfigs.kubernetes.talos.dev", ip, `{"image": "kubelet:v1.37.1"}`)
	}
	s.answers(t, "APIServerConfigs.kubernetes.talos.dev", "192.0.2.100", `{"image": "apiserver:v1.37.4@sha256:0f"}`)
	s.answers(t, "ControllerManagerConfigs.kubernetes.talos.dev", "192.0.2.100", `{"image": "manager:v1.37.1"}`)
	s.answers(t, "SchedulerConfigs.kubernetes.talos.dev", "192.0.2.100", `{"image": "scheduler:v1.37.1"}`)

	for name, body := range map[string]string{
		// A root that recorded nothing has no such output, and tofu fails.
		"tofu": `case "$1 $*" in
  "state "*) cat state ;;
  *running*) cat recorded ;;
  *) echo "context: site0" ;;
esac`,
		// A machine with no answer written is one that does not answer.
		"talosctl": `[ "$1 $3 $6 $7" = "--nodes get -o json" ] || exit 9
echo "$4 $2" >> asked
for node in $(echo "$2" | tr , ' '); do
  printf '{"node": "%s", "metadata": {"type": "%s", "id": "%s"}, "spec": ' "$node" "$4" "$5"
  cat "$4.$node" || exit 1
  echo '}'
done`,
	} {
		script := "#!/bin/sh\ncd '" + s.dir + "' || exit 8\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", s.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return s
}

func (s *standingSite) holds(t *testing.T, addresses ...string) {
	t.Helper()
	mustWriteFile(t, filepath.Join(s.dir, "state"), strings.Join(addresses, "\n")+"\n")
}

func (s *standingSite) answers(t *testing.T, kind, ip, spec string) {
	t.Helper()
	mustWriteFile(t, filepath.Join(s.dir, kind+"."+ip), spec)
}

func (s *standingSite) handOver() error { return handOverRunning(s.ctx, s.hosts, s.site) }

// handed is what the root was handed, or nil for nothing.
func handedRunning(t *testing.T) *siteRuns {
	t.Helper()
	raw := os.Getenv("TF_VAR_" + runningInput)
	if raw == "" {
		return nil
	}
	var got siteRuns
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("what was handed over is not what the root's variable takes: %v", err)
	}
	return &got
}

// A machine's configuration says which Kubernetes it runs and Talos acts on
// it at once, so a converge writes back what each machine has: image by
// image, because halfway through a move they differ.
func TestAConvergeHandsOverWhatEachMachineRuns(t *testing.T) {
	s := newStandingSite(t)
	s.answers(t, talosVersion, "192.0.2.200", `{"version": "v1.14.10"}`)
	if err := s.handOver(); err != nil {
		t.Fatal(err)
	}
	want := &siteRuns{
		// The oldest of each, and ten is after nine.
		Talos: "v1.14.9", Kubernetes: "1.37.1",
		Images: map[string]map[string]string{
			"100": {
				"KubeletConfig":               "kubelet:v1.37.1",
				"KubeAPIServerConfig":         "apiserver:v1.37.4@sha256:0f",
				"KubeControllerManagerConfig": "manager:v1.37.1",
				"KubeSchedulerConfig":         "scheduler:v1.37.1",
			},
			"200": {"KubeletConfig": "kubelet:v1.37.1"},
		},
	}
	if got := handedRunning(t); !reflect.DeepEqual(got, want) {
		t.Errorf("the root was handed\n  %+v\nand the machines run\n  %+v", got, want)
	}
}

// Written from the release instead, a new version would reach the machine
// nobody could read, past the one thing that upgrades a site (#1520).
func TestAConvergeThatCannotReadAMachineStops(t *testing.T) {
	for name, broken := range map[string]func(*standingSite){
		"a machine that does not answer": func(s *standingSite) {
			_ = os.Remove(filepath.Join(s.dir, "KubeletConfigs.kubernetes.talos.dev.192.0.2.200"))
		},
		"a control plane with no scheduler": func(s *standingSite) {
			s.answers(t, "SchedulerConfigs.kubernetes.talos.dev", "192.0.2.100", `{}`)
		},
		"an image with no version in it": func(s *standingSite) {
			s.answers(t, "KubeletConfigs.kubernetes.talos.dev", "192.0.2.200", `{"image": "kubelet:latest"}`)
		},
		"a Talos with no version": func(s *standingSite) {
			s.answers(t, talosVersion, "192.0.2.200", `{"version": "main"}`)
		},
		"an answer that is not JSON": func(s *standingSite) {
			s.answers(t, talosVersion, "192.0.2.200", `nothing`)
		},
		"a machine that is left out of the answer": func(s *standingSite) {
			mustWriteFile(t, filepath.Join(s.dir, "short"), "")
			script := "#!/bin/sh\necho '{\"node\": \"192.0.2.100\", \"spec\": {\"version\": \"v1.14.9\", \"image\": \"a:v1.37.1\"}}'\n"
			if err := os.WriteFile(filepath.Join(s.dir, "talosctl"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"a state that cannot be listed": func(s *standingSite) {
			_ = os.Remove(filepath.Join(s.dir, "state"))
		},
	} {
		s := newStandingSite(t)
		broken(s)
		err := s.handOver()
		if err == nil || !strings.Contains(err.Error(), "Nothing has been changed") {
			t.Errorf("%s: the converge went on, or did not say that nothing changed: %v", name, err)
		}
		if got := handedRunning(t); got != nil {
			t.Errorf("%s: the root was handed %+v, which nobody read", name, got)
		}
	}
}

// A machine that is gone is built again by a converge, as it always was, and
// one that was never configured has nothing to keep. Neither is asked.
func TestOnlyAMachineThatStandsIsAsked(t *testing.T) {
	for name, gone := range map[string]func(*standingSite){
		"gone from its hypervisor": func(s *standingSite) {
			s.hosts["node0"] = hypervisorapi.Host{Machines: []hypervisorapi.Machine{{ID: 10100}}}
		},
		"built and never configured": func(s *standingSite) {
			s.holds(t, steps.ControlPlaneConfig+`["100"]`, steps.Workers+`["200"]`)
		},
	} {
		s := newStandingSite(t)
		gone(s)
		if err := s.handOver(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := handedRunning(t)
		if got == nil || got.Images["100"] == nil || got.Images["200"] != nil {
			t.Errorf("%s: the root was handed %+v", name, got)
		}
		asked, err := os.ReadFile(filepath.Join(s.dir, "asked"))
		if err != nil || strings.Contains(string(asked), "192.0.2.200") {
			t.Errorf("%s: the machine was asked what it runs (%v):\n%s", name, err, asked)
		}
	}

	// And a site with none is built at its release.
	s := newStandingSite(t)
	s.holds(t, "module.cluster.something.else")
	if err := s.handOver(); err != nil {
		t.Fatal(err)
	}
	if got := handedRunning(t); got != nil {
		t.Errorf("a site that runs nothing was handed %+v", got)
	}
}

// A plan and a record write to no machine. They are handed what the last
// converge recorded, or an upgrade since would read as a change nobody made.
func TestAnythingButAConvergeIsHandedWhatWasRecorded(t *testing.T) {
	s := newStandingSite(t)
	s.ctx.Converge = false
	for name, c := range map[string]struct{ recorded, want string }{
		"recorded":            {`{"talos": "v1.14.8"}`, `{"talos": "v1.14.8"}`},
		"recorded as nothing": {"null", ""},
		"never recorded":      {"", ""},
	} {
		t.Setenv("TF_VAR_"+runningInput, "left over")
		if c.recorded == "" {
			_ = os.Remove(filepath.Join(s.dir, "recorded"))
		} else {
			mustWriteFile(t, filepath.Join(s.dir, "recorded"), c.recorded+"\n")
		}
		if err := s.handOver(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := os.Getenv("TF_VAR_" + runningInput); got != c.want {
			t.Errorf("%s: handed %q, want %q", name, got, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, "asked")); err == nil {
		t.Error("the machines were asked, by a run that writes to none")
	}
}

// Through the verb: a converge hands over what the machines run, in the same
// breath as the hardware and before anything is applied.
func TestAConvergeReadsTheMachinesBeforeItAppliesAnything(t *testing.T) {
	s := newStandingSite(t)
	asked(t, func(*run.Context) (map[string]hypervisorapi.Host, *config.SiteNetwork, error) {
		return s.hosts, s.site, nil
	})
	for _, m := range []*config.PlannedMachine{&s.site.Machines[0], &s.site.Machines[1]} {
		m.Hypervisor, m.MemoryBytes = "node0", 0
	}
	if _, err := rootFor(s.ctx, config.ClusterRoot, nil); err != nil {
		t.Fatal(err)
	}
	if got := handedRunning(t); got == nil || !slices.Equal([]string{got.Talos, got.Kubernetes}, []string{"v1.14.9", "1.37.1"}) {
		t.Errorf("a run that reached the cluster root was handed %+v", got)
	}
}
