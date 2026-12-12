package parsed

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func taskTree(t *testing.T, files map[string]string) *Tree {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Tree{root: root, fixture: true}
}

func firstWords(commands []Command) []string {
	var out []string
	for _, c := range commands {
		out = append(out, strings.Join(c.Words, " "))
	}
	return out
}

// A task is followed into what it calls, what it depends on, and the
// scripts those hand to bash or source - a script's sibling found from the
// script's own directory - and each is read once.
func TestTaskCommandsFollowsCallsDepsAndScripts(t *testing.T) {
	tree := taskTree(t, map[string]string{
		"taskfile.yml": `version: "3"
tasks:
  check:
    deps: [lint]
    cmds:
      - task: test
      - cmd: echo {{.SITE}}
  lint:
    cmds:
      - shellcheck x.sh
  test:
    cmds:
      - bash scripts/tasks/test/unit.sh
      - task lint
`,
		"scripts/tasks/test/unit.sh":    "source \"$(dirname \"$0\")/context.sh\"\ngo test ./...\n",
		"scripts/tasks/test/context.sh": "REPO=x\nbash scripts/tasks/test/unit.sh\n",
	})
	got := firstWords(tree.TaskCommands(t, "check"))
	want := []string{
		"shellcheck x.sh",
		"bash scripts/tasks/test/unit.sh",
		`source "$(dirname "$0")/context.sh"`,
		"", // REPO=x: an assignment, with no words
		"bash scripts/tasks/test/unit.sh",
		`dirname "$0"`,
		"go test ./...",
		"task lint",
		"echo {{.SITE}}",
	}
	if !slices.Equal(got, want) {
		t.Errorf("task check runs\n  %q\nwant\n  %q", got, want)
	}
}

func TestTasksListsEveryTask(t *testing.T) {
	tree := taskTree(t, map[string]string{"taskfile.yml": "tasks:\n  b: {}\n  a: {}\n"})
	if got := tree.Tasks(t); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("tasks are %q", got)
	}
}
