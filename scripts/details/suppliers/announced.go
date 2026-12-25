package suppliers

import (
	"fmt"
	"strings"
)

// Announced is one entry under advisories: whose GitHub project speaks for a
// thing whose name does not say so, and the list its publisher keeps
// elsewhere.
type Announced struct {
	// Of is the thing, as Renovate names it. One that ends in a slash is
	// everything under it.
	Of string
	// Project is owner/name on GitHub.
	Project string
	// List is a publisher's own list, by the name procurement reads it under.
	List string
}

// Place is where a version's vulnerabilities are looked up.
type Place struct {
	// Project is owner/name on GitHub, for its own advisories and for what
	// OSV has of it.
	Project string
	// Ecosystem and Names are what OSV has a package under.
	Ecosystem string
	Names     []string
	// List is a publisher's own.
	List string
}

// Announcements is every entry under advisories:, in the order written.
func Announcements(body []byte) ([]Announced, error) {
	doc, err := list(body)
	if err != nil {
		return nil, err
	}
	entries, _ := doc["advisories"].([]any)
	var out []Announced
	for i, e := range entries {
		entry, _ := e.(map[string]any)
		one := Announced{}
		one.Of, _ = entry["of"].(string)
		one.Project, _ = entry["project"].(string)
		one.List, _ = entry["list"].(string)
		if one.Of == "" || one.Project == "" && one.List == "" {
			return nil, fmt.Errorf("%s: entry %d under advisories: does not say what it is of, and a project or a list", Path, i+1)
		}
		out = append(out, one)
	}
	return out, nil
}

// PlaceOf is where the vulnerabilities of a thing are looked up, by where
// Renovate finds its versions and what it calls it. It is false when there is
// nowhere, and such a thing is one to stop using (#1098).
func PlaceOf(datasource, name string, entries []Announced) (Place, bool) {
	place := Place{}
	switch datasource {
	case "pypi":
		return Place{Ecosystem: "PyPI", Names: []string{name}}, true
	case "npm":
		return Place{Ecosystem: "npm", Names: []string{name}}, true
	case "go":
		return Place{Ecosystem: "Go", Names: []string{name}}, true
	case "golang-version":
		// Its library, and what comes with it to build one.
		return Place{Ecosystem: "Go", Names: []string{"stdlib", "toolchain"}}, true
	case "github-releases", "github-tags":
		place.Project = name
	case "terraform-provider":
		// Never by an entry: tailscale/tailscale is a provider's name, and that
		// of the program it drives.
		owner, provider, ok := strings.Cut(name, "/")
		return Place{Project: owner + "/terraform-provider-" + provider}, ok
	case "docker":
		// An account on GitHub's registry is the one on GitHub. No other
		// registry's says whose project an image is of.
		if rest, ok := strings.CutPrefix(name, "ghcr.io/"); ok && strings.Count(rest, "/") == 1 {
			place.Project = rest
		}
	}
	for _, e := range entries {
		if e.Of != name && !(strings.HasSuffix(e.Of, "/") && strings.HasPrefix(name, e.Of)) {
			continue
		}
		if e.Project != "" {
			place.Project = e.Project
		}
		if e.List != "" {
			place.List = e.List
		}
	}
	return place, place.Project != "" || place.List != ""
}
