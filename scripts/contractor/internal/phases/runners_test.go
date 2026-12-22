package phases

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/platform"
)

// scriptTofu puts a tofu first on PATH whose behaviour is the body given,
// run by sh with the arguments tofu was called with.
func scriptTofu(t *testing.T, body string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "tofu"), []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// The state goes into the copy through stdin, never a file, with the lock
// skipped because a copy has nobody else to hold it; a refusal says why.
func TestStateIsPushedThroughStdin(t *testing.T) {
	scriptTofu(t, "echo \"$*\" > args\ncat > received\n")
	dir := t.TempDir()
	if err := pushState(dir, []byte(`{"serial": 4}`)); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	got, _ := os.ReadFile(filepath.Join(dir, "received"))
	if strings.TrimSpace(string(args)) != "state push -lock=false -" || string(got) != `{"serial": 4}` {
		t.Errorf("pushed %q with %q", got, args)
	}

	scriptTofu(t, "echo 'Error: Failed to write state' >&2\nexit 1\n")
	if err := pushState(dir, []byte("{}")); err == nil || !strings.Contains(err.Error(), "Failed to write state") {
		t.Errorf("a refused push reported %v", err)
	}
}

// The phases run the real runner: a record that cannot be taken is a
// failure, except in a converge; a plan that cannot start says why; and each
// removes its workspace however it ends.
func TestThePhasesRunTofuAndCleanUpAfterIt(t *testing.T) {
	scriptTofu(t, "echo 'Error: the estate is unreachable' >&2\nexit 1\n")

	ctx := recordContext(t)
	for _, d := range []string{ctx.AsBuiltDir, ctx.Dir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := Record(ctx); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Errorf("a record against an unreachable estate: %v", err)
	}
	if _, err := os.Stat(ctx.AsBuiltDir); err == nil {
		t.Error("the record left its workspace behind")
	}
	ctx.Converge = true
	if err := Record(ctx); err != nil {
		t.Errorf("a failed record failed the converge: %v", err)
	}

	ctx = recordContext(t)
	if err := os.MkdirAll(ctx.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Plan(ctx); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Errorf("a plan that could not start: %v", err)
	}
	if _, err := os.Stat(ctx.AsBuiltDir); err == nil {
		t.Error("the plan left its copy behind")
	}
	// No token, and tofu told of the offline provider mirror: a pull
	// request's plan has nothing to fetch with, and needs nothing (#1055).
	for _, name := range tokenVariables {
		t.Setenv(name, "")
	}
	const mirror = "/the-offline-mirror.tfrc"
	t.Setenv(platform.CLIConfigVariable, mirror)
	if err := os.MkdirAll(filepath.Dir(ctx.RegistryCredential), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := PlanAsBuilt(ctx, t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "-release") {
		t.Errorf("a plan with no release to read: %v", err)
	}
	if err := PlanAsBuilt(ctx, t.TempDir(), filepath.Join(t.TempDir(), "absent")); err == nil || !strings.Contains(err.Error(), "-release") {
		t.Errorf("a plan given a release that is not there: %v", err)
	}
	if err := PlanAsBuilt(ctx, t.TempDir(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "record") {
		t.Errorf("an empty directory was planned against as a record: %v", err)
	}
	if _, err := os.Stat(ctx.RegistryCredential); err == nil {
		t.Error("the plan wrote a registry credential, which it has no use for")
	}
	if got := os.Getenv(platform.CLIConfigVariable); got != mirror {
		t.Errorf("the plan pointed tofu at %q, not the provider mirror it was handed", got)
	}
}
