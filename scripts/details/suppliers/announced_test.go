package suppliers

import (
	"reflect"
	"strings"
	"testing"
)

func TestWhereAVulnerabilityIsLookedUp(t *testing.T) {
	entries, err := Announcements([]byte(`advisories:
  - of: quay.io/a/
    project: a-project/a
  - of: quay.io/a/b
    project: b-project/b
  - of: node
    project: nodejs/node
    list: node
  - of: x/y
    list: elsewhere
`))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		datasource, thing string
		want              Place
		found             bool
	}{
		"a release on GitHub is its project":       {"github-releases", "c/d", Place{Project: "c/d"}, true},
		"and one with a list as well has both":     {"github-tags", "x/y", Place{Project: "x/y", List: "elsewhere"}, true},
		"an image on GitHub's registry is too":     {"docker", "ghcr.io/c/d", Place{Project: "c/d"}, true},
		"one deeper in it says no project":         {"docker", "ghcr.io/c/d/e", Place{}, false},
		"an image elsewhere is as the list says":   {"docker", "quay.io/a/z", Place{Project: "a-project/a"}, true},
		"and the later entry is the closer one":    {"docker", "quay.io/a/b", Place{Project: "b-project/b"}, true},
		"one the list does not name has nowhere":   {"docker", "quay.io/other/z", Place{}, false},
		"a provider is in a repository for it":     {"terraform-provider", "c/d", Place{Project: "c/terraform-provider-d"}, true},
		"and an entry is of no provider":           {"terraform-provider", "x/y", Place{Project: "x/terraform-provider-y"}, true},
		"a Python package is in OSV":               {"pypi", "p", Place{Ecosystem: "PyPI", Names: []string{"p"}}, true},
		"a Node package is":                        {"npm", "p", Place{Ecosystem: "npm", Names: []string{"p"}}, true},
		"a Go package is":                          {"go", "p", Place{Ecosystem: "Go", Names: []string{"p"}}, true},
		"and Go itself, by its two halves":         {"golang-version", "go", Place{Ecosystem: "Go", Names: []string{"stdlib", "toolchain"}}, true},
		"Node itself is as the list says":          {"node-version", "node", Place{Project: "nodejs/node", List: "node"}, true},
		"a kind nobody has thought of has nowhere": {"something-new", "c/d", Place{}, false},
	} {
		if got, found := PlaceOf(c.datasource, c.thing, entries); found != c.found || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v and %v", name, got, found)
		}
	}
}

func TestAnEntryThatSaysNoPlaceIsRefused(t *testing.T) {
	for _, body := range []string{"advisories:\n  - of: a\n", "advisories:\n  - project: a/b\n"} {
		if _, err := Announcements([]byte(body)); err == nil || !strings.Contains(err.Error(), "entry 1 under advisories:") {
			t.Errorf("%q: %v", body, err)
		}
	}
}
