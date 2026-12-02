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
func judgedFine([]byte) (string, error) { return "", nil }

// restartedWorkers is a plan against a state that restarts the named
// workers, as tofu shows one: their memory changes.
func restartedWorkers(names ...string) []byte {
	var changes []string
	for _, n := range names {
		changes = append(changes, `{"address": "module.cluster.proxmox_virtual_environment_vm.talos_worker[\"`+n+`\"]",
		  "mode": "managed", "type": "proxmox_virtual_environment_vm", "name": "talos_worker",
		  "change": {"actions": ["update"], "before": {"memory": [{"dedicated": 10240}]}, "after": {"memory": [{"dedicated": 8192}]}, "after_unknown": {}}}`)
	}
	return []byte(`{"format_version": "1.2", "resource_changes": [` + strings.Join(changes, ",") + `]}`)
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
	refuses := func(plan []byte) (string, error) {
		judged = append(judged, plan)
		return "this plan restarts 2 machines at once", nil
	}
	err := planAsBuilt(ctx, savedRecord(t), tofu, noModulesOfItsOwn, refuses)
	if err == nil || !strings.Contains(err.Error(), "restarts 2 machines") {
		t.Fatalf("a plan the rules refused was not refused: %v", err)
	}
	if len(judged) != 1 || !strings.Contains(string(judged[0]), `talos_worker[\"a\"]`) {
		t.Errorf("the judge was not handed the plan the site would make: %q", judged)
	}
	body, _ := os.ReadFile(ctx.CommentOut)
	if !strings.Contains(string(body), "REFUSED: this plan restarts 2 machines at once") {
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
	refusesRestarts := func(plan []byte) (string, error) {
		judged++
		if strings.Contains(string(plan), "talos_worker") {
			return "this plan restarts 2 machines at once", nil
		}
		return "", nil
	}
	err := planAsBuilt(ctx, savedRecord(t), tofu, noModulesOfItsOwn, refusesRestarts)
	if err == nil || !strings.Contains(err.Error(), "once site0 runs this change's modules, this plan restarts 2") {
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
		fails := func([]byte) (string, error) {
			calls++
			if calls == at {
				return "", broken
			}
			return "", nil
		}
		if err := planAsBuilt(ctx, savedRecord(t), tofu, noModulesOfItsOwn, fails); !errors.Is(err, broken) {
			t.Errorf("a judge that failed on plan %d was taken as a pass: %v", at, err)
		}
	}
}

// The real judge, with the real rule: two machines restarted together are
// refused by name, and one is not.
func TestTheRealJudgeRefusesTwoRestartsAndPassesOne(t *testing.T) {
	if _, err := exec.LookPath("conftest"); err != nil {
		t.Skip("conftest is not installed: take delivery of it with scripts/take-delivery.sh conftest")
	}
	repo, err := repopath.Root()
	if err != nil {
		t.Fatal(err)
	}
	judged := judgeRestarts(repo)
	refused, err := judged(restartedWorkers("a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refused, "restarts 2 machines at once") || !strings.Contains(refused, `talos_worker["b"]`) {
		t.Errorf("two workers restarted together were not refused by name: %q", refused)
	}
	if refused, err := judged(restartedWorkers("a")); err != nil || refused != "" {
		t.Errorf("one worker restarted was refused: %q, %v", refused, err)
	}
	if _, err := judged([]byte("not a plan")); err == nil {
		t.Error("what is not a plan was judged as passing")
	}
}

// With no Conftest to ask, the judge refuses and says how to get one.
func TestTheJudgeRefusesWhenItHasNoEngine(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := judgeRestarts(t.TempDir())(restartedWorkers("a"))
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
