// Package flux names the kinds of Flux object this estate's programs and
// guards tell apart.
//
// The contractor's health gate asks which Kustomizations and HelmReleases
// have reconciled; the guards over a site's applications tell a release
// source from the Kustomization that runs it. Each reads a kind out of a
// document and compares it, so the kinds are written here once.
package flux

const (
	// Kustomization reconciles a directory of manifests from a source.
	Kustomization = "Kustomization"
	// HelmRelease reconciles a chart.
	HelmRelease = "HelmRelease"
	// HelmRepository is a source a HelmRelease names its chart's repository
	// by.
	HelmRepository = "HelmRepository"
	// Core is where what every site's Flux runs is written.
	Core = "infrastructure/"
	// StandInsPath is a stand-in for each value Flux fills in at a site.
	StandInsPath = "tests/flux-substitutions.env"
	// ChartsPath holds the package of each chart installed here, brought by
	// what moves the chart and rendered by the tests.
	ChartsPath = "tests/charts"
	// OCIRepository is a source pinned to an artifact in a registry: how a
	// site names the release of an application it runs.
	OCIRepository = "OCIRepository"
	// GitRepository is a source that follows a branch of a repository: how a
	// site's Flux reads this one.
	GitRepository = "GitRepository"
	// KustomizeAPI begins the apiVersion of every Kustomization Flux runs,
	// whichever version it is; Kubernetes' own kustomize has its own.
	KustomizeAPI = "kustomize.toolkit.fluxcd.io/"
	// Kustomizations is the kind above as kubectl is asked for it, said in
	// full: Kubernetes' own kustomize has a kind of the same short name.
	Kustomizations = "kustomizations.kustomize.toolkit.fluxcd.io"
	// PartOf is the label that says what an object belongs to, and Upgrades
	// what it says on a step of an upgrade (clusters/<site>/upgrades.yaml). A
	// step is unfinished while an upgrade is due, and what ends it comes after
	// a converge. So nothing that asks whether the site is well may wait for one.
	PartOf   = "app.kubernetes.io/part-of"
	Upgrades = "upgrades"
	// Force is the annotation that has Flux replace an object - delete it
	// and make it again - when an edit of it is refused, and only then; and
	// Forced is its value that says so.
	Force  = "kustomize.toolkit.fluxcd.io/force"
	Forced = "Enabled"
)
