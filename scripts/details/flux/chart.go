package flux

import (
	"path"
	"strings"
)

// Chart is what a HelmRelease installs. Repository is the address its chart
// is listed under, without the chart's own name.
type Chart struct{ Name, Version, Repository string }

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
