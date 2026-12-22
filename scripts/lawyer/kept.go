package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"homelab/details/console"
	"homelab/details/ghapi"
)

// kept is one setting of the repository's that nothing in management/estate
// sets, and what it is meant to be.
type kept struct {
	// says is the setting as GitHub's own page names it, or near enough to
	// find it by: it is what an issue tells the operator to look at.
	says string
	// at is where GitHub answers for it, under /repos/<owner>/<name>, and
	// field the way to it in the answer.
	at, field string
	want      any
}

// keptByHand is every one. The repository itself is here and not declared in
// OpenTofu because a resource that is the repository can delete it, with
// everything the estate is built from; and the approval of an outside
// contributor's workflows because the provider has no word for it (#833).
//
// Changing one is a change here first, and then by hand at GitHub. Read
// every night and never set: the night only reports.
var keptByHand = []kept{
	{"Approval for running fork pull request workflows from contributors", "/actions/permissions/fork-pr-contributor-approval", "approval_policy", "all_external_contributors"},
	{"Secret scanning", "", "security_and_analysis.secret_scanning.status", "enabled"},
	{"Secret scanning: push protection", "", "security_and_analysis.secret_scanning_push_protection.status", "enabled"},
	{"Visibility", "", "visibility", "public"},
	{"Archived", "", "archived", false},
	{"Default branch", "", "default_branch", "main"},
	{"Who may open a pull request", "", "pull_request_creation_policy", "collaborators_only"},
	{"Issues", "", "has_issues", true},
	{"Projects", "", "has_projects", true},
	{"Wikis", "", "has_wiki", true},
	{"Discussions", "", "has_discussions", true},
	{"Pages", "", "has_pages", false},
	{"Allow merge commits", "", "allow_merge_commit", true},
	{"Allow squash merging", "", "allow_squash_merge", true},
	{"Allow rebase merging", "", "allow_rebase_merge", true},
	{"Allow auto-merge", "", "allow_auto_merge", false},
	{"Always suggest updating pull request branches", "", "allow_update_branch", false},
	{"Automatically delete head branches", "", "delete_branch_on_merge", true},
	{"Require contributors to sign off on web-based commits", "", "web_commit_signoff_required", false},
}

// notKept is every setting that is not what it is meant to be, by name and
// never by value. One GitHub does not answer for is said as that: an answer
// that is missing is not an answer that agrees.
func (s sourceControl) notKept(settings []kept) ([]string, error) {
	token, err := s.app.Token(time.Now())
	if err != nil {
		return nil, fmt.Errorf("signing in as the estate's App: %w", err)
	}
	answers := map[string]map[string]any{}
	var out []string
	for _, k := range settings {
		if _, asked := answers[k.at]; !asked {
			answers[k.at], err = ghapi.Get[map[string]any](sourceControlBase, token, "/repos/"+s.owner+"/"+s.repository+k.at)
			if err != nil {
				return nil, fmt.Errorf("asking GitHub for %q: %w", k.says, err)
			}
		}
		var got any = answers[k.at]
		for _, name := range strings.Split(k.field, ".") {
			within, _ := got.(map[string]any)
			got = within[name]
		}
		switch got {
		case k.want:
		case nil:
			out = append(out, k.says+": GitHub did not say what it is")
		default:
			out = append(out, k.says+": not what scripts/lawyer/kept.go says it is")
		}
	}
	return out, nil
}

// drift says everything about the estate that is not as it is declared, and
// fails when there is anything: what a converge would change, and each
// setting kept by hand that is no longer what it was. It changes nothing.
//
// Both are looked at whatever the first finds, so one night says all of it.
func (e *estate) drift(source sourceControl) error {
	shown, err := e.shownPlan("estate.tfplan")
	if err != nil {
		return err
	}
	found, err := plannedChanges([]byte(shown))
	if err != nil {
		return err
	}
	byHand, err := source.notKept(keptByHand)
	found = append(found, byHand...)
	for _, line := range found {
		console.Warn(line)
	}
	if said := sayDrift(found); said != nil || err != nil {
		return errors.Join(err, said)
	}
	if len(found) > 0 {
		return fmt.Errorf("%d thing(s) in the estate are not as they are declared, listed above. Nothing was changed", len(found))
	}
	console.Ok("the estate is as it is declared")
	return nil
}

// sayDrift hands what was found to the next job of a workflow, as the output
// `drift`: one JSON list, on one line, empty when there is nothing. Outside
// a workflow there is nobody to hand it to.
func sayDrift(found []string) error {
	list, err := json.Marshal(append([]string{}, found...))
	if err != nil {
		return err
	}
	return console.HandOn("drift", string(list))
}
