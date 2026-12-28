// A Go package with no releases, held to the Go we run.
//
// Renovate leaves out a release that needs a newer Go. A package with no
// releases is known by its commit, and of those Renovate takes the newest and
// does not look at what it needs: one that needed Go 1.27 raised Go itself,
// and held up the three it came with (#1254). So what the newest commit needs
// is asked here, and one that needs more than we run is left out until Go has
// moved. There is no older commit to offer: Renovate knows the newest alone.
package main

import (
	"fmt"
	"regexp"

	"homelab/details/deliveries"
)

const goPackages = "https://proxy.golang.org/"

var (
	// aCommit is a version Go made of a commit: when it was, and which.
	aCommit = regexp.MustCompile(`[.-]\d{14}-[0-9a-f]{12}$`)
	// needsGo is the oldest Go a package works with, in its go.mod.
	needsGo  = regexp.MustCompile(`(?m)^go\s+(\S+)`)
	aCapital = regexp.MustCompile(`[A-Z]`)
)

// waitsForGo is the rule that leaves out a package's newest commit, and why,
// where that needs a newer Go than ours. A release of the package is not left
// out with it: Renovate looks at what that needs.
func waitsForGo(p pinned, ours version, ask asking) (*choiceRule, []string, error) {
	var newest struct{ Version string }
	if err := askedFor(ask, proxied(p.Name)+"/@latest", &newest); err != nil {
		return nil, nil, fmt.Errorf("the newest commit of %s: %w", p.Name, err)
	}
	needs, err := goNeededBy(ask, p.Name, newest.Version)
	if err != nil {
		return nil, nil, err
	}
	if needs.compare(ours) <= 0 {
		return nil, nil, nil
	}
	off := false
	rule := &choiceRule{Description: "The newest commit of " + p.Name + " left out", Updates: []string{"digest"},
		Rule: deliveries.Rule{Managers: []string{p.Manager}, Names: []string{p.Name}}, Force: &forced{Rule: deliveries.Rule{On: &off}}}
	return rule, []string{fmt.Sprintf("Left out until Go moves: the newest commit of %s needs Go %s, and ours is %s", p.Name, needs, ours)}, nil
}
