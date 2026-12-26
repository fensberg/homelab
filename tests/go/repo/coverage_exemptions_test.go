package repo

import (
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"homelab/tests/parsed"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Every function the tests do not run is declared, or the build fails.
//
// The coverage baseline is one number over a growing program, so it catches a
// collapse and misses drift: adding forty uncovered lines to scripts/contractor
// moves the total by a fraction of a percent. That is not a hypothetical shape
// of failure here - the baseline sat at 24.5 while the real figure was 34.1,
// ten points of slack, for long enough that nobody remembered setting it.
//
// This is the per-function version, kept readable by counting per file. A new
// untested function raises its file's count and fails until somebody writes
// the new number down; a newly tested one lowers it and fails the same way,
// so the file tightens as the program gets better tested rather than sagging.
// A file with no entry may have no untested functions at all.
//
// WHAT COUNTS AS RUN. A function is tested when more than half of its
// statements are run, and a function is anything with a body: a declaration,
// or a function written as a value at the top of a file.
//
// It used to be "any statement at all", read from `go tool cover -func`, and
// both halves of that were holes one change walked through. A check was added
// to the top of a function nothing ran, a test ran the check, and the
// function left this ledger with its original body - a write and the
// read-back that verifies it - exactly as untested as before. And the call
// that had made it untestable was moved into a function held in a variable,
// which that report does not list, so the one piece of code the change was
// for had no test and nothing here to say so.
//
// More than half is a line, and an arbitrary one. It is drawn where a
// function's own work, and not only a guard at its door, has to have run.
//
// It deliberately does not require coverage. Most of this program shells out
// to tofu, ansible, talosctl, kubectl, op and rclone against a real estate,
// and no amount of rule-making changes that. What it requires is that the
// decision has been made and written down, so an untested decision cannot sit
// unnoticed among plumbing that genuinely cannot be tested.

type coverageExemptions struct {
	Files []struct {
		Path      string `yaml:"path"`
		Uncovered int    `yaml:"uncovered"`
		CoveredBy string `yaml:"covered_by"`
	} `yaml:"files"`
}

// The tiers an entry may name. "nothing" is deliberately spellable: a gap
// somebody has looked at and written down is worth more than one nobody has,
// and refusing to allow the honest answer would only produce dishonest ones.
var knownTiers = map[string]bool{
	"e2e": true, "integration": true, "api": true,
	"not-worth-testing": true, "nothing": true,
}

// uncoveredByFile runs the shipped program's own tests with coverage and
// returns how many functions in each file are untested.
//
// Measured rather than read from a checked-in profile: a profile committed
// alongside the code it describes is a second copy that drifts, and the whole
// point here is to catch drift.
// coverageProfilesEnv names the directory of coverage profiles a lane has
// already written, one <module>.out per program's module. The Go modules
// lane runs every module's tests once, with coverage, and this judges what that
// run measured rather than running them again (#815). Unset, as on a
// workstation, the profiles are made here in the same way.
const coverageProfilesEnv = "GO_COVERAGE_PROFILES"

// coverageProfile is a module's profile in the directory a lane gave, or
// nothing when no directory was given. A directory that holds no profile for
// a module is refused: that module's tests did not run with coverage, and
// judging the others alone would pass it unread.
func coverageProfile(given, module string) (string, error) {
	if given == "" {
		return "", nil
	}
	profile := filepath.Join(given, module+".out")
	if _, err := os.Stat(profile); err != nil {
		return "", fmt.Errorf("%s is %s, and it holds no coverage profile for %s, so that module's tests did not run with coverage: %w", coverageProfilesEnv, given, module, err)
	}
	return profile, nil
}

// coveredModules is the modules this run judges: every program's, or, in a
// shard of test / unit (SHARD is i/N, and the lane hands in the profiles
// it wrote), the shard's own, dealt as scripts/tasks/test/unit.sh deals
// them. The harness's runs against a copy are judged whole.
func coveredModules(t *testing.T) []goProgram {
	t.Helper()
	all := goModules(t)
	value := os.Getenv(shardEnv)
	if os.Getenv(coverageProfilesEnv) == "" || value == "" || parsed.Inner() {
		return all
	}
	i, n, count, err := shardAsked(value)
	if err != nil {
		t.Fatal(err)
	}
	if count {
		return all
	}
	mine := map[string]bool{}
	for _, dir := range dealtModules(unitModuleDirs(t), i, n) {
		mine[dir] = true
	}
	var out []goProgram
	for _, m := range all {
		if mine[m.dir] {
			out = append(out, m)
		}
	}
	return out
}

// changedOnly has the coverage guard judge only the modules a push changes,
// which the push hook asks for (go test ... -changed). Without it, as in CI,
// it judges every one.
var changedOnly = flag.Bool("changed", false, "judge the coverage of the Go modules changed since main alone")

// slowAtPush is the modules whose tests take minutes, so a push does not wait
// for them and the pull request judges them.
var slowAtPush = map[string]string{
	"engineer": "its tests take about five minutes",
}

// changedModules is the modules that hold a changed file, less the slow ones,
// and which of those were left out.
func changedModules(all []goProgram, changed []string) (judged []goProgram, left []string) {
	for _, m := range all {
		if !slices.ContainsFunc(changed, func(rel string) bool { return strings.HasPrefix(rel, m.dir+"/") }) {
			continue
		}
		if why, slow := slowAtPush[m.name]; slow {
			left = append(left, m.name+": "+why)
			continue
		}
		judged = append(judged, m)
	}
	return judged, left
}

// changedSinceMain is every file this branch changes, from where it left main.
func changedSinceMain(t *testing.T) []string {
	t.Helper()
	out, errs, err := repository(t).Invoke(parsed.Run{}, "git", "diff", "--name-only", "origin/main...HEAD")
	if err != nil {
		t.Fatalf("what changed since main could not be read: %v\n%s", err, errs)
	}
	return strings.Fields(string(out))
}

// A push is judged on the modules it changes, and says which it left to CI.
func TestAPushIsJudgedOnTheModulesItChanges(t *testing.T) {
	light(t)
	all := []goProgram{{"clerk", "scripts/clerk"}, {"clerkship", "scripts/clerkship"}, {"engineer", "scripts/engineer"}, {"lawyer", "scripts/lawyer"}}
	judged, left := changedModules(all, []string{"scripts/clerk/main.go", "scripts/engineer/main.go", "README.md"})
	if !slices.Equal(judged, []goProgram{{"clerk", "scripts/clerk"}}) {
		t.Errorf("a push that changes clerk and engineer is judged on %v, and it should be clerk alone", judged)
	}
	if len(left) != 1 || !strings.HasPrefix(left[0], "engineer") {
		t.Errorf("a push that changes engineer left out %v, and it should say engineer is left to CI", left)
	}
	named := map[string]bool{}
	for _, m := range goModules(t) {
		named[m.name] = true
	}
	for name := range slowAtPush {
		if !named[name] {
			t.Errorf("%s is left out at push as slow, and no program has that name", name)
		}
	}
}

func uncoveredByFile(t *testing.T, modules []goProgram, somethingDeclared bool) map[string][]string {
	t.Helper()
	tree := repository(t)
	counts := map[string][]string{}

	// Every module, not just the contractor.
	//
	// This looked at scripts/contractor alone, so a function with no coverage
	// anywhere else was invisible. The operator's question is the one that
	// matters here: "I want to know if in two weeks we've built a function that
	// itself has no coverage." For six of the seven modules the answer was no -
	// including security, whose functions refuse unsigned pushes and
	// unapproved deliveries, and signedpush, which reads the App private key.
	//
	// Paths are prefixed with the module, so two modules with an internal/run
	// cannot collide and the file says which program each entry is about.
	given := os.Getenv(coverageProfilesEnv)
	for _, program := range modules {
		module, dir := program.name, program.dir

		profile, err := coverageProfile(given, module)
		if err != nil {
			t.Fatal(err)
		}
		if profile == "" {
			profile = filepath.Join(t.TempDir(), module+".out")
			if out, errs, err := tree.Invoke(parsed.Run{Dir: dir}, "go", "test", "-covermode=atomic", "-coverprofile="+profile, "./..."); err != nil {
				t.Fatalf("running the %s tests with coverage: %v\n%s%s", module, err, out, errs)
			}
		}
		raw, err := os.ReadFile(profile)
		if err != nil {
			t.Fatalf("reading the %s coverage profile: %v", module, err)
		}
		blocks, err := coverageBlocks(string(raw))
		if err != nil {
			t.Fatalf("the %s coverage profile: %v", module, err)
		}

		prefix := "homelab/" + module + "/"
		for file, in := range blocks {
			rel, ok := strings.CutPrefix(file, prefix)
			if !ok {
				t.Fatalf("the %s coverage profile names %s, which is not a file of that module", module, file)
			}
			fset := token.NewFileSet()
			untested, err := untestedFunctions(fset, tree.Go(t, fset, dir+"/"+rel), in)
			if err != nil {
				t.Fatalf("%s/%s: %v", module, rel, err)
			}
			if len(untested) > 0 {
				counts[module+"/"+rel] = untested
			}
		}
	}
	if len(counts) == 0 && somethingDeclared {
		t.Fatal("the coverage profiles reported no untested functions at all, which " +
			"is not these programs - the reading of the profile has stopped matching its shape")
	}
	return counts
}

// coverageBlock is one line of a coverage profile: a run of statements, where
// it starts, and whether a test ran it.
type coverageBlock struct {
	line, col  int
	statements int
	ran        bool
}

// coverageBlocks reads a profile into its blocks, by file.
func coverageBlocks(profile string) (map[string][]coverageBlock, error) {
	// homelab/details/onepassword/upsert.go:109.44,112.16 3 0
	shape := regexp.MustCompile(`^(.+):(\d+)\.(\d+),\d+\.\d+ (\d+) (\d+)$`)
	out := map[string][]coverageBlock{}
	for _, line := range strings.Split(strings.TrimSpace(profile), "\n") {
		if strings.HasPrefix(line, "mode:") || line == "" {
			continue
		}
		m := shape.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("a line is not a coverage block: %q", line)
		}
		b := coverageBlock{ran: m[5] != "0"}
		b.line, _ = strconv.Atoi(m[2])
		b.col, _ = strconv.Atoi(m[3])
		b.statements, _ = strconv.Atoi(m[4])
		out[m[1]] = append(out[m[1]], b)
	}
	return out, nil
}

// untestedFunctions is the functions of one file that tests run half of or
// less, by name. A function is a declaration with a body, or a function
// written as a value outside any declaration - which is the form a variable
// takes when a test is meant to replace it, and so the form most likely to
// hold what no test runs.
func untestedFunctions(fset *token.FileSet, file *ast.File, blocks []coverageBlock) ([]string, error) {
	type function struct {
		name       string
		from, to   token.Position
		total, ran int
	}
	var functions []*function
	add := func(name string, body *ast.BlockStmt) {
		if body != nil {
			functions = append(functions, &function{name: name, from: fset.Position(body.Pos()), to: fset.Position(body.End())})
		}
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			add(d.Name.Name, d.Body)
		case *ast.GenDecl:
			ast.Inspect(d, func(n ast.Node) bool {
				if lit, ok := n.(*ast.FuncLit); ok {
					add("a function at line "+strconv.Itoa(fset.Position(lit.Pos()).Line), lit.Body)
					return false
				}
				return true
			})
		}
	}

	before := func(line, col, thanLine, thanCol int) bool {
		return line < thanLine || line == thanLine && col <= thanCol
	}
	for _, b := range blocks {
		for _, f := range functions {
			if before(f.from.Line, f.from.Column, b.line, b.col) && before(b.line, b.col, f.to.Line, f.to.Column) {
				f.total += b.statements
				if b.ran {
					f.ran += b.statements
				}
				break
			}
		}
	}

	var untested []string
	for _, f := range functions {
		if f.total > 0 && f.ran*2 <= f.total {
			untested = append(untested, f.name)
		}
	}
	return untested, nil
}

func TestEveryUncoveredFunctionIsDeclared(t *testing.T) {
	extraHeavy(t, "runs every module's tests with coverage")
	var declared coverageExemptions
	repository(t).YAMLInto(t, "tests/coverage-exemptions.yml", &declared)
	if len(declared.Files) == 0 {
		t.Fatal("the exemptions file declares nothing, so this test would pass over " +
			"a program with no coverage at all")
	}

	modules := coveredModules(t)
	if *changedOnly {
		var left []string
		modules, left = changedModules(modules, changedSinceMain(t))
		if len(left) > 0 {
			t.Logf("left to CI: %s", strings.Join(left, "; "))
		}
		t.Logf("%d changed module(s) are judged here", len(modules))
	}
	judged := map[string]bool{}
	for _, m := range modules {
		judged[m.name] = true
	}
	want := map[string]int{}
	for _, f := range declared.Files {
		// A shard of test / unit judges its own modules, and the shards
		// between them judge every one.
		if module, _, _ := strings.Cut(f.Path, "/"); !judged[module] {
			continue
		}
		if _, dup := want[f.Path]; dup {
			t.Errorf("%s is declared twice; the second entry silently wins", f.Path)
		}
		want[f.Path] = f.Uncovered

		if !knownTiers[f.CoveredBy] {
			t.Errorf(`%s declares covered_by: %q, which is not a tier.

Use e2e, integration or api to name the tier that reaches it;
not-worth-testing for printing and process control; or nothing, which is
allowed and is the point - a gap somebody wrote down beats one nobody did.`,
				f.Path, f.CoveredBy)
		}
	}

	actual := uncoveredByFile(t, modules, len(want) > 0)

	var paths []string
	for p := range want {
		paths = append(paths, p)
	}
	for p := range actual {
		if _, ok := want[p]; !ok {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)

	for _, p := range paths {
		got, declaredCount := len(actual[p]), want[p]
		which := strings.Join(actual[p], ", ")
		switch {
		case got == declaredCount:
			continue

		case declaredCount == 0:
			t.Errorf(`%s has %d untested function(s) and no entry in tests/coverage-exemptions.yml: %s.

Either test them, or add an entry saying why they cannot be - naming what the
tested decision is, if one was extracted. An undeclared uncovered function is
the case this file exists to make impossible: something nobody decided about,
sitting among plumbing that was decided about.`, p, got, which)

		case got > declaredCount:
			t.Errorf(`%s has %d untested function(s); tests/coverage-exemptions.yml says %d. They are: %s.

Something was added without a test, or a test stopped running most of one. Add one, or raise the number here and say
in the commit message why that function cannot be covered.`, p, got, declaredCount, which)

		default:
			t.Errorf(`%s has %d untested function(s); tests/coverage-exemptions.yml says %d.

Coverage improved - lower the number to %d so the file keeps ratcheting. Left
alone it becomes slack, which is exactly how the coverage baseline came to sit
ten points below reality.`, p, got, declaredCount, got)
		}
	}
}

// The two ways a function used to leave the ledger without being tested,
// each as the smallest file that shows it.
const guardedAtTheDoor = `package p

func write(item string) error {
	if item == "" {
		return errEmpty
	}
	raw := fetch(item)
	changed := apply(raw)
	store(changed)
	return verify(item)
}

var run = func(args ...string) error {
	out := start(args)
	return wait(out)
}

func covered() int {
	a := one()
	b := two()
	return a + b
}
`

func blocksOf(t *testing.T, profile string) []coverageBlock {
	t.Helper()
	blocks, err := coverageBlocks(profile)
	if err != nil {
		t.Fatal(err)
	}
	return blocks["p/p.go"]
}

// A test that runs the check at the top of a function and nothing below it
// has not tested the function.
func TestAFunctionWhoseDoorAloneIsRunIsUntested(t *testing.T) {
	light(t)
	blocks := blocksOf(t, `mode: atomic
p/p.go:3.31,4.16 1 4
p/p.go:4.16,6.3 1 4
p/p.go:7.2,10.21 4 0
p/p.go:13.38,16.2 2 3
p/p.go:18.20,22.2 3 1
`)
	fset, file := guardedFixture(t)
	got, err := untestedFunctions(fset, file, blocks)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "write" {
		t.Fatalf("untested: %v, want write alone. Two of its six statements ran, and they are the check at its door", got)
	}
}

// A function held in a variable is a function, and one no test runs is
// counted. `go tool cover -func` does not list it at all.
func TestAFunctionHeldInAVariableIsCounted(t *testing.T) {
	light(t)
	blocks := blocksOf(t, `mode: atomic
p/p.go:3.31,4.16 1 4
p/p.go:4.16,6.3 1 4
p/p.go:7.2,10.21 4 4
p/p.go:13.38,16.2 2 0
p/p.go:18.20,22.2 3 1
`)
	fset, file := guardedFixture(t)
	got, err := untestedFunctions(fset, file, blocks)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "line 13") {
		t.Fatalf("untested: %v, want the function at line 13 and nothing else", got)
	}
}

func TestAProfileLineThatIsNotABlockIsRefused(t *testing.T) {
	light(t)
	if _, err := coverageBlocks("mode: atomic\np/p.go: something else\n"); err == nil {
		t.Fatal("a profile this cannot read was read as a file with nothing untested")
	}
}

// guardedFixture is guardedAtTheDoor as a file of a fixture tree, read the
// way the tree reads the programs' own files.
func guardedFixture(t *testing.T) (*token.FileSet, *ast.File) {
	t.Helper()
	fixture := parsed.Empty(t)
	fixture.Write(t, "p.go", guardedAtTheDoor)
	fset := token.NewFileSet()
	return fset, fixture.Go(t, fset, "p.go")
}

// A lane's profiles are read where it says they are, and a module it did not
// profile is refused rather than passed over.
func TestACoverageProfileIsReadWhereTheLaneWroteIt(t *testing.T) {
	light(t)
	if p, err := coverageProfile("", "contractor"); p != "" || err != nil {
		t.Errorf("with no directory given, got %q, %v; want the profile made here", p, err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "contractor.out"), []byte("mode: atomic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := coverageProfile(dir, "contractor"); err != nil || p != filepath.Join(dir, "contractor.out") {
		t.Errorf("got %q, %v; want the lane's profile", p, err)
	}
	if _, err := coverageProfile(dir, "security"); err == nil || !strings.Contains(err.Error(), "holds no coverage profile for security") {
		t.Errorf("a module the lane did not profile was not refused: %v", err)
	}
}
