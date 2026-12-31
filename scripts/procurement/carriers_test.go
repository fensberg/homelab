package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/details/ghapi"
)

// Images as charts write them, read as the night reads a chart, and none twice.
func TestWhatSomethingRunsIsReadFromWhatItRenders(t *testing.T) {
	runs, err := chartHolds(helmRelease{Chart: "thing", Version: "1.0.0"}, func(helmRelease) (string, error) {
		return `
image: "quay.io/a/one:v1.2.3@sha256:abc"
        image: b/two:2.0
      - image: 'ghcr.io/c/three:3.1.0-distroless'
image: "quay.io/a/one:v1.2.3"
args:
  - --prometheus-config-reloader=quay.io/a/reloader:v0.9.1
  - --listen=0.0.0.0:8080
image: d/latest:latest
`, nil
	})("1.0.0")
	if want := "[{docker.io/b/two 2.0 } {docker.io/d/latest latest } {ghcr.io/c/three 3.1.0-distroless } {quay.io/a/one v1.2.3 } {quay.io/a/reloader v0.9.1 }]"; err != nil || fmt.Sprint(runs) != want {
		t.Errorf("%v, %v, want %s", runs, err, want)
	}
}

// What another version of a chart runs is what it ships, and not what our
// values pin for the one we have.
func TestAChartIsLookedIntoAtTheVersionItShips(t *testing.T) {
	r := helmRelease{Chart: "thing", Version: "1.0.0", Values: map[string]any{"image": map[string]any{"repository": "a/thing", "tag": "v1", "digest": oldDigest}}}
	var asked helmRelease
	runs, err := chartHolds(r, func(r helmRelease) (string, error) {
		asked = r
		return "image: a/thing:2.0.0\n", nil
	})("2.0.0")
	if err != nil || fmt.Sprint(runs) != "[{docker.io/a/thing 2.0.0 }]" {
		t.Errorf("%v, %v", runs, err)
	}
	if asked.Version != "2.0.0" || fmt.Sprint(asked.Values["image"]) != "map[repository:a/thing]" {
		t.Errorf("rendered %+v", asked)
	}
	// And the runners' chart is told what it would ask a cluster.
	runners := helmRelease{Chart: ghapi.RunnerScaleSetChart, Values: map[string]any{"a": 1}}
	if _, err := chartHolds(runners, func(r helmRelease) (string, error) {
		asked = r
		return "", nil
	})("2.0.0"); err != nil || len(asked.Values) != 2 || len(runners.Values) != 1 {
		t.Errorf("rendered with %v from %v, %v", asked.Values, runners.Values, err)
	}
}

func TestAPublishersVersionsAreAllRead(t *testing.T) {
	got, err := versionsListed("entries:\n  thing:\n    - version: 1.0.0\n      created: \"2026-01-02T03:04:05.123Z\"\n    - version: 1.1.0\n  other:\n    - version: 9.0.0\n", "thing")
	if err != nil || fmt.Sprint(tagsOf(got)) != "[1.0.0 1.1.0]" || got[0].On.Format(time.DateOnly) != "2026-01-02" || !got[1].On.IsZero() {
		t.Errorf("an index: %v, %v", got, err)
	}
	if _, err := versionsListed("a: b: c", "thing"); err == nil {
		t.Error("an index that is no YAML is no error")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/v2/a/thing/tags/list?n=1000":
			w.Header().Set("Link", `</v2/more>; rel="next"`)
			fmt.Fprint(w, `{"tags":["1.0.0"]}`)
		case "/index.yaml":
			fmt.Fprint(w, "entries:\n  thing:\n    - version: 1.0.0\n")
		case "/v2/more":
			fmt.Fprint(w, `{"tags":["1.1.0"]}`)
		case "/v2/a/page/tags/list?n=1000":
			fmt.Fprint(w, "<html>")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	if got, err := registryTags(server.Client(), server.URL, "a/thing"); err != nil || fmt.Sprint(tagsOf(got)) != "[1.0.0 1.1.0]" {
		t.Errorf("a registry: %v, %v", got, err)
	}
	if got, err := chartVersions(server.URL+"/", "thing"); err != nil || fmt.Sprint(tagsOf(got)) != "[1.0.0]" {
		t.Errorf("a repository of charts: %v, %v", got, err)
	}
	if _, err := chartVersions(server.URL+"/gone", "thing"); err == nil {
		t.Error("a repository of charts that is gone is no error")
	}
	for _, name := range []string{"a/page", "a/gone"} {
		if _, err := registryTags(server.Client(), server.URL, name); err == nil {
			t.Errorf("%s is no error", name)
		}
	}
	releases := gitHubAPI + "/repos/o/r/releases?per_page=100"
	if got, err := releasesOf(says(map[string]string{releases: `[{"tag_name":"v2"},{"tag_name":"v1"}]`}), "o/r"); err != nil || fmt.Sprint(got) != "[v2 v1]" {
		t.Errorf("a project: %v, %v", got, err)
	}
	for _, answers := range []map[string]string{nil, {releases: "{"}} {
		if _, err := releasesOf(says(answers), "o/r"); err == nil {
			t.Error("a project that cannot be asked is no error")
		}
	}
}

// chartsDated is what else is asked, and GitHub saying nothing of any chart.
func chartsDated(ask asking) asking {
	return func(address, body string) ([]byte, string, error) {
		if strings.Contains(address, "/packages/container/") {
			return []byte("[]"), "", nil
		}
		return ask(address, body)
	}
}

// undated is versions whose publisher does not say when they came out.
func undated(tags ...string) []published {
	var out []published
	for _, tag := range tags {
		out = append(out, published{Tag: tag})
	}
	return out
}

// anEstate is a checkout with one of each thing that carries others.
func anEstate(t *testing.T, more map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		".git/HEAD":                 "",
		flux.StandInsPath:           "ADDRESSES=a\n",
		"infrastructure/chart.yaml": "kind: HelmRepository\nmetadata: {name: c, namespace: n}\nspec: {url: https://charts.example.com}\n---\nkind: HelmRelease\nmetadata: {name: thing, namespace: n}\nspec:\n  chart:\n    spec: {chart: thing, version: \"1.0.0\", sourceRef: {name: c}}\n  values: {}\n",
		"infrastructure/other.yaml": "kind: ConfigMap\n",
		deliveries.UpdatesPath:      `{"constraints":{"python":"3.12.0"},"packageRules":[]}`,
		versionsPath: "# renovate: datasource=github-releases depName=" + talosProject + "\n" + deliveries.TalosVersion + "=v1.1.0\n" +
			"# renovate: datasource=github-releases depName=" + kubernetesProject + "\n" + deliveries.KubernetesVersion + "=v1.30.1\n" +
			"# renovate: datasource=github-releases depName=etcd-io/etcd\n" + deliveries.EtcdVersion + "=3.0.0\n" +
			"# renovate: datasource=github-releases depName=o/tool\nTOOL_VERSION=1.0.0\n" +
			"# renovate: datasource=golang-version depName=go\n" + deliveries.GoVersion + "=1.26.12\n" +
			"# renovate: datasource=node-version depName=node\n" + deliveries.NodeVersion + "=24.19.0\n" +
			"# renovate: datasource=github-releases depName=" + fluxProject + "\n" + deliveries.FluxVersion + "=2.0.0\n",
		deliveries.CarriedPath: `{"versions":{"` + deliveries.TalosVersion + `":{"at":"v1.1.0","runs":{"` + deliveries.KubernetesVersion + `":{"oldest":"1.29","newest":"1.30"}}}}}`,
	}
	for file, key := range deliveries.Controllers {
		files[file] = "image:\n  tag: v1\n"
		files[versionsPath] += "# renovate: datasource=docker depName=ghcr.io/o/charts/" + strings.ToLower(key) + "\n" + key + "=1.0.0\n"
	}
	for file, body := range more {
		files[file] = body
	}
	for file, body := range files {
		at := filepath.Join(root, file)
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, []byte(body), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestEveryPinThatCarriesOthersIsFound(t *testing.T) {
	render := func(r helmRelease) (string, error) { return "image: a/" + r.Chart + ":" + r.Version, nil }
	lists := func(repository, chart string) ([]published, error) {
		return []published{{Tag: repository + " " + chart}}, nil
	}
	read := func(url string) (string, error) { return "image: read/" + url[len(fluxPublisher):] + ":1.0", nil }
	ask := chartsDated(says(map[string]string{gitHubAPI + "/repos/" + fluxProject + "/releases?per_page=100": `[{"tag_name":"v3"}]`}))
	found, err := carriersIn(anEstate(t, nil), render, lists, read, ask)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range found {
		runs, err := c.holds(c.At)
		later, err2 := c.later()
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprint(c.Name, " ", c.At, " ", runs, " ", tagsOf(later)))
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{
		"thing 1.0.0 [{docker.io/a/thing 1.0.0 }] [https://charts.example.com thing]",
		fluxProject + " 2.0.0 [{docker.io/read/2.0.0/install.yaml 1.0 }] [v3]",
		"ghcr.io/o/charts/" + strings.ToLower(deliveries.MachinesChart) + " 1.0.0 ",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	if len(found) != 2+len(deliveries.Controllers) {
		t.Errorf("found\n%s", all)
	}
	if _, err := carriersIn(t.TempDir(), render, lists, read, ask); err == nil {
		t.Error("a checkout with none is no error")
	}
}

// The fix is the first chart with as little wrong as the newest has, and never
// one that is not out yet.
func TestAChartMovesToTheFirstThatIsMended(t *testing.T) {
	in := map[string]int{"1.0.0": 3, "1.1.0": 3, "1.2.0": 1, "1.10.0": 1, "2.0.0": 1}
	flaws := func(v string) (int, error) {
		n, ok := in[v]
		if !ok {
			return 0, errors.New("asked of " + v)
		}
		return n, nil
	}
	of := func(at string, later ...string) carrier {
		return carrier{Name: "c", At: at, later: func() ([]published, error) { return undated(later...), nil }}
	}
	for name, c := range map[string]struct {
		carrier carrier
		want    string
	}{
		"the first of three": {of("1.0.0", "2.0.0", "1.10.0", "1.2.0", "1.1.0", "1.0.0", "3.0.0-rc.1", "sha-1"), "1.2.0"},
		"the newest":         {of("1.0.0", "1.1.0", "1.2.0"), "1.2.0"},
		"none is mended":     {of("1.0.0", "1.1.0"), ""},
		"none is later":      {of("2.0.0", "1.0.0"), ""},
	} {
		got, ok, err := firstMended(c.carrier, flaws)
		if err != nil || got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, %v, %v", name, got, ok, err)
		}
	}
	gone := of("1.0.0")
	gone.later = func() ([]published, error) { return nil, errors.New("gone") }
	for name, c := range map[string]carrier{"no version": of("latest"), "no list": gone, "unread newest": of("1.0.0", "4.0.0"), "unread between": of("1.0.0", "1.1.5", "1.2.0")} {
		if _, ok, err := firstMended(c, flaws); err == nil || ok {
			t.Errorf("%s: %v, %v", name, ok, err)
		}
	}
}
