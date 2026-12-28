package repo

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// An update that left one of Renovate's pull requests is found by what the
// branch's commit says it holds, held against what Renovate means it to hold.
// Renovate rewrites the description and keeps the commit, so whoever approved
// #1234 would have let in an update it no longer named (#1398).
//
// The commit says it in the words .github/renovate.json gives it, filled in
// here as Renovate fills them, so the two cannot drift apart. A commit from
// before it said so is built again where more than one update is in it. One
// Renovate says somebody else has added to is theirs, and so is a fork's.
func TestAnUpdateThatLeftAPullRequestIsFound(t *testing.T) {
	light(t)
	type update struct{ Name, Value, Digest, File string }
	var settings struct {
		Body string `json:"commitBody"`
	}
	repository(t).JSONInto(t, deliveries.UpdatesPath, &settings)
	each := regexp.MustCompile(`(?s)^\{\{#each upgrades\}\}(.*)\{\{/each\}\}$`).FindStringSubmatch(settings.Body)
	if each == nil {
		t.Fatalf("%s has a commit say %q, which is not a line for each update", deliveries.UpdatesPath, settings.Body)
	}
	says := func(updates ...update) string {
		said := "fix(deps): update a thing\n\n"
		for _, u := range updates {
			said += strings.NewReplacer("{{{depName}}}", u.Name, "{{{newValue}}}", u.Value, "{{{newDigest}}}", u.Digest, "{{{packageFile}}}", u.File).Replace(each[1])
		}
		if strings.Contains(said, "{{") {
			t.Fatalf("%s has a commit say %q, and this test fills in less than that", deliveries.UpdatesPath, settings.Body)
		}
		return said
	}
	write := func(file, body string) {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	action := update{"actions/setup-go", "v7.1.0", "d8cbb80", ".github/workflows/setup-go/action.yml"}
	module := update{"golang.org/x/crypto", "v0.62.0", "", "tests/go/go.mod"}
	digest := update{"k8s.io/kube-openapi", "", "bbbbbbb", "tests/go/go.mod"}
	other := module
	other.File = "scripts/procurement/go.mod"
	for name, c := range map[string]struct {
		meant  []update
		commit string
		result string
		owner  string
		found  bool
		says   string
	}{
		"it holds what it names":              {[]update{action, module, digest}, says(action, module, digest), "", "o/r", false, ""},
		"an update left":                      {[]update{module, digest}, says(action, module, digest), "", "o/r", true, "actions/setup-go v7.1.0 d8cbb80 in .github/workflows/setup-go/action.yml"},
		"one known by its commit alone left":  {[]update{action, module}, says(action, module, digest), "", "o/r", true, "k8s.io/kube-openapi bbbbbbb in tests/go/go.mod"},
		"one left one file and not the other": {[]update{module}, says(module, other), "", "o/r", true, "in scripts/procurement/go.mod"},
		"only one is left":                    {[]update{module}, says(action, module), "", "o/r", true, "actions/setup-go"},
		"a commit that says nothing":          {[]update{action, module}, "fix(deps): update a thing", "", "o/r", true, "does not say what it holds"},
		"one update that says nothing":        {[]update{action}, "fix(deps): update a thing", "", "o/r", false, ""},
		"somebody else added to it":           {[]update{module}, says(action, module), "pr-edited", "o/r", false, ""},
		"a fork's branch of the same name":    {[]update{module}, says(action, module), "", "fork/r", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			text := func(v any) string {
				body, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(body)
			}
			meant := []map[string]string{}
			for _, u := range c.meant {
				one := map[string]string{"depName": u.Name, "packageFile": u.File}
				for field, value := range map[string]string{"newValue": u.Value, "newDigest": u.Digest} {
					if value != "" {
						one[field] = value
					}
				}
				meant = append(meant, one)
			}
			report := t.TempDir() + "/report.json"
			write(report, fmt.Sprintf(`{"repositories":{"o/r":{"branches":[{"branchName":"renovate/tools","result":%q,"upgrades":%s}]}}}`, c.result, text(meant)))
			run := parsed.Run{Env: []string{"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r",
				"COMMIT=" + text(map[string]string{"message": c.commit}),
				"PULLS=" + fmt.Sprintf(`[{"number":7,"head":{"ref":"renovate/tools","sha":"abc","repo":{"full_name":%q}}}]`, c.owner),
				"PATH=" + fakeTools(t, map[string]string{"curl": `case "${!#}" in */git/commits/abc) printf '%s' "$COMMIT" ;; *) printf '%s' "$PULLS" ;; esac`})}}
			out, errs, err := repository(t).Invoke(run, "bash", parsed.Here("scripts/tasks/update/left-behind.sh"), report)
			if err != nil {
				t.Fatalf("%v\n%s%s", err, out, errs)
			}
			want := "[]"
			if c.found {
				want = `["renovate/tools"]`
			}
			if got := strings.TrimSpace(string(out)); got != want {
				t.Errorf("builds again %s, want %s\n%s", got, want, errs)
			}
			if c.found && !(strings.Contains(string(errs), "#7") && strings.Contains(string(errs), c.says)) {
				t.Errorf("does not say %q of #7:\n%s", c.says, errs)
			}
		})
	}
	t.Run("a report that names no branch", func(t *testing.T) {
		report := t.TempDir() + "/report.json"
		write(report, `{"repositories":{"o/r":{}}}`)
		run := parsed.Run{Env: []string{"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r",
			`PULLS=[{"number":7,"head":{"ref":"renovate/tools","sha":"abc","repo":{"full_name":"o/r"}}}]`,
			"PATH=" + fakeTools(t, map[string]string{"curl": `printf '%s' "$PULLS"`})}}
		if out, errs, err := repository(t).Invoke(run, "bash", parsed.Here("scripts/tasks/update/left-behind.sh"), report); err == nil {
			t.Errorf("a pull request is open and nothing says what it is meant to hold, and that passed:\n%s%s", out, errs)
		}
	})
}
