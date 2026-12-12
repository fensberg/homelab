package parsed

import (
	"path"
	"sort"
	"strings"
	"testing"
)

// The taskfile, read as what each task runs.
//
// A job's work is one `task <name>` (epoch 16, decision 18), so a guard that
// asks what CI runs asks what that task runs: its commands, the tasks it
// calls and depends on, and each script a command hands to bash or sources,
// all the way down. Reading the workflow's steps alone now finds a word,
// `task test:unit`, and nothing of what it does.

// Taskfile is the root taskfile, the one every task lives in.
const Taskfile = "taskfile.yml"

type taskfile struct {
	Tasks map[string]struct {
		Cmds []any `yaml:"cmds"`
		Deps []any `yaml:"deps"`
	} `yaml:"tasks"`
}

// Tasks is every task the taskfile defines, by name, sorted.
func (r *Tree) Tasks(t testing.TB) []string {
	t.Helper()
	var tf taskfile
	r.YAMLInto(t, Taskfile, &tf)
	names := make([]string, 0, len(tf.Tasks))
	for name := range tf.Tasks {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TaskCommands is every command `task <name>` runs, in the order written: a
// command of its own, a task it calls or depends on in turn, and a script
// one of those hands to bash or sources, in turn. A task the taskfile does
// not define fails the test: a guard asking about one is asking about
// nothing.
func (r *Tree) TaskCommands(t testing.TB, name string) []Command {
	t.Helper()
	var tf taskfile
	r.YAMLInto(t, Taskfile, &tf)
	seen := map[string]bool{}
	var out []Command
	var task func(name string)
	var script func(rel string)
	follow := func(source string, commands []Command) {
		for _, c := range commands {
			out = append(out, c)
			if rel, ok := r.scriptRun(source, c); ok {
				script(rel)
			}
			if len(c.Words) >= 2 && c.Words[0] == "task" {
				for _, w := range c.Words[1:] {
					if !strings.HasPrefix(w, "-") && !strings.Contains(w, "=") {
						task(w)
						break
					}
				}
			}
		}
	}
	script = func(rel string) {
		if seen["script "+rel] {
			return
		}
		seen["script "+rel] = true
		follow(rel, Commands(r.Shell(t, rel)))
	}
	task = func(name string) {
		def, ok := tf.Tasks[name]
		if !ok {
			t.Fatalf("%s defines no task %q", Taskfile, name)
		}
		if seen["task "+name] {
			return
		}
		seen["task "+name] = true
		for _, dep := range def.Deps {
			switch d := dep.(type) {
			case string:
				task(d)
			case map[string]any:
				if called, ok := d["task"].(string); ok {
					task(called)
				}
			}
		}
		for _, entry := range def.Cmds {
			switch e := entry.(type) {
			case string:
				follow(Taskfile, r.taskShell(t, e))
			case map[string]any:
				if called, ok := e["task"].(string); ok {
					task(called)
				}
				if cmd, ok := e["cmd"].(string); ok {
					follow(Taskfile, r.taskShell(t, cmd))
				}
			}
		}
	}
	task(name)
	return out
}

func (r *Tree) taskShell(t testing.TB, cmd string) []Command {
	t.Helper()
	commands, err := TemplateCommands(Taskfile, cmd)
	if err != nil {
		t.Fatalf("%s holds a command that is not shell that can be read: %v", Taskfile, err)
	}
	return commands
}

// scriptRun is the script of the tree a command runs, when it runs one:
// `bash x.sh`, `source x.sh`, `. x.sh`, or the script's own path. A path
// written from the running script's directory - "$(dirname "$0")/x.sh" - is
// read from the directory of the script it is in.
func (r *Tree) scriptRun(source string, c Command) (string, bool) {
	if len(c.Words) == 0 {
		return "", false
	}
	target := c.Words[0]
	switch target {
	case "bash", "sh", "source", ".":
		if len(c.Words) < 2 {
			return "", false
		}
		target = c.Words[1]
	}
	if len(target) >= 2 && strings.HasPrefix(target, `"`) && strings.HasSuffix(target, `"`) {
		target = target[1 : len(target)-1]
	}
	for _, here := range []string{`$(dirname "$0")/`, `$(dirname "${BASH_SOURCE[0]}")/`} {
		if rest, ok := strings.CutPrefix(target, here); ok {
			target = path.Join(path.Dir(source), rest)
		}
	}
	target = strings.TrimPrefix(target, "./")
	if !strings.HasSuffix(target, ".sh") || strings.ContainsAny(target, "$`") || !r.Exists(target) {
		return "", false
	}
	return target, true
}
