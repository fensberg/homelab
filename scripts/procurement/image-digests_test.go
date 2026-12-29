package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/flux"
)

var (
	oldDigest = "sha256:" + strings.Repeat("a", 64)
	newDigest = "sha256:" + strings.Repeat("b", 64)
)

// aChart is a file with one release of a chart that takes three images, each
// with its digest in another of the forms charts read.
func aChart(front, side, exporter string) string {
	return `kind: HelmRepository
metadata: {name: charts, namespace: things}
spec: {url: https://charts.example.com}
---
kind: HelmRelease
metadata: {name: thing, namespace: things}
spec:
  chart:
    spec: {chart: thing, version: "2.0.0", sourceRef: {name: charts}}
  values:
    addresses: ${ADDRESSES}
    image:
      # Why this one is here.
      registry: ghcr.io
      repository: a/front
` + front + `
      pullPolicy: Always
    sidecar:
      image:
        repository: quay.io/a/side
` + side + `
    exporter:
      image:
` + exporter + `
        repository: a/exporter
    unpinned:
      repository: a/unpinned
      tag: v9
`
}

func pinnedAt(tag, digest string) string {
	return aChart("      tag: "+tag+"\n      digest: "+digest, "        tag: "+tag+"@"+digest,
		"        tag: "+tag+"\n        sha: "+strings.TrimPrefix(digest, "sha256:"))
}

// chartShipping renders as a chart does: an image at the version it was
// given, else the one it ships, and by its digest when it has one. It adds
// -distroless to the exporter's.
func chartShipping(version string, asked *[]string) renderFunc {
	return func(r helmRelease) (string, error) {
		if _, ok := r.Values["addresses"].([]any); !ok {
			return "", errors.New("a list was wanted and not what Flux fills in")
		}
		*asked = append(*asked, fmt.Sprintf("%s %s %s %s %s", r.Name, r.Namespace, r.Chart, r.Version, r.Repository))
		at := func(path ...string) map[string]any {
			v := r.Values
			for _, key := range path {
				v, _ = v[key].(map[string]any)
			}
			return v
		}
		named := func(registry, suffix string, image map[string]any) string {
			tag, _ := image["tag"].(string)
			if tag == "" {
				tag = version
			}
			if tag == "v0.1" {
				return "refused: this chart takes nothing that old"
			}
			tag, digest, _ := strings.Cut(tag, "@")
			if d := pinnedIn(image); d != "" {
				digest = d
			}
			if digest != "" {
				digest = "@" + digest
			}
			return fmt.Sprintf("image: %s%s:%s%s%s\n", registry, image["repository"], tag, suffix, digest)
		}
		return named("ghcr.io/", "", at("image")) + named("", "", at("sidecar", "image")) + named("docker.io/", "-distroless", at("exporter", "image")) +
			"image: other/a/front-end:v7\n", nil
	}
}

var standIns = map[string]string{"ADDRESSES": `["192.0.2.1"]`}

// Every image moves to the version the new chart ships, in whichever form it
// is written, and everything else in the file stays as it was.
func TestEveryImageMovesWithItsChart(t *testing.T) {
	var asked, looked []string
	digest := func(repository, tag string) (string, error) {
		looked = append(looked, repository+":"+tag)
		return newDigest, nil
	}
	got, moved, err := withImageDigests(pinnedAt("v0.1", oldDigest), standIns, chartShipping("v2", &asked), digest)
	if err != nil {
		t.Fatal(err)
	}
	if want := pinnedAt("v2", newDigest); got != want {
		t.Errorf("the file is\n%s\nwant\n%s", got, want)
	}
	if len(moved) != 3 {
		t.Errorf("moved %v, want three images", moved)
	}
	// The digest is of the image that runs, with what the chart adds.
	if want := "docker.io/a/exporter:v2-distroless ghcr.io/a/front:v2 quay.io/a/side:v2"; strings.Join(looked, " ") != want {
		t.Errorf("looked up %v, want %s", looked, want)
	}
	if asked[0] != "thing things thing 2.0.0 https://charts.example.com" {
		t.Errorf("rendered %q", asked[0])
	}
}

// A chart taken whole, from a source of its own, is read by that source: its
// version is the tag, and its repository the address above it.
func TestAChartTakenFromItsOwnSourceIsRenderedToo(t *testing.T) {
	var asked []string
	body := strings.NewReplacer(
		"kind: HelmRepository\nmetadata: {name: charts, namespace: things}\nspec: {url: https://charts.example.com}",
		"kind: OCIRepository\nmetadata: {name: thing, namespace: sources}\nspec: {url: oci://registry.example.com/charts/thing, ref: {tag: \"2.0.0\"}}",
		"  chart:\n    spec: {chart: thing, version: \"2.0.0\", sourceRef: {name: charts}}",
		"  chartRef: {kind: OCIRepository, name: thing, namespace: sources}").Replace(pinnedAt("v2", oldDigest))
	if _, _, err := withImageDigests(body, standIns, chartShipping("v2", &asked), nil); err != nil {
		t.Fatal(err)
	}
	if want := "thing things thing 2.0.0 oci://registry.example.com/charts"; asked[0] != want {
		t.Errorf("rendered %q, want %q", asked[0], want)
	}
}

// A version that did not change is not looked up again: a publisher can point
// it at another image, and that would come in with whatever moved.
func TestAnImageAtTheVersionItsChartShipsIsLeftAlone(t *testing.T) {
	var asked []string
	body := pinnedAt("v2", oldDigest)
	got, moved, err := withImageDigests(body, standIns, chartShipping("v2", &asked), func(string, string) (string, error) {
		return "", errors.New("looked up")
	})
	if err != nil || got != body || len(moved) != 0 {
		t.Errorf("got %v, %v; the file changed: %v", moved, err, got != body)
	}
	// Nor is a chart asked whose values pin no image.
	asked = nil
	if _, _, err := withImageDigests("kind: HelmRelease\nspec: {values: {a: 1}}\n", nil, chartShipping("v2", &asked), nil); err != nil || len(asked) != 0 {
		t.Errorf("a chart with no image of ours was rendered: %v, %v", asked, err)
	}
}

func TestWhatCannotBeWrittenIsRefused(t *testing.T) {
	finds := func(string, string) (string, error) { return newDigest, nil }
	var asked []string
	ships := chartShipping("v2", &asked)
	for name, c := range map[string]struct {
		body   string
		render renderFunc
		digest digestFunc
		want   string
	}{
		"a digest with no version":         {aChart("      digest: "+oldDigest, "        tag: v1", "        tag: v1"), ships, finds, "ghcr.io"},
		"a chart that will not render":     {pinnedAt("v1", oldDigest), func(helmRelease) (string, error) { return "", errors.New("no such chart") }, finds, "no such chart"},
		"an image the chart does not name": {pinnedAt("v1", oldDigest), func(helmRelease) (string, error) { return "image: b/other:v1\n", nil }, finds, "0 ways"},
		"an image it names two ways":       {pinnedAt("v1", oldDigest), func(helmRelease) (string, error) { return "a/exporter:v1 a/exporter:v2\n", nil }, finds, "2 ways"},
		"a registry with no such image":    {pinnedAt("v1", oldDigest), ships, func(string, string) (string, error) { return "", errors.New("404") }, "404"},
		"a digest the chart no longer reads": {pinnedAt("v1", oldDigest), func(r helmRelease) (string, error) {
			out, err := ships(r)
			return strings.ReplaceAll(out, "@"+newDigest, ""), err
		}, finds, "no longer reads one there"},
		"a version written in a line with others": {strings.Replace(pinnedAt("v1", oldDigest), "      registry: ghcr.io\n      repository: a/front\n      tag: v1\n      digest: "+oldDigest+"\n      pullPolicy: Always\n",
			"      {repository: a/front, tag: v1, digest: \""+oldDigest+"\"}\n", 1), ships, finds, "a/front"},
		"no YAML": {"a: [", ships, finds, "drafter"},
	} {
		_, _, err := withImageDigests(c.body, standIns, c.render, c.digest)
		if name == "a digest with no version" {
			c.want = "a/front has a digest and no tag"
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want one saying %q", name, err, c.want)
		}
	}
	twice := map[string]any{"a": map[string]any{"repository": "r", "tag": "v1", "digest": oldDigest}, "b": []any{map[string]any{"repository": "r", "tag": "v1@" + oldDigest}}}
	if _, err := imagesIn(twice); err == nil || !strings.Contains(err.Error(), "pinned twice") {
		t.Errorf("one image pinned twice: got %v", err)
	}
}

// A registry that wants a token says where one is had, and is asked for the
// digest of the image for every kind of machine.
func TestARegistryIsAskedForADigestAsAnybody(t *testing.T) {
	var server *httptest.Server
	answer := newDigest
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token" && r.URL.Query().Get("scope") == "repository:a/b:pull" && r.URL.Query().Get("service") == "s":
			fmt.Fprint(w, `{"access_token":"given"}`)
		case r.URL.Path == "/v2/a/b/manifests/v1" && r.Header.Get("Authorization") == "Bearer given" && strings.Contains(r.Header.Get("Accept"), "image.index"):
			w.Header().Set("Docker-Content-Digest", answer)
		case r.URL.Path == "/v2/a/b/manifests/v1":
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+server.URL+`/token",service="s",scope="repository:a/b:pull"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v2/a/nowhere/manifests/v1":
			w.Header().Set("WWW-Authenticate", `Bearer realm="http://elsewhere.example.com"`)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	if got, err := askRegistry(server.Client(), server.URL, "a/b", "v1"); err != nil || got != newDigest {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := askRegistry(server.Client(), server.URL, "a/b", "v2"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a version that is not there: %v", err)
	}
	if _, err := askRegistry(server.Client(), server.URL, "a/nowhere", "v1"); err == nil || !strings.Contains(err.Error(), "names no address") {
		t.Errorf("a token asked for in the clear: %v", err)
	}
	answer = "sha256:cut"
	if _, err := askRegistry(server.Client(), server.URL, "a/b", "v1"); err == nil || !strings.Contains(err.Error(), "gave no digest") {
		t.Errorf("an answer that is no digest: %v", err)
	}
}

type answering func(*http.Request) (*http.Response, error)

func (a answering) RoundTrip(r *http.Request) (*http.Response, error) { return a(r) }

// The verb, whole: the file is named, its chart rendered by the one script
// that renders charts, and Docker Hub asked for an image that names no
// registry.
func TestTheVerbWritesTheFileItIsGiven(t *testing.T) {
	root := t.TempDir()
	const rel = "infrastructure/thing.yaml"
	body := func(tag, digest string) string {
		return "kind: HelmRelease\nmetadata: {name: thing}\nspec:\n  chart: {spec: {chart: thing, version: 2.0.0}}\n  values:\n    image:\n      repository: a/b\n      tag: " + tag + "\n      digest: " + digest + "\n"
	}
	for file, text := range map[string]string{".git/HEAD": "", flux.StandInsPath: "A=1\n", rel: body("v1", oldDigest)} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Stands in for bash: it is asked for one script, and writes what a chart
	// that ships v2 would, or the chart itself.
	tools := t.TempDir()
	if err := os.WriteFile(filepath.Join(tools, "packed"), chartAt(t, "2.0.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
if [ "$1 $2 $4 $5" = "./scripts/tasks/render/chart.sh --package thing 2.0.0" ]; then
	cat "${0%/*}/packed" > "$3"
	exit
fi
[ "$1 $2" = "./scripts/tasks/render/chart.sh ` + deliveries.ImageDigestsVerb + `" ] || exit 1
[ -f "$1" ] || exit 1
for last; do :; done
digest="$(sed -n 's/.*"digest":"\([^"]*\)".*/@\1/p' "$last")"
echo "image: a/b:v2$digest" > "$3"
`
	if err := os.WriteFile(filepath.Join(tools, "bash"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(root)
	was := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = was })
	http.DefaultTransport = answering(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://index.docker.io/v2/a/b/manifests/v2" {
			return nil, fmt.Errorf("asked %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Docker-Content-Digest": {newDigest}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if code := renderImageDigests([]string{rel}); code != 0 {
		t.Fatalf("exited %d", code)
	}
	if got, _ := os.ReadFile(filepath.Join(root, rel)); string(got) != body("v2", newDigest) {
		t.Errorf("the file is\n%s", got)
	}
	if at, err := packedVersion(filepath.Join(root, flux.ChartsPath, "thing.tgz")); at != "2.0.0" {
		t.Errorf("the chart that moved is kept as %q, %v", at, err)
	}
	for _, args := range [][]string{nil, {"../outside.yaml"}, {"infrastructure/none.yaml"}} {
		if code := renderImageDigests(args); code == 0 {
			t.Errorf("%v was taken", args)
		}
	}
}
