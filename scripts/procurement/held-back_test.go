package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/details/suppliers"
)

// What waits for something of ours is handed on with what it waits for, and a
// serious flaw with no fix as waiting for nothing of ours.
func TestWhatIsHeldBackIsHandedOnWithWhatHoldsIt(t *testing.T) {
	tool := pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases, File: versionsPath}
	none := func(pinned, []version) ([]string, error) { return nil, nil }
	limits := runBy(tool, map[string]string{"T": "o/tool"}, deliveries.Carried{Runs: map[string]deliveries.Range{"T": {Oldest: "1.4", Newest: "1.5"}}})
	lines := habits{group: "tool", closest: sameMinor, byLines: true, limits: limits}
	open := func(severity string) string { return "[" + advisory("GHSA-open", severity, ">= 1.5.0", "") + "]" }
	for name, c := range map[string]struct {
		h                    habits
		advisories, versions string
		want                 string
	}{
		"what Talos does not run":      {lines, "[]", came("v1.7.0", "v1.6.0", "v1.5.0"), "[{Talos tool 1.7.0}]"},
		"the same, still in its week":  {lines, "[]", came("v1.6.0@2026-12-19", "v1.5.0"), "[]"},
		"what Talos runs":              {lines, "[]", came("v1.5.1", "v1.5.0"), "[]"},
		"a serious flaw nothing mends": {habits{closest: sameMajor}, open("high"), came("v1.5.0"), "[{ tool 1.5.0: GHSA-open}]"},
		"a lesser one":                 {habits{closest: sameMajor}, open("medium"), came("v1.5.0"), "[]"},
		"one it goes back from":        {habits{closest: sameMajor, tool: true}, open("high"), came("v1.5.0", "v1.4.9"), "[]"},
	} {
		got, err := lookUp(tool, aShop(c.advisories, c.versions, nil), c.h, none)
		if err != nil || fmt.Sprint(got.held) != c.want {
			t.Errorf("%s: %v, %v, want %s", name, got.held, err, c.want)
		}
	}
	chart := func(runs map[string]string) carrier {
		return carrier{Name: "ghcr.io/o/chart", At: "1.0.0", File: "a.yaml",
			holds: func(v string) ([]reference, error) {
				if runs[v] == "" {
					return nil, needsOther{">= 1.38.0-0", "v1.37.1"}
				}
				return flux.ImagesRunBy("image: a/tool:" + runs[v]), nil
			},
			later: func() ([]published, error) { return undated("1.1.0", "1.2.0"), nil }}
	}
	for name, c := range map[string]struct {
		runs map[string]string
		want string
	}{
		"a chart that needs a newer Kubernetes": {map[string]string{"1.0.0": "1.4.0"}, "[{Kubernetes chart chart 1.2.0}]"},
		"a chart nothing mends":                 {map[string]string{"1.0.0": "1.5.0", "1.1.0": "1.5.0", "1.2.0": "1.5.0"}, "[{ chart 1.0.0: GHSA-open}]"},
	} {
		l := aShop(open("high"), came(), nil)
		l.entries = []suppliers.Announced{{Of: "docker.io/a/tool", Project: "o/tool"}}
		got, err := lookInto(chart(c.runs), l, "chart", "")
		if err != nil || fmt.Sprint(got.held) != c.want {
			t.Errorf("%s: %v, %v, want %s", name, got.held, err, c.want)
		}
	}
}

func TestWhatIsHeldBackIsWrittenOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "held.json")
	rules := told{Ours: map[string]string{"Go": "1.26.12"}, HeldBack: []heldBack{{"Go", "b"}, {"Go", "a"}, {"Go", "b"}, {"", "c"}}}
	if err := errors.Join(rules.writeHeld(file), rules.writeHeld("")); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(file)
	if want := `{"ours":{"Go":"1.26.12"},"held":[{"by":"","what":"c"},{"by":"Go","what":"a"},{"by":"Go","what":"b"}]}`; err != nil || string(body) != want {
		t.Errorf("%s, %v, want %s", body, err, want)
	}
	if err := (told{}).writeHeld(file); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(file); string(body) != `{"ours":null,"held":[]}` {
		t.Errorf("nothing held is written as %s", body)
	}
	if err := rules.writeHeld(filepath.Join(file, "x")); err == nil {
		t.Error("it could not be written, and that is no error")
	}
}
