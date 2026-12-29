package deliveries

import (
	"encoding/json"
	"fmt"
	"os"
)

// UpdatesPath is where Renovate is told which versions it may move.
const UpdatesPath = ".github/renovate.json"

// Dependency is one version, as Renovate's report has it.
type Dependency struct {
	Name       string `json:"depName"`
	Package    string `json:"packageName"`
	Version    string `json:"currentValue"`
	Locked     string `json:"lockedVersion"`
	Digest     string `json:"currentDigest"`
	Datasource string `json:"datasource"`
	Kind       string `json:"depType"`
	Skipped    string `json:"skipReason"`
	Written    string `json:"replaceString"`
	// On is false for what Renovate leaves alone unless a rule says otherwise,
	// as it does every Go package taken in through another.
	On *bool `json:"enabled"`
	// File is where it is written, and Manager which of Renovate's readers
	// found it there.
	File    string `json:"-"`
	Manager string `json:"-"`
}

// Where Renovate finds the versions of a thing, and its readers, where a
// program tells them apart.
const (
	GitHubReleases    = "github-releases"
	GitHubRunners     = "github-runners"
	GoVersions        = "golang-version"
	NodeVersions      = "node-version"
	KubernetesKinds   = "kubernetes-api"
	TerraformProvider = "terraform-provider"

	ReadsActions  = "github-actions"
	ReadsRenovate = "renovate-config"
)

// Reading is every version in a report of Renovate's. One that holds none is
// an error: it looks the same as a repository with nothing to move.
func Reading(file string) ([]Dependency, error) {
	var report struct {
		Repositories map[string]struct {
			PackageFiles map[string][]struct {
				File string       `json:"packageFile"`
				Deps []Dependency `json:"deps"`
			} `json:"packageFiles"`
		} `json:"repositories"`
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &report); err != nil {
		return nil, fmt.Errorf("%s is no report of Renovate's: %w", file, err)
	}
	var all []Dependency
	for _, repository := range report.Repositories {
		for manager, files := range repository.PackageFiles {
			for _, f := range files {
				for _, d := range f.Deps {
					d.File, d.Manager = f.File, manager
					all = append(all, d)
				}
			}
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("%s holds no version at all", file)
	}
	return all, nil
}

// Rule is one of Renovate's packageRules: what it matches on and what it
// says, of those a program here reads or writes.
type Rule struct {
	Managers    []string `json:"matchManagers,omitempty"`
	Datasources []string `json:"matchDatasources,omitempty"`
	Kinds       []string `json:"matchDepTypes,omitempty"`
	Names       []string `json:"matchDepNames,omitempty"`
	Packages    []string `json:"matchPackageNames,omitempty"`
	Files       []string `json:"matchFileNames,omitempty"`
	On          *bool    `json:"enabled,omitempty"`
	Slug        string   `json:"groupSlug,omitempty"`
	After       struct {
		Commands []string `json:"commands"`
	} `json:"postUpgradeTasks,omitzero"`
}

// RulesIn is each of the packageRules in Renovate's settings, as it is
// written.
func RulesIn(settings []byte) ([]json.RawMessage, error) {
	var file struct {
		Rules []json.RawMessage `json:"packageRules"`
	}
	err := json.Unmarshal(settings, &file)
	return file.Rules, err
}
