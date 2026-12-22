package repo

import (
	"strings"
	"testing"
)

// estateDriftTask keeps the one issue the estate's drift opens (#535, #894).
const estateDriftTask = "report/estate-drift.sh"

// A night the estate has drifted opens one issue naming each thing, or adds
// to the one open; a night it has not closes it; and a night that could not
// look says that, and never that nothing was found.
func TestTheNightKeepsOneIssueOpenWhileTheEstateHasDrifted(t *testing.T) {
	light(t)
	root := repository(t).CopyOf(t, "scripts/tasks/"+estateDriftTask)
	night := func(env ...string) map[string]string {
		t.Helper()
		return whatANightDid(t, root, estateDriftTask, env...)
	}
	const drifted = `DRIFT=["module.repository[\"r\"].a_rule.this: update (method)","Wikis: not as declared"]`

	if did := night("RESULT=success", "DRIFT=[]"); len(did) != 0 {
		t.Errorf("a night that found nothing with no issue open did %v, want nothing", did)
	}
	if did := night("RESULT=success", "DRIFT=[]", "OPEN=12"); did["close-number"] != "12" {
		t.Errorf("a night that found nothing left the open issue open: %v", did)
	}

	did := night("RESULT=failure", drifted)
	for _, want := range []string{"- `module.repository[\"r\"].a_rule.this: update (method)`", "- `Wikis: not as declared`", "https://example.invalid/run"} {
		if !strings.Contains(did["create-body"], want) {
			t.Errorf("the issue does not say %q:\n%s", want, did["create-body"])
		}
	}
	if did := night("RESULT=failure", drifted, "OPEN=12"); did["comment-number"] != "12" || !strings.Contains(did["comment-body"], "Wikis") || did["create-title"] != "" {
		t.Errorf("a second night did not add to the issue open: %v", did)
	}

	for _, found := range []string{"DRIFT=", "DRIFT=[]"} {
		if did := night("RESULT=failure", found); !strings.Contains(did["create-body"], "could not finish") {
			t.Errorf("a night that could not look (%s) does not say so:\n%s", found, did["create-body"])
		}
	}
	for _, r := range []string{"cancelled", "skipped"} {
		if did := night("RESULT="+r, "OPEN=12"); len(did) != 0 {
			t.Errorf("a night that finished as %s did %v; it says nothing about the estate", r, did)
		}
	}
}
