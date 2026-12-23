package repo

import (
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"homelab/contractor/config"
	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/tests/parsed"
)

// A new OpenTofu root is seen by everything that has to see one.
//
// WHY THIS EXISTS. The site's root was split in two, and the checks that knew
// about "the root" went on knowing about one. The pull request checks
// validated one directory; the one guard that listed every secret OpenTofu
// creates read one directory, found none after the move, and went on passing;
// and a validation in the new root counted as tested because a test in the old
// root named a variable of the same name. Nothing was removed. Each of those
// was a list of one, written when there was one.
//
// A guard that reads named files guards what was known when it was written.
// This one is for what was not: it finds the roots by what a root is - a
// directory with a provider block - and holds each to the list below. A root
// nobody has thought about fails every line of it at once, which is the point.
func TestEveryOpenTofuRootIsSeenByWhatMustSeeARoot(t *testing.T) {
	light(t)
	tree := repository(t)
	files := tree.Files(t)
	roots := parsed.OpenTofuRoots(tree.OpenTofu(t))
	if len(roots) < 3 {
		t.Fatalf("found %d OpenTofu root(s) (%v), and this estate has at least three, so the enumeration has stopped matching", len(roots), roots)
	}
	for _, r := range roots {
		for _, p := range sightingsOf(t, tree, files).problems(r) {
			t.Error(p)
		}
	}

	// A site's roots are the ones the contractor runs, and every one it runs
	// is a root: its sterilize, backup, restore and record all walk
	// config.Roots, so a root missing from it keeps its state on disk after a
	// run and is in no backup.
	for _, p := range siteRootProblems(roots, config.Roots) {
		t.Error(p)
	}
}

// estateRootDir is the one root that is not a site's: the lawyer runs it, with
// the estate's credentials, and the contractor never does.
const estateRootDir = "management/estate"

// rootSightings is everything that has to know a root exists, each as its
// own parser reads it.
type rootSightings struct {
	tracked []string
	tofu    []parsed.OpenTofuFile
	// Each directory the pull request checks validate OpenTofu in, each
	// `task validate:infrastructure` does, each Renovate reads, and each
	// path .gitignore leaves out.
	checkedIn, validatedIn, watched, ignored map[string]bool
}

// sightingsOf reads what has to see a root from the repository.
func sightingsOf(t *testing.T, tree *parsed.Tree, files []string) rootSightings {
	t.Helper()
	s := rootSightings{tracked: files, tofu: tree.OpenTofu(t),
		checkedIn: map[string]bool{}, validatedIn: map[string]bool{}, watched: map[string]bool{}, ignored: map[string]bool{}}

	// What a pull request's checks validate is what its jobs' tasks run;
	// what `task validate:infrastructure` validates is what that task runs. Each is read
	// through the taskfile and the scripts its tasks hand to bash.
	for _, commands := range jobCommands(t, "pr-validation.yml") {
		for _, c := range commands {
			if dir, ok := validates(c); ok {
				s.checkedIn[dir] = true
			}
		}
	}
	for _, c := range tree.TaskCommands(t, "validate:infrastructure") {
		if dir, ok := validates(c); ok {
			s.validatedIn[dir] = true
		}
	}

	var updates struct {
		Managers []string `json:"enabledManagers"`
		Included []string `json:"includePaths"`
	}
	tree.JSONInto(t, deliveries.UpdatesPath, &updates)
	for _, p := range updates.Included {
		if dir, whole := strings.CutSuffix(p, "/**"); whole && slices.Contains(updates.Managers, "terraform") {
			s.watched[dir] = true
		}
	}

	entries, _ := tree.Conftest(t, ".gitignore", "ignore").([]any)
	for _, e := range entries {
		if entry, _ := e.(map[string]any); entry["Kind"] == "Path" {
			p, _ := entry["Value"].(string)
			s.ignored[strings.TrimPrefix(p, "/")] = true
		}
	}
	return s
}

// validates is the directory a command validates OpenTofu in, when it does:
// tofu -chdir=<dir> validate.
func validates(c parsed.Command) (string, bool) {
	if len(c.Words) < 3 || c.Words[0] != "tofu" || !slices.Contains(c.Words[1:], "validate") {
		return "", false
	}
	for _, w := range c.Words[1:] {
		if dir, ok := strings.CutPrefix(w, "-chdir="); ok {
			return dir, true
		}
	}
	return "", false
}

// refusing is the kinds of block that make a root refuse something.
var refusing = map[string]bool{"validation": true, "precondition": true, "postcondition": true, "check": true}

// problems is each thing that should see the root and does not.
func (s rootSightings) problems(root string) []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, root+" "+fmt.Sprintf(format, args...)) }

	if !slices.Contains(s.tracked, root+"/.terraform.lock.hcl") {
		say("has no committed .terraform.lock.hcl, so every machine resolves its providers for itself and none of them is pinned by hash.")
	}
	if !s.checkedIn[root] {
		say("is not validated by the pull request checks (no job of pr-validation.yml runs `tofu -chdir=%s validate` through its task), so a change that does not parse there merges green.", root)
	}
	if !s.validatedIn[root] {
		say("is not validated by `task validate:infrastructure`, so a run of it before a push passes a change that does not parse there.")
	}
	if !s.watched[root] {
		say("is not in what %s includes, so its providers are never offered an update and a vulnerable one stays pinned.", deliveries.UpdatesPath)
	}

	// A backend a run switches on by copying a file into place is a file a
	// failed run leaves behind, and it must never be committed.
	for _, rel := range s.tracked {
		if on, switched := strings.CutSuffix(rel, ".disabled"); switched && path.Dir(rel) == root && strings.HasSuffix(on, ".tf") && !s.ignored[on] {
			say("switches its backend on by copying %s into place, and .gitignore does not list %s, so a run that stops partway leaves a file that commits the estate's backend into the repository.", path.Base(rel), on)
		}
	}
	asserts := false
	for _, f := range s.tofu {
		if path.Dir(f.Path) != root {
			continue
		}
		_ = hclsyntax.VisitAll(f.Body, func(n hclsyntax.Node) hcl.Diagnostics {
			if b, ok := n.(*hclsyntax.Block); ok && refusing[b.Type] {
				asserts = true
			}
			return nil
		})
	}

	// A root that refuses something has its own test of the refusal. The
	// per-file check is TestEveryUnitIsExecutedByATestOrIsADeclaredDebt; this
	// is the plainer question of whether the root is run by a test at all.
	if asserts {
		tested := false
		for _, rel := range s.tracked {
			if strings.HasSuffix(rel, ".tftest.hcl") && testsTheRootOf(rel, root+"/x.tf") {
				tested = true
			}
		}
		if !tested {
			say("declares a validation or a precondition and has no .tftest.hcl of its own, so nothing has ever seen it refuse.")
		}
	}
	return out
}

// siteRootProblems holds the roots the repository has to the roots the
// contractor runs: every root but the estate's is one of a site's, and every
// one of a site's exists.
func siteRootProblems(roots, siteRoots []string) []string {
	var out []string
	for _, r := range roots {
		if r == estateRootDir {
			continue
		}
		if name := strings.TrimPrefix(r, "management/"); name == r || !slices.Contains(siteRoots, name) {
			out = append(out, r+" is an OpenTofu root the contractor does not know: it is not management/<one of config.Roots>. Its state is not sterilized after a run, not backed up, not restored and not in the as-built record, and no step applies it.")
		}
	}
	for _, name := range siteRoots {
		if !slices.Contains(roots, "management/"+name) {
			out = append(out, "config.Roots names "+name+", and management/"+name+" is not an OpenTofu root, so the contractor would run tofu in a directory that holds none.")
		}
	}
	return out
}

// tofuOf is OpenTofu a test writes, parsed as the repository's is.
func tofuOf(t *testing.T, files map[string]string) []parsed.OpenTofuFile {
	t.Helper()
	tree := parsed.Empty(t)
	for rel, body := range files {
		tree.Write(t, rel, body)
	}
	tree.Index(t)
	return tree.OpenTofu(t)
}

func TestRootSightingsNamesEachThingThatCannotSeeARoot(t *testing.T) {
	light(t)
	const r = "management/new"
	set := func(v string) map[string]bool { return map[string]bool{v: true} }
	whole := rootSightings{
		tracked: []string{r + "/.terraform.lock.hcl", r + "/tests/new.tftest.hcl", r + "/backend_pg.tf.disabled"},
		tofu: tofuOf(t, map[string]string{
			r + "/access.tf": "provider \"x\" {}\n",
			r + "/inputs.tf": "variable \"a\" {\n  validation {\n  }\n}\n",
		}),
		checkedIn:   set(r),
		validatedIn: set(r),
		watched:     set(r),
		ignored:     set(r + "/backend_pg.tf"),
	}
	if got := whole.problems(r); len(got) != 0 {
		t.Fatalf("a root everything sees was refused: %v", got)
	}
	if got := parsed.OpenTofuRoots(whole.tofu); !slices.Equal(got, []string{r}) {
		t.Errorf("roots are %v", got)
	}
	for name, tc := range map[string]struct {
		blind func(*rootSightings)
		want  string
	}{
		"no lock file":          {func(s *rootSightings) { s.tracked = s.tracked[1:] }, "no committed .terraform.lock.hcl"},
		"not validated in CI":   {func(s *rootSightings) { s.checkedIn = set("management/other") }, "not validated by the pull request checks"},
		"not validated locally": {func(s *rootSightings) { s.validatedIn = nil }, "not validated by `task validate:infrastructure`"},
		"no provider updates":   {func(s *rootSightings) { s.watched = set(r + "-other") }, "not in what .github/renovate.json includes"},
		"backend not ignored":   {func(s *rootSightings) { s.ignored = nil }, "does not list " + r + "/backend_pg.tf"},
		"asserts and untested": {func(s *rootSightings) {
			s.tracked = []string{r + "/.terraform.lock.hcl", r + "/backend_pg.tf.disabled"}
		}, "no .tftest.hcl of its own"},
	} {
		blind := whole
		tc.blind(&blind)
		got := blind.problems(r)
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%s: got %v, want one problem saying %q", name, got, tc.want)
		}
	}
	// What a task validates is read from its words, not from a mention.
	for cmd, want := range map[string]string{"tofu -chdir=" + r + " validate": r, "echo tofu -chdir=" + r + " validate": "", "tofu -chdir=" + r + " plan": ""} {
		c, _ := parsed.WorkflowCommands("taskfile.yml", cmd)
		if got, _ := validates(c[0]); got != want {
			t.Errorf("%q validates %q, want %q", cmd, got, want)
		}
	}
}

func TestSiteRootProblemsHoldsTheRootsToTheContractors(t *testing.T) {
	light(t)
	site := config.Roots
	cluster, platform := "management/"+config.ClusterRoot, "management/"+config.PlatformRoot
	for name, tc := range map[string]struct {
		roots []string
		want  string
	}{
		"as built":                    {[]string{cluster, estateRootDir, platform}, ""},
		"a root the contractor lacks": {[]string{cluster, platform, "management/extra"}, "management/extra is an OpenTofu root the contractor does not know"},
		"a root somewhere else":       {[]string{cluster, platform, "elsewhere/root"}, "elsewhere/root is an OpenTofu root the contractor does not know"},
		"a named root that is gone":   {[]string{cluster}, "config.Roots names " + config.PlatformRoot},
	} {
		got := strings.Join(siteRootProblems(tc.roots, site), "|")
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// Validation proves the code resolves: every root initialised and
// validated against the placeholder config, which is removed after; every
// layer of the core, every site's entry and every environment of every
// application built and checked against its schemas with the Flux
// substitutions and the applications' stand-ins applied, an application's
// base only through what uses it; and every Go file gofmt-clean. A manifest
// the checker refuses, or a file not formatted, fails it.
func TestValidationResolvesEveryRootEveryLayerAndEveryApplication(t *testing.T) {
	light(t)
	logs, read := toolLog(t)
	root := repository(t).CopyOf(t, "scripts/tasks/validate/infrastructure.sh", "scripts/tasks/validate/manifests.sh")
	root.WriteExecutable(t, ".github/scripts/placeholder-config.sh", "mkdir -p config && echo '{}' > config/management.placeholder.json\n")
	root.WriteExecutable(t, ".github/scripts/application-standins.sh", "echo STANDIN=from-the-applications\n")
	root.Write(t, flux.StandInsPath, "SUBSTITUTED=from-flux\n")
	root.Write(t, "scripts/versions.env", "KUBERNETES_VERSION=1.2.3\n")
	for _, rel := range []string{fluxCore + "controllers/kustomization.yaml", fluxTree + "/site0/kustomization.yaml",
		"modules/applications/app/base/kustomization.yaml", "modules/applications/app/staging/kustomization.yaml"} {
		root.Write(t, rel, "resources: []\n")
	}
	root.Write(t, fluxTree+"/site0/sync.yaml", "kind: Sync\n")
	root.Write(t, fluxTree+"/unused/README.md", "not an entry\n")
	root.Write(t, "x/clean.go", "package x\n")
	root.Commit(t, "fixture")
	path := fakeTools(t, map[string]string{
		"tofu":        `echo "$*" >> "` + logs + `/tofu"`,
		"kustomize":   `echo "$*" >> "` + logs + `/kustomize"; echo "built: $2"`,
		"envsubst":    `cat; echo "subst: $SUBSTITUTED $STANDIN"`,
		"kubeconform": `echo "$*" >> "` + logs + `/conform"; cat "${@: -1}" >> "` + logs + `/checked"; [ -z "${REFUSE:-}" ]`,
	})
	home := t.TempDir()
	if err := os.MkdirAll(home+"/.local/share/deliveries/schemas/kubernetes-json-schema/v1.2.3-standalone-strict", 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(env ...string) (string, error) {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{Bare: true, Env: append([]string{"PATH=" + path, "HOME=" + home, "GIT_CONFIG_GLOBAL=/dev/null"}, env...)},
			"bash", "scripts/tasks/validate/infrastructure.sh")
		return string(out) + string(errs), err
	}
	if out, err := run(); err != nil {
		t.Fatalf("validation failed: %v\n%s", err, out)
	}
	tofu := read("tofu")
	// The formatter over the whole repository: the modules are written here too,
	// and named one directory it passed over all of them (#907).
	if !slices.Contains(strings.Split(tofu, "\n"), "fmt -check -recursive") {
		t.Errorf("tofu was not asked to check the format of every file:\n%s", tofu)
	}
	for _, want := range []string{
		"-chdir=management/cluster init -backend=false", "-chdir=management/cluster validate",
		"-chdir=management/platform init -backend=false", "-chdir=management/platform validate",
		"-chdir=management/estate init -backend=false", "-chdir=management/estate validate"} {
		if !strings.Contains(tofu, want) {
			t.Errorf("tofu was not asked %q:\n%s", want, tofu)
		}
	}
	checked := read("checked")
	for _, want := range []string{"built: infrastructure/controllers/\nsubst: from-flux from-the-applications",
		"kind: Sync\nsubst: from-flux from-the-applications", "built: modules/applications/app/staging/\nsubst: from-flux from-the-applications"} {
		if !strings.Contains(checked, want) {
			t.Errorf("the schema check was not handed %q:\n%s", want, checked)
		}
	}
	// Against the schemas delivered for the Kubernetes a site runs, and a
	// kind with none refused rather than passed unread.
	conform := read("conform")
	if !strings.Contains(conform, "-kubernetes-version 1.2.3") || !strings.Contains(conform, "/.local/share/deliveries/schemas/") ||
		!strings.Contains(conform, "scripts/tasks/validate/crds/") ||
		strings.Contains(conform, "-ignore-missing-schemas") || strings.Contains(conform, "https://") {
		t.Errorf("the schema check was not held to the delivered schemas at the version a site runs:\n%s", conform)
	}
	// Schemas not delivered for that version: refused, naming the delivery,
	// rather than every kind reported as having no schema.
	if out, err := run("DELIVERED_SCHEMAS=" + t.TempDir()); err == nil || !strings.Contains(out, "take-delivery.sh kubernetes-json-schema") {
		t.Errorf("with no schemas delivered for the version a site runs, validation did not refuse naming the delivery that brings them:\n%s", out)
	}
	if strings.Contains(checked, "/base/") || !strings.Contains(read("kustomize"), "build clusters/site0/") {
		t.Errorf("an application's base was checked on its own, or a site's entry was not built:\n%s\n%s", checked, read("kustomize"))
	}
	if root.Exists("config/management.placeholder.json") {
		t.Error("the placeholder config was left behind")
	}
	if out, err := run("REFUSE=1"); err == nil {
		t.Errorf("a manifest the schema check refused passed validation:\n%s", out)
	}
	root.Write(t, "x/unformatted.go", "package x\nfunc  f( ) {}\n")
	root.Commit(t, "unformatted")
	if out, err := run(); err == nil || !strings.Contains(out, "not gofmt-clean") || !strings.Contains(out, "x/unformatted.go") {
		t.Errorf("a Go file that is not formatted passed validation: %v\n%s", err, out)
	}
}
