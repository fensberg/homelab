package repo

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/tests/parsed"
)

// issueForm is one of GitHub's issue forms, as far as an issue is held to it.
type issueForm struct {
	Type string
	Body []struct {
		Type       string
		ID         string
		Attributes struct {
			Label   string
			Options []string
		}
	}
}

// formFor is the form that files issues of a type, found by what it declares.
func formFor(t *testing.T, kind string) issueForm {
	t.Helper()
	for _, rel := range repository(t).Files(t) {
		if filepath.Dir(rel) != ".github/ISSUE_TEMPLATE" {
			continue
		}
		var form issueForm
		repository(t).YAMLInto(t, rel, &form)
		if form.Type == kind {
			return form
		}
	}
	t.Fatalf("no issue form files the type %q", kind)
	return issueForm{}
}

// offForm is how an issue differs from what its form asks for: its sections,
// in order and none empty, and one label for each answer the form offers.
func offForm(form issueForm, labels, body string) (wrong []string) {
	said := map[string]string{}
	var got, want []string
	for _, part := range strings.Split("\n"+body, "\n### ")[1:] {
		name, text, _ := strings.Cut(part, "\n")
		got = append(got, name)
		said[name] = strings.Trim(text, "-\n ")
	}
	for _, field := range form.Body {
		switch field.Type {
		case "textarea":
			want = append(want, field.Attributes.Label)
			if said[field.Attributes.Label] == "" {
				wrong = append(wrong, "nothing under "+field.Attributes.Label)
			}
		case "dropdown":
			var answers, given []string
			for _, o := range field.Attributes.Options {
				answer, _, _ := strings.Cut(o, ":")
				answers = append(answers, field.ID+":"+strings.ReplaceAll(strings.ToLower(answer), " ", "-"))
			}
			for _, l := range strings.Split(labels, ",") {
				if strings.HasPrefix(l, field.ID+":") {
					given = append(given, l)
				}
			}
			if len(given) != 1 || !slices.Contains(answers, given[0]) {
				wrong = append(wrong, "its "+field.ID+" labels are "+strings.Join(given, ", ")+", not one of "+strings.Join(answers, ", "))
			}
		}
	}
	if !slices.Equal(got, want) {
		wrong = append(wrong, "its sections are "+strings.Join(got, ", ")+", not "+strings.Join(want, ", "))
	}
	return wrong
}

// The issues a run opens carry what their form asks for. GitHub holds only
// the web page to its forms, so a script that opens one with gh is held here
// (#991).
func TestEveryIssueARunOpensIsTheOneItsFormAsksFor(t *testing.T) {
	light(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(strings.Replace(fakeIssues, `"issue list")`, `"issue list"|"run list")`, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		task string
		env  []string
		kind string
	}{
		"a cluster not at rest":            {"report/converge.sh", []string{"EXACT=waiting"}, ""},
		"a converge that may have written": {"report/converge.sh", []string{"EXACT=false"}, ""},
		"a roll stopped on a machine":      {stoppedRollTask, []string{"TOUCHED=true", "MACHINE=wk-200", "CORDONED=true"}, ""},
		"a roll that has not started":      {stoppedRollTask, []string{"TOUCHED=false"}, ""},
		"an upgrade that stopped":          {stoppedUpgradeTask, []string{"TOUCHED=true", "CORDONED=wk-200"}, ""},
		"an upgrade that has not started":  {stoppedUpgradeTask, []string{"TOUCHED="}, ""},
		"a night a mutant survives":        {mutationNightTask, []string{"RESULT=failure"}, ""},
		"an estate that has drifted":       {estateDriftTask, []string{"RESULT=failure", `DRIFT=["Wikis: not as declared"]`}, ""},
		"a version that holds others back": {heldBackTask, []string{`HELD=[{"by":"Python","at":"1.2.3","waits":["one 4.5"]}]`}, "Tech debt"},
		"a flaw with no fix":               {heldBackTask, []string{`HELD=[{"by":"","at":"","waits":["tool 1.0.0: CVE-1"]}]`}, "Tech debt"},
	} {
		form := formFor(t, cmp.Or(c.kind, "Correctness"))
		out := t.TempDir()
		root := repository(t).CopyOf(t, "scripts/tasks/"+c.task)
		run := parsed.Run{Bare: true, Env: append([]string{
			"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "OUT=" + out, "GH_TOKEN=x",
			"SHA=0123abcdef", "DETAIL=- site0: said", "WHY=HALTED: words",
			"RUN_URL=https://example.invalid/run"}, c.env...)}
		if stdout, stderr, err := root.Invoke(run, "bash", "scripts/tasks/"+c.task); err != nil {
			t.Errorf("%s: the step failed: %v\n%s%s", name, err, stdout, stderr)
			continue
		}
		read := func(file string) string {
			b, err := os.ReadFile(filepath.Join(out, file))
			if err != nil {
				t.Errorf("%s: the step opened no issue with a %s: %v", name, file, err)
			}
			return string(b)
		}
		for _, wrong := range offForm(form, read("labels"), read("body")) {
			t.Errorf("%s opens an issue its form would not: %s", name, wrong)
		}
		if got := read("edit"); !strings.HasSuffix(got, " --type "+form.Type) {
			t.Errorf("%s: the issue's type was not set to %s: gh %s", name, form.Type, got)
		}
	}
}
