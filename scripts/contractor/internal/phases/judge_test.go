package phases

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/details/repopath"
)

// judgedFine is a judge that refuses nothing.
func judgedFine([]byte, bool) (string, error) { return "", nil }

// restartedWorkers is a plan against a state that restarts the named
// workers, as tofu shows one: their memory changes.
func restartedWorkers(names ...string) []byte {
	var changes []string
	for _, n := range names {
		changes = append(changes, `{"address": "proxmox_virtual_environment_vm.machine[\"`+n+`\"]",
		  "mode": "managed", "type": "proxmox_virtual_environment_vm", "name": "machine",
		  "change": {"actions": ["update"], "before": {"memory": [{"dedicated": 10240}]}, "after": {"memory": [{"dedicated": 8192}]}, "after_unknown": {}}}`)
	}
	return []byte(`{"format_version": "1.2", "resource_changes": [` + strings.Join(changes, ",") + `]}`)
}

// kubernetesMoves is a plan that tells the site's machines to run a
// Kubernetes, from the one they were told before, with whatever else it
// changes. The empty string is a side that says none.
func kubernetesMoves(before, after string, others ...string) []byte {
	side := func(version string) string {
		if version == "" {
			return "null"
		}
		return `{"data": {"kubernetes_version": "` + version + `"}}`
	}
	told := `{"address": "module.platform.kubernetes_config_map.machine_image", "mode": "managed",
	  "type": "kubernetes_config_map", "name": "machine_image",
	  "change": {"actions": ["update"], "before": ` + side(before) + `, "after": ` + side(after) + `, "after_unknown": {}}}`
	return []byte(`{"format_version": "1.2", "resource_changes": [` + strings.Join(append(others, told), ",") + `]}`)
}

// A plan the rules refuse is refused, and the comment leads with why: the
// refusal reaches the pull request before the job stops.
func TestAPlanTheRulesRefuseIsRefusedAndSaysWhy(t *testing.T) {
	ctx := recordContext(t)
	ctx.CommentOut = filepath.Join(t.TempDir(), "comment.md")
	for _, root := range ctx.Roots() {
		if err := os.MkdirAll(root.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tofu := func(_ string, _ []string, args ...string) ([]byte, []byte, error) {
		if args[0] != "show" {
			return nil, nil, nil
		}
		return restartedWorkers("a", "b"), nil, nil
	}
	var judged [][]byte
	refuses := func(plan []byte, _ bool) (string, error) {
		judged = append(judged, plan)
		return "this plan takes 2 machines down at once", nil
	}
	err := planAsBuilt(ctx, savedRecord(t), aRelease, tofu, noModulesOfItsOwn, refuses)
	if err == nil || !strings.Contains(err.Error(), "takes 2 machines down") {
		t.Fatalf("a plan the rules refused was not refused: %v", err)
	}
	if len(judged) != 1 || !strings.Contains(string(judged[0]), `machine[\"a\"]`) {
		t.Errorf("the judge was not handed the plan the site would make: %q", judged)
	}
	body, _ := os.ReadFile(ctx.CommentOut)
	if !strings.Contains(string(body), "REFUSED: this plan takes 2 machines down at once") {
		t.Errorf("the comment does not lead with the refusal:\n%s", body)
	}
}

// The release a change moves the site to is judged too, and said as that: a
// change to a module is decided on its own pull request, and that is where
// a restart of every machine is refused.
func TestWhatTheChangesModulesWouldDoIsJudgedOnItsOwn(t *testing.T) {
	ctx := recordContext(t)
	ctx.CommentOut = filepath.Join(t.TempDir(), "comment.md")
	for _, root := range ctx.Roots() {
		if err := os.MkdirAll(root.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tofu := func(_ string, env []string, args ...string) ([]byte, []byte, error) {
		if args[0] != "show" {
			return nil, nil, nil
		}
		if slices.Contains(env, viaTheCheckout) {
			return restartedWorkers("a", "b"), nil, nil
		}
		return nothingPlanned(), nil, nil
	}
	var judged int
	refusesRestarts := func(plan []byte, _ bool) (string, error) {
		judged++
		if strings.Contains(string(plan), "virtual_environment_vm.machine") {
			return "this plan takes 2 machines down at once", nil
		}
		return "", nil
	}
	err := planAsBuilt(ctx, savedRecord(t), aRelease, tofu, noModulesOfItsOwn, refusesRestarts)
	if err == nil || !strings.Contains(err.Error(), "once site0 runs this change's modules, this plan takes 2") {
		t.Fatalf("a module change that would restart every worker was not refused as that: %v", err)
	}
	if judged != 2 {
		t.Errorf("the two plans were judged %d times, not once each", judged)
	}
}

// A judge that cannot answer stops the plan: a plan nobody judged has not
// passed.
func TestAPlanThatCannotBeJudgedIsNotPassed(t *testing.T) {
	ctx := recordContext(t)
	for _, root := range ctx.Roots() {
		if err := os.MkdirAll(root.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tofu := func(_ string, env []string, args ...string) ([]byte, []byte, error) {
		if args[0] != "show" {
			return nil, nil, nil
		}
		if slices.Contains(env, viaTheCheckout) {
			return restartedWorkers("a"), nil, nil
		}
		return nothingPlanned(), nil, nil
	}
	broken := errors.New("no engine")
	for _, at := range []int{1, 2} {
		calls := 0
		fails := func([]byte, bool) (string, error) {
			calls++
			if calls == at {
				return "", broken
			}
			return "", nil
		}
		if err := planAsBuilt(ctx, savedRecord(t), aRelease, tofu, noModulesOfItsOwn, fails); !errors.Is(err, broken) {
			t.Errorf("a judge that failed on plan %d was taken as a pass: %v", at, err)
		}
	}
}

// The real judge, with the real rule: a machine restarted where it stands
// is refused by name, even one, and a plan that takes nothing down passes.
func TestTheRealJudgeRefusesAMachineRestartedWhereItStands(t *testing.T) {
	if _, err := exec.LookPath("conftest"); err != nil {
		t.Skip("conftest is not installed: take delivery of it with scripts/take-delivery.sh conftest")
	}
	repo, err := repopath.Root()
	if err != nil {
		t.Fatal(err)
	}
	judged := judgeMachines(repo, false)
	refused, err := judged(restartedWorkers("a"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refused, "where it stands") || !strings.Contains(refused, `machine["a"]`) {
		t.Errorf("a machine restarted where it stands was not refused by name: %q", refused)
	}
	if refused, err := judged(kubernetesMoves("1.37.1", "1.37.1"), false); err != nil || refused != "" {
		t.Errorf("a plan that takes nothing down was refused: %q, %v", refused, err)
	}
	if _, err := judged([]byte("not a plan"), false); err == nil {
		t.Error("what is not a plan was judged as passing")
	}
}

// The real judge again: another configuration sent to a machine that stands
// is refused on the plan of what merging does, unless the change moves the
// site to a release; and never on the plan of the site once it has moved.
func TestTheRealJudgeHoldsAMachinesConfigurationToTheRelease(t *testing.T) {
	if _, err := exec.LookPath("conftest"); err != nil {
		t.Skip("conftest is not installed: take delivery of it with scripts/take-delivery.sh conftest")
	}
	repo, err := repopath.Root()
	if err != nil {
		t.Fatal(err)
	}
	plan := kubernetesMoves("1.37.1", "1.37.1", `{"address": "talos_machine_configuration_apply.control_plane[\"a\"]",
	  "mode": "managed", "type": "talos_machine_configuration_apply", "name": "control_plane",
	  "change": {"actions": ["update"], "before": {}, "after": {}, "after_unknown": {}}}`)
	for _, c := range []struct{ moves, adopted, refused bool }{
		{false, false, true}, {true, false, false}, {false, true, false},
	} {
		refused, err := judgeMachines(repo, c.moves)(plan, c.adopted)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(refused, "leaves the site on the release it runs"); got != c.refused || !c.refused && refused != "" {
			t.Errorf("moves %v, adopted %v: refused %q", c.moves, c.adopted, refused)
		}
	}
}

// The real judge once more: a site that stands keeps its Kubernetes, on the
// plan of what merging does and on the plan of the change's own modules, and
// also when the change moves it to a release. A site not built yet takes any.
func TestTheRealJudgeKeepsASitesKubernetes(t *testing.T) {
	if _, err := exec.LookPath("conftest"); err != nil {
		t.Skip("conftest is not installed: take delivery of it with scripts/take-delivery.sh conftest")
	}
	repo, err := repopath.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		before         string
		moves, adopted bool
		says           string
	}{
		{"1.37.1", false, true, "from Kubernetes 1.37.1 to 1.37.4"},
		{"1.37.1", true, false, "from Kubernetes 1.37.1 to 1.37.4"},
		{"", true, false, ""},
	} {
		refused, err := judgeMachines(repo, c.moves)(kubernetesMoves(c.before, "1.37.4"), c.adopted)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(refused, c.says) || c.says == "" && refused != "" {
			t.Errorf("from %q, moves %v, adopted %v: refused %q, want %q", c.before, c.moves, c.adopted, refused, c.says)
		}
	}
}

// With no Conftest to ask, the judge refuses and says how to get one.
func TestTheJudgeRefusesWhenItHasNoEngine(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := judgeMachines(t.TempDir(), false)(restartedWorkers("a"), false)
	if err == nil || !strings.Contains(err.Error(), "take-delivery.sh conftest") {
		t.Errorf("a judge with no conftest did not refuse as that: %v", err)
	}
}

func TestConftestsAnswerIsReadOrRefused(t *testing.T) {
	msgs, err := conftestFailures([]byte(`[{"failures": [{"msg": "one"}, {"msg": "two"}]}, {"failures": []}]`))
	if err != nil || !slices.Equal(msgs, []string{"one", "two"}) {
		t.Errorf("read %q, %v", msgs, err)
	}
	if _, err := conftestFailures([]byte("FAIL - something")); err == nil {
		t.Error("an answer that is not JSON was read as no refusal")
	}
}
