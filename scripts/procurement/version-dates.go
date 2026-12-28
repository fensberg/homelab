// Which versions of a thing there are, and when each was put where we take it
// from.
//
// The week a new version waits is counted from the day it reached whoever
// serves the file we install, and not from its project's own release: a bad
// file uploaded today for an old release would else not wait at all. So each
// kind is asked for where it comes from. Renovate reads the same places.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

const (
	dockerHub     = "https://hub.docker.com/v2/repositories/"
	quayAPI       = "https://quay.io/api/v1/repository/"
	kubernetesHub = "https://registry.k8s.io/v2/"
	goDownloads   = "https://go.dev/dl/?mode=json&include=all"
	goToolchains  = goPackages + "golang.org/toolchain/@v/v0.0.1-go"
)

// published is one version of a thing, and when it came out.
type published struct {
	Tag  string    `json:"tag_name"`
	On   time.Time `json:"published_at"`
	Test bool      `json:"prerelease"`
}

// errNoList is that a thing's versions are listed nowhere this reads.
var errNoList = errors.New("its versions are listed nowhere that is read here")

// runs is the Go and Node we have, which a package may need a newer one than.
type runs struct{ Go, Node version }

// image is whether a pin is of an image or a chart in a registry.
func (p pinned) image() bool {
	host, _, _ := strings.Cut(p.Name, "/")
	return !p.alertedOn() && (p.Datasource == "docker" || strings.Contains(host, "."))
}

// versionsFor is every version of a pin where it is published. Of a package
// GitHub raises alerts for, it is those that run on what we have.
func (l *library) versionsFor(p pinned, place suppliers.Place) ([]published, error) {
	v, _ := versionOf(p.at())
	switch {
	case aCommit.MatchString(p.at()):
		return nil, errNoList
	case p.image():
		return imageVersions(l.ask, p)
	case p.Datasource == deliveries.GoVersions:
		return goVersions(l.ask, v)
	case place.Ecosystem == "Go":
		return goPackageVersions(l.ask, place.Names[0], v, l.runs.Go)
	case place.Ecosystem == "npm":
		return onNpm(l.ask, place.Names[0], l.runs.Node)
	case place.Ecosystem == "PyPI":
		return onPyPI(l.ask, place.Names[0])
	case place.Project != "" && !strings.HasPrefix(p.Datasource, "custom."):
		return releases(l.ask, place.Project)
	}
	return nil, errNoList
}

func onPyPI(ask asking, name string) ([]published, error) {
	var said struct {
		Releases map[string][]struct {
			At     time.Time `json:"upload_time_iso_8601"`
			Yanked bool      `json:"yanked"`
		} `json:"releases"`
	}
	if err := askedFor(ask, pypiRegistry+name+"/json", &said); err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", name, err)
	}
	var out []published
	for tag, files := range said.Releases {
		if len(files) > 0 && !files[0].Yanked {
			out = append(out, published{Tag: tag, On: files[0].At})
		}
	}
	return out, nil
}

// onNpm is each version that runs on our Node, that its author has not
// withdrawn, and that is not past the one npm calls the latest.
func onNpm(ask asking, name string, node version) ([]published, error) {
	var said struct {
		Tags     map[string]string    `json:"dist-tags"`
		At       map[string]time.Time `json:"time"`
		Versions map[string]struct {
			// Written as a list by a few old ones, which then say nothing.
			Needs      any `json:"engines"`
			Deprecated any `json:"deprecated"`
		}
	}
	if err := askedFor(ask, npmRegistry+"/"+strings.ReplaceAll(name, "/", "%2F"), &said); err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", name, err)
	}
	latest, known := versionOf(said.Tags["latest"])
	var out []published
	for tag, one := range said.Versions {
		at, ok := versionOf(tag)
		needs, _ := one.Needs.(map[string]any)
		wants, _ := needs["node"].(string)
		withdrawn := one.Deprecated != nil && one.Deprecated != false && one.Deprecated != ""
		if ok && !withdrawn && !(known && at.compare(latest) > 0) && runsOn(wants, node) {
			out = append(out, published{Tag: tag, On: said.At[tag]})
		}
	}
	return out, nil
}

var (
	aNeed = regexp.MustCompile(`(\^|~|>=|<=|>|<|=)?\s*v?(\d+(?:\.\d+){0,2})(?:\.[xX*])*`)
	aSpan = regexp.MustCompile(`(\S+)\s+-\s+(\S+)`)
)

// runsOn is whether a range as npm writes one holds a version. One that is not
// understood holds none, so what it is of is not taken.
func runsOn(needs string, v version) bool {
	if needs = strings.TrimSpace(needs); needs == "" {
		return true
	}
	for part := range strings.SplitSeq(needs, "||") {
		part = aSpan.ReplaceAllString(strings.TrimSpace(part), ">=$1 <=$2")
		if part == "*" || part == "x" {
			return true
		}
		if part == "" || strings.Trim(aNeed.ReplaceAllString(part, ""), " ,") != "" {
			continue
		}
		var s span
		for _, m := range aNeed.FindAllStringSubmatch(part, -1) {
			at, _ := versionOf(m[2])
			given := strings.Count(m[2], ".") + 1
			next := version{numbers: at.numbers}
			// Up to the next of what is given, or of what the sign says.
			step := given - 1
			switch m[1] {
			case "^":
				step = 0
			case "~":
				step = min(step, 1)
			}
			next.numbers[step]++
			for i := step + 1; i < len(next.numbers); i++ {
				next.numbers[i] = 0
			}
			switch m[1] {
			case ">=", "<":
				s = append(s, limit{m[1], at})
			case ">":
				s = append(s, limit{">=", next})
			case "<=":
				s = append(s, limit{"<", next})
			default:
				s = append(s, limit{">=", at}, limit{"<", next})
			}
		}
		if s.holds(v) {
			return true
		}
	}
	return false
}

// proxied is a Go package's place in Go's index: a capital is written there as
// ! and its small letter.
func proxied(name string) string {
	return goPackages + aCapital.ReplaceAllStringFunc(name, func(c string) string { return "!" + strings.ToLower(c) })
}

// goNeededBy is the Go one version of a package needs, and the oldest of all
// where it names none: that is from before Go had it, and works with any.
func goNeededBy(ask asking, name, tag string) (version, error) {
	body, _, err := ask(proxied(name)+"/@v/"+tag+".mod", "")
	if err != nil {
		return version{}, fmt.Errorf("the Go %s needs: %w", name, err)
	}
	m := needsGo.FindSubmatch(body)
	if m == nil {
		return version{}, nil
	}
	needs, ok := versionOf(string(m[1]))
	if !ok {
		return version{}, fmt.Errorf("the Go %s needs is written %q, which is no version", name, m[1])
	}
	return needs, nil
}

// goPackageVersions is each version of a package after ours, of its major
// version, that our Go can build. The index lists them without dates, so each
// is asked for by itself.
func goPackageVersions(ask asking, name string, v, ours version) ([]published, error) {
	body, _, err := ask(proxied(name)+"/@v/list", "")
	if err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", name, err)
	}
	return datedEach(strings.Fields(string(body)), v, func(tag string) (time.Time, error) {
		needs, err := goNeededBy(ask, name, tag)
		if err != nil || needs.compare(ours) > 0 {
			return time.Time{}, err
		}
		return proxiedOn(ask, proxied(name)+"/@v/"+tag+".info")
	})
}

// goVersions is each version of Go after ours.
func goVersions(ask asking, v version) ([]published, error) {
	var said []struct{ Version string }
	if err := askedFor(ask, goDownloads, &said); err != nil {
		return nil, fmt.Errorf("the versions of Go: %w", err)
	}
	var tags []string
	for _, r := range said {
		tags = append(tags, strings.TrimPrefix(r.Version, "go"))
	}
	return datedEach(tags, v, func(tag string) (time.Time, error) {
		return proxiedOn(ask, goToolchains+tag+".linux-amd64.info")
	})
}

func proxiedOn(ask asking, address string) (time.Time, error) {
	var said struct{ Time time.Time }
	err := askedFor(ask, address, &said)
	return said.Time, err
}

// datedEach is the versions past ours, in its major, with the day of each.
func datedEach(tags []string, v version, on func(tag string) (time.Time, error)) ([]published, error) {
	tags = slices.DeleteFunc(tags, func(tag string) bool {
		at, ok := versionOf(tag)
		return !ok || at.before != "" || at.compare(v) <= 0 || at.near(v) < sameMajor
	})
	out, errs := make([]published, len(tags)), make([]error, len(tags))
	together(len(tags), func(i int) {
		out[i].Tag = tags[i]
		out[i].On, errs[i] = on(tags[i])
	})
	return out, errors.Join(errs...)
}

// imageVersions is the versions of an image with the same ending as ours, such
// as -bookworm-slim, each without it, by the registry it is in.
func imageVersions(ask asking, p pinned) ([]published, error) {
	base, repository := registryOf(p.Name)
	var all []published
	var err error
	switch strings.TrimPrefix(base, "https://") {
	case "index.docker.io":
		all, err = onDockerHub(ask, repository)
	case "quay.io":
		all, err = onQuay(ask, repository)
	case "registry.k8s.io":
		all, err = onKubernetes(ask, repository)
	case "ghcr.io":
		all, err = onGitHub(ask, repository)
	default:
		return nil, errNoList
	}
	if err != nil {
		return nil, fmt.Errorf("the versions of %s: %w", p.Name, err)
	}
	ending := ""
	if m := aVersion.FindStringSubmatch(p.at()); m != nil && m[2] != "" && !leadsUp.MatchString(m[2]) {
		ending = "-" + m[2]
	}
	var out []published
	for _, r := range all {
		tag, ours := strings.CutSuffix(r.Tag, ending)
		if m := aVersion.FindStringSubmatch(tag); ours && m != nil && (m[2] == "" || leadsUp.MatchString(m[2])) {
			r.Tag = tag
			out = append(out, r)
		}
	}
	return out, nil
}

func onDockerHub(ask asking, repository string) ([]published, error) {
	var said struct {
		Results []struct {
			Name string    `json:"name"`
			At   time.Time `json:"tag_last_pushed"`
		} `json:"results"`
	}
	err := askedFor(ask, dockerHub+repository+"/tags?page_size=100", &said)
	var out []published
	for _, r := range said.Results {
		out = append(out, published{Tag: r.Name, On: r.At})
	}
	return out, err
}

func onQuay(ask asking, repository string) ([]published, error) {
	var said struct {
		Tags []struct {
			Name string `json:"name"`
			At   int64  `json:"start_ts"`
		} `json:"tags"`
	}
	err := askedFor(ask, quayAPI+repository+"/tag/?onlyActiveTags=true&limit=100", &said)
	var out []published
	for _, r := range said.Tags {
		out = append(out, published{Tag: r.Name, On: time.Unix(r.At, 0)})
	}
	return out, err
}

func onKubernetes(ask asking, repository string) ([]published, error) {
	var said struct {
		Manifest map[string]struct {
			Tags []string `json:"tag"`
			At   string   `json:"timeUploadedMs"`
		} `json:"manifest"`
	}
	err := askedFor(ask, kubernetesHub+repository+"/tags/list", &said)
	var out []published
	for _, r := range said.Manifest {
		at, unread := strconv.ParseInt(r.At, 10, 64)
		for _, tag := range r.Tags {
			one := published{Tag: tag}
			if unread == nil {
				one.On = time.UnixMilli(at)
			}
			out = append(out, one)
		}
	}
	return out, err
}

// onGitHub is what GitHub's API says of its registry, which gives no dates
// itself: the newest hundred of a package, with the signatures among them.
func onGitHub(ask asking, repository string) ([]published, error) {
	owner, name, _ := strings.Cut(repository, "/")
	body, _, err := ask(gitHubAPI+"/users/"+owner+"/packages/container/"+url.PathEscape(name)+"/versions?per_page=100", "")
	if err != nil {
		return nil, err
	}
	var said []struct {
		At   time.Time `json:"created_at"`
		Held struct {
			Container struct {
				Tags []string `json:"tags"`
			}
		} `json:"metadata"`
	}
	if err := json.Unmarshal(body, &said); err != nil {
		return nil, err
	}
	var out []published
	for _, r := range said {
		for _, tag := range r.Held.Container.Tags {
			out = append(out, published{Tag: tag, On: r.At})
		}
	}
	return out, nil
}

// datedCharts is a registry's list of a chart with the day of each version,
// for the registry that has none of its own. One it does not say stays
// undated, and is never taken for old.
func datedCharts(ask asking, repository, chart string, all []published) ([]published, error) {
	name, ok := strings.CutPrefix(repository, "oci://ghcr.io/")
	if !ok {
		return all, nil
	}
	dates, err := onGitHub(ask, name+"/"+chart)
	if err != nil {
		return nil, fmt.Errorf("when each version of %s came: %w", chart, err)
	}
	out := slices.Clone(all)
	for i, r := range out {
		if at := slices.IndexFunc(dates, func(d published) bool { return d.Tag == r.Tag }); at >= 0 {
			out[i].On = dates[at].On
		}
	}
	return out, nil
}
