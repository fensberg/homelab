package repo

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/token"
	"os"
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
// ten minutes. So it kills every mutant its change touched itself, and of the
// rest at most one for each policy test or rule, drawn by a seed, up to a cap
// (choose). A run that would kill nothing kills one, so a selection that
// quietly chose nothing cannot pass every pull request until the night.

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

// pullRequestCap is how many mutants a pull request's run kills, past the ones
// its change touched itself. Sized for a slow runner: on main's runs of
// 2026-12-10 a mutant cost about 5.3 s of a job's time, whatever it broke, and
// the same job took from 582 s to 1,054 s from one run to the next. Sixty fit
// ten minutes at that worst case. Each mutant's time is in the run's log (-v).
const pullRequestCap = 60

// seedEnv draws a run's sample again: the seed a run prints.
const seedEnv = "MUTANTS_SEED"

// seedOf is the run's seed: the one asked for, or the tree under test, so
// the same tree always draws the same mutants and a different change draws
// different ones, with nothing kept between runs.
func seedOf(t *testing.T, tree *parsed.Tree) string {
	t.Helper()
	if s := os.Getenv(seedEnv); s != "" {
		return s
	}
	out, errs, err := tree.Invoke(parsed.Run{}, "git", "rev-parse", "HEAD^{tree}")
	if err != nil {
		t.Fatalf("the tree a seed is drawn from could not be read: %v\n%s", err, errs)
	}
	return strings.TrimSpace(string(out))
}

// draw is where a name falls under a seed: a fixed order for one seed, and
// another for the next.
func draw(seed, name string) uint64 {
	h := sha256.Sum256([]byte(seed + "\x00" + name))
	return binary.BigEndian.Uint64(h[:8])
}

// target is what a mutant is evidence about: its policy test, and the rule or
// application test it names.
func target(m mutation) string { return m.Guard + "/" + m.Rule + "/" + m.Test }

// choose is what a run kills, and says how it chose.
//
// With no change named (the night, or a terminal) it is everything. With one,
// it is every mutant the change touched itself, and the rest of what it
// reaches up to cap: all of it when it fits, otherwise at most one for each
// target, drawn by the seed. When that is nothing, it is one mutant drawn from
// all of them.
func choose(all []mutation, r reach, named bool, seed string, cap int) ([]mutation, string) {
	if !named {
		return all, fmt.Sprintf("every mutant, %d", len(all))
	}
	var chosen, rest []mutation
	for _, m := range all {
		switch {
		case r.touches(m):
			chosen = append(chosen, m)
		case r.holds(m):
			rest = append(rest, m)
		}
	}
	touched := len(chosen)
	if touched+len(rest) <= cap {
		chosen = append(chosen, rest...)
		if len(chosen) > 0 {
			return chosen, fmt.Sprintf("every mutant the change reaches, %d", len(chosen))
		}
		if len(all) == 0 {
			return nil, "no mutant at all"
		}
		one := all[0]
		for _, m := range all[1:] {
			if draw(seed, m.Source) < draw(seed, one.Source) {
				one = m
			}
		}
		return []mutation{one}, "the change reaches no mutant, so one drawn from them all"
	}
	best := map[string]mutation{}
	for _, m := range rest {
		k := target(m)
		if b, ok := best[k]; !ok || draw(seed, m.Source) < draw(seed, b.Source) {
			best[k] = m
		}
	}
	targets := make([]string, 0, len(best))
	for k := range best {
		targets = append(targets, k)
	}
	sort.Slice(targets, func(i, j int) bool { return draw(seed, targets[i]) < draw(seed, targets[j]) })
	for _, k := range targets {
		if len(chosen) >= cap {
			break
		}
		chosen = append(chosen, best[k])
	}
	return chosen, fmt.Sprintf("the %d mutants the change touched and %d drawn of the %d more it reaches, at most one per policy test or rule; the night kills the rest",
		touched, len(chosen)-touched, len(rest))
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
	job := findLedgerJob(t)
	before, there, err := tree.YAMLAt(since, job.workflow)
	if err != nil {
		return reach{}, fmt.Errorf("reading how %s ran the ledger at %s: %w", job.workflow, since, err)
	}
	after, _, err := tree.YAMLAt("HEAD", job.workflow)
	if err != nil {
		return reach{}, fmt.Errorf("reading how %s runs the ledger: %w", job.workflow, err)
	}
	// Not there before: the ledger's job is new, and so is everything about
	// how it runs.
	if !there || !sameLedgerJob(before, after, job.name) {
		r.whole = true
	}
	// And the task the job runs, which is where the ledger's command is: the
	// task itself and the variables the taskfile gives every task.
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
}

// ledgerTest is the guard the ledger is, by its own name, so a rename
// cannot leave this looking for a test nobody runs.
func ledgerTest() string {
	name := runtime.FuncForPC(reflect.ValueOf(TestTheLedgerProvesEachGuardFailsWhenItShould).Pointer()).Name()
	return name[strings.LastIndex(name, ".")+1:]
}

// laneRunsVariable is a lane that runs the tests a taskfile variable names.
var laneRunsVariable = regexp.MustCompile(`^go test -C tests/go \./repo/ -run "\$([A-Z_]+)"`)

// findLedgerJob is the one job, in any workflow, that runs the ledger against
// a change: found by what it runs and what it is handed, not by its name or
// its file. The night runs it too, handed nothing, so it kills every mutant
// and has no change for a selection to read. Its actions are followed
// from its steps through every action of this repository they run, so an
// action added to its steps, or to an action it runs, is part of what the
// ledger runs in without anybody writing it down.
func findLedgerJob(t *testing.T) ledgerJob {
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
				found = append(found, ledgerJob{workflow: rel, name: name, task: task, actions: actionsRunBy(t, tree, scalarsAt(steps, "uses"))})
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("found %d jobs that run %s handed %s, and what the ledger runs in is read from the one that is: %v", len(found), test, changedSinceEnv, found)
	}
	return found[0]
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
// and its pins - with the pools' manifests, which pin that image by digest.
// A change to any of it can alter any proof's answer, and the proofs it
// reaches are not the ones whose files it touched: #879 moved the ledger into
// an image three weeks behind its Dockerfile, its pull request proved a
// handful, and main found the rest failing. The job's own definition is
// compared in changeSince.
func checkEnvironment(t *testing.T) func(rel string) bool {
	t.Helper()
	order := pullRequestRunnerOrder(t)
	within := append([]string{order.Context}, findLedgerJob(t).actions...)
	within = append(within, order.Reads...)
	exact := map[string]bool{}
	if order.Pins != "" {
		exact[order.Pins] = true
	}
	for _, release := range runnerSets(t) {
		path, _ := fluxObject(t, kindHelmRelease, release)
		exact[path] = true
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
// offline jobs run, the runner image's build and its pins, and the manifests
// that pin it. Each reaches the whole ledger, and nothing beside them does.
func TestWhatEveryCheckRunsInReachesTheWholeLedger(t *testing.T) {
	light(t)
	in := checkEnvironment(t)
	job := findLedgerJob(t)
	if len(job.actions) == 0 {
		t.Fatalf("%s runs no action of this repository's, which is not how the ledger runs: the reading of its steps has stopped matching", job.name)
	}
	order := pullRequestRunnerOrder(t)
	path, _ := fluxObject(t, kindHelmRelease, runnerSets(t)[0])
	reached := []string{order.Context + "/Dockerfile", path}
	for _, dir := range job.actions {
		reached = append(reached, dir+"/action.yml")
	}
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

// A pull request kills what its change touched, then a sample of the rest by
// the seed, at most one per target; the same seed draws the same sample, and
// a change reaching nothing still kills one.
func TestAPullRequestKillsWhatItTouchedAndASampleOfTheRest(t *testing.T) {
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
	everything := reach{whole: true, files: map[string]bool{"scripts/g0/f0.sh": true, "scripts/g0/f1.sh": true}}
	sources := func(ms []mutation) []string {
		var out []string
		for _, m := range ms {
			out = append(out, m.Source)
		}
		return out
	}

	if got, _ := choose(all, everything, false, "s", 10); len(got) != len(all) {
		t.Errorf("with no change named, %d of %d mutants run, want every one", len(got), len(all))
	}

	got, how := choose(all, everything, true, "s", 10)
	if len(got) != 2+6 {
		t.Errorf("a change reaching all %d killed %d, want the 2 it touched and one for each of the 6 policy tests (%s)", len(all), len(got), how)
	}
	if capped, how := choose(all, everything, true, "s", 5); len(capped) != 5 {
		t.Errorf("a change reaching all %d killed %d, want the cap of 5 (%s)", len(all), len(capped), how)
	}
	if !slices.Contains(sources(got), "TestG0.m0.yml") || !slices.Contains(sources(got), "TestG0.m1.yml") {
		t.Errorf("a mutant the change touched was left out of the run: %v", sources(got))
	}
	perTarget := map[string]int{}
	for _, m := range got[2:] {
		perTarget[target(m)]++
	}
	for k, n := range perTarget {
		if n > 1 {
			t.Errorf("%d mutants of %s were drawn; one per policy test or rule spreads the sample", n, k)
		}
	}

	again, _ := choose(all, everything, true, "s", 10)
	if !slices.Equal(sources(got), sources(again)) {
		t.Errorf("one seed drew two samples, so a rerun can disagree with the run: %v, then %v", sources(got), sources(again))
	}
	differs := false
	for _, seed := range []string{"t", "u", "v", "w"} {
		other, _ := choose(all, everything, true, seed, 10)
		differs = differs || !slices.Equal(sources(got), sources(other))
	}
	if !differs {
		t.Error("every seed drew the same sample, so the ones left out are left out on every pull request")
	}

	if got, _ := choose(all, everything, true, "s", 1); len(got) != 2 {
		t.Errorf("past the cap, %d ran, want both mutants the change touched", len(got))
	}

	if got, how := choose(all, reach{}, true, "s", 10); len(got) != 1 {
		t.Errorf("a change reaching nothing killed %d, want one drawn from them all (%s)", len(got), how)
	}

	few := reach{guards: map[string]bool{"TestG3": true}}
	if got, _ := choose(all, few, true, "s", 20); len(got) != 10 {
		t.Errorf("a change reaching 10 mutants killed %d; under the cap it kills them all", len(got))
	}
}
