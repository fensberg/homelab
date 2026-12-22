package parsed

import (
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"homelab/tests/harness"
)

// A document taken out leaves every other one as it was written - comments,
// order and all - and one that does not decode stays.
func TestRemoveDocumentsTakesOutWhatItIsToldAndLeavesTheRest(t *testing.T) {
	block := func(name string) string {
		return "# " + name + "'s release\nkind: OCIRepository\nmetadata:\n  name: " + name + "\n"
	}
	named := func(name string) func(any) bool {
		return func(doc any) bool {
			m, _ := doc.(map[string]any)
			meta, _ := m["metadata"].(map[string]any)
			return meta["name"] == name
		}
	}
	for _, c := range []struct {
		drop, want string
	}{
		{"first", "---\n" + block("second")},
		{"second", "---\n" + strings.TrimSuffix(block("first"), "\n")},
		{"absent", "---\n" + block("first") + "---\n" + block("second")},
	} {
		tree := Empty(t)
		tree.Write(t, "site.yaml", "---\n"+block("first")+"---\n"+block("second"))
		tree.RemoveDocuments(t, "site.yaml", named(c.drop))
		if got := tree.OwnText(t, "site.yaml"); got != c.want {
			t.Errorf("dropping %s left:\n%s", c.drop, got)
		}
	}
	tree := Empty(t)
	tree.Write(t, "bad.yaml", "a: [\n---\n"+block("first"))
	tree.RemoveDocuments(t, "bad.yaml", func(any) bool { return true })
	if got := tree.OwnText(t, "bad.yaml"); got != "a: [" {
		t.Errorf("a document that does not decode was dropped, or everything else kept:\n%s", got)
	}
}

// Text is given for what a test, or a program it ran, wrote, and for nothing
// else: never the repository's, nor a copy of one of its files.
func TestOnlyATestsOwnFilesGiveTheirText(t *testing.T) {
	fixture := Empty(t)
	fixture.Write(t, "a.txt", "written here")
	if fixture.OwnText(t, "a.txt") != "written here" {
		t.Error("a fixture did not give back what was written")
	}
	scratch := fixture.CopyOf(t, "a.txt")
	if !refuses(t, func(tb testing.TB) { scratch.OwnText(tb, "a.txt") }) {
		t.Error("a copied file gave its text back")
	}
	scratch.Write(t, "a.txt", "rewritten")
	if scratch.OwnText(t, "a.txt") != "rewritten" {
		t.Error("a file the test wrote over a copy did not give back what it wrote")
	}
	scratch.Write(t, "b.txt", "new")
	if scratch.OwnText(t, "b.txt") != "new" {
		t.Error("a file the test wrote beside a copy did not give back what it wrote")
	}
	if !refuses(t, func(tb testing.TB) { Repository(tb).OwnText(tb, "CLAUDE.md") }) {
		t.Error("the repository gave a file's text back")
	}
}

// refuses reports whether f fails the test it is given.
func refuses(t *testing.T, f func(testing.TB)) bool {
	r := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		f(r)
	}()
	<-done
	return r.failed
}

type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Fatalf(string, ...any) { r.failed = true; runtime.Goexit() }
func (r *recorder) Fatal(...any)          { r.failed = true; runtime.Goexit() }
func (r *recorder) Errorf(string, ...any) { r.failed = true }

// A file is read as it was at a commit; one that was not there then is said
// to be absent, and a commit that is not one is an error, not an absence.
func TestAFileIsReadAsItWasAtACommit(t *testing.T) {
	tree := Empty(t)
	tree.Write(t, "a.yaml", "jobs:\n  one: {}\n")
	tree.Commit(t, "a")
	tree.Write(t, "a.yaml", "jobs:\n  two: {}\n")

	doc, there, err := tree.YAMLAt("HEAD", "a.yaml")
	jobs, _ := doc.(map[string]any)["jobs"].(map[string]any)
	if err != nil || !there || jobs["one"] == nil || jobs["two"] != nil {
		t.Errorf("read %v, there %v, %v; want the committed version, not the working tree's", doc, there, err)
	}
	if _, there, err := tree.YAMLAt("HEAD", "b.yaml"); err != nil || there {
		t.Errorf("a file the commit does not hold: there %v, %v", there, err)
	}
	if _, _, err := tree.YAMLAt("a-commit-nobody-made", "a.yaml"); err == nil {
		t.Error("a commit that is not one was read as a file being absent")
	}
	tree.Write(t, "c.yaml", "jobs: [\n")
	tree.Commit(t, "c")
	if _, _, err := tree.YAMLAt("HEAD", "c.yaml"); err == nil {
		t.Error("a file that is not YAML was read")
	}
}

// A scratch tree is read as it is now. A test changes its tree after reading
// it, so a parse kept from before the change would judge the tree it was, not
// the one it is; and a run copying the repository hundreds of times would keep
// every copy's parses at once (#1039).
// The copy a guard is judged against in a process of its own keeps what it
// parsed, as the repository does: nothing there changes it, and parsing it
// again at every question was what made the ledger's guards run for minutes
// (#1039). Its files are changed here behind its back, through the tree
// that made them, to see the answer kept.
func TestTheTreeAGuardIsJudgedAgainstKeepsWhatItParsed(t *testing.T) {
	made := Empty(t)
	manifest := path.Join(harness.FluxTree, "layer", "m.yaml")
	write := func(word string) {
		made.Write(t, "CLAUDE.md", "the repository\n")
		made.Write(t, "p.rego", "package "+word+"\n")
		made.Write(t, "x.env", word+"=1\n")
		made.Write(t, manifest, "kind: ConfigMap\nmetadata:\n  name: "+word+"\n")
		made.Index(t)
	}
	write("before")
	t.Setenv(RootEnv, made.root)
	judged := Repository(t)
	read := func() (rego, env string, flux []string) {
		return fmt.Sprint(judged.Rego(t, "p.rego")), fmt.Sprint(judged.Conftest(t, "x.env", "dotenv")), judged.FluxObjectPaths(t, "ConfigMap", "before")
	}
	read()
	write("after")
	rego, env, flux := read()
	if !strings.Contains(rego, "before") {
		t.Errorf("the policy file was parsed again: %s", rego)
	}
	if !strings.Contains(env, "before") {
		t.Errorf("the env file was parsed again: %s", env)
	}
	if len(flux) != 1 {
		t.Errorf("the Flux tree was read again: the object it held is in %v", flux)
	}
}

func TestAScratchTreeIsReadAsItIsNow(t *testing.T) {
	tree := Empty(t)
	manifest := path.Join(harness.FluxTree, "layer", "m.yaml")
	write := func(word string) {
		tree.Write(t, "p.rego", "package "+word+"\n")
		tree.Write(t, "x.env", word+"=1\n")
		tree.Write(t, manifest, "kind: ConfigMap\nmetadata:\n  name: "+word+"\n")
		tree.Index(t)
	}
	read := func() (rego, env string, flux []string) {
		return fmt.Sprint(tree.Rego(t, "p.rego")), fmt.Sprint(tree.Conftest(t, "x.env", "dotenv")), tree.FluxObjectPaths(t, "ConfigMap", "after")
	}
	write("before")
	read()
	write("after")
	rego, env, flux := read()
	if !strings.Contains(rego, "after") || strings.Contains(rego, "before") {
		t.Errorf("the policy file was read as it was before it changed: %s", rego)
	}
	if !strings.Contains(env, "after") || strings.Contains(env, "before") {
		t.Errorf("the env file was read as it was before it changed: %s", env)
	}
	if len(flux) != 1 {
		t.Errorf("the object a changed manifest declares was found in %v", flux)
	}
}

// A program a test wrote runs, whatever other tests are starting meanwhile
// (#1137).
func TestAProgramJustWrittenRuns(t *testing.T) {
	done := make(chan struct{})
	var others sync.WaitGroup
	for range 8 {
		others.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					_ = exec.Command("true").Run()
				}
			}
		})
	}
	defer others.Wait()
	defer close(done)
	dir := t.TempDir()
	for i := range 300 {
		program := filepath.Join(dir, fmt.Sprintf("program-%d", i))
		WriteProgram(t, program, "#!/bin/sh\nexit 0\n")
		if out, err := exec.Command(program).CombinedOutput(); err != nil {
			t.Fatalf("program %d, just written: %v\n%s", i, err, out)
		}
	}
}
