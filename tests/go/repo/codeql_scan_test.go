package repo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// A CodeQL result as SARIF 2.1.0 holds one: the rule, the message, and
// where.
func codeqlResult(t *testing.T, rule, message, uri string, line int) string {
	t.Helper()
	text, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	return `{"ruleId":"` + rule + `","message":{"text":` + string(text) + `},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"` + uri + `"},` +
		`"region":{"startLine":` + strconv.Itoa(line) + `}}}]}`
}

// CodeQL's pull-request run uploads nothing, because a job a pull request
// runs holds no token that writes (#1104). So its findings fail the run
// themselves: each one an error where it is, the list on the run's summary.
// Run as the job runs it, over SARIF written as CodeQL writes it.
func TestAPullRequestsCodeQLRunFailsOnWhatItFinds(t *testing.T) {
	light(t)
	// covers: shell:scripts/tasks/scan/codeql.sh
	root := repository(t).CopyOf(t, "scripts/tasks/scan/codeql.sh")
	scan := func(sarif ...string) (ok bool, out, summary string) {
		t.Helper()
		dir := t.TempDir()
		for i, results := range sarif {
			body := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"CodeQL"}},"results":[` + results + `]}]}`
			if err := os.WriteFile(filepath.Join(dir, "actions-"+strconv.Itoa(i)+".sarif"), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		shown := filepath.Join(t.TempDir(), "summary")
		stdout, stderr, err := root.Invoke(parsed.Run{Bare: true, Env: []string{"PATH=" + fakeTools(t, nil), "HOME=" + t.TempDir(),
			"SARIF=" + dir, "GITHUB_STEP_SUMMARY=" + shown}}, "bash", "scripts/tasks/scan/codeql.sh")
		said, _ := os.ReadFile(shown)
		return err == nil, string(stdout) + string(stderr), string(said)
	}

	if ok, out, summary := scan(""); !ok || summary != "CodeQL found nothing.\n" {
		t.Errorf("a run that found nothing did not pass saying so: ok=%v, summary %q\n%s", ok, summary, out)
	}

	ok, out, summary := scan(codeqlResult(t, "actions/untrusted-checkout/high", "Checks out 100% of a fork,\nthen runs it", ".github/workflows/x.yml", 3))
	if ok {
		t.Errorf("a run that found something passed:\n%s", out)
	}
	if want := "::error file=.github/workflows/x.yml,line=3,title=CodeQL actions/untrusted-checkout/high::Checks out 100%25 of a fork,%0Athen runs it"; !strings.Contains(out, want) {
		t.Errorf("the finding was not an error where it is, escaped as a workflow command needs; want %q in:\n%s", want, out)
	}
	if !strings.Contains(summary, "## CodeQL found 1 finding(s)") || !strings.Contains(summary, "`.github/workflows/x.yml:3`") {
		t.Errorf("the run's summary does not list the finding:\n%s", summary)
	}

	if ok, out, _ := scan("", codeqlResult(t, "actions/a", "m", "a.yml", 1)+","+codeqlResult(t, "actions/b", "m", "b.yml", 2)); ok || strings.Count(out, "::error file=") != 2 {
		t.Errorf("findings in a second results file, two of them, were not both errors:\n%s", out)
	}

	if ok, out, _ := scan(); ok || !strings.Contains(out, "CodeQL wrote no results") {
		t.Errorf("a run that wrote no SARIF passed, or did not say why:\n%s", out)
	}
}
