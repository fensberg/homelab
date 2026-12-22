// Package parsed is the one way a guard reads the repository.
//
// WHY THIS EXISTS. A guard that reads a file as text and matches a pattern in
// it can be satisfied by a comment, misses a call split across two lines, and
// is a place nothing else knows it reads. The configuration rules read only
// through lib's selectors and the code rules through their paths, each place
// proved; a Go guard reads only through here. Every file comes back parsed by
// a parser for its kind, never as text, and where the repository is - its
// root - is known here and nowhere else, so a guard cannot reach a file some
// other way (agreed 2026-10-18). A guard's own temporary files are its own.
//
// A Tree is the repository, or a scratch copy of it that a meta test breaks:
// the mutation ledger points the guards at a copy through RootEnv, and every
// reader here honours it.
package parsed

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"gopkg.in/yaml.v3"

	"homelab/details/repopath"
)

// RootEnv names the tree the guards are judged against when it is not the
// repository: the scratch copy a meta test made.
const RootEnv = "HOMELAB_REPO_ROOT"

// fewestPlausibleFiles is fewer tracked files than this repository can have,
// so a listing below it is a broken listing, not a smaller tree.
const fewestPlausibleFiles = 100

// Tree is a checkout of the repository: the real one, or a scratch copy.
type Tree struct {
	root    string
	scratch bool
	// fixture is a tree a test made from nothing, holding only what it wrote.
	fixture bool
	// judged is the scratch copy a guard is run against in a process of its
	// own (RootEnv): read there, and changed by nothing.
	judged bool
	// copied is every file a scratch tree holds as a copy of another tree's,
	// whose text is never given back.
	copied map[string]bool
}

// Repository is the tree the guards are judged against: the scratch copy a
// meta test named in RootEnv, or else the checkout this package was built in.
func Repository(t testing.TB) *Tree {
	t.Helper()
	if override := os.Getenv(RootEnv); override != "" {
		if _, err := os.Stat(filepath.Join(override, "CLAUDE.md")); err != nil {
			t.Fatalf("%s is set to %s, which does not look like the repository: %v", RootEnv, override, err)
		}
		return &Tree{root: override, scratch: true, judged: true}
	}
	root, err := repopath.Root()
	if err != nil {
		t.Fatal(err)
	}
	return &Tree{root: root}
}

func (r *Tree) path(rel string) string { return filepath.Join(r.root, filepath.FromSlash(rel)) }

// Files is every tracked file, from the repository's top. Tracked is the
// honest universe: .gitignore already says what is not the repository's.
func (r *Tree) Files(t testing.TB) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", r.root, "ls-files", "-z").Output()
	if err != nil {
		t.Fatalf("listing tracked files: %v", err)
	}
	var files []string
	for _, rel := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if rel != "" {
			files = append(files, rel)
		}
	}
	// A fixture holds only what its test wrote; the repository and copies of
	// it hold far more, and fewer means the listing broke.
	if !r.fixture && len(files) < fewestPlausibleFiles {
		t.Fatalf("git ls-files returned %d file(s), and this repository has many more; the listing has broken, and a guard reading it would pass by examining nothing", len(files))
	}
	return files
}

// Untracked is every file present and neither tracked nor ignored.
func (r *Tree) Untracked(t testing.TB) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", r.root, "ls-files", "-z", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatalf("listing untracked files: %v", err)
	}
	var files []string
	for _, rel := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if rel != "" {
			files = append(files, rel)
		}
	}
	return files
}

// Exists reports whether anything is at a path.
func (r *Tree) Exists(rel string) bool {
	_, err := os.Lstat(r.path(rel))
	return err == nil
}

// Stat is what the file system says of a path - its size and its mode - and
// never where it is.
func (r *Tree) Stat(rel string) (fs.FileInfo, error) {
	return os.Stat(r.path(rel))
}

// IsDir reports whether a path is a directory.
func (r *Tree) IsDir(rel string) bool {
	info, err := os.Stat(r.path(rel))
	return err == nil && info.IsDir()
}

// Entries is the names in a directory, sorted.
func (r *Tree) Entries(t testing.TB, rel string) []string {
	t.Helper()
	entries, err := os.ReadDir(r.path(rel))
	if err != nil {
		t.Fatalf("reading the directory %s: %v", rel, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func (r *Tree) read(t testing.TB, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(r.path(rel))
	if err != nil {
		t.Fatalf("reading %s: %v", rel, err)
	}
	return b
}

// Digest is a file's SHA256, in hex: how a generated file names the file it
// was made from, so a guard can tell that file has changed since without
// reading either as text.
func (r *Tree) Digest(t testing.TB, rel string) string {
	t.Helper()
	sum := sha256.Sum256(r.read(t, rel))
	return hex.EncodeToString(sum[:])
}

// YAMLInto decodes the one document of a YAML file into v.
func (r *Tree) YAMLInto(t testing.TB, rel string, v any) {
	t.Helper()
	if err := yaml.Unmarshal(r.read(t, rel), v); err != nil {
		t.Fatalf("%s is not YAML that can be read: %v", rel, err)
	}
}

// YAMLDocuments is every document of a YAML file, decoded.
func (r *Tree) YAMLDocuments(t testing.TB, rel string) []any {
	t.Helper()
	dec := yaml.NewDecoder(bytes.NewReader(r.read(t, rel)))
	var docs []any
	for {
		var doc any
		err := dec.Decode(&doc)
		if err == io.EOF {
			return docs
		}
		if err != nil {
			t.Fatalf("%s is not YAML that can be read: %v", rel, err)
		}
		if doc != nil {
			docs = append(docs, doc)
		}
	}
}

// YAMLAt is the one document of a YAML file as it was at a commit, decoded,
// and whether the file was there. A commit that cannot be read is an error,
// never a file that was not there: the two would read the same otherwise.
func (r *Tree) YAMLAt(commit, rel string) (doc any, there bool, err error) {
	if _, errs, err := r.Invoke(Run{}, "git", "rev-parse", "--verify", "--quiet", commit+"^{commit}"); err != nil {
		return nil, false, fmt.Errorf("%s is not a commit here: %w\n%s", commit, err, errs)
	}
	object := commit + ":" + rel
	if _, _, err := r.Invoke(Run{}, "git", "cat-file", "-e", object); err != nil {
		return nil, false, nil
	}
	raw, errs, err := r.Invoke(Run{}, "git", "cat-file", "blob", object)
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w\n%s", object, err, errs)
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, false, fmt.Errorf("%s is not YAML that can be read: %w", object, err)
	}
	return doc, true, nil
}

// MaybeYAML is every document of a file, decoded, and false when it is not
// YAML at all: for a guard asking every file whether it is one of a kind
// whose own validator owns its being well formed.
func (r *Tree) MaybeYAML(t testing.TB, rel string) ([]any, bool) {
	t.Helper()
	dec := yaml.NewDecoder(bytes.NewReader(r.read(t, rel)))
	var docs []any
	for {
		var doc any
		err := dec.Decode(&doc)
		if err == io.EOF {
			return docs, true
		}
		if err != nil {
			return nil, false
		}
		if doc != nil {
			docs = append(docs, doc)
		}
	}
}

// YAMLNode is a YAML file as its node tree, with every comment and position.
func (r *Tree) YAMLNode(t testing.TB, rel string) *yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal(r.read(t, rel), &node); err != nil {
		t.Fatalf("%s is not YAML that can be read: %v", rel, err)
	}
	return &node
}

// YAMLNodes is every document of a YAML file as its node tree, comments
// and positions kept; an empty document is left out.
func (r *Tree) YAMLNodes(t testing.TB, rel string) []*yaml.Node {
	t.Helper()
	dec := yaml.NewDecoder(bytes.NewReader(r.read(t, rel)))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if err == io.EOF {
			return docs
		}
		if err != nil {
			t.Fatalf("%s is not YAML that can be read: %v", rel, err)
		}
		if len(doc.Content) > 0 {
			docs = append(docs, &doc)
		}
	}
}

// JSONInto decodes a JSON file into v.
func (r *Tree) JSONInto(t testing.TB, rel string, v any) {
	t.Helper()
	if err := json.Unmarshal(r.read(t, rel), v); err != nil {
		t.Fatalf("%s is not JSON that can be read: %v", rel, err)
	}
}

// HCL is an HCL or OpenTofu file as HCL parses it.
func (r *Tree) HCL(t testing.TB, rel string) *hcl.File {
	t.Helper()
	f, diags := hclparse.NewParser().ParseHCL(r.read(t, rel), rel)
	if diags.HasErrors() {
		t.Fatalf("%s is not HCL that can be read: %s", rel, diags.Error())
	}
	return f
}

// Go is a Go file as Go's own parser reads it, comments kept.
func (r *Tree) Go(t testing.TB, fset *token.FileSet, rel string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(fset, rel, r.read(t, rel), parser.ParseComments)
	if err != nil {
		t.Fatalf("%s is not Go that can be read: %v", rel, err)
	}
	return f
}

// Rego is a policy file as OPA parses it: the whole syntax tree, locations
// kept, decoded.
func (r *Tree) Rego(t testing.TB, rel string) any {
	t.Helper()
	key := r.root + "\x00" + rel
	if v, ok := r.recall(&regoParses, key); ok {
		return v
	}
	tree := r.parseRego(t, rel)
	r.remember(&regoParses, key, tree)
	return tree
}

// keeps is the one rule every parse kept here follows: the repository's are
// kept for every guard that asks, and so are those of the copy a guard is
// judged against in a process of its own, which nothing there changes. A
// copy or fixture a test made is never kept. The test changes it after
// asking, so a kept answer would be the tree before the change; and the
// mutation ledger copies the repository once for each of hundreds of
// proofs, and kept every copy's parses until the runner killed it (#1039).
// Keeping none for the judged copy too made each guard the ledger ran parse
// again at every question, and some ran for twenty minutes where the
// repository's take two seconds (#1039).
func (r *Tree) keeps() bool { return !r.scratch || r.judged }

func (r *Tree) recall(kept *sync.Map, key string) (any, bool) {
	if !r.keeps() {
		return nil, false
	}
	return kept.Load(key)
}

func (r *Tree) remember(kept *sync.Map, key string, v any) {
	if r.keeps() {
		kept.Store(key, v)
	}
}

// regoParses is every policy file parsed already: a guard asks for the rules'
// trees once per proof, and each parse is a program run.
var regoParses sync.Map

func (r *Tree) parseRego(t testing.TB, rel string) any {
	t.Helper()
	if _, err := exec.LookPath("opa"); err != nil {
		t.Fatal("opa is not on PATH; take delivery of it: scripts/take-delivery.sh opa")
	}
	out, err := exec.Command("opa", "parse", "--format", "json", "--json-include", "locations", r.path(rel)).Output()
	if err != nil {
		t.Fatalf("opa could not parse %s: %v", rel, err)
	}
	var tree any
	if err := json.Unmarshal(out, &tree); err != nil {
		t.Fatalf("opa's syntax tree for %s could not be read: %v", rel, err)
	}
	return tree
}

// conftestParses is every parse asked for already, by file and parser: many
// guards read the same file, and each parse is a program run.
var conftestParses sync.Map

// Conftest is a file as Conftest's own parser for a kind reads it: an INI
// file's sections, an env file's keys, an ignore file's entries with its
// comments said to be comments, TOML's tables, a Dockerfile's instructions.
// The parsers of the engine the configuration rules run on, so a kind is read
// one way here and there.
func (r *Tree) Conftest(t testing.TB, rel, kind string) any {
	t.Helper()
	key := r.root + "\x00" + rel + "\x00" + kind
	if v, ok := r.recall(&conftestParses, key); ok {
		return v
	}
	if _, err := exec.LookPath("conftest"); err != nil {
		t.Fatal("conftest is not on PATH; take delivery of it: scripts/take-delivery.sh conftest")
	}
	// Combined, whatever the tree's own conftest.toml says: one file, as its
	// path and its contents.
	out, errs, err := r.Invoke(Run{}, "conftest", "parse", "--combine", "--parser", kind, rel)
	if err != nil {
		t.Fatalf("conftest could not read %s as %s: %v\n%s", rel, kind, err, errs)
	}
	var parsed []struct {
		Contents any `json:"contents"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed) != 1 {
		t.Fatalf("conftest's reading of %s could not be read: %v", rel, err)
	}
	r.remember(&conftestParses, key, parsed[0].Contents)
	return parsed[0].Contents
}

// Run is a program run in the tree: in a directory of it, from the
// repository's top when dir is "", with the environment given beside the
// process's own. When judged is set it also runs judging this tree, as a guard
// run inside it does (RootEnv).
type Run struct {
	Dir    string
	Env    []string
	Stdin  string
	Judged bool
	// Outside runs the program in a directory of no tree's, so that a path
	// it is given relative to where it starts reaches nothing in one: how a
	// meta test runs the guards against a copy.
	Outside bool
	// In runs the program in a directory of the test's own, outside the
	// tree: a script of the repository run against a fixture repository.
	In string
	// Bare gives the program Env and nothing of this process's own.
	Bare bool
}

// here marks a path of the tree in an argument; only Invoke reads it.
const here = "\x00tree\x00"

// Here names a file of the tree to a program Invoke runs - a script to run,
// or a flag's value - without handing anyone its path: the token holds a NUL,
// so every file function refuses it, and Invoke alone turns it into the path.
func Here(rel string) string {
	if strings.Contains(rel, "..") {
		panic("parsed.Here names a file of the tree, and " + rel + " climbs out of it")
	}
	return here + rel
}

func (r *Tree) expand(s string) string {
	for {
		i := strings.Index(s, here)
		if i < 0 {
			return s
		}
		rest := s[i+len(here):]
		end := strings.IndexAny(rest, " =:,")
		if end < 0 {
			end = len(rest)
		}
		s = s[:i] + r.path(rest[:end]) + rest[end:]
	}
}

// Invoke runs a program in the tree and gives what it wrote to standard
// output, what it wrote to standard error, and how it ended.
func (r *Tree) Invoke(run Run, name string, args ...string) (stdout, stderr []byte, err error) {
	expanded := make([]string, len(args))
	for i, a := range args {
		expanded[i] = r.expand(a)
	}
	// The program as it is named: a guard names what it runs, and a file of
	// the tree it runs is an argument to the program that runs it.
	cmd := exec.Command(name, expanded...)
	cmd.Dir = r.path(run.Dir)
	switch {
	case run.Outside:
		cmd.Dir = os.TempDir()
	case run.In != "":
		cmd.Dir = run.In
	}
	// Without the run's summary file: a program a guard runs is a fixture, and
	// what it reports is not this run's to say. A test that wants one names it.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(e string) bool {
		return strings.HasPrefix(e, "GITHUB_STEP_SUMMARY=")
	})
	if run.Bare {
		cmd.Env = nil
	}
	for _, e := range run.Env {
		cmd.Env = append(cmd.Env, r.expand(e))
	}
	if run.Judged {
		cmd.Env = append(cmd.Env, RootEnv+"="+r.root)
	}
	if run.Stdin != "" {
		cmd.Stdin = strings.NewReader(run.Stdin)
	}
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	return out.Bytes(), errs.Bytes(), err
}

// InvokeBinary runs a program a test built itself - an absolute path under
// the temporary directory - in the tree, as Invoke runs a named one. A guard
// names every other program it runs, so what it runs can be read from its
// source; a binary it built is the one program that cannot be named.
func (r *Tree) InvokeBinary(run Run, binary string, args ...string) (stdout, stderr []byte, err error) {
	if !filepath.IsAbs(binary) || !strings.HasPrefix(filepath.Clean(binary), filepath.Clean(os.TempDir())+string(filepath.Separator)) {
		return nil, nil, fmt.Errorf("%s is not a binary a test built under %s; name the program instead", binary, os.TempDir())
	}
	return r.Invoke(run, binary, args...)
}

// Copy is a scratch copy of the tree's tracked files, in a directory of the
// test's own, made a git repository so that it is listed as this one is.
func (r *Tree) Copy(t testing.TB) *Tree {
	t.Helper()
	return r.CopyOf(t, r.Files(t)...)
}

// CopyOf is a scratch copy of the named files of the tree alone: one a meta
// test breaks a file in to ask a program about that file and nothing else.
func (r *Tree) CopyOf(t testing.TB, rels ...string) *Tree {
	t.Helper()
	dir := t.TempDir()
	for _, rel := range rels {
		info, err := os.Lstat(r.path(rel))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // tracked and deleted in the working tree: not there to copy
		case err != nil:
			t.Fatalf("reading %s to copy it: %v", rel, err)
		case !info.Mode().IsRegular():
			continue // a link or a submodule, which a copy of the files does not hold
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, r.read(t, rel), info.Mode().Perm()); err != nil {
			t.Fatal(err)
		}
	}
	copied := &Tree{root: dir, scratch: true, copied: map[string]bool{}}
	for _, rel := range rels {
		copied.copied[filepath.ToSlash(rel)] = true
	}
	if _, errs, err := copied.Invoke(Run{}, "git", "init", "-q"); err != nil {
		t.Fatalf("git init in the scratch tree: %v\n%s", err, errs)
	}
	copied.Index(t)
	return copied
}

// Empty is a tree of the test's own, holding nothing yet: a fixture a test
// writes the files it means into, read the way the repository is read.
func Empty(t testing.TB) *Tree {
	t.Helper()
	tree := &Tree{root: t.TempDir(), scratch: true, fixture: true}
	if _, errs, err := tree.Invoke(Run{}, "git", "init", "-q"); err != nil {
		t.Fatalf("git init in a fixture tree: %v\n%s", err, errs)
	}
	return tree
}

// OwnText is a file of a tree a test made, as text: what the test wrote, or
// what a program it ran there wrote. Never the repository's, nor a copy of
// one of its files, changed or not.
func (r *Tree) OwnText(t testing.TB, rel string) string {
	t.Helper()
	if !r.scratch || r.copied[filepath.ToSlash(rel)] {
		t.Fatalf("asked for the text of %s in %s; text is given only for a file a test or what it ran wrote", rel, r)
	}
	return string(r.read(t, rel))
}

// RemoveDocuments takes out of a scratch tree's YAML file every document drop
// picks, given it decoded, and leaves the others exactly as written: comments,
// order and all. A document that does not decode is never dropped.
func (r *Tree) RemoveDocuments(t testing.TB, rel string, drop func(doc any) bool) {
	t.Helper()
	r.mustBeScratch(t, "change")
	const separator = "\n---\n"
	body, lead := string(r.read(t, rel)), ""
	if strings.HasPrefix(body, "---\n") {
		lead, body = "---\n", strings.TrimPrefix(body, "---\n")
	}
	var kept []string
	for _, doc := range strings.Split(body, separator) {
		var decoded any
		if err := yaml.Unmarshal([]byte(doc), &decoded); err == nil && decoded != nil && drop(decoded) {
			continue
		}
		kept = append(kept, doc)
	}
	r.Write(t, rel, lead+strings.Join(kept, separator))
}

// Index records the scratch tree's files as tracked, so that a file planted
// or removed is listed as the change it is.
func (r *Tree) Index(t testing.TB) {
	t.Helper()
	r.mustBeScratch(t, "index")
	if _, errs, err := r.Invoke(Run{}, "git", "add", "-A", "-f"); err != nil {
		t.Fatalf("indexing the scratch tree: %v\n%s", err, errs)
	}
}

// Commit indexes a scratch tree and records it as a commit, made the same
// way on every machine: no configuration of the machine's is read, so no
// identity it lacks and no signing it asks for can stop it.
func (r *Tree) Commit(t testing.TB, message string) {
	t.Helper()
	r.Index(t)
	run := Run{Env: []string{
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.test",
		"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.test",
	}}
	if _, errs, err := r.Invoke(run, "git", "commit", "-q", "--allow-empty", "-m", message); err != nil {
		t.Fatalf("committing the scratch tree: %v\n%s", err, errs)
	}
}

func (r *Tree) mustBeScratch(t testing.TB, what string) {
	t.Helper()
	if !r.scratch {
		t.Fatalf("asked to %s the repository itself; only a scratch copy is changed", what)
	}
	if r.judged {
		t.Fatalf("asked to %s the tree this guard is judged against; its parses are kept, so only a copy of it is changed", what)
	}
}

// Replace changes the first place a scratch tree's file holds find, and says
// whether it held it.
func (r *Tree) Replace(t testing.TB, rel, find, replace string) bool {
	t.Helper()
	r.mustBeScratch(t, "change")
	body := string(r.read(t, rel))
	changed := strings.Replace(body, find, replace, 1)
	if changed == body {
		return false
	}
	r.Write(t, rel, changed)
	return true
}

// Write puts a file into a scratch tree.
func (r *Tree) Write(t testing.TB, rel, body string) {
	t.Helper()
	r.mustBeScratch(t, "write into")
	target := r.path(rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
		t.Fatalf("writing %s: %v", rel, err)
	}
	delete(r.copied, filepath.ToSlash(rel))
}

// WriteExecutable writes a file into a scratch tree that may be run.
func (r *Tree) WriteExecutable(t testing.TB, rel, body string) {
	t.Helper()
	r.mustBeScratch(t, "write into")
	if err := os.MkdirAll(filepath.Dir(r.path(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	WriteProgram(t, r.path(rel), body)
	delete(r.copied, filepath.ToSlash(rel))
}

// WriteProgram writes a file a test is about to run.
//
// With no child started while it is open for writing. One started then holds
// the file open too until it runs its own program, and the kernel refuses to
// run a file anybody has open to write: "Text file busy", in whichever test
// was unlucky (#1137, golang/go#22315). ForkLock is what Go takes to start a
// child, and is exported for this.
func WriteProgram(t testing.TB, path, body string) {
	t.Helper()
	// An existing file keeps its mode when written over, so it is set too.
	write := func() error {
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			return err
		}
		return os.Chmod(path, 0o755)
	}
	if err := write(); err != nil {
		t.Fatalf("writing the program %s: %v", path, err)
	}
}

// Remove takes a file or a directory out of a scratch tree.
func (r *Tree) Remove(t testing.TB, rel string) {
	t.Helper()
	r.mustBeScratch(t, "remove from")
	if err := os.RemoveAll(r.path(rel)); err != nil {
		t.Fatalf("removing %s: %v", rel, err)
	}
}

// String names the tree for a message, without saying where it is.
func (r *Tree) String() string {
	if r.scratch {
		return "the scratch copy"
	}
	return "the repository"
}

var _ fmt.Stringer = (*Tree)(nil)
