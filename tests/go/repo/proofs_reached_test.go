package repo

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"homelab/tests/parsed"
)

// The ledger breaks every guarded file and runs its guard, which is half an
// hour of runners, and on a pull request most of that was asking questions the
// change could not have altered. So a pull request proves what it could have
// changed, and the night proves everything (epoch 16, decisions 2 and 20).
//
// A proof is reached by the file it breaks, the place it is written, the guard
// it proves, or the rule it names. What this cannot see is a helper a guard
// calls, so a change to a helper is answered at night. A change to the ledger's
// own machinery reaches everything: nothing else could say the machinery works.
//
// What a pull request reaches can be most of the ledger, which is more than
// ten minutes in one job. So a first job counts the shards that fit it and
// each shard kills its share, dealt round robin (shardsFor, dealt).

// changedSinceEnv is the commit a pull request's run compares itself with.
// Unset, as on main or at a terminal, the whole ledger runs.
const changedSinceEnv = "PROOFS_CHANGED_SINCE"

// reach is which proofs a change could have altered the answer of.
type reach struct {
	whole  bool
	files  map[string]bool
	guards map[string]bool
	rules  map[string]bool
	// harnesses are the rule harnesses whose shared files changed, so every
	// rule they run is reached.
	harnesses map[string]bool
}

// proofMachinery is what every proof depends on.
func proofMachinery(rel string) bool {
	return strings.HasPrefix(rel, "tests/go/parsed/") || rel == "tests/go/repo/mutation_ledger_test.go"
}

// reachOf reads a change: the paths it touched, the guards each declares,
// and whether it touched what every check runs in.
func reachOf(changed []string, guardsIn func(rel string) []string, environment func(rel string) bool) reach {
	r := reach{files: map[string]bool{}, guards: map[string]bool{}, rules: map[string]bool{}, harnesses: map[string]bool{}}
	for _, rel := range changed {
		r.files[rel] = true
		if proofMachinery(rel) || environment(rel) {
			r.whole = true
		}
		for _, g := range guardsIn(rel) {
			r.guards[g] = true
		}
		rest, ok := strings.CutPrefix(rel, conftestRules+"/rules/")
		switch {
		case ok:
			r.rules[strings.SplitN(rest, "/", 2)[0]] = true
		case strings.HasPrefix(rel, semgrepRules+"/"):
			r.harnesses[codeRulesHarness] = true
		case strings.HasPrefix(rel, conftestRules+"/"):
			r.harnesses[configurationRulesHarness] = true
		}
	}
	return r
}

// touches reports whether the change touched this proof itself: the file it
// breaks or the place it is written. Those always run; they are the evidence
// about this change.
func (r reach) touches(m mutation) bool {
	written, _, _ := strings.Cut(m.Source, "#")
	return r.files[m.File] || r.files[written] || r.files[ledgerEntries+"/"+written]
}

// holds reports whether the change could have altered this proof's answer.
func (r reach) holds(m mutation) bool {
	return r.whole ||
		r.touches(m) ||
		r.guards[m.Guard] ||
		(m.Rule != "" && r.rules[m.Rule]) ||
		r.harnesses[m.Guard]
}

// choose is what a run kills, and says how it chose: with no change named
// (the night, or a terminal) every mutant, and with one every mutant the
// change touched or reaches. A mutant it cannot reach could only fail for a
// reason that is not the change's, and the night kills it (decision 20).
func choose(all []mutation, r reach, named bool) ([]mutation, string) {
	if !named {
		return all, fmt.Sprintf("every mutant, %d", len(all))
	}
	var chosen []mutation
	for _, m := range all {
		if r.holds(m) {
			chosen = append(chosen, m)
		}
	}
	return chosen, fmt.Sprintf("every mutant the change reaches, %d of %d", len(chosen), len(all))
}

// A pull request's mutants are dealt to shards, each sized to fit the
// commit stage's ten minutes (epoch 16, decisions 2 and 20). The size is
// worked out here, from what was measured, so a new measurement changes one
// number and not a sum somebody did by hand. Measured on #1039's run of
// 2026-12-12 that killed every mutant in 21 shards, and on main's runs of
// 2026-12-10 for the slow runner.
const (
	// commitStage is the time a pull request's lane is held to.
	commitStage = 600.0
	// counting is the job that works out the shards, before any starts: its
	// whole run, start to finish, as most of it is the runner image pulled.
	counting = 132.0
	// shardSetup is a shard's start, from the job's first line to the
	// ledger's: checkout, the runner image pulled, and tools, modules,
	// providers and pinned actions fetched. The mean of 21 shards.
	shardSetup = 109.0
	// mutantTime is a mutant's share of the ledger's wall time in a shard,
	// four at once, the test binary's compile included: the 21 shards'
	// ledger time over the 711 mutants they killed.
	mutantTime = 5.77
	// slowRunner is how much longer the same job took on a slow runner.
	slowRunner = 1.8
	// mostShards is the most jobs GitHub makes of one matrix.
	mostShards = 256
)

// shardSize is how many mutants a shard kills inside the commit stage on a
// slow runner.
func shardSize() int {
	fits := (commitStage - counting - shardSetup) / (mutantTime * slowRunner)
	return int(fits)
}

// shardsFor is how many shards kill n mutants, extra of them an
// extra-heavy guard's: none for none, one for each extra-heavy mutant at
// least, so each has a shard to start first in, and never more than GitHub
// makes of a matrix, past which each shard holds more.
func shardsFor(n, extra int) int {
	shards := max((n+shardSize()-1)/shardSize(), extra)
	return min(shards, mostShards)
}

// extraHeavyFirst is the chosen mutants with every extra-heavy guard's
// first, each kind in the order it was chosen. Dealt round robin to at
// least as many shards as there are of them, each extra-heavy mutant is
// the first of a shard of its own, and a shard starts its mutants in the
// order they are dealt: on #1039's run of 2026-12-12 the longest was dealt
// last of 34, and its shard took 491 s of ledger for a mutant of 389.
func extraHeavyFirst(chosen []mutation, extra map[string]bool) (ordered []mutation, extras int) {
	var rest []mutation
	for _, m := range chosen {
		if extra[m.Guard] {
			ordered = append(ordered, m)
		} else {
			rest = append(rest, m)
		}
	}
	return append(ordered, rest...), len(ordered)
}

// shardEnv tells a run of a sharded lane which shard it is, as i/N, or to
// count the shards and run nothing, as count. Unset, the run runs
// everything it chose. One name for every lane, the form Jest, Playwright
// and Vitest take as --shard=i/N.
const shardEnv = "SHARD"

// shardAsked is what SHARD asks of a run: to count (count), to run shard i
// of n, or, unset, everything it chose (n is 0). A value it cannot
// read is an error, which the ledger fails on: guessing would prove another
// shard's mutants, or none.
func shardAsked(value string) (i, n int, count bool, err error) {
	if value == "" {
		return 0, 0, false, nil
	}
	if value == "count" {
		return 0, 0, true, nil
	}
	if _, scanErr := fmt.Sscanf(value, "%d/%d", &i, &n); scanErr != nil || fmt.Sprintf("%d/%d", i, n) != value || i < 1 || i > n || n > mostShards {
		return 0, 0, false, fmt.Errorf("%s is %q, which is neither count nor a shard i/N with 1 <= i <= N <= %d", shardEnv, value, mostShards)
	}
	return i, n, false, nil
}

// dealt is shard i of n: every nth mutant, from the ith. Round robin, so
// each shard holds a like share of every policy test's mutants.
func dealt(chosen []mutation, i, n int) []mutation {
	var out []mutation
	for k := i - 1; k < len(chosen); k += n {
		out = append(out, chosen[k])
	}
	return out
}

// shardsSaid is how the counting job says the shards to its matrix, one
// entry a shard, which names it (i of n) and tells it which it is: an empty
// list when the change reaches nothing.
func shardsSaid(n int) string {
	entries := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		entries = append(entries, fmt.Sprintf(`{"i":%d,"n":%d}`, i, n))
	}
	return "[" + strings.Join(entries, ",") + "]"
}

// guardsDeclaredIn is the guards a Go test file declares.
func guardsDeclaredIn(t *testing.T, tree *parsed.Tree, rel string) []string {
	t.Helper()
	if !strings.HasSuffix(rel, "_test.go") || !tree.Exists(rel) {
		return nil
	}
	var guards []string
	for _, d := range tree.Go(t, token.NewFileSet(), rel).Decls {
		if f, ok := d.(*ast.FuncDecl); ok && strings.HasPrefix(f.Name.Name, "Test") {
			guards = append(guards, f.Name.Name)
		}
	}
	return guards
}

// changeSince is the change since a commit, or the whole ledger when none is
// named. A commit it cannot compare with is an error, which the ledger fails
// on: passing would say the change was proved.
func changeSince(t *testing.T, tree *parsed.Tree, since string) (reach, error) {
	t.Helper()
	if since == "" {
		return reach{whole: true}, nil
	}
	out, errs, err := tree.Invoke(parsed.Run{}, "git", "diff", "--name-only", since, "HEAD")
	if err != nil {
		return reach{}, fmt.Errorf("%s is %s, and what changed since it could not be read: %w\n%s", changedSinceEnv, since, err, errs)
	}
	r := reachOf(strings.Fields(string(out)), func(rel string) []string { return guardsDeclaredIn(t, tree, rel) }, checkEnvironment(t))
	for _, job := range findLedgerJobs(t) {
		before, there, err := tree.YAMLAt(since, job.workflow)
		if err != nil {
			return reach{}, fmt.Errorf("reading how %s ran the ledger at %s: %w", job.workflow, since, err)
		}
		after, _, err := tree.YAMLAt("HEAD", job.workflow)
		if err != nil {
			return reach{}, fmt.Errorf("reading how %s runs the ledger: %w", job.workflow, err)
		}
		// Not there before: the job is new, and so is everything about how
		// it runs.
		if !there || !sameLedgerJob(before, after, job.name) {
			r.whole = true
		}
		// And the task the job runs, which is where the ledger's command is:
		// the task itself and the variables the taskfile gives every task.
		tasksBefore, there, err := tree.YAMLAt(since, parsed.Taskfile)
		if err != nil {
			return reach{}, fmt.Errorf("reading how %s ran the ledger at %s: %w", parsed.Taskfile, since, err)
		}
		tasksAfter, _, err := tree.YAMLAt("HEAD", parsed.Taskfile)
		if err != nil {
			return reach{}, fmt.Errorf("reading how %s runs the ledger: %w", parsed.Taskfile, err)
		}
		if !there || !sameLedgerTask(tasksBefore, tasksAfter, job.task) {
			r.whole = true
		}
	}
	return r, nil
}

// ledgerJob is the job that runs the ledger, in the workflow it is in.
type ledgerJob struct {
	workflow, name string
	// task is the task the job runs, which runs the ledger.
	task string
	// actions are this repository's actions it runs, each followed through
	// the actions it runs in turn.
	actions []string
	// counts is a job that runs the ledger only to count its shards, and
	// kills nothing.
	counts bool
}

// onlyCounts reports whether a job runs the ledger only to count the shards
// (SHARD=count), wherever that is set: the workflow's variables, the
// job's, a step's, a command's own, or those of a task it runs. Such a job
// kills no mutant, so it is not what runs the ledger (#1047).
func onlyCounts(t *testing.T, workflow, job string, commands []parsed.Command) bool {
	t.Helper()
	tree := repository(t)
	counting := func(env map[string]any) bool { return fmt.Sprint(env[shardEnv]) == "count" }
	var wf struct {
		Env  map[string]any `yaml:"env"`
		Jobs map[string]struct {
			Env   map[string]any   `yaml:"env"`
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	tree.YAMLInto(t, workflowPath(workflow), &wf)
	if counting(wf.Env) || counting(wf.Jobs[job].Env) {
		return true
	}
	for _, step := range wf.Jobs[job].Steps {
		if env, ok := step["env"].(map[string]any); ok && counting(env) {
			return true
		}
	}
	var tf struct {
		Tasks map[string]struct {
			Env map[string]any `yaml:"env"`
		} `yaml:"tasks"`
	}
	tree.YAMLInto(t, parsed.Taskfile, &tf)
	for _, c := range commands {
		if c.Assigns[shardEnv] == "count" {
			return true
		}
		if task, ok := taskRun(c); ok && counting(tf.Tasks[task].Env) {
			return true
		}
	}
	return false
}

// ledgerTest is the guard the ledger is, by its own name, so a rename
// cannot leave this looking for a test nobody runs.
func ledgerTest() string {
	name := runtime.FuncForPC(reflect.ValueOf(TestTheLedgerProvesEachGuardFailsWhenItShould).Pointer()).Name()
	return name[strings.LastIndex(name, ".")+1:]
}

// laneRunsVariable is a lane that runs the tests a taskfile variable names.
var laneRunsVariable = regexp.MustCompile(`^go test -C tests/go \./repo/ -run "\$([A-Z_]+)"`)

// findLedgerJobs is every job, in any workflow, that runs the ledger against
// a change - the one that counts the shards, and the shards - found by what
// it runs and what it is handed, not by its name or its file. The night runs
// it too, handed nothing, so it kills every mutant and has no change for a
// selection to read. Its actions are followed
// from its steps through every action of this repository they run, so an
// action added to its steps, or to an action it runs, is part of what the
// ledger runs in without anybody writing it down.
func findLedgerJobs(t *testing.T) []ledgerJob {
	t.Helper()
	tree := repository(t)
	test := ledgerTest()
	var tf struct {
		Env map[string]string `yaml:"env"`
	}
	tree.YAMLInto(t, parsed.Taskfile, &tf)
	var found []ledgerJob
	for _, rel := range trackedFiles(t) {
		if !runnable(rel) || strings.HasSuffix(rel, "/action.yml") || strings.HasSuffix(rel, "/action.yaml") {
			continue
		}
		workflow := path.Base(rel)
		var wf struct {
			Jobs map[string]struct {
				Steps []map[string]any `yaml:"steps"`
			} `yaml:"jobs"`
		}
		tree.YAMLInto(t, rel, &wf)
		for name, commands := range jobCommands(t, workflow) {
			runs, task := false, ""
			for _, c := range commands {
				if named, ok := taskRun(c); ok && task == "" {
					task = named
				}
				m := laneRunsVariable.FindStringSubmatch(strings.Join(c.Words, " "))
				if m == nil {
					continue
				}
				selects, err := regexp.Compile(tf.Env[m[1]])
				if err == nil && tf.Env[m[1]] != "" && selects.MatchString(test) {
					runs = true
				}
			}
			compares := false
			for _, step := range wf.Jobs[name].Steps {
				if env, ok := step["env"].(map[string]any); ok {
					_, has := env[changedSinceEnv]
					compares = compares || has
				}
			}
			if runs && compares {
				steps := make([]any, 0, len(wf.Jobs[name].Steps))
				for _, step := range wf.Jobs[name].Steps {
					steps = append(steps, step)
				}
				found = append(found, ledgerJob{workflow: rel, name: name, task: task, actions: actionsRunBy(t, tree, scalarsAt(steps, "uses")),
					counts: onlyCounts(t, workflow, name, commands)})
			}
		}
	}
	if len(found) == 0 {
		t.Fatalf("found no job that runs %s handed %s, and what the ledger runs in is read from the jobs that do", test, changedSinceEnv)
	}
	if !slices.ContainsFunc(found, func(j ledgerJob) bool { return !j.counts }) {
		t.Fatalf("every job that runs %s handed %s runs it with %s=count, which kills no mutant: %v", test, changedSinceEnv, shardEnv, found)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].workflow+"/"+found[i].name < found[j].workflow+"/"+found[j].name })
	return found
}

// actionsRunBy is the directories of this repository's actions that these
// references run, and the actions those run in turn.
func actionsRunBy(t *testing.T, tree *parsed.Tree, uses []string) []string {
	t.Helper()
	seen := map[string]bool{}
	for len(uses) > 0 {
		ref := uses[0]
		uses = uses[1:]
		dir, ours := strings.CutPrefix(ref, "$/")
		if !ours || seen[dir] {
			continue
		}
		seen[dir] = true
		meta := dir + "/action.yml"
		if !tree.Exists(meta) {
			meta = dir + "/action.yaml"
		}
		uses = append(uses, scalarsAt(tree.YAMLDocuments(t, meta), "uses")...)
	}
	dirs := make([]string, 0, len(seen))
	for dir := range seen {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs
}

// sameLedgerJob reports whether two versions of a workflow run the ledger
// the same way: the job itself, and what the workflow gives every job - its
// variables and its defaults. Another job changing is not the ledger's.
func sameLedgerJob(before, after any, job string) bool {
	given := func(doc any) map[string]any {
		wf, _ := doc.(map[string]any)
		jobs, _ := wf["jobs"].(map[string]any)
		return map[string]any{"job": jobs[job], "env": wf["env"], "defaults": wf["defaults"]}
	}
	return reflect.DeepEqual(given(before), given(after))
}

// sameLedgerTask reports whether two versions of the taskfile run the
// ledger's task the same way: the task itself, and what the taskfile gives
// every task - its variables. Another task changing is not the ledger's.
func sameLedgerTask(before, after any, task string) bool {
	given := func(doc any) map[string]any {
		tf, _ := doc.(map[string]any)
		tasks, _ := tf["tasks"].(map[string]any)
		return map[string]any{"task": tasks[task], "env": tf["env"]}
	}
	return reflect.DeepEqual(given(before), given(after))
}

// checkEnvironment is what every proof's guard runs in: the actions the
// ledger's job runs, found from its steps, and the image the offline action
// runs it in - the build's context, what the build reads from outside it,
// and its pins.
// A change to any of it can alter any proof's answer, and the proofs it
// reaches are not the ones whose files it touched: #879 moved the ledger into
// an image three weeks behind its Dockerfile, its pull request proved a
// handful, and main found the rest failing. The job's own definition is
// compared in changeSince.
func checkEnvironment(t *testing.T) func(rel string) bool {
	t.Helper()
	order := pullRequestRunnerOrder(t)
	within := []string{order.Context}
	for _, job := range findLedgerJobs(t) {
		within = append(within, job.actions...)
	}
	within = append(within, order.Reads...)
	exact := map[string]bool{}
	if order.Pins != "" {
		exact[order.Pins] = true
	}
	return func(rel string) bool {
		if exact[rel] {
			return true
		}
		for _, dir := range within {
			if rel == dir || strings.HasPrefix(rel, dir+"/") {
				return true
			}
		}
		return false
	}
}

// A pull request's checks run on its merge with main as main is now, while the
// event's base.sha stays at the commit the branch was made from. Compared with
// that, whatever main merged since counts as the pull request's own: six
// documents killed all 838 mutants on 2026-12-26 (#1052).
func TestAPullRequestIsNotComparedWithWhereItsBranchWasMade(t *testing.T) {
	light(t)
	tree := repository(t)
	for _, job := range findLedgerJobs(t) {
		var wf struct {
			Jobs map[string]struct {
				Steps []struct {
					Env map[string]any `yaml:"env"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		tree.YAMLInto(t, job.workflow, &wf)
		for _, step := range wf.Jobs[job.name].Steps {
			since, has := step.Env[changedSinceEnv]
			if has && strings.Contains(fmt.Sprint(since), "pull_request.base.sha") {
				t.Errorf("%s job %s compares a pull request with its base.sha, where its branch was made, but runs on its merge with main as it is now, so everything main merged since counts as its own change. Compare with HEAD^1, the main that merge was made from.", job.workflow, job.name)
			}
		}
	}
}

func TestAChangeReachesTheProofsItCouldAlter(t *testing.T) {
	light(t)
	declares := func(rel string) []string {
		if rel == "tests/go/repo/x_test.go" {
			return []string{"TestX"}
		}
		return nil
	}
	environment := func(rel string) bool { return rel == "images/checks/Dockerfile" }
	proof := mutation{Guard: "TestX", File: "scripts/thing.sh", Source: "TestX.one.yml"}
	rule := mutation{Guard: configurationRulesHarness, Rule: "some_rule", File: "scripts/other.yml", Source: "TestTheConfigurationRulesHold.a.yml"}
	code := mutation{Guard: codeRulesHarness, Rule: "some-id", File: "scripts/other.yml", Source: "TestTheCodeRulesHold.a.yml"}
	inApp := mutation{Guard: "TestY", File: "modules/applications/a/x", Source: "modules/applications/a/tests/mutations.yml#3"}

	for _, c := range []struct {
		name    string
		changed []string
		proof   mutation
		want    bool
	}{
		{"the file it breaks", []string{"scripts/thing.sh"}, proof, true},
		{"its own file", []string{"tests/mutations/TestX.one.yml"}, proof, true},
		{"the file declaring its guard", []string{"tests/go/repo/x_test.go"}, proof, true},
		{"a place in an application's ledger", []string{"modules/applications/a/tests/mutations.yml"}, inApp, true},
		{"the rule it names", []string{"policy/conftest/rules/some_rule/some_rule.rego"}, rule, true},
		{"another rule", []string{"policy/conftest/rules/other_rule/other_rule.rego"}, rule, false},
		{"what every configuration rule shares", []string{"policy/conftest/lib/lib.rego"}, rule, true},
		{"the code rules", []string{"policy/semgrep/credentials.yml"}, code, true},
		{"the code rules, for a configuration rule", []string{"policy/semgrep/credentials.yml"}, rule, false},
		{"the ledger's own machinery", []string{"tests/go/repo/mutation_ledger_test.go"}, proof, true},
		{"the parsers", []string{"tests/go/parsed/proofs.go"}, proof, true},
		{"nothing of its own", []string{"docs/epochs/README.md"}, proof, false},
		{"what every check runs in", []string{"images/checks/Dockerfile"}, proof, true},
		{"nothing at all", nil, proof, false},
	} {
		if got := reachOf(c.changed, declares, environment).holds(c.proof); got != c.want {
			t.Errorf("%s: a change to %v reaching %s is %v, want %v", c.name, c.changed, c.proof.Source, got, c.want)
		}
	}
}

// No change named is main's run, so it proves the whole ledger; a change named
// and unreadable is not a pass, and proves nothing by accident.
func TestARunProvesTheWholeLedgerOrTheChangeItCanRead(t *testing.T) {
	light(t)
	tree := repository(t)
	whole, err := changeSince(t, tree, "")
	if err != nil || !whole.holds(mutation{Guard: "TestAnything"}) {
		t.Errorf("with no change named, a proof was left out of the run: %v", err)
	}
	if _, err := changeSince(t, tree, "a-commit-nobody-made"); err == nil {
		t.Error("a commit that cannot be compared with was read as a change")
	}
}

// What every check runs in is found where it is declared: the action the
// offline jobs run, and the runner image's build and its pins. Each reaches the whole ledger, and nothing beside them does.
func TestWhatEveryCheckRunsInReachesTheWholeLedger(t *testing.T) {
	light(t)
	in := checkEnvironment(t)
	order := pullRequestRunnerOrder(t)
	reached := []string{order.Context + "/Dockerfile"}
	jobs := findLedgerJobs(t)
	for _, job := range jobs {
		if len(job.actions) == 0 {
			t.Fatalf("%s runs no action of this repository's, which is not how the ledger runs: the reading of its steps has stopped matching", job.name)
		}
		for _, dir := range job.actions {
			reached = append(reached, dir+"/action.yml")
		}
	}
	job := jobs[0]
	for _, rel := range reached {
		if !in(rel) {
			t.Errorf("%s is part of what every check runs in, and a change to it would prove only the proofs that name it", rel)
		}
	}
	for _, rel := range []string{"docs/epochs/README.md", job.actions[0] + "-elsewhere/action.yml"} {
		if in(rel) {
			t.Errorf("%s is not what any check runs in, and a change to it would run the whole ledger", rel)
		}
	}
}

// An action the ledger's job runs is followed into the actions it runs, and
// a reference to anything that is not this repository's is not followed: a
// pinned action is held by the file that pins it, which is one of these.
func TestAnActionIsFollowedIntoTheActionsItRuns(t *testing.T) {
	light(t)
	tree := parsed.Empty(t)
	tree.Write(t, "a/action.yml", "runs:\n  using: composite\n  steps:\n    - uses: $/b\n    - uses: owner/repo@0123456789012345678901234567890123456789ab\n")
	tree.Write(t, "b/action.yaml", "runs:\n  using: composite\n  steps:\n    - uses: $/a\n")
	tree.Write(t, "c/action.yml", "runs:\n  using: composite\n  steps: []\n")
	got := actionsRunBy(t, tree, []string{"$/a", "actions/checkout@0123456789012345678901234567890123456789ab"})
	if want := []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("followed %v, want %v", got, want)
	}
}

// The ledger's job is the same when nothing it is given changed: its own
// block, and the workflow's variables and defaults. Another job is not it.
func TestTheLedgersTaskIsComparedByWhatItIsGiven(t *testing.T) {
	light(t)
	base := "env:\n  A: x\ntasks:\n  ledger:\n    cmds: [a]\n  other:\n    cmds: [a]\n"
	for _, c := range []struct {
		name  string
		after string
		same  bool
	}{
		{"nothing", base, true},
		{"another task", strings.Replace(base, "  other:\n    cmds: [a]", "  other:\n    cmds: [b]", 1), true},
		{"the task itself", strings.Replace(base, "  ledger:\n    cmds: [a]", "  ledger:\n    cmds: [b]", 1), false},
		{"a variable every task is given", strings.Replace(base, "A: x", "A: y", 1), false},
	} {
		var before, after any
		if err := yaml.Unmarshal([]byte(base), &before); err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal([]byte(c.after), &after); err != nil {
			t.Fatal(err)
		}
		if same := sameLedgerTask(before, after, "ledger"); same != c.same {
			t.Errorf("%s: same %v, want %v", c.name, same, c.same)
		}
	}
}

func TestTheLedgersJobIsComparedByWhatItIsGiven(t *testing.T) {
	light(t)
	base := "env:\n  A: x\ndefaults:\n  run:\n    shell: bash\njobs:\n  ledger:\n    runs-on: r\n  other:\n    runs-on: r\n"
	for _, c := range []struct {
		name  string
		after string
		same  bool
	}{
		{"nothing", base, true},
		{"another job", strings.Replace(base, "  other:\n    runs-on: r", "  other:\n    runs-on: s", 1), true},
		{"the job itself", strings.Replace(base, "  ledger:\n    runs-on: r", "  ledger:\n    runs-on: s", 1), false},
		{"a variable every job is given", strings.Replace(base, "A: x", "A: y", 1), false},
		{"the defaults", strings.Replace(base, "shell: bash", "shell: sh", 1), false},
	} {
		var before, after any
		if err := yaml.Unmarshal([]byte(base), &before); err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal([]byte(c.after), &after); err != nil {
			t.Fatal(err)
		}
		if same := sameLedgerJob(before, after, "ledger"); same != c.same {
			t.Errorf("%s: same %v, want %v", c.name, same, c.same)
		}
	}
}

// A pull request kills every mutant its change touched or reaches, and
// nothing it cannot reach; with no change named, every mutant.
func TestAPullRequestKillsEveryMutantItReaches(t *testing.T) {
	light(t)
	var all []mutation
	for g := 0; g < 6; g++ {
		for i := 0; i < 10; i++ {
			all = append(all, mutation{
				Guard:  fmt.Sprintf("TestG%d", g),
				File:   fmt.Sprintf("scripts/g%d/f%d.sh", g, i),
				Source: fmt.Sprintf("TestG%d.m%d.yml", g, i),
			})
		}
	}
	for _, c := range []struct {
		name  string
		r     reach
		named bool
		want  int
	}{
		{"no change named", reach{}, false, len(all)},
		{"a change reaching everything", reach{whole: true}, true, len(all)},
		{"a change reaching one policy test", reach{guards: map[string]bool{"TestG3": true}}, true, 10},
		{"a change touching two files", reach{files: map[string]bool{"scripts/g0/f0.sh": true, "scripts/g5/f9.sh": true}}, true, 2},
		{"a change reaching nothing", reach{}, true, 0},
	} {
		if got, how := choose(all, c.r, c.named); len(got) != c.want {
			t.Errorf("%s: %d mutants run, want %d (%s)", c.name, len(got), c.want, how)
		}
	}
}

// The shards a change's mutants need: none for none, one more each time a
// shard is full, and each shard sized to fit ten minutes on a slow runner.
// Dealt round robin, every mutant is in exactly one shard.
func TestTheMutantsAreDealtToShardsThatFitTenMinutes(t *testing.T) {
	light(t)
	size := shardSize()
	if worst := shardSetup + float64(size)*mutantTime*slowRunner; size < 1 || counting+worst > commitStage {
		t.Errorf("a shard of %d mutants takes %.0f s on a slow runner after %.0f s of counting, past the %.0f s it is sized for", size, worst, counting, commitStage)
	}
	for _, c := range []struct{ mutants, extra, shards int }{
		{0, 0, 0}, {1, 0, 1}, {size, 0, 1}, {size + 1, 0, 2}, {2 * size, 0, 2}, {700, 0, (700 + size - 1) / size}, {size * 1000, 0, mostShards},
		{3, 3, 3}, {size, 2, 2}, {2 * size, 1, 2},
	} {
		if got := shardsFor(c.mutants, c.extra); got != c.shards {
			t.Errorf("%d mutants, %d of them extra heavy, take %d shards, want %d", c.mutants, c.extra, got, c.shards)
		}
	}

	// Three extra-heavy among them, chosen last: each is still the first
	// of a shard, and no shard holds two.
	var chosen []mutation
	for i := 0; i < 2*size+3; i++ {
		guard := "TestLight"
		if i >= 2*size {
			guard = "TestLong"
		}
		chosen = append(chosen, mutation{Guard: guard, Source: fmt.Sprintf("m%d.yml", i)})
	}
	ordered, extras := extraHeavyFirst(chosen, map[string]bool{"TestLong": true})
	if extras != 3 || len(ordered) != len(chosen) {
		t.Fatalf("%d extra-heavy of %d ordered, want 3 of %d", extras, len(ordered), len(chosen))
	}
	n := shardsFor(len(ordered), extras)
	seen := map[string]int{}
	long := 0
	for i := 1; i <= n; i++ {
		share := dealt(ordered, i, n)
		if len(share) > size {
			t.Errorf("shard %d of %d holds %d mutants, past the %d that fit", i, n, len(share), size)
		}
		for k, m := range share {
			seen[m.Source]++
			if m.Guard == "TestLong" {
				long++
				if k != 0 {
					t.Errorf("shard %d of %d starts an extra-heavy mutant %d of %d, not first", i, n, k+1, len(share))
				}
			}
		}
	}
	if long != 3 {
		t.Errorf("%d extra-heavy mutants were dealt, want 3", long)
	}
	for _, m := range chosen {
		if seen[m.Source] != 1 {
			t.Errorf("%s is in %d shards, want exactly one", m.Source, seen[m.Source])
		}
	}

	if got, want := shardsSaid(2), `[{"i":1,"n":2},{"i":2,"n":2}]`; got != want {
		t.Errorf("two shards are said as %s, want %s", got, want)
	}
	if got := shardsSaid(0); got != "[]" {
		t.Errorf("no shard is said as %s, want []", got)
	}
}

// SHARD says which shard a run is, or to count: anything else fails
// the run rather than proving another shard's mutants, or none.
func TestARunReadsWhichShardItIs(t *testing.T) {
	light(t)
	for _, c := range []struct {
		value       string
		i, n        int
		count, fail bool
	}{
		{"", 0, 0, false, false},
		{"count", 0, 0, true, false},
		{"1/1", 1, 1, false, false},
		{"3/7", 3, 7, false, false},
		{"0/7", 0, 0, false, true},
		{"8/7", 0, 0, false, true},
		{"1/257", 0, 0, false, true},
		{"3/7 ", 0, 0, false, true},
		{"3 of 7", 0, 0, false, true},
		{"Count", 0, 0, false, true},
	} {
		i, n, count, err := shardAsked(c.value)
		if (err != nil) != c.fail || i != c.i || n != c.n || count != c.count {
			t.Errorf("%q read as shard %d of %d, count %v, error %v; want %d of %d, count %v, failing %v", c.value, i, n, count, err, c.i, c.n, c.count, c.fail)
		}
	}
}
