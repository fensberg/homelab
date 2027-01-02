package repo

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"slices"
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
	extraHeavy(t, "runs Semgrep, OPA and Conftest over ten changes, three times each, seconds a time")
	// covers: shell:scripts/tasks/gate/weakening/judge.sh
	root := repository(t).CopyOf(t,
		"scripts/tasks/gate/weakening.sh",
		"scripts/tasks/gate/weakening/judge.sh",
		"scripts/tasks/gate/weakening/go-tests.yml",
		"policy/conftest/lib/lib.rego",
		"policy/conftest/rules/weakening/replaced.rego",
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
	const lock, wrapper = "x/.terraform.lock.hcl", ".github/workflows/fetch/action.yml"
	provider := func(version string) string {
		return "provider \"registry.opentofu.org/x/x\" {\n  version = \"" + version + "\"\n  hashes = [\"h1:" + version + "\"]\n}\n"
	}
	action := func(commit string) string {
		return "runs:\n  using: composite\n  steps:\n    - uses: x/fetch/part@" + commit + " # v1\n"
	}
	root.Write(t, lock, provider("1.0.0"))
	root.Write(t, wrapper, action("aaa"))
	root.Write(t, versions, "# what is pinned\nGO_VERSION=1.0.0\nTALOS_VERSION=v1.0.0\nKUBERNETES_VERSION=1.0.0\n")
	// Something says how to tell that chart x works, and nothing that the other does.
	root.Write(t, "scripts/tasks/mock-up/works/x.sh", "true\n")
	// The network is no chart to Flux: a converge applies the file it is in.
	agents := func(version string) string {
		return "apiVersion: apps/v1\nkind: DaemonSet\nmetadata:\n  name: cilium\nspec:\n  template:\n    spec:\n      containers:\n        - image: cilium:" + version + "\n"
	}
	root.Write(t, deliveries.NetworkPath, agents("1.0.0"))
	root.Write(t, "scripts/tasks/mock-up/works/cilium.sh", "true\n")
	// Talos is no chart either: Tuppr moves it, by the disk images' version.
	const images = deliveries.DiskImagesPath
	root.Write(t, images, "{\"sha256\": {\"v1.0.0\": \"a\"}}\n")
	root.Write(t, "scripts/tasks/mock-up/works/talos.sh", "true\n")
	// Kubernetes is its pin and nothing beside it.
	root.Write(t, "scripts/tasks/mock-up/works/kubernetes.sh", "true\n")
	root.Commit(t, "main")
	main := git("rev-parse", "HEAD")

	for _, c := range []struct {
		name, path, body string
		refused          string
		tried            string // what a mock-up is to try, by the same reading
		by               string // what is refused, as Renovate moves it
		beside           string // another file that moves with it
	}{
		{"chart", chart, at("2.0.0"), "", `["x"]`, "[]", ""},
		{"network", deliveries.NetworkPath, agents("2.0.0"), "", `["cilium"]`, "[]", ""},
		{"untried", untried, strings.ReplaceAll(at("2.0.0"), "name: x", "name: other"), "HelmRelease other moves to another version", "[]", `["` + untried + `"]`, ""},
		{"talos", versions, "GO_VERSION=1.0.0\nTALOS_VERSION=v2.0.0\nKUBERNETES_VERSION=1.0.0\n", "TALOS_VERSION moves to another version (v1.0.0 to v2.0.0)", "[]", `["TALOS_VERSION"]`, ""},
		{"tried-talos", versions, "GO_VERSION=1.0.0\nTALOS_VERSION=v2.0.0\nKUBERNETES_VERSION=1.0.0\n", "", `["talos"]`, "[]", images},
		{"tried-by-its-pin", versions, "GO_VERSION=1.0.0\nTALOS_VERSION=v1.0.0\nKUBERNETES_VERSION=2.0.0\n", "", `["kubernetes"]`, "[]", ""},
		{"unreadable", chart, "kind: [\n", chart + " after this change could not be read", "[]", "[]", ""},
		{"provider", lock, provider("2.0.0"), "The provider x/x moves to another version (1.0.0 to 2.0.0)", "[]", `["x/x"]`, ""},
		{"action", wrapper, action("bbb"), "The action x/fetch moves to another version (aaa to bbb)", "[]", `["` + wrapper + `"]`, ""},
		{"tool", versions, "GO_VERSION=2.0.0\nTALOS_VERSION=v1.0.0\nKUBERNETES_VERSION=1.0.0\n", "", "[]", "[]", ""},
	} {
		git("checkout", "-q", "-b", c.name, main)
		root.Write(t, c.path, c.body)
		if c.beside != "" {
			root.Write(t, c.beside, "{\"sha256\": {\"v2.0.0\": \"b\"}}\n")
		}
		root.Commit(t, c.name)
		judge := func(env ...string) ([]byte, []byte, error) {
			return root.Invoke(parsed.Run{Env: append([]string{
				"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GITHUB_ACTIONS=false",
				"BASE=" + main, "HEAD=" + git("rev-parse", "HEAD"), "RULES_FROM=" + main,
			}, env...), Bare: true}, "bash", "scripts/tasks/gate/weakening.sh")
		}
		for ask, want := range map[string]string{"updates": c.tried, "refused": c.by} {
			var answer bytes.Buffer
			said, errs, err := judge("ASK=" + ask)
			if cerr := json.Compact(&answer, said); err != nil || cerr != nil || answer.String() != want {
				t.Errorf("%s: asked for %s it said %s (%v), and was to say %s\n%s", c.name, ask, said, err, want, errs)
			}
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

// What the rule lets through is used by a check of the change that moves it,
// as the workflows have it and not as somebody remembers (#1449, #1466). A
// tool is one a pull request's job takes, and an action is one its steps use.
// Listed and not used, an update of it is green with nothing having tried it.
func TestWhatIsLetThroughIsUsedByAPullRequestsChecks(t *testing.T) {
	light(t)
	tree := repository(t)
	keyOf := map[string]string{}
	for _, s := range tree.DeliveriesLock(t) {
		keyOf[s.Name] = s.VersionKey
	}
	// The checks read what main signed by the change's own copy of it.
	tools, actions := map[string]bool{deliveries.TrustVersion: true}, map[string]bool{}
	var follow func(uses string)
	follow = func(uses string) {
		if m := pinnedAction.FindStringSubmatch(uses); m != nil {
			actions[m[1]] = true
		}
		dir, ours := strings.CutPrefix(uses, "$/")
		if !ours {
			return
		}
		var action struct {
			Runs struct {
				Steps []stepOf `yaml:"steps"`
			} `yaml:"runs"`
		}
		tree.YAMLInto(t, dir+"/action.yml", &action)
		for _, step := range action.Runs.Steps {
			follow(step.Uses)
		}
	}
	read := 0
	for _, rel := range tree.Files(t) {
		if path.Dir(rel) != ".github/workflows" || path.Ext(rel) != ".yml" {
			continue
		}
		var wf struct {
			On   map[string]any `yaml:"on"`
			Jobs map[string]struct {
				If    string   `yaml:"if"`
				Needs any      `yaml:"needs"`
				Steps []stepOf `yaml:"steps"`
			} `yaml:"jobs"`
		}
		tree.YAMLInto(t, rel, &wf)
		if _, asked := wf.On["pull_request"]; !asked {
			continue
		}
		// A job is not run for an update when it is main's alone, when it
		// waits for a chart to move, or when it needs a job that is skipped
		// and does not say to go on without it, as GitHub has it.
		var skipped func(id string) bool
		skipped = func(id string) bool {
			job := wf.Jobs[id]
			if strings.Contains(job.If, "github.event_name == 'push'") || strings.Contains(job.If, "needs.updates-to-try.") {
				return true
			}
			if strings.Contains(job.If, "always()") || strings.Contains(job.If, "cancelled()") {
				return false
			}
			needs, several := job.Needs.([]any)
			if !several && job.Needs != nil {
				needs = []any{job.Needs}
			}
			return slices.ContainsFunc(needs, func(need any) bool {
				name, _ := need.(string)
				return skipped(name)
			})
		}
		for id, job := range wf.Jobs {
			if skipped(id) {
				continue
			}
			read++
			for _, name := range jobTakes(t, strings.TrimPrefix(rel, ".github/workflows/"), id) {
				tools[keyOf[name]] = true
			}
			for _, step := range job.Steps {
				follow(step.Uses)
			}
		}
	}
	if read == 0 {
		t.Fatal("no job of a pull request was read")
	}

	const rule = "policy/conftest/rules/site_updates_are_run/site_updates_are_run.rego"
	listed := func(query string) []string {
		var names []string
		out, errs, err := tree.Invoke(parsed.Run{}, opaProgram, "eval", "--v1-compatible", "--format", "raw", "--data", rule, query)
		if jerr := json.Unmarshal(out, &names); err != nil || jerr != nil || len(names) == 0 {
			t.Fatalf("%s of %s could not be read: %v %v\n%s%s", query, rule, err, jerr, out, errs)
		}
		return names
	}
	const lists = "data.rules.site_updates_are_run."
	letThrough := listed(lists + "actions_checks_use")
	for _, name := range letThrough {
		if !actions[name] {
			t.Errorf("%s lets an update of the action %s through, and no check of a pull request uses it", rule, name)
		}
	}
	for name := range actions {
		if !slices.Contains(letThrough, name) {
			t.Errorf("%s refuses an update of the action %s, and a check of a pull request uses it: name it in actions_checks_use", rule, name)
		}
	}
	for _, name := range listed(lists + "tools") {
		if !tools[name] {
			t.Errorf("%s lets an update of %s through, and no check of a pull request uses it", rule, name)
		}
	}
	for _, name := range listed("object.keys(" + lists + "used_first_by)") {
		if tools[name] {
			t.Errorf("%s refuses an update of %s as one no check uses, and a check of a pull request uses it: move it to tools", rule, name)
		}
	}
}

// Each kind of file Renovate moves a version in, and where an update of it is
// tried or refused. A kind this does not name is one nobody asked that of.
func TestEveryKindRenovateMovesIsTriedOrRefused(t *testing.T) {
	light(t)
	const rule = "read by the rule that refuses an update nothing has used"
	answered := map[string]string{
		"custom.regex":          rule,
		"flux":                  rule,
		deliveries.ReadsActions: rule,
		"kubernetes":            rule,
		"terraform":             rule,
		"gomod":                 "compiled and run by the Go tests",
		"npm":                   "installed and run by the frontend tests",
		"pep621":                "installed by the checks that run the Python tools",
	}
	var config struct {
		Managers []string `json:"enabledManagers"`
	}
	repository(t).JSONInto(t, deliveries.UpdatesPath, &config)
	if len(config.Managers) == 0 {
		t.Fatalf("%s names no kind of file Renovate reads", deliveries.UpdatesPath)
	}
	for _, kind := range config.Managers {
		if answered[kind] == "" {
			t.Errorf("Renovate moves versions in %s files, and nothing says whether a check uses the new one or the update is refused", kind)
		}
	}
}
