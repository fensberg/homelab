package main

import (
	"fmt"
	"strings"
	"testing"
)

func aVersionOf(t *testing.T, text string) version {
	t.Helper()
	v, ok := versionOf(text)
	if !ok {
		t.Fatalf("%q is no version", text)
	}
	return v
}

func versionsOf(t *testing.T, texts ...string) []version {
	t.Helper()
	var out []version
	for _, text := range texts {
		out = append(out, aVersionOf(t, text))
	}
	return out
}

// Oldest first, each comes before the one after it. What an image's version
// ends in is not a version that leads up to it.
func TestVersionsComeInTheirOrder(t *testing.T) {
	order := versionsOf(t, "1.2", "v1.2.3-alpha.2", "1.2.3-alpha.10", "1.2.3-rc.1", "1.2.3", "1.2.3.1", "1.10.0", "2.16.19a1", "2.16.19b1", "2.16.19rc1", "2.16.19", "2026.9.1")
	for i := range order {
		for j := range order {
			if got := order[i].compare(order[j]); (got < 0) != (i < j) || (got == 0) != (i == j) {
				t.Errorf("%s against %s is %d", order[i], order[j], got)
			}
		}
	}
	if aVersionOf(t, "v3.1.0-distroless") != aVersionOf(t, "3.1.0") {
		t.Error("an image's ending is taken for a version not out yet")
	}
	for _, text := range []string{"", "latest", "~> 1.2", "1.2.x", "1.2.3.post1", "sha256:11"} {
		if v, ok := versionOf(text); ok {
			t.Errorf("%q is read as %s", text, v)
		}
	}
	if got := fmt.Sprint(versionsOf(t, "v1.2.3-rc.1", "1.2.3.4", "1.2")); got != "[1.2.3-rc.1 1.2.3.4 1.2.0]" {
		t.Errorf("written as %s", got)
	}
}

// As publishers have written them.
func TestARangeIsReadAsItsPublisherWroteIt(t *testing.T) {
	for text, c := range map[string]struct{ in, out string }{
		"< 1.14.9":                     {"1.14.8 0.1", "1.14.9 2.0.0"},
		"<0.71.0":                      {"0.70.9", "0.71.0"},
		">= v1.20.0, < v1.20.2":        {"1.20.0 1.20.1", "1.19.9 1.20.2"},
		">=11.0.9 <11.28.5":            {"11.24.0", "11.0.8 11.28.5"},
		"v0.26.0 - v0.34.1":            {"0.26.0 0.34.1", "0.25.9 0.34.2"},
		"1.15.0-1.15.1":                {"1.15.0 1.15.1", "1.15.2"},
		">0.22.0, <=1.23.2":            {"0.22.1 1.23.2", "0.22.0 1.23.3"},
		"= 0.69.4":                     {"0.69.4", "0.69.3 0.69.5"},
		"v1.37.0":                      {"1.37.0", "1.37.1"},
		"< v1.11.10 || >= 1.12, <1.13": {"1.11.9 1.12.4", "1.11.10 1.13.0"},
		"< 2.16.19rc1":                 {"2.16.18", "2.16.19rc1 2.16.19"},
		"<= v3.0.0-rc.1":               {"2.9.0 3.0.0-beta.1", "3.0.0"},
	} {
		spans, ok := spansIn(text)
		if !ok {
			t.Errorf("%q is not read", text)
			continue
		}
		f := flaw{In: spans}
		for _, v := range versionsOf(t, strings.Fields(c.in)...) {
			if in, sure := f.known(v); !in || !sure {
				t.Errorf("%q leaves out %s", text, v)
			}
		}
		for _, v := range versionsOf(t, strings.Fields(c.out)...) {
			if in, _ := f.known(v); in {
				t.Errorf("%q takes in %s", text, v)
			}
		}
	}
	for _, text := range []string{"", "all", "all versions < fixed", "<9.x, <8.x", "3.54.0 source", "Experimental Channel: v1.4.0+"} {
		if spans, ok := spansIn(text); ok {
			t.Errorf("%q is read as %v, and nobody can say what it means", text, spans)
		}
	}
}

func TestAMendedVersionIsNotInARangeWithNoEnd(t *testing.T) {
	every := flaw{In: []span{{{">=", aVersionOf(t, "1.8.0")}}}, Fixed: versionsOf(t, "1.13.13", "1.12.15")}
	older := flaw{In: []span{
		{{">=", aVersionOf(t, "10.0.0")}, {"<", aVersionOf(t, "10.2.0")}},
		{{">=", aVersionOf(t, "11.0.0")}, {"<=", aVersionOf(t, "11.1.0")}},
	}, Fixed: versionsOf(t, "10.2.0")}
	unread := flaw{Unread: "all", Fixed: versionsOf(t, "1.12.15")}
	for name, c := range map[string]struct {
		f        flaw
		v        string
		in, sure bool
	}{
		"before the fix in its line":              {every, "1.12.6", true, true},
		"at it":                                   {every, "1.12.15", false, true},
		"in the later line, before its fix":       {every, "1.13.1", true, true},
		"past every fix, in a range with no end":  {every, "13.2.2", false, false},
		"named, and only an older line is mended": {older, "11.1.0", true, true},
		"the older line, once mended":             {older, "10.2.0", false, true},
		"a line nothing names":                    {older, "12.0.0", false, true},
		"words nobody can read":                   {unread, "1.12.6", false, false},
		"the same, of one as new as its fix":      {unread, "1.12.15", false, true},
		"in what was read of it":                  {flaw{Unread: "all", In: []span{{{"<", aVersionOf(t, "2.0.0")}}}}, "1.0.0", true, true},
		"words nobody can read, and no fix":       {flaw{Unread: "all"}, "9.0.0", false, false},
	} {
		if in, sure := c.f.known(aVersionOf(t, c.v)); in != c.in || sure != c.sure {
			t.Errorf("%s: %v, and sure is %v", name, in, sure)
		}
	}
}

// The smallest fix in the line that runs, and one further on for what that
// line never mends.
func TestTheNearestFixIsTheOneProposed(t *testing.T) {
	below := func(fixes ...string) flaw {
		f := flaw{Fixed: versionsOf(t, fixes...)}
		for _, fix := range f.Fixed {
			f.In = append(f.In, span{{">=", version{numbers: [4]int{fix.numbers[0], fix.numbers[1]}}}, {"<", fix}})
		}
		return f
	}
	all := func(fix string) flaw { return flaw{In: []span{{{"<", aVersionOf(t, fix)}}}, Fixed: versionsOf(t, fix)} }
	for name, c := range map[string]struct {
		now     string
		flaws   []flaw
		closest int
		want    string
	}{
		"one line, both mend it":              {"1.1.0", []flaw{below("1.1.2", "2.2.0")}, 2, "[1.1.2]"},
		"the last of several":                 {"1.14.7", []flaw{all("1.14.8"), all("1.14.9")}, 2, "[1.14.9]"},
		"some only in the next minor":         {"1.14.7", []flaw{all("1.14.9"), all("1.15.0")}, 2, "[1.14.9 1.15.0]"},
		"a tool goes to the next minor":       {"1.75.0", []flaw{all("1.75.2"), all("1.76.1")}, 1, "[1.76.1]"},
		"and keeps to its major while it can": {"1.75.0", []flaw{all("1.76.1"), all("2.0.3")}, 1, "[1.76.1 2.0.3]"},
		"only in a later one":                 {"1.1.0", []flaw{all("2.2.0")}, 2, "[2.2.0]"},
		"a fix with a flaw of its own":        {"1.1.0", []flaw{all("1.1.2"), {In: []span{{{"=", aVersionOf(t, "1.1.2")}}}, Fixed: versionsOf(t, "1.1.3")}}, 2, "[1.1.3]"},
		"none anywhere":                       {"1.1.0", []flaw{{In: []span{{{">=", aVersionOf(t, "1.0.0")}}}}}, 2, "[]"},
		"nothing wrong with it":               {"3.0.0", []flaw{all("2.2.0")}, 2, "[]"},
	} {
		if got := fmt.Sprint(cures(aVersionOf(t, c.now), c.flaws, c.closest)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
