package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/capacity"
)

// threeWorkers is a site of three workers, each holding 8Gi and 4 cores
// for pods, with work that cannot wait of 3Gi on each.
func threeWorkers(t *testing.T) capacity.Snapshot {
	t.Helper()
	node := func(name string) string {
		return `{"metadata":{"name":"` + name + `","labels":{"kubernetes.io/hostname":"` + name + `"}},"status":{"allocatable":{"memory":"8Gi","cpu":"4","pods":"110"}}}`
	}
	pod := func(name, machine string) string {
		return `{"metadata":{"namespace":"running","name":"` + name + `","ownerReferences":[{"kind":"ReplicaSet","name":"` + name + `-1"}]},"spec":{"nodeName":"` + machine + `","priorityClassName":"interactive","containers":[{"name":"c","resources":{"requests":{"memory":"3Gi"}}}]},"status":{"phase":"Running"}}`
	}
	s, err := capacity.Take(capacity.Listings{
		Nodes: []byte(`{"items":[
 {"metadata":{"name":"example-cp-100","labels":{"node-role.kubernetes.io/control-plane":""}},"spec":{"taints":[{"key":"node-role.kubernetes.io/control-plane","effect":"NoSchedule"}]},"status":{"allocatable":{"memory":"4Gi","cpu":"2","pods":"110"}}},
 ` + strings.Join([]string{node("example-wk-200"), node("example-wk-201"), node("example-wk-202")}, ",") + `]}`),
		Namespaces:      []byte(`{"items":[{"metadata":{"name":"running"}}]}`),
		PriorityClasses: []byte(`{"items":[{"metadata":{"name":"interactive"},"value":10001,"preemptionPolicy":"Never"}]}`),
		StorageClasses:  []byte(capacity.Nothing), Volumes: []byte(capacity.Nothing), Claims: []byte(capacity.Nothing),
		Pods: []byte(`{"items":[` + strings.Join([]string{pod("a", "example-wk-200"), pod("b", "example-wk-201"), pod("c", "example-wk-202")}, ",") + `]}`),
	}, nil, "now")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// template writes a config template whose site north has one pool.
func template(t *testing.T, count, memoryMiB, cores int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "management.tpl.json")
	body := fmt.Sprintf(`{"sites": {"north": {"worker_pools": {"workers": {"hypervisor": "node0", "first": 200, "count": %d, "num_cores": %d, "memory_mib": %d}}}}}`, count, cores, memoryMiB)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func allocatable(t *testing.T, s capacity.Snapshot, name string) (string, string) {
	t.Helper()
	for _, n := range s.Of("Node") {
		if dig(n, "metadata", "name") == name {
			return fmt.Sprint(dig(n, "status", "allocatable", "memory")), fmt.Sprint(dig(n, "status", "allocatable", "cpu"))
		}
	}
	t.Fatalf("%s is not in the snapshot", name)
	return "", ""
}

// What a change leaves: a worker its pool no longer counts is taken away,
// a worker its pool resizes holds what it held moved by the change in its
// size, and a change to neither changes nothing.
func TestAChangeLeavesTheWorkersItsPoolsSay(t *testing.T) {
	s := threeWorkers(t)
	was := template(t, 3, 8192, 4)

	fewer, err := leftBy(s, was, template(t, 2, 8192, 4), "north")
	if err != nil {
		t.Fatal(err)
	}
	if !fewer.changed || strings.Join(fewer.removed, ",") != "wk-202" || strings.Join(fewer.remaining(), ",") != "wk-200,wk-201" {
		t.Errorf("a pool of three made two took away %v and left %v", fewer.removed, fewer.remaining())
	}

	smaller, err := leftBy(s, was, template(t, 3, 6144, 6), "north")
	if err != nil {
		t.Fatal(err)
	}
	if mem, cpu := allocatable(t, smaller.after, "wk-201"); !smaller.changed || mem != "6291456Ki" || cpu != "6000m" {
		t.Errorf("a worker 2 GiB smaller and 2 cores larger holds %s and %s for pods, want 6Gi and 6 cores", mem, cpu)
	}

	same, err := leftBy(s, was, template(t, 3, 8192, 4), "north")
	if err != nil {
		t.Fatal(err)
	}
	if same.changed || len(same.removed) > 0 {
		t.Errorf("a change to no pool changed the workers: %+v", same.removed)
	}

	none, err := leftBy(s, filepath.Join(t.TempDir(), "absent.json"), filepath.Join(t.TempDir(), "absent.json"), "north")
	if err != nil || none.changed {
		t.Errorf("trees with no template changed the workers: %v %v", none.changed, err)
	}
}

func TestAResizeThatLeavesAWorkerNothingIsRefused(t *testing.T) {
	if _, err := leftBy(threeWorkers(t), template(t, 3, 8192, 4), template(t, 3, 0, 4), "north"); err == nil || !strings.Contains(err.Error(), "no memory") {
		t.Errorf("a worker left with no memory for pods was taken as a size: %v", err)
	}
	if _, err := millicores("lots"); err == nil {
		t.Error("what is not a processor amount was read as one")
	}
	if m, err := millicores("5800m"); err != nil || m != 5800 {
		t.Errorf("5800m read as %d, %v", m, err)
	}
}

// The site's own scheduler, given the workers a change leaves: a pool made
// smaller, in count or in size, is refused when what cannot wait would have
// nowhere to run with one of the workers left also gone, as the roll takes
// them down one at a time; and stamped when it fits.
func TestTheSchedulerHoldsAChangeToTheWorkersItLeaves(t *testing.T) {
	// Side by side with the others that start a cluster: each has a
	// cluster of its own, by name, and only their starts take turns
	// (capacity.StartTrial), so the package's time is the slowest of them
	// rather than their sum (epoch 16, decision 20).
	t.Parallel()
	for _, program := range []string{starter, asker, store, apiServer, scheduler} {
		if _, err := exec.LookPath(program); err != nil {
			if os.Getenv(needsScheduler) == "" {
				t.Skipf("%s is not on this machine, so the real scheduler is not tried here", program)
			}
			t.Fatalf("%s was to have been delivered and is not on the path: %v", program, err)
		}
	}
	s := threeWorkers(t)
	was := template(t, 3, 8192, 4)
	for _, tc := range []struct {
		name    string
		now     string
		refused bool
	}{
		{"three to two", template(t, 2, 8192, 4), true},
		{"three as they are", template(t, 3, 8192, 4), false},
		{"three at 6 GiB, so two hold the three", template(t, 3, 6144, 4), false},
		{"three at 5 GiB, so two do not", template(t, 3, 5120, 4), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			left, err := leftBy(s, was, tc.now, "north")
			if err != nil {
				t.Fatal(err)
			}
			waits, err := heldOn(s, left, asks{}, asks{}, realScheduler)
			if err != nil {
				t.Fatal(err)
			}
			if refused := len(waits) > 0; refused != tc.refused {
				t.Errorf("refused is %v, want %v: %v", refused, tc.refused, waits)
			}
		})
	}
}

// A change to the workers alone is tried, as a change to the work is; a
// change to neither is not.
func TestAChangeToTheWorkersAloneIsTried(t *testing.T) {
	work := asks{Core: map[string]workload{"a": {Pods: 1, PodBytes: 1 << 30}}}
	if worthTrying(work, work, machinesLeft{}) {
		t.Error("a change to neither the work nor the workers was tried")
	}
	if !worthTrying(work, work, machinesLeft{changed: true}) {
		t.Error("a change to the workers alone was not tried")
	}
	if !worthTrying(asks{}, work, machinesLeft{}) {
		t.Error("a change to the work was not tried")
	}
}
