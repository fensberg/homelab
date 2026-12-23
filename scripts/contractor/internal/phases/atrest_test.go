package phases

import (
	"errors"
	"fmt"
	"homelab/details/capacity"
	"homelab/details/console"
	"homelab/details/flux"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func cluster(ready int, phase string) string {
	return `{"items":[{"spec":{"instances":3},"status":{"readyInstances":` + string(rune('0'+ready)) + `,"phase":"` + phase + `"}}]}`
}

// A database is at rest when its operator is doing nothing to it and every
// instance is ready. A port that answers says neither.
func TestADatabaseBeingRestartedIsNotAtRest(t *testing.T) {
	if err := databaseMoving([]byte(cluster(3, atRestHealthy))); err != nil {
		t.Errorf("a database with every instance ready and nothing being done to it is said to be moving: %v", err)
	}
	for _, moving := range []string{
		cluster(3, "Upgrading cluster"),
		cluster(3, "Switchover in progress"),
		cluster(2, atRestHealthy),
		cluster(3, ""),
	} {
		if err := databaseMoving([]byte(moving)); err == nil || !strings.Contains(err.Error(), "not at rest") {
			t.Errorf("%s was read as a database at rest: %v", moving, err)
		}
	}
	if err := databaseMoving([]byte(capacity.Nothing)); err == nil {
		t.Error("a cluster with no state database was read as one at rest")
	}
	if err := databaseMoving([]byte(`no`)); err == nil {
		t.Error("an answer that is not a list was read as a database at rest")
	}
}

// holdsTheDatabase is how Flux's inventory lists a state database.
const holdsTheDatabase = "cnpg-system_state_postgresql.cnpg.io_Cluster"

// kustomizations is a Kustomization at each revision, each holding the state
// database.
func kustomizations(revisions ...string) string {
	var items []string
	for i, r := range revisions {
		items = append(items, `{"kind":"Kustomization","metadata":{"name":"k`+string(rune('0'+i))+`","namespace":"flux-system"},"status":{"inventory":{"entries":[{"id":"`+holdsTheDatabase+`"}]},"lastAppliedRevision":"`+r+`"}}`)
	}
	return `{"items":[` + strings.Join(items, ",") + `]}`
}

// holdsNothing is GitHub saying no commit asked about holds this one.
func holdsNothing(string) (bool, error) { return false, nil }

// Flux has applied a commit when every Kustomization that follows the
// repository says it has. One that follows something else is not asked, and
// none following the repository is not the same as all of them being there.
func TestFluxHasAppliedACommitWhenEveryFollowerOfTheRepositorySaysSo(t *testing.T) {
	const commit = "c4e28c649222bb817318477ba8422f2936a6fb02"
	if err := fluxBehind([]byte(kustomizations("main@sha1:"+commit, "main@sha1:"+commit, "sha256:2b5f20aa")), commit, holdsNothing); err != nil {
		t.Errorf("every follower of the repository is at the commit, and Flux is said to be behind: %v", err)
	}
	err := fluxBehind([]byte(kustomizations("main@sha1:"+commit, "main@sha1:6237ef6000000000000000000000000000000000")), commit, holdsNothing)
	if err == nil || !strings.Contains(err.Error(), "k1 is at 6237ef6") || strings.Contains(err.Error(), "k0") {
		t.Errorf("the one Kustomization still at the commit before was not named, or the other was: %v", err)
	}
	if err := fluxBehind([]byte(kustomizations("sha256:2b5f20aa")), commit, holdsNothing); err == nil || !strings.Contains(err.Error(), "none can be shown") {
		t.Errorf("no Kustomization following the repository was read as Flux having applied the commit: %v", err)
	}
	if err := fluxBehind([]byte(`no`), commit, holdsNothing); err == nil {
		t.Error("an answer that is not a list was read as Flux having applied the commit")
	}
}

// A converge asks the cluster before it applies anything, and a plan or a
// record does not: they only read the state, and wait for nothing.
func TestOnlyAConvergeWaitsForItsStateDatabaseToBeAtRest(t *testing.T) {
	f := newVerbFixture(t)
	asked := filepath.Join(f.dir, "asked-of-the-cluster")
	// A checkout of the test's own, with one commit for Flux to have
	// applied. Asking the repository's instead skipped wherever it was not a
	// checkout - the ledger's copy - and measured awaitRest untested there.
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "a commit"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	// A cluster that has applied this commit and whose database is at rest.
	kubectl := "#!/bin/sh\necho \"$*\" >> " + asked + "\ncase \"$*\" in\n" +
		"  *kustomizations*) echo '" + kustomizations("main@sha1:"+strings.TrimSpace(string(head))) + "' ;;\n" +
		"  *clusters*) echo '" + cluster(3, atRestHealthy) + "' ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(f.dir, "kubectl"), []byte(kubectl), 0o755); err != nil {
		t.Fatal(err)
	}
	questions := func() string {
		raw, _ := os.ReadFile(asked)
		_ = os.Remove(asked)
		return string(raw)
	}

	for _, root := range f.ctx.Roots() {
		_ = os.Remove(root.LocalState)
	}
	if err := Run(f.ctx, "take-over"); err != nil {
		t.Fatal(err)
	}
	if said := questions(); said != "" {
		t.Errorf("a run that only reads the state asked the cluster:\n%s", said)
	}

	f.ctx.Converge = true
	if err := Run(f.ctx, "take-over"); err != nil {
		t.Fatal(err)
	}
	said := questions()
	if strings.Count(said, "clusters.postgresql.cnpg.io") != 2 {
		t.Errorf("a converge did not look at its state database twice before applying anything:\n%s", said)
	}
	if strings.Contains(said, "kustomizations") {
		t.Errorf("a converge somebody is watching waited on Flux:\n%s", said)
	}

	// Unattended, it is racing the merge that started it, and waits for Flux
	// to have applied that commit first.
	t.Setenv(console.ActionsVariable, "true")
	if err := Run(f.ctx, "take-over"); err != nil {
		t.Fatal(err)
	}
	said = questions()
	flux, database := strings.Index(said, "get kustomizations"), strings.Index(said, "get clusters")
	if flux < 0 || database < flux {
		t.Errorf("an unattended converge did not ask whether Flux had applied its commit before looking at the database:\n%s", said)
	}
}

// A converge that gave up waiting says what the wait said, and is still
// known for what it is by whoever is handed it: the status a converge ends
// with is decided from it (#713).
func TestAConvergeThatGaveUpWaitingSaysWhyAndIsKnownForWhatItIs(t *testing.T) {
	gaveUp := errors.New("Flux to have applied this commit did not become healthy within 10m0s")
	var handed error = fmt.Errorf("at rest: %w", &NotAtRestError{Err: gaveUp})

	var waiting *NotAtRestError
	if !errors.As(handed, &waiting) {
		t.Fatal("a converge that gave up waiting is not known for it once a phase has wrapped it")
	}
	if waiting.Error() != gaveUp.Error() {
		t.Errorf("it says %q, and what the wait said was %q", waiting.Error(), gaveUp.Error())
	}
	if !errors.Is(handed, gaveUp) {
		t.Error("what the wait said cannot be reached through it")
	}
}

// A layer that is behind says why, where Flux says: what it was refused, as
// the object, the field and the rule and never a value the refusal quotes,
// or which layer it waits behind. One still at work says neither (#766).
func TestALayerBehindSaysWhatItWasRefusedOrWhatItWaitsOn(t *testing.T) {
	const commit = "c4e28c649222bb817318477ba8422f2936a6fb02"
	layer := func(name, reason, message string) string {
		return `{"kind":"Kustomization","metadata":{"name":"` + name + `"},"status":{"inventory":{"entries":[{"id":"` + holdsTheDatabase + `"}]},"lastAppliedRevision":"main@sha1:6237ef6000000000000000000000000000000000",
			"conditions":[{"type":"Healthy","reason":"x","message":"not this one"},{"type":"Ready","status":"False","reason":"` + reason + `","message":` + strconv.Quote(message) + `}]}}`
	}
	body := `{"items":[` + strings.Join([]string{
		layer("controllers", "ReconciliationFailed", `StorageClass/kept dry-run failed (Invalid): StorageClass.storage.k8s.io "kept" is invalid: parameters: Forbidden: updates to parameters are forbidden, provisioner: Invalid value: "a-provisioner-never-said": field is immutable`),
		layer("configs", "DependencyNotReady", `dependency 'flux-system/controllers' is not ready`),
		layer("apps", "Progressing", `Reconciliation in progress`),
		layer("sources", "ArtifactFailed", flux.PathNotFound+" stat /tmp/kustomization-42/clusters/south: no such file or directory"),
		layer("odd", "not a reason", `connection reset by peer`),
	}, ",") + `]}`
	err := fluxBehind([]byte(body), commit, holdsNothing)
	if err == nil {
		t.Fatal("three layers behind were read as Flux having applied the commit")
	}
	said := err.Error()
	for _, want := range []string{
		"controllers is at 6237ef60, refused (ReconciliationFailed): StorageClass/kept: parameters: updates to parameters are forbidden; provisioner: field is immutable",
		"configs is at 6237ef60, waiting on controllers",
		// The halt of #956, named.
		"sources is at 6237ef60, refused (ArtifactFailed): the path it reconciles is not in the commit it was given",
		"odd is at 6237ef60, refused: a refusal this does not read",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the converge did not say %q:\n%s", want, said)
		}
	}
	for _, never := range []string{"a-provisioner-never-said", "not this one", "in progress", "/tmp/kustomization", "not a reason"} {
		if strings.Contains(said, never) {
			t.Errorf("the converge said %q:\n%s", never, said)
		}
	}
}

// Flux has applied a commit, for a converge, where the state database rests:
// the layer whose inventory holds it and every layer that one depends on.
// The layer Flux starts from, whose path the converge itself sets, is not
// asked. On 2026-12-03 its path had gone, it refused every commit, and every
// converge waited on it, so nothing could ever give it its path back (#956).
func TestOnlyTheLayersTheStateDatabaseRestsOnAreWaitedFor(t *testing.T) {
	const (
		commit = "c4e28c649222bb817318477ba8422f2936a6fb02"
		before = "6237ef6000000000000000000000000000000000"
	)
	layer := func(name, at, dependsOn string, holds ...string) string {
		var entries []string
		for _, h := range holds {
			entries = append(entries, `{"id":"`+h+`"}`)
		}
		deps := ""
		if dependsOn != "" {
			deps = `"spec":{"dependsOn":[{"name":"` + dependsOn + `"}]},`
		}
		return `{"kind":"Kustomization","metadata":{"name":"` + name + `","namespace":"flux-system"},` + deps +
			`"status":{"inventory":{"entries":[` + strings.Join(entries, ",") + `]},"lastAppliedRevision":"main@sha1:` + at + `",
			"conditions":[{"type":"Ready","reason":"ArtifactFailed","message":"kustomization path not found"}]}}`
	}
	site := func(frontDoor, controllers, configs string) []byte {
		return []byte(`{"items":[` + strings.Join([]string{
			layer("flux-system", frontDoor, "", "flux-system_controllers_kustomize.toolkit.fluxcd.io_Kustomization", "flux-system_configs_kustomize.toolkit.fluxcd.io_Kustomization"),
			layer("controllers", controllers, "", "cnpg-system_operator_apps_Deployment"),
			layer("configs", configs, "controllers", holdsTheDatabase),
		}, ",") + `]}`)
	}

	if err := fluxBehind(site(before, commit, commit), commit, holdsNothing); err != nil {
		t.Errorf("the layer Flux starts from was behind and the database's layers were not, and the converge was held: %v", err)
	}
	for name, s := range map[string][]byte{
		"configs":     site(commit, commit, before),
		"controllers": site(commit, before, commit),
	} {
		err := fluxBehind(s, commit, holdsNothing)
		if err == nil || !strings.Contains(err.Error(), name+" is at 6237ef60") {
			t.Errorf("%s, which the state database rests on, was behind and not named: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "flux-system") {
			t.Errorf("the layer Flux starts from was named: %v", err)
		}
	}
	noDatabase := []byte(`{"items":[` + layer("configs", commit, "") + `]}`)
	if err := fluxBehind(noDatabase, commit, holdsNothing); err == nil || !strings.Contains(err.Error(), "holds the state database") {
		t.Errorf("no layer holding the state database was read as Flux having applied the commit: %v", err)
	}
}

// A layer that has gone past this commit has applied it. On 2026-12-23 a
// converge run again after another merge waited ten minutes for Flux to come
// back to it, and said Flux had been refused (#1220).
func TestALayerAtALaterCommitHasAppliedThisOne(t *testing.T) {
	const (
		commit = "c4e28c649222bb817318477ba8422f2936a6fb02"
		later  = "3b0586e300000000000000000000000000000000"
		before = "6237ef6000000000000000000000000000000000"
	)
	holds := func(at string) (bool, error) { return at == later, nil }
	if err := fluxBehind([]byte(kustomizations("main@sha1:"+later, "main@sha1:"+commit)), commit, holds); err != nil {
		t.Errorf("a layer at a later commit held the converge: %v", err)
	}
	err := fluxBehind([]byte(kustomizations("main@sha1:"+later, "main@sha1:"+before)), commit, holds)
	if err == nil || !strings.Contains(err.Error(), "k1 is at 6237ef60") || strings.Contains(err.Error(), "k0") {
		t.Errorf("the one layer still behind was not named, or the one ahead was: %v", err)
	}
	// Not being able to ask is not an answer.
	unasked := func(string) (bool, error) { return false, errors.New("GitHub answered 403") }
	if err := fluxBehind([]byte(kustomizations("main@sha1:"+later)), commit, unasked); err == nil || !strings.Contains(err.Error(), "could not be compared with this commit (GitHub answered 403)") {
		t.Errorf("a commit nobody could compare was read as holding this one, or it was not said: %v", err)
	}
	// And a layer that is ready is behind, but was refused nothing.
	ready := `{"items":[{"kind":"Kustomization","metadata":{"name":"configs"},"status":{"inventory":{"entries":[{"id":"` + holdsTheDatabase + `"}]},"lastAppliedRevision":"main@sha1:` + before + `",
		"conditions":[{"type":"Ready","status":"True","reason":"ReconciliationSucceeded","message":"Applied revision"}]}}]}`
	if err := fluxBehind([]byte(ready), commit, holds); err == nil || strings.Contains(err.Error(), "refused") {
		t.Errorf("a ready layer at the commit before was not behind, or was called refused: %v", err)
	}
}

// Which commits hold this one is GitHub's to say, each asked about once, and
// one it did not answer for is asked again.
func TestGitHubSaysWhichCommitsHoldThisOne(t *testing.T) {
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := strings.TrimPrefix(r.URL.Path, "/repos/example/yard/compare/ours...")
		asked[at]++
		// The first page carries every changed file, more than is read.
		if r.URL.Query().Get("page") != "2" {
			t.Errorf("asked for %s, whose size grows with the change", r.URL)
		}
		if at == "unanswered" && asked[at] == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		status := map[string]string{"later": "ahead", "ours": "identical", "earlier": "behind", "beside": "diverged", "unanswered": "ahead"}[at]
		_, _ = fmt.Fprintf(w, `{"status":%q}`, status)
	}))
	defer srv.Close()
	defer pointAt(t, srv.URL, "example/yard")()

	holds := remembered(func(at string) (bool, error) { return commitHolds(at, "ours") })
	for range 2 {
		for at, want := range map[string]bool{"later": true, "ours": true, "earlier": false, "beside": false} {
			if got, err := holds(at); err != nil || got != want {
				t.Errorf("the commit %s holds ours = %v, %v", at, got, err)
			}
		}
	}
	for at, n := range asked {
		if n != 1 {
			t.Errorf("GitHub was asked about %s %d times", at, n)
		}
	}
	if _, err := holds("unanswered"); err == nil {
		t.Error("an answer that never came was read as one")
	}
	if held, err := holds("unanswered"); err != nil || !held {
		t.Errorf("a question that failed was not asked again: %v, %v", held, err)
	}
}
