// The fingerprint of every image a chart ships, written beside it.
//
// A HelmRelease's values name each image its chart runs, by version and by
// digest. The version is the chart's to say, so a chart moved alone leaves
// the images of the one before it running under it, and nothing refused that.
// This asks the chart: it is rendered with every version and digest of ours
// taken out, and what it names then is what it ships.
//
// A VERSION THAT DID NOT CHANGE KEEPS ITS DIGEST. A publisher can point an old
// version at a new image, or somebody who took its account can. Looking it up
// again would carry that into whatever pull request came next, with no wait.
//
// WHAT IS WRITTEN IS TRIED. A chart takes a value at a path it does not read
// without a word, so the chart is rendered again with what was written, and
// refused unless it runs every image by its new digest.
//
// The schemas of what the chart defines come with it (chart-schemas.go), and
// so do what an image of it was built for (order-carried.go) and the chart
// itself (chart-packages.go).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/drafter"
	"homelab/details/envfile"
	"homelab/details/flux"
	"homelab/details/release"
	"homelab/details/repopath"
)

// helmRelease is what is read of one.
type helmRelease struct {
	Name, Namespace, Chart, Version, Repository string
	Values                                      map[string]any
	// Definitions asks for what the chart defines too, which Flux installs
	// unless the release says to skip them.
	Definitions, SkipsDefinitions bool
	// Tests is whether Flux runs the chart's own tests. The images of those it
	// does not run are not run here.
	Tests bool
	// Kubernetes is the one it has to run on, where that is asked.
	Kubernetes string
}

// chartImage is one image a release's values name. holder is the mapping it is
// written in.
type chartImage struct {
	Repository, Tag string
	holder          map[string]any
}

// reference is an image as a rendered chart names it.
type reference = flux.Image

// renderFunc is a chart rendered with the values it is given.
type renderFunc func(r helmRelease) (string, error)

// digestFunc is the digest a registry has for an image at a version.
type digestFunc func(repository, tag string) (string, error)

func renderImageDigests(args []string) int {
	fs := flag.NewFlagSet(deliveries.ImageDigestsVerb, flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	refuses := func(err error) int {
		fmt.Fprintln(os.Stderr, "procurement "+deliveries.ImageDigestsVerb+": "+err.Error())
		return 1
	}
	if fs.NArg() == 0 {
		return refuses(errors.New("name each file whose charts moved"))
	}
	root, err := repositoryRoot()
	if err != nil {
		return refuses(err)
	}
	stand, err := os.ReadFile(filepath.Join(root, flux.StandInsPath))
	if err != nil {
		return refuses(err)
	}
	for _, rel := range fs.Args() {
		if !filepath.IsLocal(rel) {
			return refuses(fmt.Errorf("%s is not a file of this repository", rel))
		}
		file := filepath.Join(root, rel)
		body, err := os.ReadFile(file)
		if err != nil {
			return refuses(err)
		}
		given := envfile.Parse(string(stand))
		written, moved, err := withImageDigests(string(body), given, renderChart, registryDigest)
		if err != nil {
			return refuses(fmt.Errorf("%s: %w", rel, err))
		}
		if err := os.WriteFile(file, []byte(written), 0o644); err != nil {
			return refuses(err)
		}
		for _, m := range moved {
			fmt.Printf("%s: %s\n", rel, m)
		}
		fmt.Printf("%s: %d image(s) moved with their chart\n", rel, len(moved))
		releases, err := releasesIn(written, given)
		if err != nil {
			return refuses(fmt.Errorf("%s: %w", rel, err))
		}
		if err := errors.Join(drawChartSchemas(root, releases, renderChart, ownScripts), orderNeeds(root, releases, readText), bringCharts(root, releases, takeChart)); err != nil {
			return refuses(fmt.Errorf("%s: %w", rel, err))
		}
	}
	return 0
}

// withImageDigests is a file with every image its releases name at the
// version its chart ships, and what moved.
func withImageDigests(body string, stand map[string]string, render renderFunc, digest digestFunc) (string, []string, error) {
	return withDigestsOf(body, func(body string) ([]helmRelease, error) { return releasesIn(body, stand) }, render, digest)
}

// withDigestsOf is the same of a file whose releases are read by reads.
func withDigestsOf(body string, reads func(string) ([]helmRelease, error), render renderFunc, digest digestFunc) (string, []string, error) {
	releases, err := reads(body)
	if err != nil {
		return "", nil, err
	}
	var moved []string
	for _, r := range releases {
		images, err := imagesIn(r.Values)
		if err != nil {
			return "", nil, err
		}
		if len(images) == 0 {
			continue
		}
		for _, image := range images {
			delete(image.holder, "tag")
			delete(image.holder, "digest")
			delete(image.holder, "sha")
		}
		bare, err := render(r)
		if err != nil {
			return "", nil, err
		}
		// And with each version it ships written down as one of ours, which
		// shows what it adds to a version it is given: -distroless, to one.
		// Never with the versions before it, which a chart may refuse.
		for _, image := range images {
			ships, err := namedOnce(bare, image.Repository)
			if err != nil {
				return "", nil, fmt.Errorf("%s %s: %w", r.Chart, r.Version, err)
			}
			image.holder["tag"] = ships.Tag
		}
		given, err := render(r)
		if err != nil {
			return "", nil, err
		}
		for _, image := range images {
			ships, err := namedOnce(bare, image.Repository)
			if err != nil {
				return "", nil, fmt.Errorf("%s %s: %w", r.Chart, r.Version, err)
			}
			back, err := namedOnce(given, image.Repository)
			if err != nil {
				return "", nil, fmt.Errorf("%s %s: %w", r.Chart, r.Version, err)
			}
			tag := strings.TrimSuffix(ships.Tag, strings.TrimPrefix(back.Tag, ships.Tag))
			if tag == image.Tag {
				continue
			}
			found, err := digest(ships.Name, ships.Tag)
			if err != nil {
				return "", nil, fmt.Errorf("%s:%s: %w", ships.Name, ships.Tag, err)
			}
			if body, err = rewritten(body, image.Repository, tag, found); err != nil {
				return "", nil, err
			}
			moved = append(moved, fmt.Sprintf("%s %s -> %s", ships.Name, image.Tag, tag))
		}
	}
	if len(moved) == 0 {
		return body, nil, nil
	}
	return body, moved, runsWhatItPins(body, reads, render)
}

// runsWhatItPins is whether each chart, given what a file now holds, runs
// every image the file names by the digest the file has.
func runsWhatItPins(body string, reads func(string) ([]helmRelease, error), render renderFunc) error {
	releases, err := reads(body)
	if err != nil {
		return err
	}
	for _, r := range releases {
		images, err := imagesIn(r.Values)
		if err != nil || len(images) == 0 {
			return errors.Join(err)
		}
		out, err := render(r)
		if err != nil {
			return err
		}
		for _, image := range images {
			ran, err := namedOnce(out, image.Repository)
			if err != nil {
				return fmt.Errorf("%s %s: %w", r.Chart, r.Version, err)
			}
			if ran.Digest == "" || ran.Digest != pinnedIn(image.holder) {
				return fmt.Errorf("%s %s runs %s by %q, not by the digest written for it: the chart no longer reads one there", r.Chart, r.Version, image.Repository, ran.Digest)
			}
		}
	}
	return nil
}

// releasesIn is each HelmRelease in a file, with what Flux fills in at a site
// stood in for, and the repository its chart is from.
func releasesIn(body string, stand map[string]string) ([]helmRelease, error) {
	docs, err := drafter.Documents([]byte(flux.StoodIn(body, stand)))
	if err != nil {
		return nil, err
	}
	at := func(doc map[string]any, path ...string) any {
		var v any = doc
		for _, key := range path {
			m, _ := v.(map[string]any)
			v = m[key]
		}
		return v
	}
	text := func(doc map[string]any, path ...string) string { s, _ := at(doc, path...).(string); return s }
	var out []helmRelease
	for _, doc := range docs {
		if doc["kind"] != flux.HelmRelease {
			continue
		}
		values, _ := at(doc, "spec", "values").(map[string]any)
		chart := flux.ChartOf(doc, docs)
		out = append(out, helmRelease{
			Name: text(doc, "metadata", "name"), Namespace: text(doc, "metadata", "namespace"),
			Chart: chart.Name, Version: chart.Version, Repository: chart.Repository, Values: values,
			SkipsDefinitions: text(doc, "spec", "install", "crds") == "Skip", Tests: flux.RunsTests(doc),
		})
	}
	return out, nil
}

// pinnedIn is the digest a mapping holds, in whichever of the three forms
// its chart reads: digest, sha, or on the end of the tag.
func pinnedIn(holder map[string]any) string {
	for _, key := range []string{"digest", "sha"} {
		if d, _ := holder[key].(string); d != "" {
			return "sha256:" + strings.TrimPrefix(d, "sha256:")
		}
	}
	tag, _ := holder["tag"].(string)
	_, d, _ := strings.Cut(tag, "@")
	return d
}

// imagesIn is every image the values pin. One with a digest and no version is
// refused: nothing would say whether it is the one its chart ships.
func imagesIn(values map[string]any) ([]chartImage, error) {
	var out []chartImage
	var errs []error
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, inner := range v {
				walk(inner)
			}
		case map[string]any:
			repository, _ := v["repository"].(string)
			if repository != "" && pinnedIn(v) != "" {
				tag, _ := v["tag"].(string)
				tag, _, _ = strings.Cut(tag, "@")
				switch {
				case tag == "":
					errs = append(errs, fmt.Errorf("%s has a digest and no tag: write the version beside it", repository))
				case slices.ContainsFunc(out, func(i chartImage) bool { return i.Repository == repository }):
					errs = append(errs, fmt.Errorf("%s is pinned twice, and which is which cannot be told", repository))
				}
				out = append(out, chartImage{repository, tag, v})
			}
			for _, inner := range v {
				walk(inner)
			}
		}
	}
	walk(values)
	slices.SortFunc(out, func(a, b chartImage) int { return strings.Compare(a.Repository, b.Repository) })
	return out, errors.Join(errs...)
}

// namedOnce is the one way a rendered chart names an image. Named two ways,
// two versions of it run.
func namedOnce(rendered, repository string) (reference, error) {
	named := regexp.MustCompile(`(?m)(?:^|[^\w./-])((?:[\w.-]+(?::[0-9]+)?/)?` + regexp.QuoteMeta(repository) +
		`)(?::(\w[\w.-]*))?(?:@(sha256:[0-9a-f]{64}))?`)
	var found []reference
	for _, m := range named.FindAllStringSubmatch(rendered, -1) {
		if r := (reference{Name: m[1], Tag: m[2], Digest: m[3]}); r.Tag+r.Digest != "" && !slices.Contains(found, r) {
			found = append(found, r)
		}
	}
	if len(found) != 1 {
		return reference{}, fmt.Errorf("the chart names %s %d ways, want one: %v", repository, len(found), found)
	}
	return found[0], nil
}

var pinLine = regexp.MustCompile(`^( *)(repository|tag|digest|sha): *(\S+)`)

// rewritten is a file with one image's version and digest changed, and every
// other byte of it as it was: the reasons beside a pin are somebody's.
func rewritten(body, repository, tag, digest string) (string, error) {
	lines := strings.Split(body, "\n")
	indent := func(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }
	at := slices.IndexFunc(lines, func(line string) bool {
		m := pinLine.FindStringSubmatch(line)
		return m != nil && m[2] == "repository" && strings.Trim(m[3], `"'`) == repository
	})
	if at < 0 {
		return "", fmt.Errorf("no line of its own says repository: %s", repository)
	}
	wrote := map[string]bool{}
	change := func(i int) {
		m := pinLine.FindStringSubmatch(lines[i])
		if m == nil || indent(lines[i]) != indent(lines[at]) || m[2] == "repository" {
			return
		}
		old, value := strings.Trim(m[3], `"'`), ""
		switch _, onTag, _ := strings.Cut(old, "@"); {
		case m[2] == "tag" && onTag != "":
			value, wrote["digest"] = tag+"@"+digest, true
		case m[2] == "tag":
			value = tag
		case strings.HasPrefix(old, "sha256:"):
			value, wrote["digest"] = digest, true
		default:
			value, wrote["digest"] = strings.TrimPrefix(digest, "sha256:"), true
		}
		wrote[m[2]] = true
		lines[i] = strings.Replace(lines[i], old, value, 1)
	}
	// The mapping it is in: up and down from it until one less indented.
	inside := func(i int) bool {
		return strings.TrimSpace(lines[i]) == "" || indent(lines[i]) >= indent(lines[at])
	}
	for i := at - 1; i >= 0 && inside(i); i-- {
		change(i)
	}
	for i := at + 1; i < len(lines) && inside(i); i++ {
		change(i)
	}
	if !wrote["tag"] || !wrote["digest"] {
		return "", fmt.Errorf("the version and the digest of %s are not on lines of their own beside it", repository)
	}
	return strings.Join(lines, "\n"), nil
}

// renderChart renders a release's chart as every other render here does, by
// scripts/tasks/render/chart.sh, with the helm the tools' lock orders. The
// script is the one this program was built beside.
func renderChart(r helmRelease) (string, error) {
	repository, err := repopath.Root()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "chart-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	values, err := json.Marshal(r.Values)
	if err != nil {
		return "", err
	}
	in, out := filepath.Join(dir, "values.json"), filepath.Join(dir, "rendered.yaml")
	if err := os.WriteFile(in, values, 0o600); err != nil {
		return "", err
	}
	cmd := exec.Command("bash", "./scripts/tasks/render/chart.sh", deliveries.ImageDigestsVerb, out,
		r.Name, r.Chart, r.Version, r.Repository, "--namespace", r.Namespace)
	if !r.Tests {
		cmd.Args = append(cmd.Args, flux.SkipTestsFlag)
	}
	cmd.Args = append(cmd.Args, "--values", in)
	if r.Definitions && !r.SkipsDefinitions {
		cmd.Args = append(cmd.Args, "--include-crds")
	}
	if r.Kubernetes != "" {
		cmd.Args = append(cmd.Args, flux.KubernetesFlag, r.Kubernetes)
	}
	cmd.Dir = repository
	if said, err := cmd.CombinedOutput(); err != nil {
		if needs, ok := refusedByHelm(said); ok {
			return "", fmt.Errorf("rendering %s %s: %w", r.Chart, r.Version, needs)
		}
		return "", fmt.Errorf("rendering %s %s: %w\n%s", r.Chart, r.Version, err, bytes.TrimSpace(said))
	}
	rendered, err := os.ReadFile(out)
	return string(rendered), err
}

// manifestKinds asks for the image for every kind of machine, whichever way
// a registry writes one, and for a single machine's where that is all it is.
const manifestKinds = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

var challenged = regexp.MustCompile(`(realm|service|scope)="([^"]*)"`)

// registryDigest asks an image's registry for its digest, as anybody: a
// registry that wants a token says where one is had.
func registryDigest(name, tag string) (string, error) {
	base, repository := registryOf(name)
	return askRegistry(&http.Client{Timeout: time.Minute}, base, repository, tag)
}

// registryOf is the address of the registry an image is in, and what it is
// called there.
func registryOf(name string) (base, repository string) {
	host, repository, found := strings.Cut(name, "/")
	if !found || !strings.ContainsAny(host, ".:") {
		host, repository = "docker.io", name
	}
	if host == "docker.io" && !strings.Contains(repository, "/") {
		// Docker's own images are named without whose they are.
		repository = "library/" + repository
	}
	if host == "docker.io" {
		host = "index.docker.io"
	}
	return "https://" + host, repository
}

func askRegistry(client *http.Client, base, repository, tag string) (string, error) {
	answer, err := registryAnswer(client, http.MethodHead, base, base+"/v2/"+repository+"/manifests/"+url.PathEscape(tag))
	if err != nil {
		return "", err
	}
	answer.Body.Close()
	digest := answer.Header.Get("Docker-Content-Digest")
	if !release.Digest.MatchString(digest) {
		return "", fmt.Errorf("the registry gave no digest")
	}
	return digest, nil
}

// registryAnswer is what a registry answers anybody, asking for a token where
// it wants one.
func registryAnswer(client *http.Client, method, base, address string) (*http.Response, error) {
	ask := func(method, address, token string) (*http.Response, error) {
		request, err := http.NewRequest(method, address, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", manifestKinds)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		return client.Do(request)
	}
	answer, err := ask(method, address, "")
	if err != nil {
		return nil, err
	}
	if answer.StatusCode == http.StatusUnauthorized {
		answer.Body.Close()
		says := map[string]string{}
		for _, m := range challenged.FindAllStringSubmatch(answer.Header.Get("WWW-Authenticate"), -1) {
			says[m[1]] = m[2]
		}
		if !strings.HasPrefix(says["realm"], "https://") && !strings.HasPrefix(says["realm"], base) {
			return nil, fmt.Errorf("the registry wants a token and names no address to ask for one")
		}
		token, err := ask(http.MethodGet, says["realm"]+"?"+url.Values{"service": {says["service"]}, "scope": {says["scope"]}}.Encode(), "")
		if err != nil {
			return nil, err
		}
		defer token.Body.Close()
		var given struct {
			Token  string `json:"token"`
			Access string `json:"access_token"`
		}
		if err := json.NewDecoder(io.LimitReader(token.Body, 1<<20)).Decode(&given); err != nil {
			return nil, fmt.Errorf("reading the registry's token: %w", err)
		}
		if given.Token == "" {
			given.Token = given.Access
		}
		if answer, err = ask(method, address, given.Token); err != nil {
			return nil, err
		}
	}
	if answer.StatusCode != http.StatusOK {
		answer.Body.Close()
		return nil, fmt.Errorf("the registry answered %s", answer.Status)
	}
	return answer, nil
}
