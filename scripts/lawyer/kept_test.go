package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/console"
	"homelab/details/ghapi/ghapitest"
)

// gitHub is a source control that answers each address with what is given
// for it, and refuses every other.
func gitHub(t *testing.T, answers map[string]string) sourceControl {
	t.Helper()
	base, credential := ghapitest.Server(t, func(w http.ResponseWriter, r *http.Request) {
		body, known := answers[r.URL.Path]
		if !known {
			w.WriteHeader(http.StatusForbidden)
			body = `{"message":"Resource not accessible by integration"}`
		}
		_, _ = w.Write([]byte(body))
	})
	old := sourceControlBase
	sourceControlBase = base
	t.Cleanup(func() { sourceControlBase = old })
	c := validConfig()
	c.SourceControl.AppCredential = credential
	s, err := c.sourceControl()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const (
	theRepository   = "/repos/example/homelab"
	theForkApproval = theRepository + "/actions/permissions/fork-pr-contributor-approval"

	asItIsKept = `{"visibility":"public","archived":false,"default_branch":"main","pull_request_creation_policy":"collaborators_only",
		"has_issues":true,"has_projects":true,"has_wiki":true,"has_discussions":true,"has_pages":false,
		"allow_merge_commit":true,"allow_squash_merge":true,"allow_rebase_merge":true,"allow_auto_merge":false,
		"allow_update_branch":false,"delete_branch_on_merge":true,"web_commit_signoff_required":false,
		"security_and_analysis":{"secret_scanning":{"status":"enabled"},"secret_scanning_push_protection":{"status":"enabled"}}}`
	approvalAsItIsKept = `{"approval_policy":"all_external_contributors"}`
)

// Every setting kept by hand is compared, one that differs is said by its
// name and never its value, and one GitHub leaves out is never read as one
// that agrees.
func TestASettingKeptByHandThatChangedIsSaidByNameAndNeverByValue(t *testing.T) {
	s := gitHub(t, map[string]string{theRepository: asItIsKept, theForkApproval: approvalAsItIsKept})
	if got, err := s.notKept(keptByHand); err != nil || len(got) != 0 {
		t.Errorf("a repository set as it is kept was said to differ: %v, %v", got, err)
	}

	changed := strings.NewReplacer(`"has_wiki":true`, `"has_wiki":false`, `"secret_scanning_push_protection":{"status":"enabled"}`, `"x":{}`).Replace(asItIsKept)
	s = gitHub(t, map[string]string{theRepository: changed, theForkApproval: `{"approval_policy":"a-value-it-holds"}`})
	got, err := s.notKept(keptByHand)
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(got, "\n")
	for _, want := range []string{"Wikis: not what", "push protection: GitHub did not say", "workflows from contributors: not what"} {
		if !strings.Contains(said, want) {
			t.Errorf("nothing says %q:\n%s", want, said)
		}
	}
	if len(got) != 3 || strings.Contains(said, "a-value-it-holds") {
		t.Errorf("three settings changed, and this was said:\n%s", said)
	}

	s = gitHub(t, map[string]string{theRepository: asItIsKept})
	if _, err := s.notKept(keptByHand); err == nil || !strings.Contains(err.Error(), "fork pull request workflows") {
		t.Errorf("a setting GitHub refused to answer for was read as kept: %v", err)
	}
	s.app.Key = []byte("not a key")
	if _, err := s.notKept(keptByHand); err == nil || !strings.Contains(err.Error(), "signing in as the estate's App") {
		t.Errorf("a sign-in that cannot be made: %v", err)
	}
}

// The night fails when anything differs, hands on everything it found, both
// what a converge would change and what is kept by hand, and changes nothing.
func TestTheNightFailsOnAnyDriftAndHandsOnAllOfIt(t *testing.T) {
	wiki := strings.Replace(asItIsKept, `"has_wiki":true`, `"has_wiki":false`, 1)
	for name, c := range map[string]struct {
		plan, repository string
		refused          bool
		says, hands      string
	}{
		"nothing differs":          {aPlanThatChangesNothing, asItIsKept, false, "", "drift=[]\n"},
		"the plan would change it": {aPlan, asItIsKept, false, "4 thing(s)", `"thing.changed: update (secret)"`},
		"a setting kept by hand":   {aPlanThatChangesNothing, wiki, false, "1 thing(s)", `"Wikis: not what scripts/lawyer/kept.go says it is"`},
		"both":                     {aPlan, wiki, false, "5 thing(s)", `"Wikis: `},
		"GitHub refuses to answer": {aPlan, asItIsKept, true, "asking GitHub for", `"thing.gone: delete"`},
	} {
		asked := tofuStandIn(t, c.plan)
		out := filepath.Join(t.TempDir(), "output")
		t.Setenv(console.OutputVariable, out)
		answers := map[string]string{theRepository: c.repository, theForkApproval: approvalAsItIsKept}
		if c.refused {
			delete(answers, theForkApproval)
		}
		e, calls := fakeEstate(t)
		e.dir = t.TempDir()
		err := e.drift(gitHub(t, answers))
		if (c.says == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: want an error saying %q, got %v", name, c.says, err)
		}
		handed, _ := os.ReadFile(out)
		if !strings.Contains(string(handed), c.hands) || strings.Count(string(handed), "\n") != 1 {
			t.Errorf("%s: handed on %q, which does not say %q on one line", name, handed, c.hands)
		}
		if len(*calls) != 0 || strings.Contains(asked(), "apply") {
			t.Errorf("%s: the night changed something: %v\n%s", name, *calls, asked())
		}
	}
	tofuStandIn(t, "not a plan")
	e, _ := fakeEstate(t)
	e.dir = t.TempDir()
	if err := e.drift(sourceControl{}); err == nil {
		t.Error("something that is not a plan was read as an estate with no drift")
	}
	t.Setenv(console.OutputVariable, filepath.Join(t.TempDir(), "no", "such", "place"))
	if err := sayDrift(nil); err == nil {
		t.Error("what was found could not be handed on, and nothing said so")
	}
	t.Setenv(console.OutputVariable, "")
	if err := sayDrift([]string{"x"}); err != nil {
		t.Errorf("at a terminal there is nobody to hand it to, and that failed: %v", err)
	}
}

const aPlanThatMakesEnvironments = `{"format_version":"1.2","resource_changes":[
  {"address":"env[\"vault\"]","mode":"managed","type":"github_repository_environment","change":{"actions":["create"],"after":{"environment":"vault","repository":"homelab"}}},
  {"address":"env[\"new\"]","mode":"managed","type":"github_repository_environment","change":{"actions":["create"],"after":{"environment":"new","repository":"homelab"}}},
  {"address":"env[\"kept\"]","mode":"managed","type":"github_repository_environment","change":{"actions":["no-op"],"after":{"environment":"kept","repository":"homelab"}}},
  {"address":"main[\"vault\"]","mode":"managed","type":"github_repository_environment_deployment_policy","change":{"actions":["create"],"after":{"environment":"vault","repository":"homelab","branch_pattern":"main"}}},
  {"address":"other[\"vault\"]","mode":"managed","type":"github_repository_environment_deployment_policy","change":{"actions":["create"],"after":{"environment":"vault","repository":"homelab","branch_pattern":"not there"}}}
]}`

// An environment made by hand is taken with the branch it is held to, and
// what the repository lacks is left for the apply to make.
func TestAStandingEnvironmentIsAdoptedWithItsBranch(t *testing.T) {
	s := gitHub(t, map[string]string{
		theRepository + "/environments":                                  `{"environments":[{"name":"vault"}]}`,
		theRepository + "/environments/vault/deployment-branch-policies": `{"branch_policies":[{"id":7,"name":"main"}]}`,
	})
	got, err := standingEnvironments([]byte(aPlanThatMakesEnvironments), s)
	if err != nil {
		t.Fatal(err)
	}
	want := []adoption{{`env["vault"]`, "homelab:vault"}, {`main["vault"]`, "homelab:vault:7"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("adopted %v, want %v", got, want)
	}

	tofuStandIn(t, aPlanThatMakesEnvironments)
	e, _ := fakeEstate(t)
	e.dir = t.TempDir()
	if err := e.adoptSourceControl(s); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(filepath.Join(e.dir, adoptionsFile))
	if !strings.Contains(string(written), "import {\n  to = main[\"vault\"]\n  id = \"homelab:vault:7\"\n}\n") {
		t.Errorf("the branch was not adopted:\n%s", written)
	}

	for name, answers := range map[string]map[string]string{
		"the environments are refused": {},
		"their branches are refused":   {theRepository + "/environments": `{"environments":[{"name":"vault"}]}`},
	} {
		if err := e.adoptSourceControl(gitHub(t, answers)); err == nil {
			t.Errorf("%s, and that was read as none standing", name)
		}
	}
	if _, err := standingEnvironments([]byte(strings.Replace(aPlanThatMakesEnvironments, `"environment":"new",`, "", 1)), &whatStands{}); err == nil {
		t.Error("an environment planned without a name was not refused")
	}
	if _, err := standingEnvironments([]byte("not a plan"), &whatStands{err: errors.New("asked")}); err == nil {
		t.Error("something that is not a plan was read as one that makes nothing")
	}
	s.app.Key = []byte("not a key")
	if _, err := s.environments("homelab"); err == nil || !strings.Contains(err.Error(), "signing in as the estate's App") {
		t.Errorf("a sign-in that cannot be made: %v", err)
	}
}

// A check that writes nothing takes no lock, so one stopped part-way leaves
// none behind to refuse the next converge. Anything else that plans takes it.
func TestOnlyACheckForDriftPlansWithoutTheStatesLock(t *testing.T) {
	for _, unlocked := range []bool{true, false} {
		asked := tofuStandIn(t, aPlanThatChangesNothing)
		e, _ := fakeEstate(t)
		e.dir, e.unlocked = t.TempDir(), unlocked
		if _, err := e.shownPlan("estate.tfplan"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(asked(), "-lock=false"); got != unlocked {
			t.Errorf("unlocked is %v, and tofu was asked\n%s", unlocked, asked())
		}
	}
}
