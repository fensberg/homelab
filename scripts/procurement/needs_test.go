package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/flux"
)

const ourPins = deliveries.GoVersion + "=1.26.12\n" + deliveries.NodeVersion + "=24.19.0\n" + deliveries.KubernetesVersion + "=v1.37.1\n"

// One rule holds everything to what we run, whatever kind it is.
func TestEverythingIsHeldToWhatWeRun(t *testing.T) {
	rule, said, err := heldToWhatWeRun(ourPins, []byte(`{"constraints":{"python":"3.12.0"}}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(told{Held: rule, Choices: []choiceRule{{Description: "after"}}})
	want := `[{"description":"Everything is held to what we run","matchPackageNames":["*"],"constraints":{"%goMod":"\u003c=1.26.12","node":"24.19.0"},"constraintsVersioning":{"%goMod":"semver-coerced"}},{"description":"after"}]`
	if string(body) != want {
		t.Errorf("Renovate is told\n%s\nwant\n%s", body, want)
	}
	if want := "Held to what we run: Go 1.26.12, Kubernetes 1.37.1, Node 24.19.0, Python 3.12.0"; said != want {
		t.Errorf("says %q, want %q", said, want)
	}
}

// What cannot be told is said, and what can be is held even so.
func TestWhatWeRunIsNeverGuessed(t *testing.T) {
	settings := []byte(`{"constraints":{"python":"3.12.0"}}`)
	for _, key := range []string{deliveries.GoVersion, deliveries.NodeVersion, deliveries.KubernetesVersion} {
		rule, _, err := heldToWhatWeRun(strings.Replace(ourPins, key+"=", "OTHER=", 1), settings)
		if err == nil || !strings.Contains(err.Error(), "which "+called[key]+" we run is not in "+versionsPath) {
			t.Errorf("with no %s: %v", key, err)
		}
		if rule == nil || len(rule.To) == 0 {
			t.Errorf("with no %s, nothing is held to the rest: %+v", key, rule)
		}
	}
	for name, body := range map[string]string{"none": `{}`, "no version": `{"constraints":{"python":"new"}}`, "unread": `{`} {
		if _, _, err := heldToWhatWeRun(ourPins, []byte(body)); err == nil {
			t.Errorf("a Python that is %s is no error", name)
		}
	}
}

func TestWhatNobodyReadsANeedOfIsCounted(t *testing.T) {
	all := []deliveries.Dependency{
		{Name: "a", Datasource: "docker"}, {Name: "b", Datasource: "docker"}, {Name: "b", Datasource: "docker"},
		{Name: "chart", Datasource: "docker"}, {Name: "p", Datasource: "npm"}, {Name: "t", Datasource: deliveries.GitHubReleases}, {Name: "here"},
	}
	got := unread(all, []string{"npm", "go"}, map[string]bool{"chart": true})
	if want := "Nobody reads what these need, so only the checks on their own pull request can tell: 2 of docker, 1 of " + deliveries.GitHubReleases; got != want {
		t.Errorf("says %q, want %q", got, want)
	}
	if got := unread(all[4:5], []string{"npm"}, nil); got != "" {
		t.Errorf("with everything read, says %q", got)
	}
}

// A later chart that does not run on our Kubernetes is left out, is no fix,
// and is nothing to go back to.
func TestAChartThatNeedsAnotherKubernetesIsLeftOut(t *testing.T) {
	runs := map[string]string{"1.0.0": "a/front:1.0.0", "1.1.0": "a/front:1.1.0", "1.2.0": "a/front:1.2.0", "1.3.0": "", "1.4.0": ""}
	of := func(runs map[string]string) carrier {
		return carrier{Name: "chart", At: "1.0.0", File: "a.yaml",
			holds: func(v string) ([]reference, error) {
				if runs[v] == "" {
					return nil, fmt.Errorf("rendering chart %s: %w", v, needsOther{">= 1.38.0-0", "v1.37.1"})
				}
				return flux.ImagesRunBy("image: " + runs[v]), nil
			},
			later: func() ([]published, error) {
				var out []string
				for v := range runs {
					out = append(out, v)
				}
				return undated(append(out, "3.0.0-rc.1")...), nil
			}}
	}
	got, err := lookInto(of(runs), aLibrary(), "chart", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.choice == nil || got.choice.AllowedVersions != `!/^v?(?:1\.4\.0|1\.3\.0)$/` {
		t.Errorf("leaves out %+v", got.choice)
	}
	if got.rule == nil || !strings.Contains(got.rule.Force.AllowedVersions, `1\.2\.0`) {
		t.Errorf("the fix that runs here is not proposed: %+v", got.rule)
	}
	said := strings.Join(got.notes, "\n")
	if want := "Left out for chart 1.0.0: 1.4.0, 1.3.0. Each needs Kubernetes >= 1.38.0-0, and ours is 1.37.1"; !strings.Contains(said, want) || strings.Contains(said, "Not looked into") {
		t.Errorf("says %q, want %q", said, want)
	}

	// The only one that mends it does not run here.
	delete(runs, "1.2.0")
	if got, err = lookInto(of(runs), aLibrary(), "chart", ""); err != nil || got.rule != nil {
		t.Errorf("proposes a fix that does not run here: %+v, %v", got.rule, err)
	}
}

// The older version that is free of a flaw may be too old for our Kubernetes.
func TestAnOlderChartThatDoesNotRunHereIsNotNamed(t *testing.T) {
	c := carrier{Name: "chart", At: "1.0.0", File: "a.yaml",
		holds: func(v string) ([]reference, error) {
			if v == "0.9.0" {
				return nil, needsOther{"< 1.30.0-0", "v1.37.1"}
			}
			return flux.ImagesRunBy("image: a/front:" + v), nil
		},
		later: func() ([]published, error) { return undated("0.9.0", "1.0.0"), nil }}
	got, err := lookInto(c, aLibrary(), "chart", "")
	if err != nil || strings.Contains(strings.Join(got.notes, "\n"), "0.9.0") {
		t.Errorf("says %q, %v", got.notes, err)
	}
}

// The words are Helm's own, so every look asks the Helm it uses to refuse a
// chart that runs nowhere.
func TestAHelmThatRefusesInOtherWordsIsAProblem(t *testing.T) {
	refuses := func(r helmRelease) (string, error) {
		body, err := os.ReadFile(filepath.Join(r.Chart, "Chart.yaml"))
		if err != nil || !strings.Contains(string(body), "kubeVersion: ") || r.Kubernetes == "" {
			t.Errorf("handed %+v, and a chart of\n%s", r, body)
		}
		return "", fmt.Errorf("rendering: %w", needsOther{">= 9999.0.0-0", r.Kubernetes})
	}
	if err := helmRefuses(refuses); err != nil {
		t.Error(err)
	}
	for name, render := range map[string]renderFunc{
		"takes it":          func(helmRelease) (string, error) { return "kind: Pod\n", nil },
		"says it otherwise": func(helmRelease) (string, error) { return "", errors.New("too old") },
	} {
		if err := helmRefuses(render); err == nil || !strings.Contains(err.Error(), "no chart is held to our Kubernetes") {
			t.Errorf("a helm that %s: %v", name, err)
		}
	}
}

// Only the look at later versions asks for our Kubernetes: what is committed
// renders as it did.
func TestAChartIsRenderedForOurKubernetesWhereItIsAskedFor(t *testing.T) {
	tools := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *refused*) echo 'Error: chart requires kubeVersion: >= 1.38.0-0 which is incompatible with Kubernetes v1.37.1' >&2; exit 1 ;; *broken*) echo 'Error: no such chart' >&2; exit 1 ;; esac\necho \"$*\" > \"$3\"\n"
	if err := os.WriteFile(filepath.Join(tools, "bash"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	for on, want := range map[string]bool{"": false, "v1.37.1": true} {
		asked, err := renderChart(helmRelease{Name: "a", Chart: "a", Kubernetes: on})
		if err != nil || strings.Contains(asked, "--kube-version v1.37.1") != want {
			t.Errorf("for %q: asked %q, %v", on, asked, err)
		}
	}
	// What nothing runs is not looked up: a chart's own tests, unless Flux
	// runs them.
	for tests, want := range map[bool]bool{false: true, true: false} {
		asked, err := renderChart(helmRelease{Name: "a", Chart: "a", Tests: tests})
		if err != nil || strings.Contains(asked, flux.SkipTestsFlag) != want {
			t.Errorf("with its tests run %v: asked %q, %v", tests, asked, err)
		}
	}
	var needs needsOther
	if _, err := renderChart(helmRelease{Name: "a", Chart: "refused", Kubernetes: "v1.37.1"}); !errors.As(err, &needs) || needs.needs != ">= 1.38.0-0" {
		t.Errorf("a chart helm refuses is told as %v", err)
	}
	if _, err := renderChart(helmRelease{Name: "a", Chart: "broken", Kubernetes: "v1.37.1"}); err == nil || errors.As(err, &needs) || !strings.Contains(err.Error(), "no such chart") {
		t.Errorf("a chart that fails for something else is told as %v", err)
	}
}
