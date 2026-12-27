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
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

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

// goWeRun is the Go the tools here are built with, of what Renovate read.
func goWeRun(all []deliveries.Dependency) (version, bool) {
	for _, d := range all {
		if d.File == versionsPath && d.Datasource == deliveries.GoVersions {
			return versionOf(d.Version)
		}
	}
	return version{}, false
}

// waitsForGo is the rule that leaves out a package's newest commit, and why,
// where that needs a newer Go than ours. A release of the package is not left
// out with it: Renovate looks at what that needs.
func waitsForGo(p pinned, ours version, ask asking) (*choiceRule, []string, error) {
	// A capital is written there as ! and its small letter.
	at := goPackages + aCapital.ReplaceAllStringFunc(p.Name, func(c string) string { return "!" + strings.ToLower(c) })
	body, _, err := ask(at+"/@latest", "")
	if err != nil {
		return nil, nil, fmt.Errorf("the newest commit of %s: %w", p.Name, err)
	}
	var newest struct{ Version string }
	if err := json.Unmarshal(body, &newest); err != nil {
		return nil, nil, fmt.Errorf("the newest commit of %s: %w", p.Name, err)
	}
	if body, _, err = ask(at+"/@v/"+newest.Version+".mod", ""); err != nil {
		return nil, nil, fmt.Errorf("the Go %s needs: %w", p.Name, err)
	}
	// One that names none is from before Go had it, and works with any.
	m := needsGo.FindSubmatch(body)
	if m == nil {
		return nil, nil, nil
	}
	needs, ok := versionOf(string(m[1]))
	if !ok {
		return nil, nil, fmt.Errorf("the Go %s needs is written %q, which is no version", p.Name, m[1])
	}
	if needs.compare(ours) <= 0 {
		return nil, nil, nil
	}
	off := false
	rule := &choiceRule{Description: "The newest commit of " + p.Name + " left out", Updates: []string{"digest"},
		Rule: deliveries.Rule{Managers: []string{p.Manager}, Names: []string{p.Name}, On: &off}}
	return rule, []string{fmt.Sprintf("Left out until Go moves: the newest commit of %s needs Go %s, and ours is %s", p.Name, needs, ours)}, nil
}
