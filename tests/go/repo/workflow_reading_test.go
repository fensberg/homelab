package repo

import (
	"homelab/tests/parsed"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// How the guards that still read workflows in Go find a uses line and tell
// a file GitHub executes. The rule that once lived beside these is a
// configuration rule now (policy/conftest/rules/action_commits/action_commits.rego).

var (
	usesLine     = regexp.MustCompile(`(?m)^\s*(?:-\s+)?uses:\s*["']?([^\s"'#]+)`)
	pinnedAction = regexp.MustCompile(`^([A-Za-z0-9._-]+/[A-Za-z0-9._-]+)((?:/[^@]+)?)@([0-9a-f]{40})$`)
	sterilize    = regexp.MustCompile(`-phase[ =]sterilize\b`)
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

// jobCommands is what each job of a workflow runs, by job: the commands its
// steps write down, and after a step's `task <name>` every command that task
// runs, through the tasks it calls and the scripts it hands to bash. A job's
// work is one task (epoch 16, decision 18), so a guard asking what CI runs
// asks this; its steps alone say only the task's name.
func jobCommands(t *testing.T, workflow string) map[string][]parsed.Command {
	t.Helper()
	tree := repository(t)
	var wf struct {
		Jobs map[string]struct {
			Steps []stepOf `yaml:"steps"`
		} `yaml:"jobs"`
	}
	tree.YAMLInto(t, workflowPath(workflow), &wf)
	out := map[string][]parsed.Command{}
	for name, job := range wf.Jobs {
		for _, step := range job.Steps {
			commands, err := parsed.WorkflowCommands(workflow, step.command())
			if err != nil {
				t.Fatalf("a step of %s's job %s is not shell that can be read: %v", workflow, name, err)
			}
			out[name] = append(out[name], commands...)
			for _, c := range commands {
				if task, ok := taskRun(c); ok {
					out[name] = append(out[name], tree.TaskCommands(t, task)...)
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s has no jobs this can read", workflow)
	}
	return out
}

// A step that runs the contractor hands it the token it fetches the site's
// release with, which it does before anything but sterilize and a plan handed
// the release already fetched (-release): refused at
// Render for want of one, a nightly goes red with nobody watching, as the
// backup step did for five nights. The step runs a task and the task's
// script runs the contractor, so what a step reaches is read through the
// task; the token is the step's to hand over, from its own env, its job's
// or its workflow's. The task passes on the one it is handed
// (registry-token in taskfile.yml).
func TestAStepThatRunsTheContractorHandsItTheTokenItFetchesAReleaseWith(t *testing.T) {
	light(t)
	tree := repository(t)
	type step struct {
		stepOf `yaml:",inline"`
		Name   string            `yaml:"name"`
		Env    map[string]string `yaml:"env"`
	}
	hands := func(envs ...map[string]string) bool {
		for _, env := range envs {
			if env["GH_TOKEN"] != "" || env["GITHUB_TOKEN"] != "" {
				return true
			}
		}
		return false
	}
	runs := 0
	for _, rel := range tree.Files(t) {
		if path.Dir(rel) != ".github/workflows" || !strings.HasSuffix(rel, ".yml") {
			continue
		}
		var wf struct {
			Env  map[string]string `yaml:"env"`
			Jobs map[string]struct {
				Env   map[string]string `yaml:"env"`
				Steps []step            `yaml:"steps"`
			} `yaml:"jobs"`
		}
		tree.YAMLInto(t, rel, &wf)
		for name, job := range wf.Jobs {
			for _, s := range job.Steps {
				commands, err := parsed.WorkflowCommands(path.Base(rel), s.command())
				if err != nil {
					t.Fatalf("a step of %s's job %s is not shell that can be read: %v", rel, name, err)
				}
				reached := commands
				for _, c := range commands {
					if task, ok := taskRun(c); ok {
						reached = append(reached, tree.TaskCommands(t, task)...)
					}
				}
				var verbs []string
				for _, c := range reached {
					if len(c.Words) < 2 || !strings.HasSuffix(c.Words[0], "toolshed/contractor") {
						continue
					}
					// Handed the release already fetched, and with no
					// network to fetch one, it asks the registry nothing.
					if slices.Contains(c.Words, "-release") {
						continue
					}
					if line := strings.Join(c.Words, " "); !sterilize.MatchString(line) {
						verbs = append(verbs, c.Words[1])
					}
				}
				if len(verbs) == 0 {
					continue
				}
				runs++
				if !hands(s.Env, job.Env, wf.Env) {
					t.Errorf("%s, job %s, step %q runs the contractor (%s) and hands it no GitHub token. The contractor fetches the release the site runs before anything it does but sterilize, and is refused at Render without a token. Give the step GH_TOKEN, the job's own token.",
						rel, name, s.Name, strings.Join(verbs, ", "))
				}
			}
		}
	}
	if runs == 0 {
		t.Error("found no step that runs the contractor, so this checked nothing: the reading has stopped matching")
	}
}
