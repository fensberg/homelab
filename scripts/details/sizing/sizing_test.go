package sizing

import (
	"strings"
	"testing"
)

// A size is believed only for what its source can bear. A publisher's figure
// and an estimate need saying what they are; a measurement needs the window
// it was taken over and what the thing was doing, because a reading from a
// thing that sat idle is the mistake this exists to stop.
func TestASourceSaysEnoughToBeBelievedOrIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		s    Source
		want string
	}{
		"a publisher's figure":               {Source{Kind: Publisher, Detail: "the vendor's guide"}, ""},
		"an estimate":                        {Source{Kind: Estimate, Detail: "twice the chart's default"}, ""},
		"a measurement, with its window":     {Source{Kind: Measured, Detail: "peak plus a fifth", Over: "720h", Load: "ten players, a built-up world"}, ""},
		"no detail":                          {Source{Kind: Estimate}, "gives no detail"},
		"a kind that is not one":             {Source{Kind: "guess", Detail: "x"}, "is not one of"},
		"a measurement with no window":       {Source{Kind: Measured, Detail: "x", Load: "players"}, "not over how long"},
		"a measurement of an afternoon":      {Source{Kind: Measured, Detail: "x", Over: "3h", Load: "players"}, "a day or more"},
		"a measurement of a thing left idle": {Source{Kind: Measured, Detail: "x", Over: "720h"}, "sat idle"},
		"an estimate that claims a window":   {Source{Kind: Estimate, Detail: "x", Over: "720h"}, "only a measured size was watched"},
	} {
		err := c.s.Check("the thing")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s was refused: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: wanted a refusal saying %q, got %v", name, c.want, err)
		}
	}
}

// A declaration is believed whole or not at all: every entry names an
// object, says something about it, and gives a source that can be believed.
func TestADeclarationOfSizesIsBelievedOnlyWhole(t *testing.T) {
	good := Source{Kind: Estimate, Detail: "twice the chart's default"}
	for name, c := range map[string]struct {
		d    Declared
		want string
	}{
		"nothing declared":          {Declared{}, ""},
		"an object and its source":  {Declared{"Deployment/thing": {"app": good}}, ""},
		"not a Kind/name":           {Declared{"thing": {"app": good}}, "not a Kind/name"},
		"a kind with no name":       {Declared{"Deployment/": {"app": good}}, "not a Kind/name"},
		"an object said nothing of": {Declared{"Deployment/thing": {}}, "says nothing about it"},
		"a source not to believe":   {Declared{"Deployment/thing": {"app": {Kind: Estimate}}}, "container app"},
	} {
		err := c.d.Check("the declaration")
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s was refused: %v", name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: wanted a refusal saying %q, got %v", name, c.want, err)
		}
	}
}
