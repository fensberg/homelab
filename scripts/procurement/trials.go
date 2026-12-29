// Which update made the shared pull request red (#1098).
//
// Renovate keeps every routine update in one pull request, and one update our
// checks refuse turns all of it red. Two verbs find it and part it from the
// rest. trials reads which checks failed and says what to try: each update
// whose tool the check takes, alone, against that check. set-aside reads how
// those trials ended and writes the rules that give a refused update a pull
// request of its own.
//
// An update that nothing here has run needs no trial: the rule that refuses it
// says which it is (policy/conftest/rules/site_updates_are_run, asked by
// scripts/tasks/update/trials.sh), and it is set aside the same way (#1446).
//
// Nothing remembers which updates are set aside but the pull requests
// themselves: one that is open keeps its update out of the shared one, and
// once it merges the update's tool is back with the rest.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"homelab/details/asbuilt"
	"homelab/details/deliveries"
	"homelab/details/drafter"
)

const (
	validationPath = ".github/workflows/pr-validation.yml"

	// parkedPrefix starts the branch of every update that was set aside.
	parkedPrefix = "renovate/parked-"

	// mainAlone is the trial of a check with no update in it.
	mainAlone = "none"

	// nodePackages is the update of the Node packages: they are at the top of
	// the repository, so no directory of theirs names them.
	nodePackages = "npm"

	// mutationTask fails whenever a test does, on top of what it proves
	// itself, and is most of what a run costs.
	mutationTask = "test:mutation"
)

// workflowJobs is what GitHub says of a run's jobs.
type workflowJobs struct {
	Jobs []workflowJob `json:"jobs"`
}

type workflowJob struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	// Said is what a trial said its check made of the update
	// (scripts/tasks/update/try.sh), which set-aside.sh adds.
	Said []string `json:"said,omitempty"`
}

// What a trial says.
const (
	trialPassed  = "passed"
	trialRefused = "refused"
)

// found is what a trial's job found, or nothing when it cannot be told: it
// failed, which is the trial that broke and not the update that was refused,
// or it did not say one thing.
func (j workflowJob) found() string {
	if j.Conclusion != "success" || len(j.Said) != 1 {
		return ""
	}
	return j.Said[0]
}

// lane is one check a pull request runs with no network, as the workflow
// declares it.
type lane struct {
	Task  string
	Tools []string
	Env   []string
	name  *regexp.Regexp
}

// trial is one update tried alone against one check that failed.
type trial struct {
	Name   string `json:"name"`
	Update string `json:"update"`
	Check  string `json:"check"`
	Shard  string `json:"shard"`
	Tools  string `json:"tools"`
}

var matrixValue = regexp.MustCompile(`\\\$\\\{\\\{ matrix\\\.([in]) \\\}\\\}`)

// lanesOf reads the checks out of a workflow, as the drafter redraws it, and
// the names of the jobs that only gather what others found.
func lanesOf(drawn json.RawMessage) ([]lane, []string, error) {
	var docs []struct {
		Jobs map[string]map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal(drawn, &docs); err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", validationPath, err)
	}
	var lanes []lane
	var gates []string
	text := func(v any) string { s, _ := v.(string); return s }
	for _, doc := range docs {
		for _, job := range doc.Jobs {
			called := text(job["name"])
			steps, _ := job["steps"].([]any)
			for _, s := range steps {
				step, _ := s.(map[string]any)
				with, _ := step["with"].(map[string]any)
				// By the action's own directory, wherever it is kept.
				switch path.Base(text(step["uses"])) {
				case "main-gate":
					gates = append(gates, called)
				case "offline":
					pattern := matrixValue.ReplaceAllString(regexp.QuoteMeta(called), `(?P<$1>[0-9]+)`)
					name, err := regexp.Compile("^" + pattern + "$")
					if err != nil {
						return nil, nil, fmt.Errorf("the job named %q: %w", called, err)
					}
					lanes = append(lanes, lane{
						Task:  strings.TrimPrefix(text(with["run"]), "task "),
						Tools: strings.Fields(text(with["tools"])),
						Env:   strings.Fields(text(with["env"])),
						name:  name,
					})
				}
			}
		}
	}
	if len(lanes) == 0 {
		return nil, nil, fmt.Errorf("%s runs no check with no network, so there is nothing to try an update against", validationPath)
	}
	return lanes, gates, nil
}

var lockHeader = regexp.MustCompile(`(?m)^# \[[a-z]+: (\S+) ([A-Z][A-Z0-9_]*)=`)

// takes is whether a check could be broken by an update. A pin's is one that
// takes a tool the lock orders at it. A Go module's is any: its packages are
// in no list of tools, and most checks run a program of ours.
func takes(l lane, update, lock string, isGo func(string) bool) bool {
	return isGo(update) ||
		slices.ContainsFunc(toolsOf(update, lock), func(tool string) bool { return slices.Contains(l.Tools, tool) })
}

// nodeFiles is where Renovate finds a version of a Node package.
var nodeFiles = []string{deliveries.NodePath, deliveries.NodeWorkspacePath}

// toolsOf is the tools an update moves: those the lock orders at its version,
// or, where only one tool reads the lock, that one: pnpm for the Node
// packages, and OpenTofu for a directory's providers.
func toolsOf(update, lock string) []string {
	if update == nodePackages {
		return []string{"pnpm"}
	}
	if strings.ToUpper(update) != update {
		return []string{"opentofu"}
	}
	var out []string
	for _, m := range lockHeader.FindAllStringSubmatch(lock, -1) {
		if m[2] == update {
			out = append(out, m[1])
		}
	}
	return out
}

// trialsFor is what to try, and what to say about each failure that cannot be.
// carries is what a trial can hand a check; one that asks for anything else
// is not tried.
func trialsFor(run workflowJobs, lanes []lane, gates, updates, carries []string, lock string, isGo func(string) bool) ([]trial, []string) {
	type failure struct {
		job   string
		lane  lane
		shard string
	}
	var failures []failure
	var notes []string
	for _, job := range run.Jobs {
		if job.Conclusion != "failure" && job.Conclusion != "timed_out" || slices.Contains(gates, job.Name) {
			continue
		}
		found := false
		for _, l := range lanes {
			m := l.name.FindStringSubmatch(job.Name)
			if m == nil {
				continue
			}
			found = true
			f := failure{job: job.Name, lane: l}
			if i, n := l.name.SubexpIndex("i"), l.name.SubexpIndex("n"); i > 0 && n > 0 {
				f.shard = m[i] + "/" + m[n]
			}
			failures = append(failures, f)
		}
		if !found {
			notes = append(notes, job.Name+": not a check that runs with no network, so no update was tried against it")
		}
	}
	others := slices.ContainsFunc(failures, func(f failure) bool { return f.lane.Task != mutationTask })
	trials := []trial{}
	for _, f := range failures {
		if f.lane.Task == mutationTask && others {
			notes = append(notes, f.job+": not tried, because it fails with any other check that does")
			continue
		}
		if i := slices.IndexFunc(f.lane.Env, func(e string) bool { return !slices.Contains(carries, e) }); i >= 0 {
			notes = append(notes, f.job+": asks for "+f.lane.Env[i]+", which a trial does not hand on")
			continue
		}
		var suspects []string
		for _, u := range updates {
			if takes(f.lane, u, lock, isGo) {
				suspects = append(suspects, u)
			}
		}
		if len(suspects) == 0 {
			notes = append(notes, f.job+": takes none of the tools that moved")
			continue
		}
		// Main is tried beside them: when all of them fail, it says whether
		// that is the updates or the check.
		suspects = append(suspects, mainAlone)
		for _, u := range suspects {
			trials = append(trials, trial{
				Name: "try " + u + " against " + f.job, Update: u,
				Check: f.lane.Task, Shard: f.shard, Tools: strings.Join(f.lane.Tools, " "),
			})
		}
	}
	return trials, notes
}

// verdict is what the trials found.
type verdict struct {
	// Refused is each update a check refuses alone.
	Refused []string
	// Settled is that every check that was tried passes now, so the shared
	// pull request only has to be built again.
	Settled bool
	Notes   []string
}

// judge reads what each trial found.
func judge(trials []trial, run workflowJobs) verdict {
	found := map[string]string{}
	for _, j := range run.Jobs {
		found[j.Name] = j.found()
	}
	checks := map[string][]trial{}
	var order []string
	for _, t := range trials {
		key := strings.TrimSpace(t.Check + " " + t.Shard)
		if checks[key] == nil {
			order = append(order, key)
		}
		checks[key] = append(checks[key], t)
	}
	v := verdict{Settled: len(trials) > 0}
	refused := map[string]bool{}
	for _, key := range order {
		var failed []string
		unknown := ""
		for _, t := range checks[key] {
			switch found[t.Name] {
			case trialPassed:
			case trialRefused:
				failed = append(failed, t.Update)
			default:
				unknown = t.Name
			}
		}
		switch {
		case unknown != "":
			v.Settled = false
			v.Notes = append(v.Notes, fmt.Sprintf("%s: %q did not say what it found, so nothing is set aside for this check", key, unknown))
		case len(failed) == 0:
			v.Notes = append(v.Notes, key+": passes with each update alone")
		case len(failed) == len(checks[key]):
			v.Settled = false
			v.Notes = append(v.Notes, key+": fails whichever update is in it, so it is not an update that breaks it")
		case slices.Contains(failed, mainAlone):
			v.Settled = false
			v.Notes = append(v.Notes, key+": fails on main with no update in it")
		default:
			v.Settled = false
			for _, u := range failed {
				refused[u] = true
				v.Notes = append(v.Notes, key+": refuses "+u)
			}
		}
	}
	for u := range refused {
		v.Refused = append(v.Refused, u)
	}
	sort.Strings(v.Refused)
	return v
}

// takesOut adds what is refused because nothing here has run it. One main no
// longer has is left: the shared pull request is older than main, and what
// Renovate makes of it next will not hold it.
func (v *verdict) takesOut(refused []string, known map[string]deliveries.Rule) {
	for _, u := range refused {
		if _, ok := known[u]; !ok {
			v.Notes = append(v.Notes, u+": nothing here has run it, and it is not set aside because main has nothing by that name")
			continue
		}
		v.Notes = append(v.Notes, u+": nothing here has run it")
		if !slices.Contains(v.Refused, u) {
			v.Refused = append(v.Refused, u)
		}
	}
}

var notInABranch = regexp.MustCompile(`[^a-z0-9]+`)

// parkedSlug names the branch of an update that was set aside.
func parkedSlug(update string) string {
	return "parked-" + strings.Trim(notInABranch.ReplaceAllString(strings.ToLower(update), "-"), "-")
}

var annotated = regexp.MustCompile(`(?m)^# renovate: datasource=\S+ depName=(\S+).*\n(?:#.*\n)*([A-Z][A-Z0-9_]*)=`)

var lockedProvider = regexp.MustCompile(`(?m)^provider "registry\.opentofu\.org/([^"]+)" \{`)

// movable is every update Renovate can propose here, and what picks it out of
// all it proposes: a pin in versions.env by what Renovate calls it; a provider
// that locks, the roots' locks, hold, by its own name; and a file it moves
// something in, or the directory of one: a root's providers, a Go module's
// packages, an action or an image. The Node packages have theirs at the top.
func movable(versions, locks string, files []string) map[string]deliveries.Rule {
	out := map[string]deliveries.Rule{}
	for _, file := range files {
		if file == deliveries.NodeLockPath {
			out[nodePackages] = deliveries.Rule{Files: nodeFiles}
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(file))
		out[file] = deliveries.Rule{Files: []string{file}}
		out[dir] = deliveries.Rule{Files: []string{dir + "/**"}}
	}
	// In OpenTofu's files alone: a tool can be a package of the same name.
	for _, m := range lockedProvider.FindAllStringSubmatch(locks, -1) {
		out[m[1]] = deliveries.Rule{Managers: []string{"terraform"}, Packages: []string{m[1]}}
	}
	for _, m := range annotated.FindAllStringSubmatch(versions, -1) {
		out[m[2]] = deliveries.Rule{Files: []string{versionsPath}, Names: []string{m[1]}}
	}
	return out
}

// packageRule is one of Renovate's. What Force holds wins over every rule in
// .github/renovate.json, which come after these.
type packageRule struct {
	Description string `json:"description"`
	deliveries.Rule
	MatchUpdateTypes []string          `json:"matchUpdateTypes,omitempty"`
	AllowedVersions  string            `json:"allowedVersions,omitempty"`
	Force            map[string]string `json:"force,omitempty"`
}

// routine is what shares a pull request: a digest is a Go package with no
// releases, at a newer commit.
var routine = []string{"minor", "patch", "digest"}

// rulesFor is what Renovate is told on top of its settings: each update set
// aside has a pull request of its own, for as long as that one is open.
func rulesFor(v verdict, parkedBranches []string, known map[string]deliveries.Rule) ([]packageRule, error) {
	aside := map[string]bool{}
	for _, u := range v.Refused {
		if _, ok := known[u]; !ok {
			return nil, fmt.Errorf("%s was refused, and is no update Renovate proposes here", u)
		}
		aside[u] = true
	}
	for _, branch := range parkedBranches {
		found := false
		for u := range known {
			if branch == "renovate/"+parkedSlug(u) {
				aside[u], found = true, true
			}
		}
		if !found {
			return nil, fmt.Errorf("%s is open and names no update Renovate proposes here, so what it keeps out of the shared pull request is unknown. Close it", branch)
		}
	}
	rules := []packageRule{}
	if v.Settled {
		rules = append(rules, packageRule{
			Description:      "What failed passes now, so the shared pull request is built again on main as it is",
			Rule:             deliveries.Rule{Files: []string{"**"}},
			MatchUpdateTypes: routine,
			Force:            map[string]string{"rebaseWhen": "behind-base-branch"},
		})
	}
	names := make([]string, 0, len(aside))
	for u := range aside {
		names = append(names, u)
	}
	sort.Strings(names)
	for _, u := range names {
		called := u
		if is := known[u]; len(is.Names) == 1 {
			called = is.Names[0]
		} else if len(is.Packages) == 1 {
			// A tool can go by the same name, and have one beside it.
			called = u + " provider"
		}
		rules = append(rules, packageRule{
			Description:      "Refused by our checks, so apart from the rest until its pull request is merged",
			Rule:             known[u],
			MatchUpdateTypes: routine,
			Force:            map[string]string{"groupName": called, "groupSlug": parkedSlug(u), "rebaseWhen": "conflicted"},
		})
	}
	return rules, nil
}

// readJSON reads a file of JSON into v.
func readJSON(file string, v any) error {
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func say(notes []string) {
	for _, n := range notes {
		fmt.Fprintln(os.Stderr, n)
	}
}

func trialsVerb(args []string) int {
	fs := flag.NewFlagSet("trials", flag.ContinueOnError)
	jobs := fs.String("jobs", "", "what GitHub says of the failed run's jobs")
	moved := fs.String("updates", "", "the updates in the shared pull request, separated by spaces")
	carries := fs.String("carries", "", "the variables a trial can hand a check, separated by spaces")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	out, err := listTrials(*jobs, strings.Fields(*moved), strings.Fields(*carries))
	if err != nil {
		return refuses("trials", err)
	}
	fmt.Println(out)
	return 0
}

func listTrials(jobs string, updates, carries []string) (string, error) {
	root, err := repositoryRoot()
	if err != nil {
		return "", err
	}
	var run workflowJobs
	if err := readJSON(jobs, &run); err != nil {
		return "", err
	}
	if len(updates) == 0 {
		return "", errors.New("the shared pull request moves nothing, so there is nothing to try")
	}
	drawn, err := drafter.Draw(root, nil, validationPath)
	if err != nil {
		return "", err
	}
	lanes, gates, err := lanesOf(drawn[validationPath])
	if err != nil {
		return "", err
	}
	lock, err := os.ReadFile(filepath.Join(root, lockPath))
	if err != nil {
		return "", err
	}
	trials, notes := trialsFor(run, lanes, gates, updates, carries, string(lock), func(dir string) bool {
		_, err := os.Stat(filepath.Join(root, dir, "go.mod"))
		return err == nil
	})
	say(notes)
	body, err := json.Marshal(trials)
	return string(body), err
}

func setAsideVerb(args []string) int {
	fs := flag.NewFlagSet("set-aside", flag.ContinueOnError)
	trials := fs.String("trials", "", "what was tried, as trials listed it")
	jobs := fs.String("jobs", "", "what GitHub says of the jobs that tried it")
	refused := fs.String("refused", "", "each update refused with no trial, because nothing here has run it, separated by spaces")
	parked := fs.String("parked", "", "the branches of the open pull requests of updates set aside, separated by spaces")
	files := fs.String("files", "", "every file Renovate can move beside the tools' pins, separated by spaces")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	out, err := setAside(*trials, *jobs, strings.Fields(*refused), strings.Fields(*parked), strings.Fields(*files))
	if err != nil {
		return refuses("set-aside", err)
	}
	fmt.Println(out)
	return 0
}

func setAside(trialsFile, jobsFile string, refused, parked, files []string) (string, error) {
	root, err := repositoryRoot()
	if err != nil {
		return "", err
	}
	var tried []trial
	var run workflowJobs
	if err := errors.Join(readJSON(trialsFile, &tried), readJSON(jobsFile, &run)); err != nil {
		return "", err
	}
	versions, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return "", err
	}
	var locks strings.Builder
	for _, file := range files {
		if filepath.Base(file) != asbuilt.ProviderLock {
			continue
		}
		lock, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			return "", err
		}
		locks.Write(lock)
	}
	known := movable(string(versions), locks.String(), files)
	v := judge(tried, run)
	v.takesOut(refused, known)
	say(v.Notes)
	rules, err := rulesFor(v, parked, known)
	if err != nil {
		return "", err
	}
	record, err := carriedIn(root)
	if err != nil {
		return "", err
	}
	bounds, err := withinWhatRuns(record, known)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(append(rules, bounds...))
	return string(body), err
}

func refuses(verb string, err error) int {
	fmt.Fprintf(os.Stderr, "procurement %s: %v\n", verb, err)
	return 1
}
