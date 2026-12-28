// What a new version needs, held to what we run.
//
// Every update that needs a newer Go, Node, Python or Kubernetes than ours is
// left out until ours has moved, whatever kind of thing it is. Renovate does
// that by itself for every kind whose publisher says what a version needs,
// once it is told what we run: one rule, for everything, made here from
// versions.env before each run. .github/renovate.json switches it on, and says
// which Python, because the tools' lock is made for an older one than any here.
//
// Two kinds Renovate does not read. A chart says which Kubernetes it needs,
// and Helm refuses to render it for another: every later version of a chart is
// rendered here already, so each is rendered for ours. A Go package with no
// releases is in go-commits.go. What nobody reads is counted and said.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"homelab/details/deliveries"
	"homelab/details/envfile"
)

// heldTo is the rule that tells Renovate what we run.
type heldTo struct {
	Description string            `json:"description"`
	Of          []string          `json:"matchPackageNames"`
	To          map[string]string `json:"constraints"`
	// By is how a need is compared, where it is not as the package's own
	// versions are.
	By map[string]string `json:"constraintsVersioning,omitempty"`
	// ours is each of them by the name it is said by.
	ours map[string]string
}

// called is what each version we are held to is called.
var called = map[string]string{
	deliveries.GoVersion:         "Go",
	deliveries.KubernetesVersion: "Kubernetes",
	deliveries.NodeVersion:       "Node",
}

// goNeeded is Renovate's name for the Go a package's go.mod asks for.
const goNeeded = "%goMod"

// heldToWhatWeRun is that rule, and what it holds to in words.
func heldToWhatWeRun(versions string, settings []byte) (*heldTo, string, error) {
	pins := envfile.Parse(versions)
	rule := &heldTo{Description: "Everything is held to what we run", Of: []string{"*"}, To: map[string]string{}, ours: map[string]string{}}
	var ours []string
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(called)) {
		v, ok := versionOf(pins[key])
		if !ok {
			errs = append(errs, fmt.Errorf("which %s we run is not in %s, so nothing is held to it", called[key], versionsPath))
			continue
		}
		ours = append(ours, called[key]+" "+v.String())
		rule.ours[called[key]] = v.String()
		switch key {
		case deliveries.GoVersion:
			// As Renovate writes it of a go.mod, and to the patch: a bare
			// version lets every other of its major through (2026-12-27).
			rule.To[goNeeded], rule.By = "<="+v.String(), map[string]string{goNeeded: "semver-coerced"}
		case deliveries.NodeVersion:
			rule.To["node"] = v.String()
		}
	}
	var written struct {
		To struct {
			Python string `json:"python"`
		} `json:"constraints"`
	}
	err := json.Unmarshal(settings, &written)
	if v, ok := versionOf(written.To.Python); ok {
		ours = append(ours, "Python "+v.String())
		rule.ours["Python"] = v.String()
	} else {
		errs = append(errs, cmp.Or(err, fmt.Errorf("which Python everything is held to is not in %s", deliveries.UpdatesPath)))
	}
	slices.Sort(ours)
	return rule, "Held to what we run: " + strings.Join(ours, ", "), errors.Join(errs...)
}

// unread says how many things there are, of each kind, whose needs nobody
// reads. reads is the kinds Renovate does, and here what is read by us.
func unread(all []deliveries.Dependency, reads []string, here map[string]bool) string {
	of, seen := map[string]int{}, map[string]bool{}
	for _, d := range all {
		if d.Datasource == "" || slices.Contains(reads, d.Datasource) || here[d.Name] || seen[d.Datasource+" "+d.Name] {
			continue
		}
		seen[d.Datasource+" "+d.Name] = true
		of[d.Datasource]++
	}
	var kinds []string
	for _, kind := range slices.SortedFunc(maps.Keys(of), func(a, b string) int { return cmp.Or(of[b]-of[a], strings.Compare(a, b)) }) {
		kinds = append(kinds, fmt.Sprintf("%d of %s", of[kind], kind))
	}
	if len(kinds) == 0 {
		return ""
	}
	return "Nobody reads what these need, so only the checks on their own pull request can tell: " + strings.Join(kinds, ", ")
}

// needsOther is that a chart needs another Kubernetes than ours.
type needsOther struct{ needs, ours string }

func (n needsOther) Error() string {
	return "needs Kubernetes " + n.needs + ", and ours is " + strings.TrimPrefix(n.ours, "v")
}

// refusal is Helm's own words for it.
var refusal = regexp.MustCompile(`chart requires kubeVersion: (.+) which is incompatible with Kubernetes (\S+)`)

func refusedByHelm(said []byte) (needsOther, bool) {
	m := refusal.FindSubmatch(said)
	if m == nil {
		return needsOther{}, false
	}
	return needsOther{needs: string(m[1]), ours: string(m[2])}, true
}

// helmRefuses is no error when Helm refuses a chart that runs on no
// Kubernetes, in the words read here. A newer Helm may say it otherwise, and
// every chart that does not fit would then be proposed with nothing said.
func helmRefuses(render renderFunc) error {
	chart, err := os.MkdirTemp("", "refused-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(chart)
	if err := os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: refused\nversion: 1.0.0\nkubeVersion: \">= 9999.0.0-0\"\n"), 0o600); err != nil {
		return err
	}
	_, err = render(helmRelease{Name: "refused", Chart: chart, Version: "1.0.0", Kubernetes: "v1.0.0"})
	if errors.As(err, new(needsOther)) {
		return nil
	}
	return fmt.Errorf("helm was to refuse a chart that runs on no Kubernetes, and that was not found in what it said, so no chart is held to our Kubernetes: %w", cmp.Or(err, errors.New("it rendered it")))
}

// runsHere is a carrier with none of its later versions that need another
// Kubernetes, so that a fix is never one of those.
func runsHere(c carrier, flawed func(string) (inside, error)) carrier {
	fits := c
	now, _ := versionOf(c.At)
	fits.later = func() ([]published, error) {
		all, err := c.later()
		return slices.DeleteFunc(slices.Clone(all), func(r published) bool {
			v, ok := versionOf(r.Tag)
			if !ok || v.before != "" || v.compare(now) <= 0 {
				return false
			}
			_, err := flawed(r.Tag)
			return errors.As(err, new(needsOther))
		}), err
	}
	return fits
}
