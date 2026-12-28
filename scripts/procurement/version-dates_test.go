package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

// Each kind of thing is dated by whoever serves it. What cannot be read is an
// error, and what is listed nowhere is said to be.
func TestEveryKindOfThingIsDatedWhereItComesFrom(t *testing.T) {
	const day, noon = "2026-01-02", "2026-01-02T12:00:00Z"
	ms := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC).UnixMilli()
	ask := says(map[string]string{
		pypiRegistry + "thing/json":                                                    `{"releases":{"1.1.0":[{"upload_time_iso_8601":"` + noon + `"}],"1.0.9":[{"upload_time_iso_8601":"` + noon + `","yanked":true}],"1.0.8":[]}}`,
		pypiRegistry + "broken/json":                                                   "{",
		gitHubAPI + "/repos/o/r/releases?per_page=100":                                 came("v2@" + day),
		npmRegistry + "/@a%2Fthing":                                                    `{"dist-tags":{"latest":"1.4.0"},"time":{"1.1.0":"` + noon + `"},"versions":{"1.1.0":{"engines":{"node":">=20"}},"1.2.0":{"engines":{"node":">=26"}},"1.3.0":{"deprecated":"broken"},"1.5.0":{},"next":{}}}`,
		npmRegistry + "/broken":                                                        "{",
		goPackages + "github.com/!a/b/@v/list":                                         "v1.0.0\nv1.1.0\nv1.2.0\nv1.3.0-rc.1\nv2.0.0\n",
		goPackages + "github.com/!a/b/@v/v1.1.0.mod":                                   "module x\n\ngo 1.26.0\n",
		goPackages + "github.com/!a/b/@v/v1.1.0.info":                                  `{"Time":"` + noon + `"}`,
		goPackages + "github.com/!a/b/@v/v1.2.0.mod":                                   "module x\n\ngo 1.27.0\n",
		goPackages + "o/undated/@v/list":                                               "v1.1.0\n",
		goDownloads:                                                                    `[{"version":"go1.28rc1"},{"version":"go1.27.5"},{"version":"go1.26.12"},{"version":"go1.26.11"}]`,
		goToolchains + "1.27.5.linux-amd64.info":                                       `{"Time":"` + noon + `"}`,
		dockerHub + "a/thing/tags?page_size=100":                                       `{"results":[{"name":"1.1.0-slim","tag_last_pushed":"` + noon + `"},{"name":"1.2.0","tag_last_pushed":"` + noon + `"},{"name":"slim"}]}`,
		dockerHub + "library/thing/tags?page_size=100":                                 `{"results":[{"name":"1.1.0","tag_last_pushed":"` + noon + `"},{"name":"1.2.0-slim","tag_last_pushed":"` + noon + `"}]}`,
		quayAPI + "a/thing/tag/?onlyActiveTags=true&limit=100":                         fmt.Sprintf(`{"tags":[{"name":"v1.1.0","start_ts":%d}]}`, ms/1000),
		kubernetesHub + "thing/tags/list":                                              fmt.Sprintf(`{"manifest":{"sha256:1":{"tag":["1.1.0","latest"],"timeUploadedMs":"%d"}}}`, ms),
		kubernetesHub + "undated/tags/list":                                            `{"manifest":{"sha256:1":{"tag":["1.1.0"],"timeUploadedMs":"once"}}}`,
		gitHubAPI + "/users/a/packages/container/charts%2Fthing/versions?per_page=100": `[{"created_at":"` + noon + `","metadata":{"container":{"tags":["1.1.0","sha256-00.sig"]}}}]`,
		gitHubAPI + "/users/a/packages/container/broken/versions?per_page=100":         "{",
	})
	image := func(name string) pinned { return pinned{Name: name, Version: "1.0.0", Datasource: "docker"} }
	named := func(ecosystem, name string) suppliers.Place {
		return suppliers.Place{Ecosystem: ecosystem, Names: []string{name}}
	}
	for name, c := range map[string]struct {
		p     pinned
		place suppliers.Place
		want  string
	}{
		"a project":                            {pinned{Name: "o/r", Datasource: deliveries.GitHubReleases}, suppliers.Place{Project: "o/r"}, "v2 " + day},
		"a package on PyPI":                    {pinned{Name: "thing"}, named("PyPI", "thing"), "1.1.0 " + day},
		"one unread":                           {pinned{Name: "broken"}, named("PyPI", "broken"), ""},
		"one out of reach":                     {pinned{Name: "gone"}, named("PyPI", "gone"), ""},
		"a package on npm":                     {pinned{Name: "@a/thing", Manager: "npm"}, named("npm", "@a/thing"), "1.1.0 " + day},
		"one unread on npm":                    {pinned{Name: "broken", Manager: "npm"}, named("npm", "broken"), ""},
		"a Go package":                         {pinned{Name: "github.com/A/b", Version: "v1.0.0", Manager: "gomod"}, named("Go", "github.com/A/b"), "v1.1.0 " + day + ", v1.2.0 undated"},
		"one with no needs to read":            {pinned{Name: "o/undated", Version: "v1.0.0", Manager: "gomod"}, named("Go", "o/undated"), ""},
		"one that is gone":                     {pinned{Name: "o/gone", Version: "v1.0.0", Manager: "gomod"}, named("Go", "o/gone"), ""},
		"one known by its commit":              {pinned{Name: "o/x", Version: "v0.0.0-20260101000000-0123456789ab", Manager: "gomod"}, named("Go", "o/x"), ""},
		"Go itself":                            {pinned{Name: "go", Version: "1.26.12", Datasource: deliveries.GoVersions}, named("Go", "stdlib"), "1.27.5 " + day},
		"an image":                             {image("thing"), suppliers.Place{Project: "o/r"}, "1.1.0 " + day},
		"an image with an ending":              {pinned{Name: "docker.io/a/thing", Version: "1.0.0-slim", Datasource: "docker"}, suppliers.Place{}, "1.1.0 " + day},
		"an image on Quay":                     {pinned{Name: "quay.io/a/thing", Version: "v1.0.0", Datasource: "custom.quay"}, suppliers.Place{Project: "o/r"}, "v1.1.0 " + day},
		"an image of Kubernetes'":              {pinned{Name: "registry.k8s.io/thing", Version: "1.0.0", Datasource: "custom.kubernetes-images"}, suppliers.Place{Project: "o/r"}, "1.1.0 " + day},
		"one with a day nobody can read":       {image("registry.k8s.io/undated"), suppliers.Place{}, "1.1.0 undated"},
		"an image on GitHub":                   {image("ghcr.io/a/charts/thing"), suppliers.Place{Project: "a/charts"}, "1.1.0 " + day},
		"one unread on GitHub":                 {image("ghcr.io/a/broken"), suppliers.Place{}, ""},
		"one out of reach on GitHub":           {image("ghcr.io/a/gone"), suppliers.Place{}, ""},
		"an image in some other registry":      {image("example.com/a/thing"), suppliers.Place{Project: "o/r"}, ""},
		"what is dated by a source of its own": {pinned{Name: "o/r", Datasource: "custom.ours"}, suppliers.Place{Project: "o/r"}, ""},
	} {
		l := &library{ask: ask, runs: runs{Go: aVersionOf(t, "1.26.12"), Node: aVersionOf(t, "24.19.0")}}
		got, err := l.versionsFor(c.p, c.place)
		if (err == nil) != (c.want != "") {
			t.Errorf("%s: %v, %v", name, got, err)
			continue
		}
		var said []string
		for _, r := range got {
			on := "undated"
			if !r.On.IsZero() {
				on = r.On.UTC().Format(time.DateOnly)
			}
			said = append(said, r.Tag+" "+on)
		}
		slices.Sort(said)
		if all := strings.Join(said, ", "); err == nil && all != c.want {
			t.Errorf("%s: %q, want %q", name, all, c.want)
		}
	}
	for repository, want := range map[string]string{"oci://ghcr.io/a/charts": day, "https://charts.example.org": "0001-01-01"} {
		got, err := datedCharts(ask, repository, "thing", undated("1.1.0", "1.0.0"))
		if err != nil || got[0].On.UTC().Format(time.DateOnly) != want || !got[1].On.IsZero() {
			t.Errorf("a chart at %s: %v, %v", repository, got, err)
		}
	}
	if _, err := datedCharts(ask, "oci://ghcr.io/a", "gone", undated("1.1.0")); err == nil {
		t.Error("a chart whose days cannot be asked after is no error")
	}
}

func TestANeedOfNodeIsReadAsNpmWritesIt(t *testing.T) {
	ours := aVersionOf(t, "24.19.0")
	for needs, want := range map[string]bool{
		"": true, "*": true, ">=18": true, ">= 24.19.0": true, ">24": false, ">24.18": true, "<24": false, "<=24": true, "<=24.18": false, "24": true, "24.x": true,
		"=24.19.0": true, "^20.19.0 || ^22.13.0 || >=24": true, "^20 || ^22": false, "^24.20.0": false, "~24.19": true, "~24.18.0": false, "~24": true,
		"18 || 20 || >=22": true, ">=18 <24": false, ">=18, <25": true, "18 - 24": true, "18 - 22": false, "lts/*": false, "lts/* || >=20": true, "||": false,
	} {
		if got := runsOn(needs, ours); got != want {
			t.Errorf("%q holds 24.19.0: %v, want %v", needs, got, want)
		}
	}
}

// Renovate mends a package GitHub raises an alert for by itself, with the
// smallest version it may take: so it may take the latest safe one alone.
func TestAPackageWithAnAlertGoesToTheLatestSafeVersion(t *testing.T) {
	const lists = goPackages + "o/x/@v/"
	flawed := `{"vulns":[{"id":"GHSA-old","affected":[{"package":{"ecosystem":"Go","name":"o/x"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.1.0"}]}]}],"database_specific":{"severity":"HIGH"}}]}`
	at := func(tag, on, needs string) map[string]string {
		return map[string]string{lists + tag + ".mod": "go " + needs + "\n", lists + tag + ".info": `{"Time":"` + on + `T00:00:00Z"}`}
	}
	for name, c := range map[string]struct {
		now, list, want string
		of              []map[string]string
	}{
		"past the fix":       {"v1.0.0", "v1.1.0 v1.2.0 v1.3.0 v1.4.0", "1.2.0", []map[string]string{at("v1.1.0", "2026-01-01", "1.20"), at("v1.2.0", "2026-01-01", "1.20"), at("v1.3.0", "2026-01-01", "1.99"), at("v1.4.0", "2026-12-19", "1.20")}},
		"the fix alone":      {"v1.0.0", "v1.1.0", "", []map[string]string{at("v1.1.0", "2026-01-01", "1.20")}},
		"with nothing wrong": {"v1.1.0", "v1.2.0", "", nil},
	} {
		answers := map[string]string{osvPage: flawed, lists + "list": strings.ReplaceAll(c.list, " ", "\n")}
		for _, one := range c.of {
			for address, body := range one {
				answers[address] = body
			}
		}
		l := &library{ask: says(answers), now: today, runs: runs{Go: aVersionOf(t, "1.26.12")}}
		got, err := lookUp(pinned{Name: "o/x", Version: c.now, Datasource: "go", Manager: "gomod"}, l, habits{group: "x", closest: sameMajor}, nil)
		if err != nil || got.rule != nil || (got.latest == nil) != (c.want == "") {
			t.Errorf("%s: %+v, %v", name, got, err)
			continue
		}
		if got.latest != nil && got.latest.Force.Only != exactly("", c.want) {
			t.Errorf("%s: lets %s, want %s", name, got.latest.Force.Only, c.want)
		}
	}
	gone := &library{ask: says(map[string]string{osvPage: flawed}), now: today}
	if _, err := lookUp(pinned{Name: "o/x", Version: "v1.0.0", Datasource: "go", Manager: "gomod"}, gone, habits{closest: sameMajor}, nil); err == nil {
		t.Error("its versions could not be read, and one was picked")
	}
}
