package repo

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every lane the gate reads stops when the first job fails. Waiting for it is
// not enough: a lane runs unless it was cancelled.
func TestEveryLaneWaitsForTheOrder(t *testing.T) {
	light(t)
	const first = "main-failing"
	type job struct {
		Needs any    `yaml:"needs"`
		If    string `yaml:"if"`
	}
	var workflow struct {
		Jobs map[string]job `yaml:"jobs"`
	}
	repository(t).YAMLInto(t, filepath.ToSlash(filepath.Join(".github", "workflows", "pr-validation.yml")), &workflow)
	lanes, _ := workflow.Jobs["tests-passed"].Needs.([]any)
	if len(lanes) < 15 {
		t.Fatalf("the gate reads %v, so this read the wrong job", lanes)
	}
	for _, lane := range lanes {
		name := lane.(string)
		// The first job itself, the queue's comparison, which a failure skips,
		// and the count of the shards, which starts beside the first.
		if name == first || name == "already-tested" || name == "shards" {
			continue
		}
		needs, _ := workflow.Jobs[name].Needs.([]any)
		stops := strings.Contains(workflow.Jobs[name].If, "needs."+first+".result == 'success'") ||
			strings.Contains(workflow.Jobs[name].If, "needs."+first+".outputs.removal == 'true'")
		if !slices.Contains(needs, any(first)) || !stops {
			t.Errorf("%s starts though a version was not ordered: it needs %v, if %s", name, needs, workflow.Jobs[name].If)
		}
	}
}
