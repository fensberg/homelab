package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"homelab/details/asbuilt"
	"homelab/details/deliveries"
)

const drawnValidation = `[{"jobs":{
"shell":{"name":"lint / shell","steps":[{"uses":"$/shared/mobilize"},{"uses":"$/shared/offline","with":{"run":"task lint:shell","tools":"shellcheck"}}]},
"policy":{"name":"test / policy (${{ matrix.i }} of ${{ matrix.n }})","steps":[{"uses":"$/shared/offline","with":{"run":"task test:policy","tools":"opentofu conftest opa","env":"SHARD"}}]},
"mutation":{"name":"test / mutation (${{ matrix.i }} of ${{ matrix.n }})","steps":[{"uses":"$/shared/offline","with":{"run":"task test:mutation","tools":"opentofu conftest opa","env":"SINCE SHARD"}}]},
"frontend":{"name":"test / frontend","steps":[{"uses":"$/shared/offline","with":{"run":"task test:frontend","tools":"pnpm"}}]},
"asks":{"name":"asks for more","steps":[{"uses":"$/shared/offline","with":{"run":"task lint:more","tools":"opa","env":"SOMETHING"}}]},
"gate":{"name":"all of it","steps":[{"uses":"$/shared/main-gate","with":{"run":"task gate:all-passed"}}]}
}}]`

const orderedLock = "# [fetch: shellcheck SHELLCHECK_VERSION=1]\n# [end]\n# [fetch: opentofu HAMMER_VERSION=1]\n# [end]\n" +
	"# [fetch: conftest CONFTEST_VERSION=1]\n# [end]\n# [fetch: opa OPA_VERSION=1]\n# [end]\n# [fetch: helm HELM_VERSION=1]\n# [end]\n"

// jobsThat is a run's jobs, from name and conclusion in turn.
func jobsThat(pairs ...string) workflowJobs {
	var run workflowJobs
	for i := 0; i < len(pairs); i += 2 {
		run.Jobs = append(run.Jobs, workflowJob{Name: pairs[i], Conclusion: pairs[i+1]})
	}
	return run
}

// trialsThat is the jobs of trials, from name and what each said in turn. One
// that said nothing broke.
func trialsThat(pairs ...string) workflowJobs {
	run := jobsThat(pairs...)
	for i, j := range run.Jobs {
		if j.Conclusion == "" {
			run.Jobs[i].Conclusion = "failure"
			continue
		}
		run.Jobs[i].Conclusion, run.Jobs[i].Said = "success", []string{j.Conclusion}
	}
	return run
}

// Each update is tried against a failed check only when the check takes the
// tool it moves, and what cannot be tried is named.
func TestOnlyAMovedToolTheFailedCheckTakesIsTried(t *testing.T) {
	lanes, gates, err := lanesOf(json.RawMessage(drawnValidation))
	if err != nil {
		t.Fatal(err)
	}
	handed := []string{"SHARD", "SINCE"}
	all := []string{"SHELLCHECK_VERSION", "HAMMER_VERSION", "OPA_VERSION", "HELM_VERSION", "a/root"}
	for name, c := range map[string]struct {
		run     workflowJobs
		updates []string
		want    []string
		says    string
	}{
		"one suspect is tried beside main": {jobsThat("lint / shell", "failure", "all of it", "failure"), all,
			[]string{"SHELLCHECK_VERSION lint:shell ", "none lint:shell "}, ""},
		"many are too, and the shard is kept": {jobsThat("test / policy (2 of 3)", "failure", "lint / shell", "success"), all,
			[]string{"HAMMER_VERSION test:policy 2/3", "OPA_VERSION test:policy 2/3", "a/root test:policy 2/3", "none test:policy 2/3"}, ""},
		"mutation waits for what else failed": {jobsThat("test / mutation (1 of 9)", "failure", "lint / shell", "failure"), all,
			[]string{"SHELLCHECK_VERSION lint:shell ", "none lint:shell "}, "test / mutation (1 of 9): not tried"},
		"mutation alone is tried": {jobsThat("test / mutation (1 of 9)", "failure"), []string{"OPA_VERSION"},
			[]string{"OPA_VERSION test:mutation 1/9", "none test:mutation 1/9"}, ""},
		"a check that ran out of time failed":  {jobsThat("lint / shell", "timed_out"), all, []string{"SHELLCHECK_VERSION lint:shell ", "none lint:shell "}, ""},
		"no moved tool in it":                  {jobsThat("lint / shell", "failure"), []string{"HELM_VERSION"}, nil, "takes none of the tools that moved"},
		"a Go module is in any of them":        {jobsThat("lint / shell", "failure"), []string{"HELM_VERSION", "a/module"}, []string{"a/module lint:shell ", "none lint:shell "}, ""},
		"the Node packages, where pnpm is":     {jobsThat("test / frontend", "failure"), append([]string{"npm"}, all...), []string{"npm test:frontend ", "none test:frontend "}, ""},
		"a job that is no offline check":       {jobsThat("Plan", "failure"), all, nil, "Plan: not a check that runs with no network"},
		"a check that asks for something else": {jobsThat("asks for more", "failure"), all, nil, "asks for SOMETHING"},
	} {
		t.Run(name, func(t *testing.T) {
			trials, notes := trialsFor(c.run, lanes, gates, c.updates, handed, orderedLock, func(dir string) bool { return dir == "a/module" })
			var got []string
			for _, tr := range trials {
				got = append(got, tr.Update+" "+tr.Check+" "+tr.Shard)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("tries %q, want %q", got, c.want)
			}
			if said := strings.Join(notes, "\n"); !strings.Contains(said, c.says) || strings.Contains(said, "all of it") {
				t.Errorf("says %q, want %q and nothing of the gate", said, c.says)
			}
		})
	}
	if _, _, err := lanesOf(json.RawMessage(`[{"jobs":{}}]`)); err == nil {
		t.Error("a workflow with no offline check was read as one with nothing to try")
	}
}

// An update is set aside when a check refuses it and takes another, or takes
// main without it. A trial that broke decides nothing.
func TestAnUpdateIsSetAsideOnlyWhenItAloneIsRefused(t *testing.T) {
	trialOf := func(update string) trial {
		return trial{Name: "try " + update, Update: update, Check: "test:policy", Shard: "1/2"}
	}
	for name, c := range map[string]struct {
		tried   []string
		ended   []string
		refused []string
		settled bool
		says    string
	}{
		"one of three":         {[]string{"A", "B", "C"}, []string{"passed", "refused", "passed"}, []string{"B"}, false, "refuses B"},
		"two of three":         {[]string{"A", "B", "C"}, []string{"refused", "refused", "passed"}, []string{"A", "B"}, false, "refuses A"},
		"one, and main passes": {[]string{"A", "none"}, []string{"refused", "passed"}, []string{"A"}, false, "refuses A"},
		"one, and main fails":  {[]string{"A", "none"}, []string{"refused", "refused"}, nil, false, "whichever update"},
		"main alone fails":     {[]string{"A", "none"}, []string{"passed", "refused"}, nil, false, "fails on main"},
		"every one fails":      {[]string{"A", "B", "C"}, []string{"refused", "refused", "refused"}, nil, false, "whichever update"},
		"every one but main":   {[]string{"A", "B", "C", "none"}, []string{"refused", "refused", "refused", "passed"}, []string{"A", "B", "C"}, false, "refuses C"},
		"every one passes":     {[]string{"A", "B", "C"}, []string{"passed", "passed", "passed"}, nil, true, "passes with each"},
		"one broke":            {[]string{"A", "B", "C"}, []string{"refused", "", "passed"}, nil, false, "did not say what it found"},
		"main's broke":         {[]string{"A", "none"}, []string{"refused", ""}, nil, false, "did not say what it found"},
		"nothing was tried":    {nil, nil, nil, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var tried []trial
			var pairs []string
			for i, u := range c.tried {
				tried = append(tried, trialOf(u))
				pairs = append(pairs, "try "+u, c.ended[i])
			}
			v := judge(tried, trialsThat(pairs...))
			if !reflect.DeepEqual(v.Refused, c.refused) || v.Settled != c.settled || !strings.Contains(strings.Join(v.Notes, "\n"), c.says) {
				t.Errorf("refused %q, settled %v, said %q; want %q, %v, %q", v.Refused, v.Settled, v.Notes, c.refused, c.settled, c.says)
			}
		})
	}
}

// Ten updates of which seven are refused end in seven pull requests of their
// own after one look, and the other three stay together. All ten refused are
// ten of their own.
func TestTenUpdatesOfWhichSevenAreRefusedArePartedInOneLook(t *testing.T) {
	lanes, gates, err := lanesOf(json.RawMessage(drawnValidation))
	if err != nil {
		t.Fatal(err)
	}
	var updates []string
	known := map[string]deliveries.Rule{}
	for _, letter := range strings.Split("abcdefghij", "") {
		updates = append(updates, "modules/"+letter)
		known["modules/"+letter] = deliveries.Rule{Files: []string{"modules/" + letter + "/**"}}
	}
	run := jobsThat("lint / shell", "failure", "test / policy (1 of 3)", "failure", "all of it", "failure")
	trials, _ := trialsFor(run, lanes, gates, updates, []string{"SHARD"}, orderedLock, func(string) bool { return true })
	for _, refused := range []int{7, 10} {
		var said []string
		for _, tr := range trials {
			// The first four fail one check and the rest the other.
			i, answer := slices.Index(updates, tr.Update), trialPassed
			if i >= 0 && i < refused && (i < 4) == (tr.Check == "lint:shell") {
				answer = trialRefused
			}
			said = append(said, tr.Name, answer)
		}
		rules, err := rulesFor(judge(trials, trialsThat(said...)), nil, known)
		if err != nil {
			t.Fatal(err)
		}
		own := map[string]bool{}
		for _, r := range rules {
			own[r.Force["groupSlug"]] = true
		}
		if len(rules) != refused || len(own) != refused {
			t.Errorf("%d of ten are refused, and %d get a pull request of their own: %v", refused, len(own), own)
		}
	}
}

// What a trial found is what it said, once, in a job that passed.
func TestATrialThatBrokeOrSaidNothingFoundNothing(t *testing.T) {
	for name, c := range map[string]struct {
		job  workflowJob
		want string
	}{
		"said so":               {workflowJob{Conclusion: "success", Said: []string{trialRefused}}, trialRefused},
		"said so and broke":     {workflowJob{Conclusion: "failure", Said: []string{trialRefused}}, ""},
		"said nothing":          {workflowJob{Conclusion: "success"}, ""},
		"said both":             {workflowJob{Conclusion: "success", Said: []string{trialPassed, trialRefused}}, ""},
		"stopped by its runner": {workflowJob{Conclusion: "timed_out"}, ""},
	} {
		if got := c.job.found(); got != c.want {
			t.Errorf("%s: found %q, want %q", name, got, c.want)
		}
	}
}

// An update stays set aside while its pull request is open and no longer, by
// a rule that wins over the settings and leaves major versions alone.
func TestAnOpenPullRequestKeepsItsUpdateSetAside(t *testing.T) {
	known := movable("# renovate: datasource=github-releases depName=a-maker/a-tool extractVersion=^v(?<version>.+)$\n# why\nHAMMER_VERSION=1\nPLAIN=2\n",
		"provider \"registry.opentofu.org/a-maker/a-tool\" {\n  version = \"1\"\n}\n",
		[]string{"a/root/" + asbuilt.ProviderLock, "a/module/go.sum", ".github/a-picture/Dockerfile", deliveries.NodeLockPath})
	in := func(files ...string) deliveries.Rule { return deliveries.Rule{Files: files} }
	if want := map[string]deliveries.Rule{
		"HAMMER_VERSION": {Files: []string{versionsPath}, Names: []string{"a-maker/a-tool"}},
		"a-maker/a-tool": {Managers: []string{"terraform"}, Packages: []string{"a-maker/a-tool"}},
		"a/root":         in("a/root/**"), "a/root/" + asbuilt.ProviderLock: in("a/root/" + asbuilt.ProviderLock),
		"a/module": in("a/module/**"), "a/module/go.sum": in("a/module/go.sum"),
		".github/a-picture": in(".github/a-picture/**"), ".github/a-picture/Dockerfile": in(".github/a-picture/Dockerfile"),
		"npm": in(deliveries.NodePath, deliveries.NodeWorkspacePath),
	}; !reflect.DeepEqual(known, want) {
		t.Fatalf("movable is %v, want %v", known, want)
	}
	slugs := func(rules []packageRule) (out []string) {
		for _, r := range rules {
			if !reflect.DeepEqual(r.MatchUpdateTypes, []string{"minor", "patch", "digest"}) {
				t.Errorf("a rule moves %v, and only routine updates share a pull request", r.MatchUpdateTypes)
			}
			out = append(out, r.Force["groupSlug"]+" "+strings.Join(slices.Concat(r.Managers, r.Files, r.Names, r.Packages), " ")+" "+r.Force["rebaseWhen"])
		}
		return out
	}
	tofu := "parked-hammer-version scripts/versions.env a-maker/a-tool conflicted"
	for name, c := range map[string]struct {
		v      verdict
		parked []string
		want   []string
	}{
		"nothing":                     {verdict{}, nil, nil},
		"refused now":                 {verdict{Refused: []string{"HAMMER_VERSION"}}, nil, []string{tofu}},
		"open since before":           {verdict{}, []string{"renovate/parked-hammer-version"}, []string{tofu}},
		"both":                        {verdict{Refused: []string{"HAMMER_VERSION"}}, []string{"renovate/parked-hammer-version"}, []string{tofu}},
		"a directory":                 {verdict{Refused: []string{"a/root"}}, nil, []string{"parked-a-root a/root/** conflicted"}},
		"a Go module":                 {verdict{Refused: []string{"a/module"}}, nil, []string{"parked-a-module a/module/** conflicted"}},
		"an image":                    {verdict{Refused: []string{".github/a-picture"}}, nil, []string{"parked-github-a-picture .github/a-picture/** conflicted"}},
		"a file":                      {verdict{Refused: []string{"a/module/go.sum"}}, nil, []string{"parked-a-module-go-sum a/module/go.sum conflicted"}},
		"a provider and not a tool":   {verdict{Refused: []string{"a-maker/a-tool"}}, nil, []string{"parked-a-maker-a-tool terraform a-maker/a-tool conflicted"}},
		"a provider open since":       {verdict{}, []string{"renovate/parked-a-maker-a-tool"}, []string{"parked-a-maker-a-tool terraform a-maker/a-tool conflicted"}},
		"the Node packages":           {verdict{Refused: []string{"npm"}}, nil, []string{"parked-npm package.json pnpm-workspace.yaml conflicted"}},
		"settled, with one set aside": {verdict{Settled: true}, []string{"renovate/parked-hammer-version"}, []string{" ** behind-base-branch", tofu}},
	} {
		t.Run(name, func(t *testing.T) {
			rules, err := rulesFor(c.v, c.parked, known)
			if err != nil {
				t.Fatal(err)
			}
			if got := slugs(rules); !reflect.DeepEqual(got, c.want) {
				t.Errorf("rules are %q, want %q", got, c.want)
			}
		})
	}
	if _, err := rulesFor(verdict{}, []string{"renovate/parked-who-knows"}, known); err == nil {
		t.Error("a pull request that names no update was passed over")
	}
	if _, err := rulesFor(verdict{Refused: []string{"GONE_VERSION"}}, nil, known); err == nil {
		t.Error("an update Renovate does not propose was set aside")
	}
}

// What nothing here has run is set aside with no trial, once, though a trial
// refused it too. One that main has moved past since the shared pull request
// was built is said and left, or every run would fail on it before Renovate
// could build that one again.
func TestAnUpdateNothingHasRunIsSetAsideWithNoTrial(t *testing.T) {
	known := map[string]deliveries.Rule{"A": {}, "B": {}}
	v := verdict{Refused: []string{"A"}}
	v.takesOut([]string{"A", "B", "GONE"}, known)
	if !reflect.DeepEqual(v.Refused, []string{"A", "B"}) {
		t.Errorf("set aside %q, want A and B once each", v.Refused)
	}
	if said := strings.Join(v.Notes, "\n"); !strings.Contains(said, "B: nothing here has run it") || !strings.Contains(said, "GONE: nothing here has run it, and it is not set aside") {
		t.Errorf("said %q, want what became of each", said)
	}
}

// Every kind the rule names is one that is known here, over this repository's
// own pins, locks and files: one it named another way would stay where it is.
func TestWhatTheRuleNamesIsWhatCanBeSetAside(t *testing.T) {
	dir := t.TempDir()
	none, jobs := filepath.Join(dir, "none"), filepath.Join(dir, "jobs")
	for file, body := range map[string]string{none: "[]", jobs: "{}"} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const action, lock = ".github/workflows/download-artifact/action.yml", "management/cluster/" + asbuilt.ProviderLock
	body, err := setAside(none, jobs, []string{"TAILSCALE_VERSION", "tailscale/tailscale", action}, nil, []string{action, lock})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"parked-tailscale-version"`, `"parked-tailscale-tailscale"`, `"groupName":"tailscale/tailscale provider"`, `"matchPackageNames":["tailscale/tailscale"]`, `"matchFileNames":["` + action + `"]`} {
		if !strings.Contains(body, want) {
			t.Errorf("the rules do not hold %s:\n%s", want, body)
		}
	}
	if _, err := setAside(none, jobs, nil, nil, []string{"gone/" + asbuilt.ProviderLock}); err == nil {
		t.Error("a lock that could not be read was taken as holding no provider")
	}
}

// The two verbs as they are run, over this repository's own workflow, lock and
// pins: a failure of today's shell check is tried with the tool it takes, and
// once that trial fails and main's does not, the tool is set aside.
func TestAFailedCheckEndsInARuleForTheToolThatBrokeIt(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	asJSON := func(v any) string {
		t.Helper()
		body, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	failed := write("failed", asJSON(jobsThat("lint / shell", "failure")))
	listed, err := listTrials(failed, []string{"SHELLCHECK_VERSION", "HAMMER_VERSION"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var trials []trial
	if err := json.Unmarshal([]byte(listed), &trials); err != nil || len(trials) != 2 || trials[0].Update != "SHELLCHECK_VERSION" || trials[0].Check != "lint:shell" {
		t.Fatalf("listed %s (%v), want ShellCheck and main tried against lint:shell", listed, err)
	}
	ended := write("ended", asJSON(trialsThat(trials[0].Name, trialRefused, trials[1].Name, trialPassed)))
	rules, err := setAside(write("trials", listed), ended, nil, nil, nil)
	if err != nil || !strings.Contains(rules, "parked-shellcheck-version") || !strings.Contains(rules, "koalaman/shellcheck") {
		t.Errorf("rules are %s (%v), want ShellCheck set aside", rules, err)
	}
	if listed, err := listTrials(failed, []string{"tests/go"}, nil); err != nil || !strings.Contains(listed, `"update":"tests/go"`) {
		t.Errorf("listed %s (%v), want the Go module tried, which any check may take", listed, err)
	}
	gone := filepath.Join(dir, "gone")
	for _, c := range []struct {
		run  func([]string) int
		args []string
		want int
	}{
		{trialsVerb, []string{"-jobs", failed, "-updates", "SHELLCHECK_VERSION"}, 0},
		{trialsVerb, []string{"-jobs", gone, "-updates", "SHELLCHECK_VERSION"}, 1},
		{trialsVerb, []string{"-unknown"}, 2},
		{setAsideVerb, []string{"-trials", filepath.Join(dir, "trials"), "-jobs", ended}, 0},
		{setAsideVerb, []string{"-trials", gone, "-jobs", ended}, 1},
		{setAsideVerb, []string{"-unknown"}, 2},
	} {
		if got := c.run(c.args); got != c.want {
			t.Errorf("%v exits %d, want %d", c.args, got, c.want)
		}
	}
	if _, err := listTrials(failed, nil, nil); err == nil {
		t.Error("a shared pull request that moves nothing was read as one with nothing wrong")
	}
	if _, err := setAside(gone, ended, nil, nil, nil); err == nil {
		t.Error("trials that could not be read were taken as none")
	}
}
