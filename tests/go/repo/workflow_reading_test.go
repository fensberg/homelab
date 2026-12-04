package repo

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// How the guards that still read workflows in Go find a uses line and tell
// a file GitHub executes. The rule that once lived beside these is a
// configuration rule now (policy/conftest/rules/action_commits/action_commits.rego).

var (
	usesLine     = regexp.MustCompile(`(?m)^\s*(?:-\s+)?uses:\s*["']?([^\s"'#]+)`)
	pinnedAction = regexp.MustCompile(`^([A-Za-z0-9._-]+/[A-Za-z0-9._-]+)((?:/[^@]+)?)@([0-9a-f]{40})$`)
)

// runnable reports whether GitHub executes a file's `uses:` lines: a workflow
// at the top of .github/workflows, or the metadata of any composite action.
func runnable(rel string) bool {
	base := filepath.Base(rel)
	if base == "action.yml" || base == "action.yaml" {
		return true
	}
	dir := filepath.ToSlash(filepath.Dir(rel))
	return dir == ".github/workflows" &&
		(strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml"))
}

// stepOf is a step as a guard reads what it runs.
type stepOf struct {
	Run  string         `yaml:"run"`
	Uses string         `yaml:"uses"`
	With map[string]any `yaml:"with"`
}

// command is what a step runs: its own run, or the run it hands one of this
// repository's own actions - masked, offline - to run for it. The rules read
// it the same way (lib.command in policy/conftest/lib). A guard that read only
// `run` stopped seeing the estate's converge build the lawyer once the step
// moved into the masked action (#970).
func (s stepOf) command() string {
	if s.Run != "" {
		return s.Run
	}
	if strings.HasPrefix(s.Uses, "$/") || strings.HasPrefix(s.Uses, "./") {
		run, _ := s.With["run"].(string)
		return run
	}
	return ""
}

// commandOf is command for a step read as a plain map.
func commandOf(step map[string]any) string {
	run, _ := step["run"].(string)
	uses, _ := step["uses"].(string)
	with, _ := step["with"].(map[string]any)
	return stepOf{Run: run, Uses: uses, With: with}.command()
}

// jobsOf is a workflow's jobs, with what these tests ask of each.
type jobOf struct {
	Permissions map[string]string `yaml:"permissions"`
	Steps       []struct {
		Name string            `yaml:"name"`
		ID   string            `yaml:"id"`
		If   string            `yaml:"if"`
		Uses string            `yaml:"uses"`
		Run  string            `yaml:"run"`
		Env  map[string]string `yaml:"env"`
		With map[string]string `yaml:"with"`
	} `yaml:"steps"`
}

// workflowPath is where a workflow of the given file name is.
func workflowPath(name string) string {
	return filepath.ToSlash(filepath.Join(".github", "workflows", name))
}

func jobsOf(t *testing.T, workflow string) map[string]jobOf {
	t.Helper()
	var wf struct {
		Jobs map[string]jobOf `yaml:"jobs"`
	}
	if rel := workflowPath(workflow); repository(t).Exists(rel) {
		repository(t).YAMLInto(t, rel, &wf)
	}
	if len(wf.Jobs) == 0 {
		t.Fatalf("%s has no jobs this can read", workflow)
	}
	return wf.Jobs
}
