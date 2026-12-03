package repo

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"homelab/tests/parsed"
)

// A test that expects OpenTofu to refuse a config proves the check it means,
// and nothing else can pass it (#929).
//
// WHY THIS EXISTS. Every check on a site's config sat on one object, and every
// test that expected a refusal named that object. OpenTofu fails such a test
// only when nothing on the object refuses, so a test meant for one check
// passed whenever any other check refused the same config. Two checks were
// held by nothing for a while, and turning each off in turn was the only way
// it was seen.
//
// OpenTofu fails a test whose named check passes, and a test where a check it
// did not name refuses too. So one check to an object makes every test exact
// by OpenTofu's own rules. What this holds is the shape that makes that true:
//
//   - an object holds one check: a precondition, a postcondition, a
//     validation or an assert;
//   - every check is named by a test of its own module, so none is held by
//     nothing;
//   - a test names only objects that hold a check;
//   - a test that targets objects, to keep its plan off what a broken config
//     would crash, still asks every check of its module, through the targets
//     and what they depend on.
func TestEveryOpenTofuCheckIsItsOwnObjectAndHasATest(t *testing.T) {
	light(t)
	tree := repository(t)

	checks := openTofuChecks(t, tree)
	if len(checks) == 0 {
		t.Fatal("no OpenTofu object holds a check, so this looked at nothing")
	}
	for _, c := range checks {
		if c.conditions > 1 {
			t.Errorf("%s in %s holds %d checks. Give each its own object, so a test that expects one to refuse can name it alone", c.address, c.module, c.conditions)
		}
	}

	runs := openTofuTestRuns(t, tree)
	named := map[string]bool{}
	for _, r := range runs {
		for _, ref := range r.expects {
			key := r.module + " " + ref
			c, ok := checks[key]
			if !ok {
				t.Errorf("%s: run %q expects %s to refuse, and nothing in %s holds a check by that name", r.file, r.name, ref, r.module)
				continue
			}
			named[key] = true
			_ = c
		}
		if len(r.expects) > 0 && len(r.targets) > 0 {
			asked := map[string]bool{}
			for _, target := range r.targets {
				asked[target] = true
				for _, dep := range dependsOn(t, tree, r.module, target) {
					asked[dep] = true
				}
			}
			for key, c := range checks {
				if c.module == r.module && c.planned && !asked[c.address] {
					t.Errorf("%s: run %q targets %s, which leaves %s unasked: another check could refuse its config and the run would not see it. Add it to what the run targets, or to what those depend on", r.file, r.name, strings.Join(r.targets, ", "), c.address)
					_ = key
				}
			}
		}
	}
	var unnamed []string
	for key, c := range checks {
		if !named[key] {
			unnamed = append(unnamed, fmt.Sprintf("%s in %s", c.address, c.module))
		}
	}
	sort.Strings(unnamed)
	for _, u := range unnamed {
		t.Errorf("%s holds a check no test names in its expect_failures, so nothing shows it refuses anything. Write the case that it alone refuses", u)
	}
}

// openTofuCheck is an object of a module that holds at least one check.
type openTofuCheck struct {
	module     string
	address    string
	conditions int
	// planned is whether a plan asks it only when it is planned: a resource
	// or a data source, which -target can leave out. A variable's validation
	// and an output's precondition are not targeted.
	planned bool
}

// openTofuChecks is every object holding a check, keyed by its module's
// directory and its address as a test names it.
func openTofuChecks(t *testing.T, tree *parsed.Tree) map[string]openTofuCheck {
	t.Helper()
	out := map[string]openTofuCheck{}
	for _, f := range tree.OpenTofu(t) {
		module := path.Dir(f.Path)
		for _, b := range f.Body.Blocks {
			address, kinds, planned := "", []string(nil), false
			switch {
			case b.Type == "resource" && len(b.Labels) == 2:
				address, kinds, planned = b.Labels[0]+"."+b.Labels[1], []string{"precondition", "postcondition"}, true
			case b.Type == "data" && len(b.Labels) == 2:
				address, kinds, planned = "data."+b.Labels[0]+"."+b.Labels[1], []string{"precondition", "postcondition"}, true
			case b.Type == "output" && len(b.Labels) == 1:
				address, kinds = "output."+b.Labels[0], []string{"precondition"}
			case b.Type == "variable" && len(b.Labels) == 1:
				address, kinds = "var."+b.Labels[0], []string{"validation"}
			case b.Type == "check" && len(b.Labels) == 1:
				address, kinds = "check."+b.Labels[0], []string{"assert"}
			default:
				continue
			}
			n := countConditions(b.Body, kinds)
			if n > 0 {
				out[module+" "+address] = openTofuCheck{module: module, address: address, conditions: n, planned: planned}
			}
		}
	}
	return out
}

// countConditions counts the check blocks of the given kinds in a body,
// directly or in its lifecycle block.
func countConditions(body *hclsyntax.Body, kinds []string) int {
	n := 0
	for _, inner := range body.Blocks {
		if inner.Type == "lifecycle" {
			n += countConditions(inner.Body, kinds)
			continue
		}
		for _, k := range kinds {
			if inner.Type == k {
				n++
			}
		}
	}
	return n
}

// openTofuRun is a run block of an OpenTofu test file.
type openTofuRun struct {
	file, module, name string
	expects, targets   []string
}

// openTofuTestRuns is every run of every OpenTofu test file, with the module
// it tests: the directory the file is in, or the one above a tests directory.
func openTofuTestRuns(t *testing.T, tree *parsed.Tree) []openTofuRun {
	t.Helper()
	var out []openTofuRun
	for _, rel := range tree.Files(t) {
		if !strings.HasSuffix(rel, ".tftest.hcl") {
			continue
		}
		module := strings.TrimSuffix(path.Dir(rel), "/tests")
		body, ok := tree.HCL(t, rel).Body.(*hclsyntax.Body)
		if !ok {
			t.Fatalf("%s is not OpenTofu's native syntax", rel)
		}
		for _, b := range body.Blocks {
			if b.Type != "run" || len(b.Labels) != 1 {
				continue
			}
			r := openTofuRun{file: rel, module: module, name: b.Labels[0]}
			if a, ok := b.Body.Attributes["expect_failures"]; ok {
				r.expects = traversals(t, rel, a.Expr)
			}
			for _, inner := range b.Body.Blocks {
				if inner.Type == "plan_options" {
					if a, ok := inner.Body.Attributes["target"]; ok {
						r.targets = traversals(t, rel, a.Expr)
					}
				}
			}
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		t.Fatal("no OpenTofu test run was found, so no check could be shown to refuse anything")
	}
	return out
}

// dependsOn is what the object at an address in a module declares it
// depends on.
func dependsOn(t *testing.T, tree *parsed.Tree, module, address string) []string {
	t.Helper()
	parts := strings.Split(address, ".")
	if len(parts) != 2 {
		return nil
	}
	for _, b := range tree.Blocks(t, "resource", parts[0], parts[1]) {
		if b.Dir() != module {
			continue
		}
		if a, ok := b.Body.Attributes["depends_on"]; ok {
			return traversals(t, b.File, a.Expr)
		}
	}
	return nil
}

// traversals reads a list of references, such as expect_failures or a
// target list, as their addresses.
func traversals(t *testing.T, file string, expr hclsyntax.Expression) []string {
	t.Helper()
	tuple, ok := expr.(*hclsyntax.TupleConsExpr)
	if !ok {
		t.Fatalf("%s: a list of references is not written as a list", file)
	}
	var out []string
	for _, e := range tuple.Exprs {
		ref, ok := e.(*hclsyntax.ScopeTraversalExpr)
		if !ok {
			t.Fatalf("%s: %s is not a reference to an object", file, e.Range())
		}
		out = append(out, traversalAddress(ref.Traversal))
	}
	return out
}

// traversalAddress is a reference as an address: terraform_data.x, var.x.
func traversalAddress(tr hcl.Traversal) string {
	parts := []string{tr.RootName()}
	for _, step := range tr[1:] {
		if a, ok := step.(hcl.TraverseAttr); ok {
			parts = append(parts, a.Name)
		}
	}
	return strings.Join(parts, ".")
}
