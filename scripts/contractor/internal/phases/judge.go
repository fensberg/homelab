package phases

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// machineRules are the configuration rules a pull request's plan is held to
// here: a plan takes no running machine down with its work still on it
// (#799), a machine that stands is changed by moving the site to a release
// (#1103), and a site that stands keeps the Kubernetes it runs. They are Conftest's, in policy/conftest beside every
// other; the contractor only hands them the plan, which is the one place
// either can be seen, and whether the change moves the site's line.
var machineRules = []string{
	"rules.plan_takes_no_machine_down_undrained",
	"rules.plan_machines_change_with_the_release",
	"rules.plan_keeps_a_sites_kubernetes",
}

// judgeMachines asks Conftest what a plan does to the site's machines. moves
// is whether the change moves the site to another release.
//
// The plan is the one made against the as-built record, which holds keyed
// fingerprints and no real value, so writing it to a file here writes
// nothing secret. What comes back is the rule's own words, which name
// machines by address and say no value. A Conftest that cannot be run, or
// that answers in a form this cannot read, refuses: a plan nobody judged has
// not passed.
func judgeMachines(repoRoot string, moves bool) judge {
	return func(plan []byte, adopted bool) (string, error) {
		dir, err := os.MkdirTemp("", "plan-judged-")
		if err != nil {
			return "", err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		file := filepath.Join(dir, "site.plan.json")
		if err := os.WriteFile(file, plan, 0o600); err != nil {
			return "", err
		}
		line := filepath.Join(dir, "site-line.json")
		if err := os.WriteFile(line, fmt.Appendf(nil, `{"site_line": {"moves": %t}}`, moves || adopted), 0o600); err != nil {
			return "", err
		}
		args := []string{
			"test", "--combine", "--no-color", "--output", "json",
			"--policy", filepath.Join(repoRoot, "policy", "conftest"),
		}
		for _, rule := range machineRules {
			args = append(args, "--namespace", rule)
		}
		cmd := exec.Command("conftest", append(args, file, line)...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr := cmd.Run()
		var exit *exec.ExitError
		if runErr != nil && !errors.As(runErr, &exit) {
			return "", fmt.Errorf("conftest could not be run (%w); take delivery of it: scripts/take-delivery.sh conftest", runErr)
		}
		refusals, err := conftestFailures(stdout.Bytes())
		if err != nil {
			return "", fmt.Errorf("%w\n%s", err, stderr.String())
		}
		if runErr != nil && len(refusals) == 0 {
			return "", fmt.Errorf("conftest failed and said no refusal (%w):\n%s", runErr, stderr.String())
		}
		return strings.Join(refusals, "\n"), nil
	}
}

// conftestFailures reads what Conftest's JSON output refused.
func conftestFailures(out []byte) ([]string, error) {
	var results []struct {
		Failures []struct {
			Msg string `json:"msg"`
		} `json:"failures"`
	}
	if err := json.Unmarshal(out, &results); err != nil {
		return nil, fmt.Errorf("conftest's answer is not the JSON it writes: %w", err)
	}
	var msgs []string
	for _, r := range results {
		for _, f := range r.Failures {
			msgs = append(msgs, f.Msg)
		}
	}
	return msgs, nil
}
