package repo

import (
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
	"homelab/tests/parsed"
)

// test / policy and test / unit are dealt to shards as the mutation lane
// is, and counted by the same job (epoch 16, decision 20). Policy is dealt
// by guard, round robin, by each guard's own opening; unit by Go module,
// whole, so every module's coverage is still judged on all of its tests in
// one place. Each lane's size is worked out from what was measured, as the
// mutation lane's is, so a lane grows shards as it grows tests and nobody
// sets a number by hand. Measured on #1039's run 49013809189, 2026-12-12.
const (
	// policySetup is test / policy's start: checkout, the runner image
	// pulled, and modules, providers and pinned actions fetched.
	policySetup = 76.0
	// guardTime is a guard's share of test / policy's wall time, four
	// processors at once: 417 s over the 370 tests it ran.
	guardTime = 1.13
	// unitSetup is test / unit's start: checkout, tools delivered, Go set
	// up.
	unitSetup = 30.0
	// moduleTime is a Go module's share of test / unit's wall time: 373 s
	// over the 18 modules it tested, 298 s of it scripts/engineer.
	moduleTime = 20.7
)

// policyShards is how many shards test / policy runs n guards in: one at
// least, since every guard outside a lane of its own is run there.
func policyShards(n int) int {
	fits := (commitStage - counting - policySetup) / (guardTime * slowRunner)
	size := int(fits)
	return min(max((n+size-1)/size, 1), mostShards)
}

// unitShards is how many shards test / unit runs n modules in: one at
// least, and never more than the runners its pool has, past which a shard
// waits for another to finish and pays its start again for nothing.
func unitShards(n, runners int) int {
	fits := (commitStage - counting - unitSetup) / (moduleTime * slowRunner)
	size := int(fits)
	return min(max((n+size-1)/size, 1), runners, mostShards)
}

// laneSelected is every guard a lane of its own selects, by the taskfile
// variables that name them, an alternation of names anchored whole: the
// full run skips them, and they are never dealt with the others.
func laneSelected(t *testing.T) map[string]bool {
	t.Helper()
	var tf struct {
		Env map[string]string `yaml:"env"`
	}
	repository(t).YAMLInto(t, parsed.Taskfile, &tf)
	named := regexp.MustCompile(`^\^\(([A-Za-z0-9_|]+)\)\$$`)
	selected := map[string]bool{}
	for _, value := range tf.Env {
		if m := named.FindStringSubmatch(value); m != nil {
			for _, name := range strings.Split(m[1], "|") {
				selected[name] = true
			}
		}
	}
	return selected
}

// policyGuards is every guard test / policy deals: each in this package
// that no lane of its own selects, by name.
func policyGuards(t *testing.T) []string {
	t.Helper()
	own := laneSelected(t)
	var guards []string
	for _, name := range repoTestFuncs(t) {
		if !own[name] {
			guards = append(guards, name)
		}
	}
	sort.Strings(guards)
	return guards
}

var (
	dealingOnce  sync.Once
	dealingIndex map[string]int
)

// dealtHere skips a guard that is not this shard's, when the run is a shard
// of test / policy: SHARD is i/N, and the guard is one policy deals. Every
// guard's opening calls it, so a guard added is dealt without anybody
// listing it, and the command the lane runs is the whole run it always was.
// A guard of a lane of its own is never dealt: the mutation lane runs the
// ledger with SHARD set, and the ledger deals its mutants itself. Nor is a
// guard run by the harness against a copy, which is judged whole.
func dealtHere(t *testing.T) {
	t.Helper()
	value := os.Getenv(shardEnv)
	if value == "" || parsed.Inner() {
		return
	}
	i, n, count, err := shardAsked(value)
	if err != nil {
		t.Fatal(err)
	}
	if count {
		return
	}
	dealingOnce.Do(func() {
		dealingIndex = map[string]int{}
		for k, name := range policyGuards(t) {
			dealingIndex[name] = k
		}
	})
	if shard, dealt := guardShard(dealingIndex, t.Name(), n); dealt && shard != i {
		t.Skipf("test / policy is dealt to %d shards, round robin by name, and this guard is shard %d's; this is shard %d", n, shard, i)
	}
}

// guardShard is the shard of n a guard is dealt to, by its place among the
// guards policy deals, and whether policy deals it at all.
func guardShard(index map[string]int, name string, n int) (shard int, dealt bool) {
	k, dealt := index[name]
	if !dealt {
		return 0, false
	}
	return k%n + 1, true
}

// unitModuleDirs is every program's Go module, by directory, in the order
// test / unit deals them: bytewise, as `LC_ALL=C sort` puts them.
func unitModuleDirs(t *testing.T) []string {
	t.Helper()
	var dirs []string
	for _, m := range goModules(t) {
		dirs = append(dirs, m.dir)
	}
	sort.Strings(dirs)
	return dirs
}

// dealtModules is the modules shard i of n tests: every nth from the ith,
// as scripts/tasks/test/unit.sh takes them.
func dealtModules(dirs []string, i, n int) []string {
	var out []string
	for k := i - 1; k < len(dirs); k += n {
		out = append(out, dirs[k])
	}
	return out
}

// runnersFor is how many jobs at once the runners of the job that runs a
// task can take: its pool's maxRunners, read from the release that makes
// the set it asks for, or as many as a matrix makes on GitHub's own.
func runnersFor(t *testing.T, workflow, task string) int {
	t.Helper()
	var wf struct {
		Jobs map[string]struct {
			RunsOn string `yaml:"runs-on"`
		} `yaml:"jobs"`
	}
	repository(t).YAMLInto(t, workflowPath(workflow), &wf)
	var jobs []string
	for job, commands := range jobCommands(t, workflow) {
		if slices.ContainsFunc(commands, func(c parsed.Command) bool { named, ok := taskRun(c); return ok && named == task }) {
			jobs = append(jobs, job)
		}
	}
	if len(jobs) != 1 {
		t.Fatalf("%s runs task %s in %d jobs, %v, where its shards are one job's matrix", workflow, task, len(jobs), jobs)
	}
	runsOn := wf.Jobs[jobs[0]].RunsOn
	for _, release := range runnerSets(t) {
		_, manifest := fluxObject(t, kindHelmRelease, release)
		prefix, templated := strings.CutSuffix(yamlScalar(t, manifest, "runnerScaleSetName"), "${SITE}")
		if !templated || prefix == "" || !strings.HasPrefix(runsOn, prefix) {
			continue
		}
		for _, d := range manifest {
			var doc struct {
				Kind string `yaml:"kind"`
				Spec struct {
					Values struct {
						MaxRunners int `yaml:"maxRunners"`
					} `yaml:"values"`
				} `yaml:"spec"`
			}
			if as(d, &doc) == nil && doc.Kind == kindHelmRelease {
				if doc.Spec.Values.MaxRunners < 1 {
					t.Fatalf("the runners %s asks for (%s) take %d jobs at once, which is no runner", jobs[0], release, doc.Spec.Values.MaxRunners)
				}
				return doc.Spec.Values.MaxRunners
			}
		}
		t.Fatalf("the runners %s asks for (%s) are made by no release found in their manifest", jobs[0], release)
	}
	return mostShards
}

// laneShards is the shards of test / policy and test / unit, as the
// counting job says them to their matrices.
func laneShards(t *testing.T) (policy, unit int) {
	t.Helper()
	return policyShards(len(policyGuards(t))), unitShards(len(unitModuleDirs(t)), runnersFor(t, "pr-validation.yml", "test:unit"))
}

// Each lane's shard is sized to fit the commit stage on a slow runner, after
// the count; one shard at least; unit no more than its pool's runners.
func TestThePolicyAndUnitLanesAreDealtToShardsThatFitTenMinutes(t *testing.T) {
	light(t)
	guardsFit := (commitStage - counting - policySetup) / (guardTime * slowRunner)
	guards := int(guardsFit)
	if worst := policySetup + float64(guards)*guardTime*slowRunner; guards < 1 || counting+worst > commitStage {
		t.Errorf("a policy shard of %d guards takes %.0f s on a slow runner after %.0f s of counting, past %.0f s", guards, worst, counting, commitStage)
	}
	for _, c := range []struct{ guards, shards int }{
		{0, 1}, {1, 1}, {guards, 1}, {guards + 1, 2}, {3 * guards, 3},
	} {
		if got := policyShards(c.guards); got != c.shards {
			t.Errorf("%d guards take %d policy shards, want %d", c.guards, got, c.shards)
		}
	}
	modulesFit := (commitStage - counting - unitSetup) / (moduleTime * slowRunner)
	modules := int(modulesFit)
	for _, c := range []struct{ modules, runners, shards int }{
		{0, 4, 1}, {modules, 4, 1}, {modules + 1, 4, 2}, {modules + 1, 1, 1}, {10 * modules, 4, 4}, {10 * modules, mostShards, 10},
	} {
		if got := unitShards(c.modules, c.runners); got != c.shards {
			t.Errorf("%d modules on %d runners take %d unit shards, want %d", c.modules, c.runners, got, c.shards)
		}
	}

	// Every module in exactly one shard, at any count.
	dirs := []string{".github/workflows/a/b", "scripts/a", "scripts/b", "scripts/c", "scripts/d"}
	for n := 1; n <= len(dirs)+1; n++ {
		seen := map[string]int{}
		for i := 1; i <= n; i++ {
			for _, d := range dealtModules(dirs, i, n) {
				seen[d]++
			}
		}
		for _, d := range dirs {
			if seen[d] != 1 {
				t.Errorf("in %d shards, %s is dealt %d times, want once", n, d, seen[d])
			}
		}
	}
}

// The guards test / policy deals are this package's, less those a lane of
// its own runs: the ledger is never dealt away from the mutation lane, nor
// the coverage guard from test / unit.
func TestPolicyDealsEveryGuardButThoseOfALaneOfItsOwn(t *testing.T) {
	light(t)
	guards := policyGuards(t)
	own := laneSelected(t)
	if len(own) == 0 {
		t.Fatal("no taskfile variable names a lane's own guards, so policy would deal the ledger and the coverage guard away from their lanes")
	}
	for _, g := range []string{ledgerTest(), "TestEveryUncoveredFunctionIsDeclared"} {
		if slices.Contains(guards, g) {
			t.Errorf("test / policy deals %s, which a lane of its own runs, so that lane's shards would skip it", g)
		}
	}
	if len(guards)+len(own) < len(repoTestFuncs(t)) {
		t.Errorf("test / policy deals %d guards and lanes of their own select %d, short of the %d this package declares", len(guards), len(own), len(repoTestFuncs(t)))
	}
	if !sort.StringsAreSorted(guards) {
		t.Error("the guards are not dealt in their sorted order, so two shards could each count another's")
	}

	// Every guard in exactly one shard, at any count; none of a lane of its
	// own in any.
	index := map[string]int{}
	for k, g := range guards {
		index[g] = k
	}
	for n := 1; n <= 3; n++ {
		ran := map[string]int{}
		for i := 1; i <= n; i++ {
			for _, g := range guards {
				if shard, dealt := guardShard(index, g, n); dealt && shard == i {
					ran[g]++
				}
			}
		}
		for _, g := range guards {
			if ran[g] != 1 {
				t.Errorf("in %d shards, %s runs in %d of them, want one", n, g, ran[g])
			}
		}
	}
	if _, dealt := guardShard(index, ledgerTest(), 2); dealt {
		t.Errorf("%s is dealt, and a shard of the mutation lane would skip the ledger itself", ledgerTest())
	}
}

// Every lane the count says reaches its matrix by the one name: the counting
// job hands each on as an output of that name, from the offline action's
// output of that name, and every job that reads the count's outputs reads
// one of them. A name said on one side and read as another leaves the
// matrix nothing to expand, and every shard of that lane fails to start.
func TestEveryLaneCountedReachesItsMatrixByOneName(t *testing.T) {
	light(t)
	const workflow = "pr-validation.yml"
	var wf struct {
		Jobs map[string]struct {
			If       string            `yaml:"if"`
			Outputs  map[string]string `yaml:"outputs"`
			Strategy yaml.Node         `yaml:"strategy"`
			Steps    []struct {
				ID   string `yaml:"id"`
				Uses string `yaml:"uses"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	repository(t).YAMLInto(t, workflowPath(workflow), &wf)
	var counting []string
	for job, commands := range jobCommands(t, workflow) {
		if slices.ContainsFunc(commands, func(c parsed.Command) bool { named, ok := taskRun(c); return ok && named == "test:shards" }) {
			counting = append(counting, job)
		}
	}
	if len(counting) != 1 {
		t.Fatalf("%s counts the shards in %d jobs, %v, where one says them to every matrix", workflow, len(counting), counting)
	}
	job := wf.Jobs[counting[0]]
	var step string
	for _, s := range job.Steps {
		if s.Uses == offlineAction {
			step = s.ID
		}
	}
	var action struct {
		Outputs map[string]struct {
			Value string `yaml:"value"`
		} `yaml:"outputs"`
	}
	repository(t).YAMLInto(t, workflowPath("offline/action.yml"), &action)
	fromCheck := regexp.MustCompile(`^\$\{\{ steps\.[A-Za-z0-9_-]+\.outputs\.([A-Za-z0-9_-]+) \}\}$`)

	lanes := lanesCounted(t, 0)
	for lane := range lanes {
		if want := "${{ steps." + step + ".outputs." + lane + " }}"; job.Outputs[lane] != want {
			t.Errorf("the count says %s=, and %s hands it on as %q, want %q", lane, counting[0], job.Outputs[lane], want)
		}
		if m := fromCheck.FindStringSubmatch(action.Outputs[lane].Value); m == nil || m[1] != lane {
			t.Errorf("the count says %s=, and the offline action hands no output %s from its check's (%q)", lane, lane, action.Outputs[lane].Value)
		}
	}
	for name := range job.Outputs {
		if _, said := lanes[name]; !said {
			t.Errorf("%s hands on %s, which the count never says", counting[0], name)
		}
	}
	read := regexp.MustCompile(`needs\.` + regexp.QuoteMeta(counting[0]) + `\.outputs\.([A-Za-z0-9_-]+)`)
	for name, j := range wf.Jobs {
		var strategy strings.Builder
		if j.Strategy.Kind != 0 {
			out, err := yaml.Marshal(&j.Strategy)
			if err != nil {
				t.Fatal(err)
			}
			strategy.Write(out)
		}
		for _, m := range read.FindAllStringSubmatch(j.If+"\n"+strategy.String(), -1) {
			if _, said := lanes[m[1]]; !said {
				t.Errorf("%s reads %s from %s, which the count never says, so it reads nothing", name, m[0], counting[0])
			}
		}
	}
}
