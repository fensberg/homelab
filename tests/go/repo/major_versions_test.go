package repo

import (
	"os"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// A lock that takes a major version nobody named is refused by the whole gate:
// git, the parsers and the rule, as a job runs it. The rule's own tests hold
// what it refuses; this holds that it is asked, and that a lock of each kind is
// read as its tool writes it (#1439).
func TestAMajorVersionOnlyALockNamesIsRefused(t *testing.T) {
	heavy(t, "runs OPA and Conftest over three changes, a second or two each")
	// covers: shell:scripts/tasks/gate/weakening/judge.sh
	root := repository(t).CopyOf(t,
		"scripts/tasks/gate/weakening/judge.sh",
		"scripts/tasks/gate/weakening/go-tests.yml",
		"policy/conftest/lib/lib.rego",
		"policy/conftest/rules/majors_are_named/majors_are_named.rego",
	)
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	uv := func(nested string) string {
		return `version = 1

[[package]]
name = "ours"
version = "0"
source = { virtual = "." }

[package.metadata.requires-dev]
tool = [{ name = "tool", specifier = "==1.0" }]

[[package]]
name = "tool"
version = "1.0"
source = { registry = "https://pypi.example" }
dependencies = [
    { name = "nested" },
]

[[package]]
name = "nested"
version = "` + nested + `"
source = { registry = "https://pypi.example" }
`
	}
	pnpm := func(nested string) string {
		return `lockfileVersion: '9.0'
importers:
  .:
    devDependencies:
      tool:
        specifier: 1.0.0
        version: 1.0.0
packages:
  nested@` + nested + `:
    resolution: {integrity: sha512-a}
  tool@1.0.0:
    resolution: {integrity: sha512-b}
snapshots:
  nested@` + nested + `: {}
  tool@1.0.0:
    dependencies:
      nested: ` + nested + `
`
	}
	const python, node = "x/uv.lock", deliveries.NodeLockPath
	root.Write(t, python, uv("2.9.0.post0"))
	root.Write(t, node, pnpm("1.4.0"))
	root.Commit(t, "main")
	main := git("rev-parse", "HEAD")

	for _, c := range []struct{ name, file, body, says string }{
		{"python", python, uv("4.0.0"), "nested goes from 2 to 4 in " + python},
		{"node", node, pnpm("2.0.0"), "nested goes from 1 to 2 in " + node},
		{"minor", python, uv("2.10.0"), ""},
	} {
		git("checkout", "-q", "-b", c.name, main)
		root.Write(t, c.file, c.body)
		root.Commit(t, "all locks refreshed")
		out, errs, err := root.Invoke(parsed.Run{Env: []string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(),
			"BASE=" + main, "HEAD=" + git("rev-parse", "HEAD"), "RULES_FROM=" + main,
		}, Bare: true}, "bash", "scripts/tasks/gate/weakening/judge.sh")
		said := string(out) + string(errs)
		if (err != nil) != (c.says != "") || !strings.Contains(said, c.says) {
			t.Errorf("%s: want it refused with %q, and it ended with %v:\n%s", c.name, c.says, err, said)
		}
	}
}
