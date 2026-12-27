package main

import (
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

const productsPage = endOfLife + "/identifiers/purl/"

func TestAReleaseLineHoldsTheVersionsUnderIt(t *testing.T) {
	for name, c := range map[string]struct{ in, out string }{
		"26":   {"26.0.0 26.15.1", "25.9.0 27.0.0 2.6.0"},
		"1.36": {"1.36.0 1.36.12", "1.35.9 1.37.0 1.3.6"},
		"rio":  {"", "1.0.0"},
	} {
		for _, v := range versionsOf(t, strings.Fields(c.in)...) {
			if !(line{Name: name}).holds(v) {
				t.Errorf("%s leaves out %s", name, v)
			}
		}
		for _, v := range versionsOf(t, strings.Fields(c.out)...) {
			if (line{Name: name}).holds(v) {
				t.Errorf("%s takes in %s", name, v)
			}
		}
	}
}

func TestAThingIsKnownByWhatItIsMadeFrom(t *testing.T) {
	known, err := products(says(map[string]string{productsPage: `{"result":[
		{"identifier":"pkg:github/O/Tool","product":{"name":"tool"}},{"identifier":"pkg:pypi/thing","product":{"name":"thing"}},
		{"identifier":"pkg:github/o/both","product":{"name":"one"}},{"identifier":"pkg:github/o/both","product":{"name":"other"}},
		{"identifier":"pkg:github/golang/go","product":{"name":"go"}}]}`}))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		p     pinned
		place suppliers.Place
		want  string
	}{
		"a project":            {pinned{}, suppliers.Place{Project: "o/tool"}, "tool"},
		"a package":            {pinned{}, suppliers.Place{Ecosystem: "PyPI", Names: []string{"thing"}}, "thing"},
		"Go":                   {pinned{Datasource: deliveries.GoVersions}, suppliers.Place{Ecosystem: "Go", Names: []string{"stdlib", "toolchain"}}, "go"},
		"one of two products":  {pinned{}, suppliers.Place{Project: "o/both"}, ""},
		"one nobody has":       {pinned{}, suppliers.Place{Project: "o/new"}, ""},
		"one with a list only": {pinned{}, suppliers.Place{List: "node"}, ""},
	} {
		if got := known[identifier(c.p, c.place)]; got != c.want {
			t.Errorf("%s is %q, want %q", name, got, c.want)
		}
	}
	for name, body := range map[string]string{"empty": `{"result":[]}`, "no JSON": "<html>"} {
		if _, err := products(says(map[string]string{productsPage: body})); err == nil {
			t.Errorf("a list that is %s is no error", name)
		}
	}
}

func TestARunWarnsBeforeTheLineWeAreOnEnds(t *testing.T) {
	for name, c := range map[string]struct {
		line line
		want string
	}{
		"over":           {line{Name: "1.36", Over: true, Until: "2026-01-01"}, "that is over"},
		"in a month":     {line{Name: "1.36", Until: "2027-01-27"}, "supports until 2027-01-27"},
		"in a year":      {line{Name: "1.36", Until: "2027-12-27"}, ""},
		"on no day said": {line{Name: "1.36"}, ""},
		"another line's": {line{Name: "1.35", Over: true}, ""},
	} {
		got := strings.Join(ending("o/tool 1.36.2", aVersionOf(t, "1.36.2"), []line{c.line}, today), "\n")
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
