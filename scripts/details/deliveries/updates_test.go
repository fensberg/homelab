package deliveries

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAReportIsReadWithWhereEachVersionIs(t *testing.T) {
	file := filepath.Join(t.TempDir(), "report.json")
	for body, want := range map[string]int{
		`{"repositories":{"r":{"packageFiles":{"npm":[{"packageFile":"a.json","deps":[{"depName":"a","lockedVersion":"1"},{"depName":"b"}]}]}}}}`: 2,
		`{"repositories":{}}`: 0,
		`{`:                   0,
	} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := Reading(file)
		if len(got) != want || (err == nil) != (want > 0) {
			t.Fatalf("%s: %v, %v", body, got, err)
		}
		if want > 0 && (got[0].Manager != "npm" || got[0].File != "a.json" || got[0].Name != "a" || got[0].Locked != "1") {
			t.Errorf("%+v", got[0])
		}
	}
	if _, err := Reading(file + ".gone"); err == nil {
		t.Error("a report that is not there is no error")
	}
}

// Renovate takes an empty list for a match on nothing, so what a rule does not
// match on is not in it.
func TestARuleSaysOnlyWhatItSays(t *testing.T) {
	rules, err := RulesIn([]byte(`{"packageRules":[{"matchDepNames":["a"],"enabled":false}]}`))
	if err != nil || len(rules) != 1 {
		t.Fatalf("%s, %v", rules, err)
	}
	var r Rule
	if err := json.Unmarshal(rules[0], &r); err != nil || r.On == nil || *r.On {
		t.Fatalf("%+v, %v", r, err)
	}
	if body, err := json.Marshal(r); err != nil || string(body) != string(rules[0]) {
		t.Errorf("%s, %v", body, err)
	}
	if _, err := RulesIn([]byte("{")); err == nil {
		t.Error("settings that are no JSON are no error")
	}
}
