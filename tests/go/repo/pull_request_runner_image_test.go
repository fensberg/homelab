package repo

import (
	"homelab/tests/parsed"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"encoding/json"
	supplierslist "homelab/details/suppliers"
	"homelab/details/workorders"
)

// takeDelivery is the one thing that installs a locked tool.
const takeDelivery = "scripts/take-delivery.sh"

// The image a pull request's jobs run in carries exactly what those jobs take
// delivery of: every tool, and nothing else.
//
// WHY EVERY. A check runs with no network, so a tool a job takes that the
// image was not built with is not there for it, and the job fails.
//
// WHY NOTHING ELSE. A tool nobody takes is weight and surface for no work.
// It is not the wall, and this does not pretend it is. What holds a pull
// request's job is structural - no credential for anything of the estate's,
// no route to it, nothing kept after it - which is the estate's own rule
// since epoch 01 ("an absent credential is not there to get around"). This
// used to be a list of programs the image might not carry, written by hand;
// the operator agreed on 2026-10-15 to hold the image to what its jobs take
// instead, so that it can be neither more nor less than they need.
//
// FOUND BY WHAT IT IS. The image is the one the checks are pinned to, and its
// Dockerfile is the one the work order of that name builds. The jobs are the
// ones the suppliers list says are offline.

// takes is every delivery a script asks take-delivery.sh for: the words
// after it, in every command that runs it, as the shell parser reads them.
// offlineAction runs a job's check with no network, in the pull-request
// runner image.
const offlineAction = "$/.github/workflows/offline"

// runsInTheImage is whether a job runs in the pull-request runner image: an
// offline one, whose check offlineAction runs in it.
func runsInTheImage(e supplierslist.Egress) bool {
	return e.Policy == "offline"
}

// mobilizeAction is the step every job starts with, which takes delivery
// of task and of the tools the job names in its deliveries input.
const mobilizeAction = "$/.github/workflows/mobilize"

// jobTakes is every delivery a job takes: task and its deliveries through
// mobilize, the tools it hands the offline action, and what its steps and
// the task it runs hand scripts/take-delivery.sh.
func jobTakes(t *testing.T, workflow, id string) []string {
	t.Helper()
	var out []string
	for _, step := range jobsOf(t, workflow)[id].Steps {
		if step.Uses == mobilizeAction && step.With["checkout"] != "false" {
			out = append(out, "task")
			out = append(out, strings.Fields(step.With["deliveries"])...)
		}
		if step.Uses == offlineAction {
			if step.With["tools"] == trialTools && listsTrials(t, workflow) {
				out = append(out, checksTake(t)...)
				continue
			}
			out = append(out, strings.Fields(step.With["tools"])...)
		}
	}
	for _, c := range jobCommands(t, workflow)[id] {
		out = append(out, takenBy(c)...)
	}
	return out
}

// trialTools is how a trial says what it takes: as task update:trials listed
// it, which copies the tools of the check it runs again from that check's own
// job. So a trial may take whatever any of a pull request's checks does, and
// the image is held to carrying all of it.
const trialTools = "${{ matrix.trial.tools }}"

// listsTrials is whether a workflow has the job that lists them.
func listsTrials(t *testing.T, workflow string) bool {
	t.Helper()
	for _, commands := range jobCommands(t, workflow) {
		for _, c := range commands {
			if task, ok := taskRun(c); ok && task == "update:trials" {
				return true
			}
		}
	}
	return false
}

// checksTake is every tool a pull request's own checks hand the offline
// action.
func checksTake(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, job := range jobsOf(t, "pr-validation.yml") {
		for _, step := range job.Steps {
			if step.Uses == offlineAction {
				out = append(out, strings.Fields(step.With["tools"])...)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no check of a pull request takes a tool, so what a trial takes was not read")
	}
	return out
}

func takes(script string) []string {
	commands, err := parsed.WorkflowCommands("a script", script)
	if err != nil {
		return []string{"(a script that is not shell that can be read: " + err.Error() + ")"}
	}
	var out []string
	for _, c := range commands {
		out = append(out, takenBy(c)...)
	}
	return out
}

var deliveryName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// takenBy is what one command hands scripts/take-delivery.sh, if it does.
func takenBy(c parsed.Command) []string {
	at := slices.IndexFunc(c.Words, func(w string) bool { return strings.HasSuffix(w, "take-delivery.sh") })
	if at < 0 {
		return nil
	}
	var out []string
	for _, w := range c.Words[at+1:] {
		if deliveryName.MatchString(w) {
			out = append(out, w)
		}
	}
	return out
}

// dockerInstruction is one instruction of a Dockerfile as Conftest's parser
// reads it: the command, its flags, and its arguments.
type dockerInstruction struct {
	Cmd   string   `json:"Cmd"`
	Flags []string `json:"Flags"`
	Value []string `json:"Value"`
}

// String is the instruction as it would be written, for a message.
func (i dockerInstruction) String() string {
	return strings.TrimSpace(strings.ToUpper(i.Cmd) + " " + strings.Join(append(append([]string{}, i.Flags...), i.Value...), " "))
}

// dockerfile is every instruction of a Dockerfile, without its comments, which
// may say anything.
func dockerfile(t *testing.T, rel string) []dockerInstruction {
	t.Helper()
	return dockerfileIn(t, repository(t), rel)
}

// dockerfileIn is dockerfile, of a file of the given tree.
func dockerfileIn(t *testing.T, tree *parsed.Tree, rel string) []dockerInstruction {
	t.Helper()
	var all []dockerInstruction
	encoded, err := json.Marshal(tree.Conftest(t, rel, "dockerfile"))
	if err == nil {
		err = json.Unmarshal(encoded, &all)
	}
	if err != nil {
		t.Fatalf("%s is not a Dockerfile that can be read: %v", rel, err)
	}
	var out []dockerInstruction
	for _, i := range all {
		if i.Cmd != "comment" {
			out = append(out, i)
		}
	}
	return out
}

// runs is what a Dockerfile's RUN instructions run, as one script.
func runs(instructions []dockerInstruction) string {
	var b strings.Builder
	for _, i := range instructions {
		if i.Cmd == "run" {
			b.WriteString(strings.Join(i.Value, " ") + "\n")
		}
	}
	return b.String()
}

// checksImage is the script that finds the image every offline check runs in.
const checksImage = "scripts/tasks/gate/checks-image.sh"

// pullRequestRunnerOrder is the work order that builds the image the checks
// run in: the one the script that finds it names.
func pullRequestRunnerOrder(t *testing.T) workorders.Order {
	t.Helper()
	name := ""
	for _, c := range parsed.Commands(repository(t).Shell(t, checksImage)) {
		if v, ok := c.Assigns["name"]; ok {
			name = v
		}
	}
	for _, o := range workOrders(t) {
		if o.Name == name && o.Context != "" {
			return o
		}
	}
	t.Fatalf("%s looks for the image of the order %q, which no work order here builds, so what is in it is not this repository's to say", checksImage, name)
	return workorders.Order{}
}

func TestThePullRequestRunnerCarriesExactlyWhatItsJobsTake(t *testing.T) {
	light(t)
	tree := repository(t)
	order := pullRequestRunnerOrder(t)
	rel := order.Context + "/Dockerfile"
	built := runs(dockerfile(t, rel))

	carried := map[string]bool{}
	for _, name := range takes(built) {
		carried[name] = true
	}
	if len(carried) == 0 {
		t.Fatalf("%s takes no delivery at all, so it is a bare runner and every job installs everything", rel)
	}

	egress := tree.Egress(t)
	jobs, asked := 0, 0
	missing := map[string][]string{}
	for _, e := range egress {
		if !runsInTheImage(e) {
			continue
		}
		jobs++
		workflow, id, _ := strings.Cut(e.Job, "/")
		for _, name := range jobTakes(t, workflow, id) {
			asked++
			if !carried[name] {
				missing[name] = append(missing[name], e.Job)
			}
		}
	}
	took := map[string]bool{}
	for _, e := range egress {
		if !runsInTheImage(e) {
			continue
		}
		workflow, id, _ := strings.Cut(e.Job, "/")
		for _, name := range jobTakes(t, workflow, id) {
			took[name] = true
		}
	}
	// And nothing of the converge's that no job takes, by any way into the
	// image: the system's packages as well as the lock's deliveries. What
	// the contractor shells out to reaches the vault, the backups, the
	// cluster and the machines, and the quickest way to make an offline job
	// work is to copy in what the converge's image has. A program a job here
	// takes is its own business; OpenTofu's delivery is its installer, which
	// installs tofu (scripts/take-delivery.sh).
	takenPrograms := map[string]bool{}
	for name := range took {
		takenPrograms[name] = true
	}
	if took["opentofu"] {
		takenPrograms["tofu"] = true
	}
	for program := range contractorInvokes(t) {
		if takenPrograms[program] {
			continue
		}
		if regexp.MustCompile(`(^|[^A-Za-z0-9_./-])` + regexp.QuoteMeta(program) + `($|[^A-Za-z0-9_-])`).MatchString(built) {
			t.Errorf("%s has %q in it, which reaches the estate and which no offline job takes.\n\n"+
				"The converge's image is where that program belongs. What runs in this one is whatever a pull request says to run.", rel, program)
		}
	}

	var unused []string
	for name := range carried {
		if !took[name] {
			unused = append(unused, name)
		}
	}
	sort.Strings(unused)
	for _, name := range unused {
		t.Errorf("%s carries %s, which no offline job takes delivery of. Take it out, or it is weight nobody asked for.", rel, name)
	}
	if jobs == 0 || asked == 0 {
		t.Fatalf("read %d offline job(s) taking %d delivery(ies), so nothing was checked", jobs, asked)
	}
	names := make([]string, 0, len(missing))
	for name := range missing {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Errorf("%v take delivery of %s, and %s does not carry it.\n\n"+
			"Those jobs run with no network and would not find it. Add it to the image's take-delivery line.", missing[name], name, rel)
	}

	// What the build reads from outside its own directory is what the order
	// says it reads: the installer and the lock it installs from.
	for _, want := range []string{takeDelivery, "scripts/deliveries.lock"} {
		named := false
		for _, r := range order.Reads {
			named = named || r == want
		}
		if !named {
			t.Errorf("the order %q does not read %s, so the build cannot install from the lock - or installs from a copy of it nothing holds to the original", order.Name, want)
		}
	}
}

// runsOn is the delivery each program of Go's and Node's is part of. pnpm is
// its own, and runs on Node.
var runsOn = map[string]string{"go": "go", "gofmt": "go", "node": "node", "npm": "node", "npx": "node", "pnpm": "node"}

// deliveryRun is the delivery of the program a command runs, and nothing for
// one that is neither Go's nor Node's. What xargs and the like are handed is
// what runs, wherever it stands among their own flags.
func deliveryRun(words []string) string {
	if len(words) == 0 {
		return ""
	}
	if !slices.Contains([]string{"xargs", "env", "timeout", "exec", "command"}, words[0]) {
		return runsOn[words[0]]
	}
	for _, word := range words[1:] {
		if of := runsOn[word]; of != "" {
			return of
		}
	}
	return ""
}

// An offline check that runs Go or Node says it takes it. One that does not
// still finds it, in the image, at the version main last ordered: so a change
// that moves it is checked on the version before, and passes (#1444).
func TestAnOfflineCheckTakesTheGoAndNodeItRuns(t *testing.T) {
	light(t)
	found := map[string]int{}
	for _, e := range repository(t).Egress(t) {
		if !runsInTheImage(e) {
			continue
		}
		workflow, id, _ := strings.Cut(e.Job, "/")
		taken := jobTakes(t, workflow, id)
		for _, c := range jobCommands(t, workflow)[id] {
			needs := deliveryRun(c.Words)
			if needs == "" {
				continue
			}
			found[needs]++
			if !slices.Contains(taken, needs) {
				t.Errorf("%s runs %q and does not say it takes %s, so a change that moves %s is checked there on the version before. Add it to the job's tools.",
					e.Job, strings.Join(c.Words, " "), needs, needs)
			}
		}
	}
	if found["go"] == 0 || found["node"] == 0 {
		t.Fatalf("found %v, and the checks run both Go and Node, so this did not read what they run", found)
	}
}
