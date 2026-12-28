// What runs inside a chart, and the first chart that carries a mended one.
//
// A chart's version says nothing of the programs in it, and those are what
// has the vulnerability. So a chart is rendered with our own values and each
// image it runs is looked up; the fix is then the latest safe chart from the
// first whose images are mended. Flux's install is the same: a version of Flux is a set of
// controllers, each with a version of its own.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/drafter"
	"homelab/details/envfile"
	"homelab/details/flux"
	"homelab/details/ghapi"
)

// carrier is a pin whose version is of something that holds other programs.
type carrier struct {
	// Name is what Renovate calls it, and At its version. File is where it is
	// pinned.
	Name, At, File string
	// holds is the images one version of it runs.
	holds func(version string) ([]reference, error)
	// later is every version its publisher has.
	later func() ([]published, error)
}

// ran is each image something rendered runs, at the version it runs it at.
var ran = regexp.MustCompile(`(?m)(?:\bimage:\s*["']?|=)((?:[\w.-]+/)*[\w.-]+/[\w.-]+):(v?\d[\w.-]*)`)

func imagesRunBy(rendered string) []reference {
	var out []reference
	for _, m := range ran.FindAllStringSubmatch(rendered, -1) {
		r := reference{Name: m[1], Tag: m[2]}
		if host, _, _ := strings.Cut(r.Name, "/"); !strings.ContainsAny(host, ".:") {
			r.Name = "docker.io/" + r.Name
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b reference) int { return strings.Compare(a.Name+a.Tag, b.Name+b.Tag) })
	return out
}

// chartHolds is what a release's chart runs at a version, with our values and
// none of the images they pin: those are of the chart we have now.
func chartHolds(r helmRelease, render renderFunc) func(string) ([]reference, error) {
	return func(version string) ([]reference, error) {
		images, err := imagesIn(r.Values)
		if err != nil {
			return nil, err
		}
		for _, image := range images {
			delete(image.holder, "tag")
			delete(image.holder, "digest")
			delete(image.holder, "sha")
		}
		at := r
		at.Version = version
		at.Values = standingIn(r)
		out, err := render(at)
		return imagesRunBy(out), err
	}
}

// standingIn is a release's values, with what its chart asks a cluster for
// where there is none to ask. The runners' chart looks for the controller's
// account, and names it in a role and in nothing that runs.
func standingIn(r helmRelease) map[string]any {
	if r.Chart != ghapi.RunnerScaleSetChart || r.Values["controllerServiceAccount"] != nil {
		return r.Values
	}
	values := maps.Clone(r.Values)
	values["controllerServiceAccount"] = map[string]any{"name": "stand-in", "namespace": "stand-in"}
	return values
}

// listsFunc is every version of a chart where it is published.
type listsFunc func(repository, chart string) ([]published, error)

// chartVersions asks a Helm repository for its index, and a registry for the
// tags it has, which says no days: datedCharts.
func chartVersions(repository, chart string) ([]published, error) {
	client := &http.Client{Timeout: time.Minute}
	if rest, ok := strings.CutPrefix(repository, "oci://"); ok {
		base, name := registryOf(rest + "/" + chart)
		return registryTags(client, base, name)
	}
	body, err := readText(strings.TrimSuffix(repository, "/") + "/index.yaml")
	if err != nil {
		return nil, err
	}
	return versionsListed(body, chart)
}

func versionsListed(index, chart string) ([]published, error) {
	docs, err := drafter.Documents([]byte(index))
	if err != nil {
		return nil, err
	}
	var out []published
	for _, doc := range docs {
		entries, _ := doc["entries"].(map[string]any)
		versions, _ := entries[chart].([]any)
		for _, v := range versions {
			entry, _ := v.(map[string]any)
			if version, ok := entry["version"].(string); ok {
				// One with no date it can be read from is never taken for old.
				on, _ := time.Parse(time.RFC3339, fmt.Sprint(entry["created"]))
				out = append(out, published{Tag: version, On: on})
			}
		}
	}
	return out, nil
}

func registryTags(client *http.Client, base, name string) ([]published, error) {
	var out []published
	for page := base + "/v2/" + name + "/tags/list?n=1000"; page != ""; {
		answer, err := registryAnswer(client, http.MethodGet, base, page)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(answer.Body)
		answer.Body.Close()
		if err != nil {
			return nil, err
		}
		var said struct {
			Tags []string `json:"tags"`
		}
		if err := json.Unmarshal(body, &said); err != nil {
			return nil, err
		}
		for _, tag := range said.Tags {
			out = append(out, published{Tag: tag})
		}
		page = ""
		if m := nextPage.FindStringSubmatch(answer.Header.Get("Link")); m != nil {
			page = m[1]
			if strings.HasPrefix(page, "/") {
				page = base + page
			}
		}
	}
	return out, nil
}

// carriersIn is every pin here that carries other programs: each release's
// chart, each cloud controller's, and Flux.
func carriersIn(root string, render renderFunc, lists listsFunc, read readFunc, ask asking) ([]carrier, error) {
	stand, err := os.ReadFile(filepath.Join(root, flux.StandInsPath))
	if err != nil {
		return nil, err
	}
	versions, err := os.ReadFile(filepath.Join(root, versionsPath))
	if err != nil {
		return nil, err
	}
	pins := envfile.Parse(string(versions))
	of := func(name, file string, r helmRelease) carrier {
		r.Kubernetes = pins[deliveries.KubernetesVersion]
		return carrier{Name: name, At: r.Version, File: file, holds: chartHolds(r, render),
			later: func() ([]published, error) {
				all, err := lists(r.Repository, r.Chart)
				if err != nil {
					return nil, err
				}
				return datedCharts(ask, r.Repository, r.Chart, all)
			}}
	}
	var out []carrier
	err = fs.WalkDir(os.DirFS(root), path.Clean(flux.Core), func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Ext(file) != ".yaml" {
			return err
		}
		body, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || !strings.Contains(string(body), "kind: "+flux.HelmRelease+"\n") {
			return err
		}
		releases, err := releasesIn(string(body), envfile.Parse(string(stand)))
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		for _, r := range releases {
			if r.Repository == "" || r.Version == "" {
				continue
			}
			name := r.Chart
			if rest, ok := strings.CutPrefix(r.Repository, "oci://"); ok {
				name = rest + "/" + r.Chart
			}
			out = append(out, of(name, file, r))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for file, key := range deliveries.Controllers {
		body, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			return nil, err
		}
		values, err := drafter.Documents(body)
		if err != nil || len(values) != 1 {
			return nil, errors.Join(err, fmt.Errorf("%s holds %d documents, and it is one chart's values", file, len(values)))
		}
		r, err := controllerChart(string(versions), key, pins[key])
		if err != nil {
			return nil, err
		}
		r.Values = values[0]
		out = append(out, of(strings.TrimPrefix(r.Repository, "oci://")+"/"+r.Chart, versionsPath, r))
	}
	out = append(out, carrier{
		Name: fluxProject, At: pins[deliveries.FluxVersion], File: versionsPath,
		holds: func(version string) ([]reference, error) {
			install, err := read(fluxPublisher + strings.TrimPrefix(version, "v") + "/install.yaml")
			return imagesRunBy(install), err
		},
		later: func() ([]published, error) { return releases(ask, fluxProject) },
	})
	if len(out) < 3 {
		return nil, errors.New("no chart was found, so none was looked into")
	}
	slices.SortFunc(out, func(a, b carrier) int { return strings.Compare(a.Name+a.File, b.Name+b.File) })
	return out, nil
}

const fluxProject = "fluxcd/flux2"

// releases is the newest hundred a project has made on GitHub.
func releases(ask asking, project string) ([]published, error) {
	body, _, err := ask(gitHubAPI+"/repos/"+project+"/releases?per_page=100", "")
	if err != nil {
		return nil, err
	}
	var said []published
	if err := json.Unmarshal(body, &said); err != nil {
		return nil, fmt.Errorf("the releases of %s: %w", project, err)
	}
	return said, nil
}

// releasesOf is what each of those is called.
func releasesOf(ask asking, project string) ([]string, error) {
	said, err := releases(ask, project)
	if err != nil {
		return nil, err
	}
	return tagsOf(said), nil
}

func tagsOf(versions []published) []string {
	var out []string
	for _, r := range versions {
		out = append(out, r.Tag)
	}
	return out
}

// firstMended is the earliest later version of a carrier with as few flaws as
// its newest has, and false when the newest has as many as the one here. A
// program mended in one chart is mended in those after it, so they are halved
// and not tried in turn.
func firstMended(c carrier, flaws func(version string) (int, error)) (string, bool, error) {
	now, ok := versionOf(c.At)
	if !ok {
		return "", false, fmt.Errorf("%s is at %q, which is no version", c.Name, c.At)
	}
	all, err := c.later()
	if err != nil {
		return "", false, fmt.Errorf("the versions of %s: %w", c.Name, err)
	}
	var after []string
	of := func(text string) version { v, _ := versionOf(text); return v }
	for _, text := range tagsOf(all) {
		if v, ok := versionOf(text); ok && v.before == "" && v.compare(now) > 0 {
			after = append(after, text)
		}
	}
	if len(after) == 0 {
		return "", false, nil
	}
	slices.SortFunc(after, func(a, b string) int { return of(a).compare(of(b)) })
	have, err := flaws(c.At)
	if err != nil {
		return "", false, err
	}
	least, err := flaws(after[len(after)-1])
	if err != nil || least >= have {
		return "", false, err
	}
	var failed error
	at := sort.Search(len(after)-1, func(i int) bool {
		if failed != nil {
			return true
		}
		n, err := flaws(after[i])
		failed = err
		return n <= least
	})
	return after[at], failed == nil, failed
}
