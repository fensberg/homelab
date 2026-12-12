package repo

import (
	"go/ast"
	"go/token"
	"homelab/tests/parsed"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every command the e2e tier gives the contractor names a verb it has.
//
// The tier is destructive and run by hand, so nothing runs it on a schedule,
// and nothing noticed when the contractor started taking a verb first: every
// call in the tier put -site first, and the teardown used a -destroy flag that
// had become the demolish-site verb. It could not run one command, while the
// coverage exemptions credited it with most of the contractor (#563).
//
// So the check is made here, in the tier that runs on every push: each
// runContractor call's verb is a string literal, and it is one of the
// contractor's knownVerbs, read from its own source.
func TestTheE2ETierNamesVerbsTheContractorHas(t *testing.T) {
	light(t)
	tree := repository(t)
	verbs := contractorVerbs(t, tree, "scripts/contractor/main.go")

	calls := 0
	for _, rel := range tree.Files(t) {
		if filepath.Dir(rel) != "tests/go/e2e" || !strings.HasSuffix(rel, ".go") {
			continue
		}
		for _, problem := range e2eVerbProblems(t, tree, rel, verbs, &calls) {
			t.Error(problem)
		}
	}
	if calls == 0 {
		t.Fatal("no runContractor call was found in tests/go/e2e, so this checked nothing: the helper was renamed, or the tier stopped calling it")
	}
}

// contractorVerbs reads the knownVerbs slice out of the contractor's main.go.
func contractorVerbs(t *testing.T, tree *parsed.Tree, path string) []string {
	t.Helper()
	f := tree.Go(t, token.NewFileSet(), path)
	var verbs []string
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "knownVerbs" || len(vs.Values) != 1 {
			return true
		}
		lit, _ := vs.Values[0].(*ast.CompositeLit)
		for _, e := range lit.Elts {
			if b, ok := e.(*ast.BasicLit); ok {
				v, _ := strconv.Unquote(b.Value)
				verbs = append(verbs, v)
			}
		}
		return false
	})
	if len(verbs) == 0 {
		t.Fatalf("no knownVerbs in %s: the contractor's verb list moved, so nothing here can check the e2e tier against it", path)
	}
	return verbs
}

// e2eVerbProblems names every runContractor call in a file whose verb is not
// a literal the contractor knows.
func e2eVerbProblems(t *testing.T, tree *parsed.Tree, path string, verbs []string, calls *int) []string {
	t.Helper()
	fset := token.NewFileSet()
	f := tree.Go(t, fset, path)
	var problems []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "runContractor" {
			return true
		}
		*calls++
		where := fset.Position(call.Pos()).String()
		if len(call.Args) < 2 {
			problems = append(problems, where+": runContractor is called without a verb")
			return true
		}
		lit, ok := call.Args[1].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			problems = append(problems, where+": the verb is not a string literal, so nothing can check it")
			return true
		}
		verb, _ := strconv.Unquote(lit.Value)
		if !slices.Contains(verbs, verb) {
			problems = append(problems, where+": "+strconv.Quote(verb)+" is not a contractor verb; it has "+strings.Join(verbs, ", "))
		}
		return true
	})
	return problems
}

// The tiers that need a real estate run against a config rendered for the
// site asked for, and the workspace is sterilized however they end: the
// integration tier against a fresh backup and a kubeconfig that lives as long
// as its tests, then the as-built record; the api tier with neither. A tier
// nobody names is refused before anything is rendered.
func TestTheEstateTiersRunRenderedAndAlwaysSterilize(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/test/integration.sh")
	root.WriteExecutable(t, "toolshed/contractor", `echo "contractor $*" >> "`+logs+`/ran"
case "$*" in *"-phase ${FAIL:-none} "*) exit 1 ;; esac
if [ "$1" = kubeconfig ]; then
  while [ "$1" != -- ]; do shift; done
  shift
  "$@"
fi
`)
	path := fakeTools(t, map[string]string{"go": `echo "go $* (site $HOMELAB_TEST_SITE)" >> "` + logs + `/ran"`})
	run := func(env ...string) (string, error) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(logs, "ran")); err != nil {
			t.Fatal(err)
		}
		_, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + t.TempDir()}, env...)},
			"bash", "scripts/tasks/test/integration.sh")
		return string(errs), err
	}
	const (
		render     = "contractor build-site -site site0 -phase render -keep-on-failure\n"
		backup     = "contractor build-site -site site0 -phase backup -keep-on-failure\n"
		api        = "go test -C tests/go -tags=api -timeout 10m -v ./api/... (site site0)\n"
		cluster    = "contractor kubeconfig -site site0 -- go test -C tests/go -tags=integration -timeout 20m -v ./integration/...\ngo test -C tests/go -tags=integration -timeout 20m -v ./integration/... (site site0)\n"
		record     = "contractor record-as-built -site site0 -record-out as-built/site0\n"
		sterilized = "contractor build-site -site site0 -phase sterilize\n"
	)
	for _, c := range []struct {
		name, want string
		env        []string
		fails      bool
	}{
		{"the integration tier, by default", render + backup + cluster + record + sterilized, nil, false},
		{"the api tier", render + api + sterilized, []string{"TIER=api"}, false},
		{"both", render + api + backup + cluster + record + sterilized, []string{"TIER=both"}, false},
		{"a render that failed", render + sterilized, []string{"FAIL=render"}, true},
		{"a backup that failed", render + backup + sterilized, []string{"FAIL=backup"}, true},
	} {
		out, err := run(append([]string{"SITE=site0"}, c.env...)...)
		if (err != nil) != c.fails || read("ran") != c.want {
			t.Errorf("%s: failed=%v, ran\n%s\nand was to run\n%s\n%s", c.name, err != nil, read("ran"), c.want, out)
		}
	}
	for _, env := range [][]string{{"SITE=site0", "TIER=e2e"}, {"TIER=api"}} {
		if out, err := run(env...); err == nil || read("ran") != "" {
			t.Errorf("%v was not refused before anything ran: %v\n%s\n%s", env, err, read("ran"), out)
		}
	}
}
