package repo

import (
	"go/token"
	"homelab/details/applications"
	"homelab/details/deliveries"
	"slices"
	"sort"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// Every Go module is vetted, built, tested and floored - and none of that is
// remembered.
//
// HOW THIS WENT WRONG, because the shape matters more than the instance.
// scripts/clerk and scripts/inspector were absent from `validate`, from
// `test:go`, and from the coverage gate. Neither was compiled or run by
// anything - not locally, not in CI - for its whole life. Every guard written
// for the clerk had therefore only ever passed in the terminal that wrote it,
// and would have gone on passing after the code it guards stopped working.
//
// Four hand-maintained lists, and not one of them asserted its own
// completeness. A module is created by making a directory with a go.mod in it,
// and nothing about that act suggests any list needs editing. The operator's
// instruction on being shown this was the right one: "we need to dig in and
// harden our guards because you will forget and I will not notice."
//
// So forgetting is now impossible rather than merely detected. taskfile.yml
// discovers the modules, and this refuses any attempt to go back to naming
// them. The one thing still written by hand is each module's coverage floor,
// deliberately: tests/coverage-baseline.json exists to record a decision that a
// floor is worth standing on, and a number nobody chose is not a decision. The
// gate refuses a key it has no baseline for, so a new module fails until
// somebody picks one.

// goProgram is a program's Go module: the name its coverage floor and
// profile go by, and the directory it is in.
type goProgram struct{ name, dir string }

// goModules is every program's module, derived from goModuleDirs rather than
// read from the filesystem a second way: two enumerations of one set would
// have been the first thing the building-block guards refused. Each carries
// its directory, because a caller that rebuilt it from the name assumed
// scripts/ and read nothing for a program beside an action (#881). Two
// programs of one name are refused: the floors and profiles go by name, so
// one would be judged as the other.
func goModules(t *testing.T) []goProgram {
	t.Helper()
	var modules []goProgram
	at := map[string]string{}
	for _, dir := range goModuleDirs(t) {
		name, ok := programModule(dir)
		if !ok {
			continue
		}
		if other, dup := at[name]; dup {
			t.Errorf("%s and %s are both the program %s, and its floor and coverage would be one of them's", other, dir, name)
		}
		at[name] = dir
		modules = append(modules, goProgram{name, dir})
	}
	if len(modules) == 0 {
		t.Fatal("no program's Go module was found, so this asserts nothing")
	}
	return modules
}

// programModule is the name a module of a program goes by, when the
// directory is one: scripts/<name>, or <name> beside a shared action in
// .github/workflows/<action>/ - a program that runs with a network, which a
// pull request may not change unseen (#881). The lanes and the taskfile
// sweep both places, and nothing else.
func programModule(dir string) (string, bool) {
	if name, ok := strings.CutPrefix(dir, "scripts/"); ok && !strings.Contains(name, "/") {
		return name, true
	}
	if rest, ok := strings.CutPrefix(dir, ".github/workflows/"); ok && strings.Count(rest, "/") == 1 {
		return rest[strings.Index(rest, "/")+1:], true
	}
	return "", false
}

// A Go module is a program's, the guards' helpers', or an application's
// tests, and none is anywhere else. The lanes find programs where
// programModule says they are; one placed anywhere else would be compiled,
// tested and held to a floor by nothing, with nothing turning red - which is
// how the clerk's module went untested for its whole life.
func TestEveryGoModuleIsWhereTheLanesLook(t *testing.T) {
	light(t)
	for _, dir := range goModuleDirs(t) {
		if _, ok := programModule(dir); ok || dir == "tests/go" || isApplicationTests(dir) {
			continue
		}
		t.Errorf("%s holds a go.mod, and no lane looks there: a program goes in scripts/<name>, or beside a shared action in .github/workflows/<action>/<name>, so it is built, tested and held to a coverage floor", dir)
	}
}

// isApplicationTests is an application's own tests module.
func isApplicationTests(dir string) bool {
	rest, ok := strings.CutPrefix(dir, applications.Dir+"/")
	name, tests, found := strings.Cut(rest, "/")
	return ok && found && name != "" && tests == "tests"
}

// Where a module is looked for, on paths made up here.
func TestAProgramModuleIsFoundInEitherPlace(t *testing.T) {
	light(t)
	for dir, want := range map[string]string{
		"scripts/contractor":                      "contractor",
		".github/workflows/offline/pinnedactions": "pinnedactions",
		"scripts/contractor/internal":             "",
		".github/workflows/offline":               "",
		"tools/elsewhere":                         "",
	} {
		got, ok := programModule(dir)
		if got != want || ok != (want != "") {
			t.Errorf("%s was read as %q, %v; want %q", dir, got, ok, want)
		}
	}
	if !isApplicationTests("modules/applications/some-app/tests") || isApplicationTests("modules/applications/some-app") {
		t.Error("an application's tests module was not told apart from the application")
	}
}

// Every module has a floor somebody chose.
//
// The gate already refuses a key it has no baseline for, so a missing floor
// fails `task test:unit` - but only once the module is measured, minutes into
// the lane. This says the same thing at push.
func TestEveryGoModuleHasACoverageFloor(t *testing.T) {
	light(t)
	var baseline struct {
		Baselines map[string]float64 `json:"baselines"`
	}
	repository(t).JSONInto(t, "tests/coverage-baseline.json", &baseline)
	if len(baseline.Baselines) == 0 {
		t.Fatal("the baseline file declares no floors at all, so this asserts nothing")
	}

	for _, m := range goModules(t) {
		key := "go/" + m.name
		if _, ok := baseline.Baselines[key]; !ok {
			t.Errorf(`tests/coverage-baseline.json has no floor for %q.

%s is a Go module, so its coverage is measured and compared - and with
no floor there is nothing to compare against. Six of seven modules were in
exactly that state, including two that no task ran at all.

Add %q with the figure you intend the project to keep standing on. It is
written by hand on purpose: a floor that ratchets automatically records
whatever the last green run happened to hit.`, key, m.dir, key)
		}
	}
}

// Every floor is one a lane measures. TestEveryGoModuleHasACoverageFloor
// holds every module to having a floor; this is the other direction. The
// helpers' floor sat in tests/coverage-baseline.json while no lane measured
// it, so it held them to nothing in CI, and its absence looked like health
// (#792). The floors a lane measures are the keys its steps hand
// scripts/coverage-gate.sh, read through the shell parser, with go/$module
// worked out from the modules the tree has.
func TestEveryCoverageFloorIsOneALaneMeasures(t *testing.T) {
	light(t)
	var baseline struct {
		Baselines map[string]float64 `json:"baselines"`
	}
	repository(t).JSONInto(t, "tests/coverage-baseline.json", &baseline)
	if len(baseline.Baselines) == 0 {
		t.Fatal("the baseline file declares no floors at all, so this asserts nothing")
	}
	var names []string
	for _, m := range goModules(t) {
		names = append(names, m.name)
	}
	measured := gatedFloors(workflowCommands(t), names)
	if len(measured) == 0 {
		t.Fatal("no workflow step runs scripts/coverage-gate.sh, so no floor is measured anywhere")
	}
	var unmeasured []string
	for key := range baseline.Baselines {
		if !measured[key] {
			unmeasured = append(unmeasured, key)
		}
	}
	sort.Strings(unmeasured)
	for _, key := range unmeasured {
		t.Errorf("tests/coverage-baseline.json holds a floor for %q, and no workflow step hands it to scripts/coverage-gate.sh. A floor nothing measures holds what it names to nothing, and looks like health.", key)
	}
}

// gatedFloors is every floor key the commands hand the coverage gate, with a
// key written for every module (go/$module) worked out for each one.
func gatedFloors(commands []parsed.Command, modules []string) map[string]bool {
	out := map[string]bool{}
	for _, c := range commands {
		if len(c.Words) < 3 || c.Words[0] != "bash" || c.Words[1] != "scripts/coverage-gate.sh" {
			continue
		}
		key := strings.Trim(c.Words[2], `"'`)
		if !strings.Contains(key, "$module") && !strings.Contains(key, "${module}") {
			out[key] = true
			continue
		}
		for _, m := range modules {
			out[strings.NewReplacer("${module}", m, "$module", m).Replace(key)] = true
		}
	}
	return out
}

// The reading, on commands made up here.
func TestAFloorIsMeasuredWhereTheGateIsHandedIt(t *testing.T) {
	light(t)
	got := gatedFloors([]parsed.Command{
		{Words: []string{"bash", "scripts/coverage-gate.sh", `"go/$module"`, `"$pct"`}},
		{Words: []string{"bash", "scripts/coverage-gate.sh", "go/tests-helpers", "$pct"}},
		{Words: []string{"bash", "scripts/other.sh", "js", "$pct"}},
		{Words: []string{"bash", "scripts/coverage-gate.sh"}},
	}, []string{"contractor", "security"})
	for _, want := range []string{"go/contractor", "go/security", "go/tests-helpers"} {
		if !got[want] {
			t.Errorf("%s was not read as measured: %v", want, got)
		}
	}
	if got["js"] || len(got) != 3 {
		t.Errorf("read %v; want the three the gate is handed and nothing else", got)
	}
}

// Every Go module is kept up to date by Renovate. Two of sixteen were once
// named for updates, and a vulnerability fixed in a module none of the others
// named got no pull request (#864). So Renovate is told of every go.mod and
// not of a list of them, and nothing passes one by: its recommended settings
// ignore whatever is under a directory called tests.
func TestEveryGoModuleIsKeptUpToDate(t *testing.T) {
	light(t)
	var config struct {
		Managers []string  `json:"enabledManagers"`
		Included []string  `json:"includePaths"`
		Ignored  *[]string `json:"ignorePaths"`
	}
	repository(t).JSONInto(t, deliveries.UpdatesPath, &config)
	if !slices.Contains(config.Managers, "gomod") {
		t.Errorf("%s does not enable gomod, so no Go module is ever offered an update", deliveries.UpdatesPath)
	}
	if !slices.Contains(config.Included, "**/go.mod") {
		t.Errorf("%s does not include **/go.mod, so a Go module is offered an update only if somebody remembered to name it", deliveries.UpdatesPath)
	}
	if config.Ignored == nil || len(*config.Ignored) != 0 {
		t.Errorf("%s does not set ignorePaths to nothing, so Renovate passes by every module under a tests directory", deliveries.UpdatesPath)
	}
}

// What a go.mod asks for is imported. A major version of a Go package is
// another package with another path, and Renovate moves one by changing the
// go.mod alone: the new version is asked for, nothing imports it, and the old
// one, still imported, falls back to the oldest version anything else here
// can do with. That built, passed every check and undid four minor versions
// of a Markdown parser (#1260). go mod tidy would have said so. Renovate
// leaves it out for a major version, and it needs a network, which no check
// here has.
//
// Read from every Go file whatever its build tags, so a package only the
// integration tier imports counts.
func TestEveryPackageAGoModuleAsksForIsImported(t *testing.T) {
	light(t)
	tree := repository(t)
	dirs := goModuleDirs(t)
	imported := map[string][]string{}
	for _, rel := range tree.Files(t) {
		if strings.HasSuffix(rel, ".go") {
			dir := owningModule(rel, dirs)
			for _, i := range tree.Go(t, token.NewFileSet(), rel).Imports {
				imported[dir] = append(imported[dir], strings.Trim(i.Path.Value, `"`))
			}
		}
	}
	asked := 0
	for _, dir := range dirs {
		requires := tree.Requires(t, dir)
		asked += len(requires)
		for _, mod := range parsed.NotImported(requires, imported[dir]) {
			t.Errorf("%s/go.mod asks for %s, and nothing there imports it.\n\n"+
				"If this is a new major version, the code still imports the old one, which is now at whatever version something else asked for: "+
				"move the imports to %s and run go mod tidy. Otherwise run go mod tidy, which takes it out.", dir, mod, mod)
		}
	}
	if asked == 0 {
		t.Fatal("no go.mod asks for anything, so this checked nothing")
	}
}
