package harness

import "testing"

// What the site asks is read off the scrape, whole: the address handed to
// the exporter has a query of its own, and half of it is another question.
func TestProbedAddressesReadsWhatTheExporterIsHanded(t *testing.T) {
	const body = `{"status": "success", "data": {"activeTargets": [
	  {"labels": {"job": "scheduled", "instance": "nightly.yml"},
	   "scrapeUrl": "http://exporter.example.invalid:7979/probe?module=runs&target=https%3A%2F%2Fapi.example.invalid%2Fnightly.yml%2Fruns%3Fevent%3Dschedule%26per_page%3D1"},
	  {"labels": {"job": "other", "instance": "x"}, "scrapeUrl": "http://192.0.2.10/metrics"}
	]}}`
	got, err := ProbedAddresses([]byte(body), "scheduled")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://api.example.invalid/nightly.yml/runs?event=schedule&per_page=1"; len(got) != 1 || got["nightly.yml"] != want {
		t.Errorf("read %v, want nightly.yml asked for %s and nothing of another job", got, want)
	}
}

func TestProbedAddressesRefusesWhatItCannotRead(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":       `not json`,
		"a failed list":  `{"status": "error"}`,
		"no address":     `{"status": "success", "data": {"activeTargets": [{"labels": {"job": "scheduled", "instance": "a"}, "scrapeUrl": "http://192.0.2.10/probe"}]}}`,
		"no instance":    `{"status": "success", "data": {"activeTargets": [{"labels": {"job": "scheduled"}, "scrapeUrl": "http://192.0.2.10/probe?target=a"}]}}`,
		"a broken place": `{"status": "success", "data": {"activeTargets": [{"labels": {"job": "scheduled", "instance": "a"}, "scrapeUrl": "http://[broken"}]}}`,
	} {
		if got, err := ProbedAddresses([]byte(body), "scheduled"); err == nil {
			t.Errorf("%s was read as %v", name, got)
		}
	}
}

// Only a count of none is a workflow that has never run. A refusal is JSON
// too, and read as none it would excuse the gap it is the cause of.
func TestNeverRanTakesOnlyACountOfNone(t *testing.T) {
	for name, tc := range map[string]struct {
		body  string
		never bool
		fails bool
	}{
		"no run":     {`{"total_count": 0, "workflow_runs": []}`, true, false},
		"some runs":  {`{"total_count": 3, "workflow_runs": [{}]}`, false, false},
		"a refusal":  {`{"message": "API rate limit exceeded"}`, false, true},
		"not JSON":   {`<html>`, false, true},
		"not a list": {`{"total_count": null}`, false, true},
	} {
		never, err := NeverRan([]byte(tc.body))
		if never != tc.never || (err != nil) != tc.fails {
			t.Errorf("%s: never ran %t, error %v; want %t, error %t", name, never, err, tc.never, tc.fails)
		}
	}
}
