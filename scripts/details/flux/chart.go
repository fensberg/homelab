package flux

import (
	"cmp"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"homelab/details/ghapi"
)

// Chart is what a HelmRelease installs. Repository is the address its chart
// is listed under, without the chart's own name.
type Chart struct{ Name, Version, Repository string }

// Package is where this repository keeps the chart's package. One for each
// chart, at the version installed, which the package itself says.
func (c Chart) Package() string { return ChartsPath + "/" + path.Base(c.Name) + ".tgz" }

var filledIn = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// StoodIn is a manifest with each value Flux fills in at a site stood in for.
// One that is not given stays as it is written.
func StoodIn(body string, given map[string]string) string {
	return filledIn.ReplaceAllStringFunc(body, func(s string) string {
		if value, ok := given[filledIn.FindStringSubmatch(s)[1]]; ok {
			return value
		}
		return s
	})
}

// KubernetesFlag tells Helm which Kubernetes to render a chart for.
const KubernetesFlag = "--kube-version"

// SkipTestsFlag tells Helm to leave out a chart's own tests.
const SkipTestsFlag = "--skip-tests"

// RunsTests is whether Flux runs the tests of a release's chart, which are
// pods like any other. It does not unless the release says so, and then
// nothing they name is run.
func RunsTests(release map[string]any) bool {
	spec, _ := release["spec"].(map[string]any)
	test, _ := spec["test"].(map[string]any)
	enabled, _ := test["enable"].(bool)
	return enabled
}

// Image is an image as something rendered names it.
type Image struct{ Name, Tag, Digest string }

// ran is each image something rendered runs: whatever image: names, by a
// version, a word or a digest alone, and what an argument names by its version.
// A chart may write the name on the line below, where one with no slash would
// be the first key of a definition's own field called image.
var ran = regexp.MustCompile(`(?m)(?:^[ \t]*(?:- )?image:(?:[ \t]*["']?((?:[\w.-]+(?::\d+)?/)?(?:[\w.-]+/)*[\w.-]+)|\s*["']?((?:[\w.-]+(?::\d+)?/)(?:[\w.-]+/)*[\w.-]+))` +
	`(?::(\w[\w.-]*))?(?:@(sha256:[0-9a-f]{64}))?|=((?:[\w.-]+/)*[\w.-]+/[\w.-]+):(v?\d[\w.-]*))`)

// ImagesRunBy is each image something rendered runs, by its registry's name
// for it. What looks one up at night and what asks of a pull request whether
// it can be both read it here, so neither knows of one the other does not.
func ImagesRunBy(rendered string) []Image {
	var out []Image
	for _, m := range ran.FindAllStringSubmatch(rendered, -1) {
		r := Image{Name: m[1] + m[2] + m[5], Tag: m[3] + m[6]}
		if r.Tag == "" {
			r.Digest = m[4]
		}
		if host, _, named := strings.Cut(r.Name, "/"); !named || !strings.ContainsAny(host, ".:") {
			r.Name = "docker.io/" + r.Name
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Image) int { return cmp.Compare(a.Name+a.Tag+a.Digest, b.Name+b.Tag+b.Digest) })
	return out
}

const controllersAccount = "controllerServiceAccount"

// Answered is a release's settings, with what its chart asks a cluster for
// where there is none to ask. The runners' chart looks for the controller's
// account, and names it in a role and in nothing that runs.
func Answered(chart string, values map[string]any) map[string]any {
	if chart != ghapi.RunnerScaleSetChart || values[controllersAccount] != nil {
		return values
	}
	answered := map[string]any{controllersAccount: map[string]any{"name": "stand-in", "namespace": "stand-in"}}
	maps.Copy(answered, values)
	return answered
}

// ChartName is the chart a HelmRelease installs: the one it names in a Helm
// repository, or the source it takes, which is named for the chart it holds
// (policy/conftest/rules/releases).
func ChartName(release map[string]any) string {
	if name := text(release, "spec", "chartRef", "name"); name != "" {
		return name
	}
	return text(release, "spec", "chart", "spec", "chart")
}

// ChartOf is the chart a HelmRelease installs, with its version and where it
// is from as the source among docs says. A source that is not among them
// leaves what it alone says empty.
func ChartOf(release map[string]any, docs []map[string]any) Chart {
	chart := Chart{Name: ChartName(release), Version: text(release, "spec", "chart", "spec", "version")}
	kind, ref := HelmRepository, []string{"spec", "chart", "spec", "sourceRef"}
	taken := text(release, "spec", "chartRef", "name") != ""
	if taken {
		kind, ref = OCIRepository, []string{"spec", "chartRef"}
	}
	of := func(key string) string { return text(release, append(ref[:len(ref):len(ref)], key)...) }
	namespace := of("namespace")
	if namespace == "" {
		namespace = text(release, "metadata", "namespace")
	}
	for _, doc := range docs {
		if doc["kind"] != kind || text(doc, "metadata", "name") != of("name") || text(doc, "metadata", "namespace") != namespace {
			continue
		}
		chart.Repository = text(doc, "spec", "url")
		if taken {
			chart.Version = text(doc, "spec", "ref", "tag")
			chart.Repository = strings.TrimSuffix(chart.Repository, "/"+path.Base(chart.Repository))
		}
	}
	return chart
}

// text is the words at a path in a document, or none.
func text(doc map[string]any, at ...string) string {
	var v any = doc
	for _, key := range at {
		m, _ := v.(map[string]any)
		v = m[key]
	}
	s, _ := v.(string)
	return s
}
