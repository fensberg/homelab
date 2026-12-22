package phases

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"homelab/contractor/config"
	"homelab/contractor/internal/budget"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
	"homelab/details/asbuilt"
	"homelab/details/hypervisorapi"
	"homelab/details/platform"
)

// PlanAsBuilt plans the change in this workspace against a saved as-built
// record, with no credential and no network (#554, #1055).
//
// It fetches nothing. The release the site's line names is pulled by its
// digest before this starts and handed in as a directory, and the providers
// come from whatever tofu is told of: on a pull request, the offline
// action's mirror. So it runs where nothing can be reached, and a fetch
// that would fail here fails before the network is gone, with the tool
// that made it saying why.
//
// It is the plan a pull request gets. The record holds nothing real, so this
// can run anywhere - a hosted runner, a laptop - and what it prints is the
// same addresses-and-verbs summary `plan` prints. What it cannot see is drift
// since the record was taken; the nightly's real plan is what reports that.
//
// Not a phase: it renders nothing, reads no vault and attaches to no state,
// so none of the sequence around a phase applies to it.
//
// base is the commit the change is a change from: a machine that stands is
// changed only by a change that moves the site to another release (#1103).
func PlanAsBuilt(ctx *run.Context, recordDir, releaseDir, base string) error {
	run.WritePhase("Plan", "Show what this change would do, planned against the as-built record.")
	defer func() { _ = run.RemoveTreeIfExists(ctx.AsBuiltDir) }()
	released, err := pulledRelease(ctx.RepoRoot, releaseDir)
	if err != nil {
		return err
	}
	if base == "" {
		return errors.New("plan-as-built needs -base: the commit the change is a change from, to tell whether it moves the site to another release")
	}
	moves, err := platform.Moves(ctx.RepoRoot, base, ctx.Site)
	if err != nil {
		return err
	}
	// Planned first with the release the change would leave the site on:
	// that is what merging it does to the site. A change to a module alone
	// moves no site, so it is then planned again with the modules as the
	// change has them (planAsBuilt).
	return planAsBuilt(ctx, recordDir, released, asbuilt.Exec, placeUnreleased, judgeMachines(ctx.RepoRoot, moves))
}

// pulledRelease is where a plan reads the release from, as a root names it:
// relative, from a copy two directories down from the top of the repository,
// as placeUnreleased says the checkout's own. tofu takes an absolute path for
// a package of its own and copies only the module it names, and a module that
// calls the one beside it is then refused for reaching outside.
func pulledRelease(repoRoot, dir string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("plan-as-built needs -release: the directory the site's release was pulled into, by the digest its line in %s names", platform.VersionsFile)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("plan-as-built was given -release %s, and there is no directory there to read the release from", dir)
	}
	top, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	from, err := filepath.Rel(top, abs)
	if err != nil {
		return "", err
	}
	return "../../" + filepath.ToSlash(from), nil
}

// placeUnreleased puts this checkout's own copy of what a release would hold
// where a root can be told to read it, and says where, as a root two
// directories down from the top of the repository names it.
func placeUnreleased(repoRoot string) (string, error) {
	// proved by TestEveryProgramRunIsNamedByAConstantOrIsTheOperators
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	tracked, err := exec.Command("git", "-C", repoRoot, "ls-files", "-z").Output()
	if err != nil {
		return "", fmt.Errorf("listing what this checkout tracks: %w", err)
	}
	if _, err := platform.PlaceUnreleased(repoRoot, strings.Split(strings.TrimRight(string(tracked), "\x00"), "\x00")); err != nil {
		return "", err
	}
	return "../../" + platform.Unreleased, nil
}

// planAsBuilt plans twice, and the second is what makes the first worth
// reading on a change to the modules.
//
// A site runs the modules of the release its line names, so a pull request
// that changes a module changes nothing a site runs: planned as the site
// runs today it says "no changes", truthfully, and the effect only appeared
// later, on the one-line change that moves the site to the new release - the
// decision on one pull request and its evidence on another. So the same
// plan is made again with the modules as they are in this checkout, and the
// reader is shown both: what merging does now, and what the site would
// change once it runs this.
// judge is what a plan is held to beyond what the contractor checks itself:
// the configuration rules, asked through their own engine. It answers with
// why the plan is refused, or nothing. adopted says the plan is of the site
// once it runs this change's modules, which it does by moving to a release.
type judge func(plan []byte, adopted bool) (refused string, err error)

func planAsBuilt(ctx *run.Context, recordDir, released string, tofu asbuilt.Tofu, unreleased func(repoRoot string) (string, error), judged judge) error {
	if recordDir == "" {
		return fmt.Errorf("plan-as-built needs -record: the directory a record was saved to")
	}
	tpl, err := os.ReadFile(ctx.ConfigTpl)
	if err != nil {
		return err
	}
	refused, err := heldToTheRecordedHardware(ctx.Site, recordDir, tpl)
	if err != nil {
		return err
	}
	merging, mergingPlan, err := planRoots(ctx, recordDir, tpl, tofu, released)
	if err != nil {
		return err
	}
	modules, err := unreleased(ctx.RepoRoot)
	defer func() { _ = os.RemoveAll(filepath.Join(ctx.RepoRoot, platform.Unreleased)) }()
	if err != nil {
		return fmt.Errorf("placing this checkout's modules to plan with them: %w", err)
	}
	adopted, adoptedPlan, err := planRoots(ctx, recordDir, tpl, tofu, modules)
	if err != nil {
		return fmt.Errorf("with the modules as they are in this change: %w", err)
	}
	// Each plan is judged on its own: they are two futures of the site, what
	// merging does now and what adopting the release does later, and a
	// machine restarted in both is restarted once, in one of them.
	restarts, err := judged(mergingPlan, false)
	if err != nil {
		return fmt.Errorf("judging the plan: %w", err)
	}
	if restarts == "" && adopted != merging {
		if restarts, err = judged(adoptedPlan, true); err != nil {
			return fmt.Errorf("judging the plan with the modules as they are in this change: %w", err)
		}
		if restarts != "" {
			restarts = "once " + ctx.Site + " runs this change's modules, " + restarts
		}
	}

	summary := merging
	if adopted != merging {
		summary = fmt.Sprintf("%s\n\n%s\n\n%s", strings.TrimRight(merging, "\n"), onceAdopted(ctx.Site), adopted)
	}
	// A change that has a template to build says who has to converge it,
	// above the plan. Not a refusal: nothing is wrong with the change.
	if notice := forTheWorkstation(ctx.Site, summary); notice != "" {
		summary = notice + "\n\n" + summary
	}
	// A change its hypervisor cannot hold leads with that, above the plan:
	// the plan below is of a converge that would be refused before it
	// built anything.
	if refused != "" {
		summary = fmt.Sprintf("REFUSED: %s.\n\nA converge of this change stops here, before it builds anything.\n\n%s", refused, summary)
	}
	// Refused here and nowhere else: a converge applies without judging its
	// own plan, which holds real values. Every change reaches a site through
	// a pull request, and this is its plan.
	if restarts != "" {
		summary = fmt.Sprintf("REFUSED: %s\n\n%s", restarts, summary)
	}
	fmt.Println()
	fmt.Println(summary)
	if ctx.CommentOut != "" {
		body := commentBody(ctx.Site, summary, plannedCommit())
		if err := os.WriteFile(ctx.CommentOut, []byte(body), 0o644); err != nil {
			return fmt.Errorf("writing the comment body: %w", err)
		}
	}
	if refused != "" {
		return errors.New(refused)
	}
	if restarts != "" {
		return errors.New(restarts)
	}
	return nil
}

// forTheWorkstation is what a plan says above itself when the change has a
// template to build, and nothing when it has none.
//
// Building a template needs SSH to the hypervisor, which a converge started
// by a merge does not have (NotFromHereError). The plan can see a template
// being made, so it says so before the merge: that merging will start a
// converge that stops having changed nothing, and that the converge is then
// run from the workstation. The first change that needed this said nothing,
// and the converge found out by failing part-way (#741).
func forTheWorkstation(site, summary string) string {
	templates := []string{resourceOf(steps.Template), resourceOf(steps.ZoneTemplate)}
	for _, line := range strings.Split(summary, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || (fields[0] != "add" && fields[0] != "replace") {
			continue
		}
		for _, template := range templates {
			if strings.HasPrefix(fields[1], template) {
				return fmt.Sprintf("NEEDS THE WORKSTATION: this change builds a template, which needs SSH to the hypervisor.\n\nA converge started by merging runs inside the cluster and cannot reach it: it will stop, having changed nothing, and say so. After merging, run this from the workstation:\n\n    task converge SITE=%s", site)
			}
		}
	}
	return ""
}

// resourceOf is a resource's own address, without the module it is in: how
// a plan's summary names it.
func resourceOf(address string) string {
	parts := strings.Split(address, ".")
	if len(parts) < 2 {
		return address
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

// heldToTheRecordedHardware holds the site's machines, as this change plans
// them, against what the record says its hypervisors have, and returns the
// refusal a converge would give.
//
// A converge asks the hypervisor and refuses a site that asks for more
// memory than it can give. A pull request's plan can ask no hypervisor
// anything, and said nothing: a change that added a machine the hypervisor
// had no room for was planned, approved and merged, and refused only by the
// converge that followed, with main left declaring a machine that could not
// be built. But the record carries what the hypervisor had at the last
// converge, which is everything the sum needs. So the same sum is done
// here, with the same words.
//
// The site is read as the plan itself reads it: this change's template,
// with the record's stand-in for everything the vault holds. What a machine
// asks comes from how many there are and of what kind, which the template
// says in the open; nothing the sum needs is in the vault.
//
// A record taken before the hardware was ever read holds none, and nothing
// is held against it: the root's own default stands, as it does for a plan.
func heldToTheRecordedHardware(site, recordDir string, tpl []byte) (refused string, err error) {
	state, recordedConfig, _, err := asbuilt.Read(filepath.Join(recordDir, config.ClusterRoot))
	if err != nil {
		return "", err
	}
	facts, err := asbuilt.OutputVars(state, hardwareInput)
	if err != nil || facts[hardwareInput] == "" {
		return "", nil
	}
	var recorded struct {
		Nodes map[string]hypervisorapi.Host `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(facts[hardwareInput]), &recorded); err != nil {
		return "", fmt.Errorf("the record's hardware cannot be read, so the site cannot be held against it: %w", err)
	}
	// The config the plan itself is made with: this change's template,
	// and the record's stand-in for everything the vault holds.
	_, filled, err := asbuilt.ConfigAgainst(tpl, recordedConfig)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(filled)
	if err != nil {
		return "", err
	}
	var cfg config.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return "", fmt.Errorf("the config cannot be read as a site's, so it cannot be held against its hardware: %w", err)
	}
	planned, err := config.ResolveSiteNetwork(&cfg, site)
	if err != nil {
		return "", err
	}
	lines, err := budget.Of(recorded.Nodes, planned)
	if err != nil {
		return "", err
	}
	for _, line := range lines {
		run.Info(line.String())
	}
	if refusal := budget.Refusal(lines); refusal != nil {
		return refusal.Error(), nil
	}
	return "", nil
}

// onceAdopted is the line between the two plans. Said only when they differ:
// a change that touches no module plans the same both ways, and saying so
// twice would teach a reader to skip the second half.
func onceAdopted(site string) string {
	return fmt.Sprintf("Merging this does only the above: %s runs the modules of the release it is pinned to.\nOnce it runs the modules as they are in this change, the whole plan is:", site)
}

// planRoots plans each root against its own record and reports them as one
// plan. The platform root is configured from the cluster root's outputs, and
// plans here with the stand-ins the cluster's record holds for them. The
// roots read their modules from the tree named: the release pulled for the
// site, or the checkout's own.
// planRoots plans every root of the site against the record, and gives the
// summary a person reads and the merged plan the rules judge.
func planRoots(ctx *run.Context, recordDir string, tpl []byte, tofu asbuilt.Tofu, modules string) (string, []byte, error) {
	var plans [][]byte
	for _, root := range ctx.Roots() {
		inputs := asbuilt.PlanInputs{
			Root: root.Dir, Work: ctx.AsBuiltDir, Record: filepath.Join(recordDir, root.Name),
			Template: tpl, Site: ctx.Site,
			Sequence: steps.Plan(root.Name),
			Vars:     map[string]string{},
		}
		if root.Name == config.PlatformRoot {
			state, _, _, err := asbuilt.Read(filepath.Join(recordDir, config.ClusterRoot))
			if err != nil {
				return "", nil, err
			}
			if inputs.Vars, err = asbuilt.OutputVars(state, platformInputs...); err != nil {
				return "", nil, err
			}
		}
		// The hardware's facts, as the record holds them from the last
		// converge. A record taken before they were read has none, and the
		// root's own default stands for it.
		if root.Name == config.ClusterRoot {
			state, _, _, err := asbuilt.Read(filepath.Join(recordDir, root.Name))
			if err != nil {
				return "", nil, err
			}
			if facts, err := asbuilt.OutputVars(state, hardwareInput); err == nil {
				inputs.Vars[hardwareInput] = facts[hardwareInput]
			}
		}
		if modules != "" {
			inputs.Vars[strings.TrimPrefix(platform.UnreleasedVariable, "TF_VAR_")] = modules
		}
		plan, _, err := asbuilt.PlanAgainst(inputs, tofu)
		if rmErr := run.RemoveTreeIfExists(ctx.AsBuiltDir); rmErr != nil && err == nil {
			err = rmErr
		}
		if err != nil {
			return "", nil, fmt.Errorf("the %s root: %w", root.Name, err)
		}
		plans = append(plans, plan)
	}
	raw, err := asbuilt.MergePlans(plans...)
	if err != nil {
		return "", nil, err
	}
	summary, err := summarisePlan(raw)
	return summary, raw, err
}
