package repo

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// An update to what a site runs is refused until something runs it (#1409),
// by the whole gate: git, the parsers and the rule, as a person runs it at a
// terminal. The rule's own tests hold what it refuses; this holds that it is
// asked, and is handed the versions as the files have them.
func TestAnUpdateNothingHasRunIsRefused(t *testing.T) {
	heavy(t, "runs Semgrep, OPA and Conftest over five changes, twice each, seconds a time")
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
	const chart, untried, versions = "modules/infrastructure/x.yaml", "modules/infrastructure/other.yaml", "scripts/versions.env"
	at := func(version string) string {
		return "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: x\n---\n" +
			"apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata:\n  name: x\n" +
			"spec:\n  chart:\n    spec:\n      version: " + version + "\n"
	}
	root.Write(t, chart, at("1.0.0"))
	root.Write(t, untried, strings.ReplaceAll(at("1.0.0"), "name: x", "name: other"))
	root.Write(t, versions, "# what is pinned\nGO_VERSION=1.0.0\nTALOS_VERSION=v1.0.0\n")
	// Something says how to tell that chart x works, and nothing that the other does.
	root.Write(t, "scripts/tasks/mock-up/works/x.sh", "true\n")
	root.Commit(t, "main")
	main := git("rev-parse", "HEAD")

	for _, c := range []struct {
		name, path, body string
		refused          string
		tried            string // what a mock-up is to try, by the same reading
	}{
		{"chart", chart, at("2.0.0"), "", `["x"]`},
		{"untried", untried, strings.ReplaceAll(at("2.0.0"), "name: x", "name: other"), "HelmRelease other moves to another version", "[]"},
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
			t.Errorf("%s: an update that a check runs was refused: %v\n%s", c.name, err, out)
		}
		if c.refused != "" && (err == nil || !strings.Contains(out, c.refused)) {
			t.Errorf("%s: an update nothing has run was let through, or refused without saying %q: %v\n%s", c.name, c.refused, err, out)
		}
	}
}

// What the rule lets through as a tool is a version a change's own checks run
// on, so it is one they can be given: a file or a package the lock orders,
// which is installed over what the image holds. One the lock only notes as
// ordered elsewhere is run as main last had it, and an update of it passes
// with nothing having run it, as Go's and Node's did (#1444).
func TestAToolLetThroughIsOneTheChecksCanBeGiven(t *testing.T) {
	light(t)
	const rule = "policy/conftest/rules/site_updates_are_run/site_updates_are_run.rego"
	out, errs, err := repository(t).Invoke(parsed.Run{}, opaProgram, "eval", "--v1-compatible", "--format", "raw", "--data", rule, "data.rules.site_updates_are_run.tools")
	var tools []string
	if jerr := json.Unmarshal(out, &tools); err != nil || jerr != nil || len(tools) == 0 {
		t.Fatalf("what the rule lets through could not be read: %v %v\n%s%s", err, jerr, out, errs)
	}
	given := map[string]bool{}
	for _, s := range repository(t).DeliveriesLock(t) {
		given[s.VersionKey] = given[s.VersionKey] || len(s.Lines) > 0
	}
	// Sigstore's list of authorities is a file of this repository, which the
	// order writes. A change to a version is planned, and the plan takes the
	// record and the release it reads only as main signed them, by the list
	// in the change's own checkout.
	if repository(t).Exists(deliveries.TrustFile) {
		given[deliveries.TrustVersion] = true
	}
	for _, tool := range tools {
		if !given[tool] {
			t.Errorf("%s lets an update of %s through as a tool the checks run on, and %s orders nothing at it: they run the one before", rule, tool, deliveries.Path)
		}
	}
}
