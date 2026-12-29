package repo

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// An update to what a site runs is refused until something runs it (#1409),
// by the whole gate: git, the parsers and the rule, as a person runs it at a
// terminal. The rule's own tests hold what it refuses; this holds that it is
// asked, and is handed the versions as the files have them.
func TestAnUpdateNothingHasRunIsRefused(t *testing.T) {
	heavy(t, "runs Semgrep, OPA and Conftest over four changes, twice each, seconds a time")
	// covers: shell:scripts/tasks/gate/weakening/judge.sh
	root := repository(t).CopyOf(t,
		"scripts/tasks/gate/weakening.sh",
		"scripts/tasks/gate/weakening/judge.sh",
		"scripts/tasks/gate/weakening/go-tests.yml",
		"policy/conftest/lib/lib.rego",
		"policy/conftest/rules/weakening/weakening.rego",
		"policy/conftest/rules/site_updates_are_run/site_updates_are_run.rego",
	)
	git := func(args ...string) string {
		t.Helper()
		out, errs, err := root.Invoke(parsed.Run{}, "git", args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, errs)
		}
		return strings.TrimSpace(string(out))
	}
	// A chart as this repository writes one: behind the namespace it goes
	// in, so the first object of the file is not the one that moves.
	const chart, versions = "modules/infrastructure/x.yaml", "scripts/versions.env"
	at := func(version string) string {
		return "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: x\n---\n" +
			"apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata:\n  name: x\n" +
			"spec:\n  chart:\n    spec:\n      version: " + version + "\n"
	}
	root.Write(t, chart, at("1.0.0"))
	root.Write(t, versions, "# what is pinned\nGO_VERSION=1.0.0\nTALOS_VERSION=v1.0.0\n")
	// Something says how to tell that chart x works.
	root.Write(t, "scripts/tasks/mock-up/works/x.sh", "true\n")
	root.Commit(t, "main")
	main := git("rev-parse", "HEAD")

	for _, c := range []struct {
		name, path, body string
		refused          string
		tried            string // what a mock-up is to try, by the same reading
	}{
		{"chart", chart, at("2.0.0"), "HelmRelease x moves to another version", `["x"]`},
		{"talos", versions, "GO_VERSION=1.0.0\nTALOS_VERSION=v2.0.0\n", "TALOS_VERSION moves to another version (v1.0.0 to v2.0.0)", "[]"},
		{"unreadable", chart, "kind: [\n", chart + " after this change could not be read", "[]"},
		{"tool", versions, "GO_VERSION=2.0.0\nTALOS_VERSION=v1.0.0\n", "", "[]"},
	} {
		git("checkout", "-q", "-b", c.name, main)
		root.Write(t, c.path, c.body)
		root.Commit(t, c.name)
		judge := func(env ...string) ([]byte, []byte, error) {
			return root.Invoke(parsed.Run{Env: append([]string{
				"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GITHUB_ACTIONS=false",
				"BASE=" + main, "HEAD=" + git("rev-parse", "HEAD"), "RULES_FROM=" + main,
			}, env...), Bare: true}, "bash", "scripts/tasks/gate/weakening.sh")
		}
		var toTry bytes.Buffer
		said, errs, err := judge("ASK=updates")
		if cerr := json.Compact(&toTry, said); err != nil || cerr != nil || toTry.String() != c.tried {
			t.Errorf("%s: a mock-up is to try %s (%v), and was to try %s\n%s", c.name, said, err, c.tried, errs)
		}
		stdout, stderr, err := judge()
		out := string(stdout) + string(stderr)
		if c.refused == "" && err != nil {
			t.Errorf("%s: a tool's update was refused: %v\n%s", c.name, err, out)
		}
		if c.refused != "" && (err == nil || !strings.Contains(out, c.refused)) {
			t.Errorf("%s: an update nothing has run was let through, or refused without saying %q: %v\n%s", c.name, c.refused, err, out)
		}
	}
}
