package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"homelab/tests/parsed"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// heavy skips a guard under `go test -short`, which is what the pre-push hook
// runs, and says why the guard can wait for the pull request.
//
// THE BUDGET. A push should take about thirty seconds, and a hook nobody
// waits on is a hook nobody bypasses. The full suite took 160 seconds at
// push, and two checks on the checks were 107 of them. So a push runs what
// cannot be undone once it is public - a real name, a secret, an unsigned
// commit - the guards that answer in milliseconds, and those that take a few
// seconds and are what pull requests fail on most (epoch 16, decision 19).
// CI's Test lane runs everything, without -short, on every pull request.
//
// WHAT MAY BE HEAVY. A guard whose failure a later push can fix, which costs
// whole seconds, and which seldom fails. Never one that stops something being published that
// cannot be unpublished - a real name or address in a fixture or a pasted
// transcript is public the moment the push lands, and no later push takes it
// back.
func heavy(t *testing.T, why string) {
	t.Helper()
	if why == "" {
		t.Fatal("heavy needs the reason this guard can wait for the pull request")
	}
	if testing.Short() {
		t.Skip("heavy, so it runs on the pull request rather than at push: " + why)
	}
	dealtHere(t)
}

// light is how a guard that answers in milliseconds opens: it runs at push,
// beside the others. Every guard opens with light, heavy, extraHeavy or
// serial, so its first line says how it runs
// (TestEveryGuardOpensBySayingHowItRuns).
func light(t *testing.T) {
	t.Helper()
	dealtHere(t)
	t.Parallel()
}

// extraHeavy is how a heavy guard opens whose every run is long: a mutant
// of it took past two minutes. It is heavy in every way, and one thing
// more: the mutation lane deals its mutants first, one to a shard, so each
// starts first in a shard of its own rather than last behind thirty others
// (epoch 16, decision 20). Said on the guard, where how it runs is said,
// rather than in a list beside the ledger. The night says when a heavy
// guard's mutant has grown long enough to be this, or this one short
// enough not to be (TestTheLedgerProvesEachGuardFailsWhenItShould).
func extraHeavy(t *testing.T, why string) {
	t.Helper()
	heavy(t, why)
}

// serial is how a guard opens that cannot run beside another, because it
// changes the process - its environment or where it runs - and says why. It
// still runs at push, after the guards beside it are done.
func serial(t *testing.T, why string) {
	t.Helper()
	if why == "" {
		t.Fatal("serial needs the reason this guard cannot run beside the others")
	}
	dealtHere(t)
}

// The skip above is honest only while something runs the heavy guards. It is
// the pull request: the test lanes run this package without -short, and this
// refuses a workflow that passes it, because a -short in CI would turn every
// heavy guard into a green skip with nothing left anywhere that runs it.
//
// The tier runs in several lanes, so "runs the whole package" is several
// commands: test:policy runs `go test ./...` skipping the meta-tests and the
// guards with lanes of their own, and those lanes run only them. Each set is
// named once, in a variable at the top of the taskfile (META_TESTS,
// OWN_LANE_TESTS, REMOVAL_TESTS), and that is where this looks for the gap.
// A name in it that matches no test would be skipped by one lane and
// selected by nothing in the other - `-run` with no match passes with "no
// tests to run" - so every name must be a test that exists.
//
// What a lane runs is read through its task: a job's work is one task
// (epoch 16, decision 18), so the commands are the taskfile's and its
// scripts', reached from pr-validation.yml's jobs.
func TestHeavyGuardsRunOnEveryPullRequest(t *testing.T) {
	light(t)
	var tf struct {
		Env map[string]string `yaml:"env"`
	}
	repository(t).YAMLInto(t, parsed.Taskfile, &tf)

	// The full run, and the variables it skips by: `-skip "$META_TESTS"` or
	// `-skip "$META_TESTS|$OWN_LANE_TESTS"`. Each one names tests some other
	// lane runs with `go test -C tests/go ./repo/ -run "$NAME"`.
	fullRun := regexp.MustCompile(`^go test -C tests/go \./\.\.\.(?: -skip "((?:\$[A-Z_]+\|)*\$[A-Z_]+)")?$`)
	// A lane may carry a -skip of its own: a guard that runs the suite in copies
	// hands them the lane's, so the tests of other lanes do not run in them.
	laneRun := regexp.MustCompile(`^go test -C tests/go \./repo/ -run "\$([A-Z_]+)"(?: -skip "(?:\$[A-Z_]+\|)*\$[A-Z_]+")?$`)
	full := false
	var skipped []string
	ranBy := map[string]bool{}
	for job, commands := range jobCommands(t, "pr-validation.yml") {
		// A job that only counts the mutation shards runs the ledger and
		// kills nothing, so it is no lane that runs it (#1047).
		counts := onlyCounts(t, "pr-validation.yml", job, commands)
		for _, c := range commands {
			run := strings.Join(c.Words, " ")
			if m := fullRun.FindStringSubmatch(run); m != nil {
				full = true
				for _, v := range strings.Split(m[1], "|") {
					if v != "" {
						skipped = append(skipped, strings.TrimPrefix(v, "$"))
					}
				}
			}
			if m := laneRun.FindStringSubmatch(run); m != nil && !counts {
				ranBy[m[1]] = true
			}
			if len(c.Words) >= 2 && c.Words[0] == "go" && c.Words[1] == "test" && slices.Contains(c.Words, "-short") {
				t.Errorf("pr-validation.yml runs Go tests with -short: %s\n\n"+
					"-short is the push budget, and the pull request is where the heavy guards "+
					"it skips are supposed to run", run)
			}
		}
	}
	if !full {
		t.Error("pr-validation.yml no longer runs `go test -C tests/go ./...` through any job's task, so the guards " +
			"heavy() skips at push run nowhere - every one of them is switched off")
		return
	}

	// What the full run skips must run somewhere else, selected by the same
	// variable, and every name in it must be a test: `-run` with no match
	// passes with "no tests to run".
	defined := map[string]bool{}
	for _, f := range repoTestFuncs(t) {
		defined[f] = true
	}
	for _, name := range skipped {
		if !ranBy[name] {
			t.Errorf("pr-validation.yml skips $%s in the full run of tests/go and no lane "+
				"runs them with `go test -C tests/go ./repo/ -run \"$%s\"`, so they run nowhere", name, name)
		}
		decl := regexp.MustCompile(`^\^\(([A-Za-z0-9_|]+)\)\$$`).FindStringSubmatch(tf.Env[name])
		if decl == nil {
			t.Errorf("the full run skips $%s but %s does not declare it at the top as "+
				"%s: \"^(TestA|TestB)$\", so this cannot check that each name is a real test", name, parsed.Taskfile, name)
			continue
		}
		for _, test := range strings.Split(decl[1], "|") {
			if !defined[test] {
				t.Errorf("%s names %s, which is not a test in tests/go/repo.\n\n"+
					"The full run skips it and the lane's -run matches nothing, which "+
					"passes with \"no tests to run\". Rename it here to match the test.", name, test)
			}
		}
	}
}

// repoTestFuncs lists every top-level test declared in this package.
func repoTestFuncs(t *testing.T) []string {
	t.Helper()
	tree := repository(t)
	fset := token.NewFileSet()
	var out []string
	for _, rel := range tree.Files(t) {
		if filepath.Dir(rel) != guardsDir || !strings.HasSuffix(rel, "_test.go") {
			continue
		}
		for _, d := range tree.Go(t, fset, rel).Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") && takesT(fn) {
				out = append(out, fn.Name.Name)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("found no tests in tests/go/repo, so no name could be checked against them")
	}
	return out
}

// takesT reports whether a function's one parameter is a *testing.T.
func takesT(fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	if len(params) != 1 || len(params[0].Names) > 1 {
		return false
	}
	star, ok := params[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "testing" && sel.Sel.Name == "T"
}

// Every guard opens by saying how it runs: light(t), heavy(t, why) or
// serial(t, why), as its first statement. The push ran 253 guards one after
// another and took 27 seconds against a budget of ten; side by side they
// take under eight. A guard that said nothing ran at push alone and made
// every guard after it wait, and it was found only by reading its whole body.
// Read here as the first statement and nothing else, so the line a reviewer
// reads first is the one this holds.
func TestEveryGuardOpensBySayingHowItRuns(t *testing.T) {
	light(t)
	tree := repository(t)
	fset := token.NewFileSet()
	read := 0
	for _, rel := range tree.Files(t) {
		if filepath.Dir(rel) != guardsDir || !strings.HasSuffix(rel, "_test.go") {
			continue
		}
		for _, d := range tree.Go(t, fset, rel).Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || !takesT(fn) || fn.Body == nil {
				continue
			}
			read++
			if opening(fn) == "" {
				t.Errorf("%s: %s does not open by saying how it runs. Its first statement is light(t), heavy(t, why), extraHeavy(t, why) or serial(t, why).", fset.Position(fn.Pos()), fn.Name.Name)
			}
		}
	}
	if read < 100 {
		t.Fatalf("read only %d guards from %s, which is not this package", read, guardsDir)
	}
}

// extraHeavyGuards is every guard that opens with extraHeavy, by name, read
// from how each guard opens.
func extraHeavyGuards(t *testing.T) map[string]bool {
	t.Helper()
	tree := repository(t)
	fset := token.NewFileSet()
	extra := map[string]bool{}
	for _, rel := range tree.Files(t) {
		if filepath.Dir(rel) != guardsDir || !strings.HasSuffix(rel, "_test.go") {
			continue
		}
		for _, d := range tree.Go(t, fset, rel).Decls {
			fn, ok := d.(*ast.FuncDecl)
			if ok && fn.Recv == nil && fn.Body != nil && strings.HasPrefix(fn.Name.Name, "Test") && opening(fn) == "extraHeavy" {
				extra[fn.Name.Name] = true
			}
		}
	}
	return extra
}

// openings is each way a guard may say how it runs.
var openings = map[string]bool{"light": true, "heavy": true, "extraHeavy": true, "serial": true}

// opening is how a test's first statement says it runs, or nothing when it
// does not.
func opening(fn *ast.FuncDecl) string {
	if len(fn.Body.List) == 0 {
		return ""
	}
	stmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return ""
	}
	call, ok := stmt.X.(*ast.CallExpr)
	if !ok {
		return ""
	}
	if f, ok := call.Fun.(*ast.Ident); ok && openings[f.Name] {
		return f.Name
	}
	return ""
}

// The reading, on tests made up here.
func TestAGuardsOpeningIsReadFromItsFirstStatement(t *testing.T) {
	light(t)
	for src, want := range map[string]string{
		"func TestA(t *testing.T) { light(t) }":                 "light",
		"func TestA(t *testing.T) { heavy(t, \"slow\") }":       "heavy",
		"func TestA(t *testing.T) { serial(t, \"sets HOME\") }": "serial",
		"func TestA(t *testing.T) { extraHeavy(t, \"long\") }":  "extraHeavy",
		"func TestA(t *testing.T) { t.Parallel() }":             "",
		"func TestA(t *testing.T) { x := 1; _ = x; light(t) }":  "",
		"func TestA(t *testing.T) { s := \"light(t)\"; _ = s }": "",
		"func TestA(t *testing.T) {}":                           "",
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "a_test.go", "package a\n"+src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := opening(f.Decls[0].(*ast.FuncDecl)); got != want {
			t.Errorf("%s: got %q, want %q", src, got, want)
		}
	}
}
