package flux

import (
	"fmt"
	"testing"

	"homelab/details/ghapi"
)

type object = map[string]any

func source(kind, namespace, url string, ref object) object {
	return object{"kind": kind, "metadata": object{"name": "thing", "namespace": namespace}, "spec": object{"url": url, "ref": ref}}
}

func TestAChartIsKeptUnderItsOwnName(t *testing.T) {
	for name, want := range map[string]string{"thing": "tests/charts/thing.tgz", "../thing": "tests/charts/thing.tgz"} {
		if got := (Chart{Name: name}).Package(); got != want {
			t.Errorf("%s is kept at %s, want %s", name, got, want)
		}
	}
}

// The runners' chart is told what it would ask a cluster, unless our settings
// say it. No other chart is told anything: one may refuse a setting it does
// not know.
func TestAChartIsAnsweredWhereThereIsNoCluster(t *testing.T) {
	ours := object{"a": 1}
	if got := Answered("thing", ours); len(got) != 1 {
		t.Errorf("a chart that asks nothing was told %v", got)
	}
	if got := Answered(ghapi.RunnerScaleSetChart, ours); got[controllersAccount] == nil || got["a"] != 1 || len(ours) != 1 {
		t.Errorf("the runners' chart was told %v, and our settings are %v", got, ours)
	}
	if got := Answered(ghapi.RunnerScaleSetChart, object{controllersAccount: "ours"}); got[controllersAccount] != "ours" {
		t.Errorf("our own answer became %v", got)
	}
}

func TestWhatFluxFillsInIsStoodInFor(t *testing.T) {
	got := StoodIn("a: ${ONE}\nb: ${ONE}-${TWO}\nc: $ONE ${3}\n", map[string]string{"ONE": "1"})
	if want := "a: 1\nb: 1-${TWO}\nc: $ONE ${3}\n"; got != want {
		t.Errorf("stood in as %q, want %q", got, want)
	}
}

func TestAReleaseSaysWhichChartItInstalls(t *testing.T) {
	listed := func(ref object) object {
		return object{"metadata": object{"namespace": "things"}, "spec": object{"chart": object{"spec": object{"chart": "a", "version": "1.0.0", "sourceRef": ref}}}}
	}
	taken := func(ref object) object {
		return object{"metadata": object{"namespace": "things"}, "spec": object{"chartRef": ref}}
	}
	docs := []object{
		source(HelmRepository, "elsewhere", "https://other.example.com", nil),
		source(HelmRepository, "things", "https://charts.example.com", nil),
		source(OCIRepository, "elsewhere", "oci://registry.example.com/other/thing", object{"tag": "9.0.0"}),
		source(OCIRepository, "things", "oci://registry.example.com/charts/thing", object{"tag": "2.0.0"}),
	}
	for name, c := range map[string]struct {
		release object
		want    Chart
	}{
		"listed in a repository":       {listed(object{"name": "thing"}), Chart{"a", "1.0.0", "https://charts.example.com"}},
		"listed in another namespace":  {listed(object{"name": "thing", "namespace": "elsewhere"}), Chart{"a", "1.0.0", "https://other.example.com"}},
		"listed somewhere not here":    {listed(object{"name": "gone"}), Chart{"a", "1.0.0", ""}},
		"taken from its own source":    {taken(object{"name": "thing"}), Chart{"thing", "2.0.0", "oci://registry.example.com/charts"}},
		"taken from another namespace": {taken(object{"name": "thing", "namespace": "elsewhere"}), Chart{"thing", "9.0.0", "oci://registry.example.com/other"}},
		"taken from one not here":      {taken(object{"name": "gone"}), Chart{"gone", "", ""}},
		"nothing at all":               {object{}, Chart{}},
	} {
		if got := ChartOf(c.release, docs); got != c.want {
			t.Errorf("%s: read as %+v, want %+v", name, got, c.want)
		}
		if got := ChartName(c.release); got != c.want.Name {
			t.Errorf("%s: named %q, want %q", name, got, c.want.Name)
		}
	}
}

// Images as charts and installs write them, however they name one, and none
// twice.
func TestEveryWayOfNamingAnImageIsRead(t *testing.T) {
	got := fmt.Sprint(ImagesRunBy(`
image: "quay.io/a/one:v1.2.3@sha256:abc"
        image: b/two:2.0
      - image: 'ghcr.io/c/three:3.1.0-distroless'
image: "quay.io/a/one:v1.2.3"
args:
  - --prometheus-config-reloader=quay.io/a/reloader:v0.9.1
  - --listen=0.0.0.0:8080
image: d/latest:latest
image: quay.io/e/pinned@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
image: "ghcr.io/f/word:latest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
image: alone:1.0
      - image:
          ghcr.io/h/below:latest
        image:
          description: g/described:1.0
`))
	if want := "[{docker.io/alone 1.0 } {docker.io/b/two 2.0 } {docker.io/d/latest latest } {ghcr.io/c/three 3.1.0-distroless } {ghcr.io/f/word latest } {ghcr.io/h/below latest } {quay.io/a/one v1.2.3 } {quay.io/a/reloader v0.9.1 } {quay.io/e/pinned  sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}]"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// A chart's own tests are pods, which nothing makes unless the release asks.
func TestAChartsTestsRunOnlyWhereTheReleaseSaysSo(t *testing.T) {
	for want, spec := range map[bool][]map[string]any{
		false: {nil, {"test": nil}, {"test": map[string]any{"enable": false}}, {"test": map[string]any{"ignoreFailures": true}}},
		true:  {{"test": map[string]any{"enable": true}}},
	} {
		for _, s := range spec {
			if got := RunsTests(map[string]any{"spec": s}); got != want {
				t.Errorf("a release with %v runs its chart's tests: %v, want %v", s, got, want)
			}
		}
	}
}
