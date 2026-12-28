package repo

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// An update that left one of Renovate's pull requests is found by what the
// branch's commit says it holds, held against what Renovate has decided it
// holds. That is asked before anything is written, and the branch is then
// built from main. Whoever approved #1234 would have let in an update it no
// longer named (#1398).
//
// The commit says it in the words .github/renovate.json gives it, filled in
// here as Renovate fills them, so the two cannot drift apart. A commit from
// before it said so is built again where more than one update is in it. One
// that somebody else has added to is theirs, and so is a fork's.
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
		others string
		owner  string
		found  bool
		says   string
	}{
		"one still waits its week":            {[]update{module}, says(module, update{"young", "2", "", "f"}), "", "o/r", true, "young 2 in f"},
		"it holds what it names":              {[]update{action, module, digest}, says(action, module, digest), "", "o/r", false, ""},
		"an update left":                      {[]update{module, digest}, says(action, module, digest), "", "o/r", true, "actions/setup-go v7.1.0 d8cbb80 in .github/workflows/setup-go/action.yml"},
		"one known by its commit alone left":  {[]update{action, module}, says(action, module, digest), "", "o/r", true, "k8s.io/kube-openapi bbbbbbb in tests/go/go.mod"},
		"one left one file and not the other": {[]update{module}, says(module, other), "", "o/r", true, "in scripts/procurement/go.mod"},
		"only one is left":                    {[]update{module}, says(action, module), "", "o/r", true, "actions/setup-go"},
		"a commit that says nothing":          {[]update{action, module}, "fix(deps): update a thing", "", "o/r", true, "does not say what it holds"},
		"one update that says nothing":        {[]update{action}, "fix(deps): update a thing", "", "o/r", false, ""},
		"somebody else added to it":           {[]update{module, digest}, says(action, module, digest), `,{"author":{"login":"a-person"},"commit":{"message":"mend it"}}`, "o/r", false, ""},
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
			// Beside them, one that waits its week and one of another branch.
			files := []any{}
			for _, u := range append(slices.Clone(c.meant), update{"young", "2", "", "f"}, update{"elsewhere", "2", "", "f"}) {
				one := map[string]any{"branchName": "renovate/tools"}
				for field, value := range map[string]string{"newValue": u.Value, "newDigest": u.Digest} {
					if value != "" {
						one[field] = value
					}
				}
				switch u.Name {
				case "young":
					one["pendingChecks"] = true
				case "elsewhere":
					one["branchName"] = "renovate/other"
				}
				files = append(files, map[string]any{"packageFile": u.File, "deps": []any{map[string]any{"depName": u.Name, "updates": []any{one}}}})
			}
			report := t.TempDir() + "/report.json"
			write(report, `{"repositories":{"o/r":{"packageFiles":{"a-kind":`+text(files)+`}}}}`)
			run := parsed.Run{Env: []string{"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r",
				"COMMITS=" + `[{"author":{"login":"renovate"},"commit":` + text(map[string]string{"message": c.commit}) + `}` + c.others + `]`,
				"PULLS=" + fmt.Sprintf(`[{"number":7,"user":{"login":"renovate"},"head":{"ref":"renovate/tools","repo":{"full_name":%q}}}]`, c.owner),
				"PATH=" + fakeTools(t, map[string]string{"curl": `case "${!#}" in */pulls/7/commits*) printf '%s' "$COMMITS" ;; *) printf '%s' "$PULLS" ;; esac`})}}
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
		write(report, `{"repositories":{"o/r":{"packageFiles":{"a-kind":[{"packageFile":"f","deps":[{"depName":"b","updates":[{"newValue":"2"}]}]}]}}}}`)
		run := parsed.Run{Env: []string{"GITHUB_TOKEN=reads", "GITHUB_REPOSITORY=o/r", "PATH=" + fakeTools(t, map[string]string{"curl": `echo '[]'`})}}
		if out, errs, err := repository(t).Invoke(run, "bash", parsed.Here("scripts/tasks/update/left-behind.sh"), report); err == nil {
			t.Errorf("nothing says which branch an update is in, and that passed:\n%s%s", out, errs)
		}
	})
}
