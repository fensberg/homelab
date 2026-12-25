package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"homelab/details/suppliers"
)

// says answers each address, or each address and what was asked of it, with
// what is written for it, and anything else as a server that does not know it.
func says(answers map[string]string) asking {
	return func(address, body string) ([]byte, string, error) {
		for asked, answer := range answers {
			if at, holds, _ := strings.Cut(asked, " "); at == address && strings.Contains(body, holds) {
				said, next, _ := strings.Cut(answer, "\nnext ")
				return []byte(said), next, nil
			}
		}
		return nil, "", fmt.Errorf("%s answered 404 Not Found", address)
	}
}

const (
	projectsPage = "https://api.github.com/repos/o/r/security-advisories?state=published&per_page=100"
	osvPage      = "https://api.osv.dev/v1/query"
)

func bears(t *testing.T, flaws []flaw, v string) string {
	t.Helper()
	in, unsure := bearing(aVersionOf(t, v), flaws)
	var out []string
	for _, f := range in {
		out = append(out, f.Names[0])
	}
	for _, f := range unsure {
		out = append(out, f.Names[0]+"?")
	}
	return strings.Join(out, " ")
}

func TestEachPlaceIsReadAsItWrites(t *testing.T) {
	nothing := map[string]string{projectsPage: "[]", osvPage: "{}"}
	with := func(more map[string]string) map[string]string {
		out := map[string]string{}
		for _, m := range []map[string]string{nothing, more} {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	project := suppliers.Place{Project: "o/r"}
	for name, c := range map[string]struct {
		place   suppliers.Place
		answers map[string]string
		v, want string
	}{
		"a project's own, over two pages": {project, with(map[string]string{
			projectsPage:               `[{"ghsa_id":"GHSA-1","vulnerabilities":[{"vulnerable_version_range":"< 1.2","patched_versions":"1.2"}]}]` + "\nnext https://api.github.com/2",
			"https://api.github.com/2": `[{"ghsa_id":"GHSA-2","vulnerabilities":[{"vulnerable_version_range":"all"}]},{"ghsa_id":"GHSA-3","vulnerabilities":[]}]`,
		}), "1.1.0", "GHSA-1 GHSA-2? GHSA-3?"},
		"OSV, of a repository": {project, with(map[string]string{
			osvPage: `{"vulns":[{"id":"CVE-1","affected":[{"ranges":[{"type":"GIT","repo":"https://github.com/O/r","events":[{"introduced":"0"},{"fixed":"abc"}],
				"database_specific":{"extracted_events":[{"source":"AFFECTED_FIELD","range":[{"introduced":"1.0.0"},{"fixed":"1.2.0"}]},{"source":"DESCRIPTION","range":[{"introduced":"0"},{"fixed":"9.0.0"}]}]}}]}]},
				{"id":"CVE-2","affected":[{"versions":["v1.1.0","v1.0.9"],"ranges":[{"type":"GIT","repo":"https://github.com/o/r"}]}]},
				{"id":"CVE-3","withdrawn":"2026-01-01T00:00:00Z"},
				{"id":"CVE-4","affected":[{"versions":["v1.1.0"],"ranges":[{"type":"GIT","repo":"https://github.com/o/another"}]}]}]}`,
		}), "1.1.0", "CVE-1 CVE-2 CVE-4?"},
		"a government's database, of what mends one": {project, map[string]string{
			projectsPage: `[{"ghsa_id":"GHSA-1","cve_id":"CVE-1","vulnerabilities":[{"vulnerable_version_range":">=0.8","patched_versions":""}]},{"ghsa_id":"GHSA-4","vulnerabilities":[{"vulnerable_version_range":">=0.8"}]}]`,
			osvPage: `{"vulns":[{"id":"CVE-1","affected":[{"ranges":[{"type":"GIT","repo":"https://github.com/o/r",
				"database_specific":{"extracted_events":[{"source":"CPE_RANGE","range":[{"introduced":"0.8.0"},{"fixed":"0.9.2"}]}]}}]}]},
				{"id":"CVE-2","affected":[{"ranges":[{"type":"GIT","repo":"https://github.com/o/r",
				"database_specific":{"extracted_events":[{"source":"CPE_RANGE","range":[{"introduced":"0"},{"fixed":"20210304"}]}]}}]}]}]}`,
		}, "1.1.0", "GHSA-4 GHSA-1? CVE-2?"},
		"OSV, of a Python package": {suppliers.Place{Ecosystem: "PyPI", Names: []string{"p"}}, map[string]string{
			osvPage: `{"vulns":[{"id":"GHSA-1","affected":[{"package":{"name":"p"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.16.19rc1"}]}]},{"package":{"name":"p"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"2.17.0b1"},{"fixed":"2.18.18rc1"}]}]}]},
				{"id":"GHSA-2","affected":[{"package":{"name":"p"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.16.19rc1"}]}]}]},
				{"id":"GHSA-3","affected":[{"package":{"name":"p"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.16.0"}]},{"type":"ECOSYSTEM","events":[{"introduced":"2.17.0.post1"},{"fixed":"2.18.18"}]}]}]}]}`,
		}, "2.17.3", "GHSA-1 GHSA-3?"},
		"OSV, of a package, over two pages": {suppliers.Place{Ecosystem: "Go", Names: []string{"stdlib"}}, map[string]string{
			osvPage + ` "page_token":""`:   `{"next_page_token":"on","vulns":[{"id":"GO-1","affected":[{"package":{"name":"stdlib"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.26.11"},{"introduced":"1.27.0-0"},{"fixed":"1.27.4"}]}]},{"package":{"name":"toolchain"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}]}]}]}`,
			osvPage + ` "page_token":"on"`: `{"vulns":[{"id":"GO-2","affected":[{"package":{"name":"stdlib"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"last_affected":"1.27.1"}]}]}]}]}`,
		}, "1.27.1", "GO-1 GO-2"},
		"one flaw told of twice is one": {project, map[string]string{
			projectsPage: `[{"ghsa_id":"GHSA-1","cve_id":"CVE-1","vulnerabilities":[{"vulnerable_version_range":"all"}]}]`,
			osvPage:      `{"vulns":[{"id":"CVE-1","affected":[{"versions":["v1.1.0"],"ranges":[{"type":"GIT","repo":"https://github.com/o/r"}]}]}]}`,
		}, "1.1.0", "CVE-1"},
		"and its project's own words are the first": {project, map[string]string{
			projectsPage: `[{"ghsa_id":"GHSA-1","cve_id":"CVE-1","vulnerabilities":[{"vulnerable_version_range":"< 1.0","patched_versions":"1.0"}]}]`,
			osvPage:      `{"vulns":[{"id":"CVE-1","affected":[{"versions":["v1.1.0"],"ranges":[{"type":"GIT","repo":"https://github.com/o/r"}]}]}]}`,
		}, "1.1.0", ""},
		"Kubernetes' list": {suppliers.Place{List: "kubernetes"}, map[string]string{kubernetesList: `{"items":[
			{"id":"CVE-1","date_published":"2026-12-08T16:28:27Z","content_text":"rated **High** (\n#### Affected Versions\r\n- kube-apiserver v1.37.0 - v1.37.3\r\n- Kubernetes kubelet <= v1.35.11\r\n- k8s.io/client-go v0.37.0\n\n#### Fixed Versions\n- kube-apiserver v1.37.4 - fixed by #144796\n"},
			{"id":"CVE-2","content_text":"### Affected Versions\n- Kubernetes Image Builder versions <= v0.1.37\n### Fixed Versions\n- v0.1.38\n"},
			{"id":"CVE-3","content_text":"another project's, in words of its own"},
			{"id":"CVE-4","content_text":"### Affected Versions\n- kubelet v1.8.0+\n## After\n- kubelet v1.37.1\n"}]}`,
		}, "1.37.1", "CVE-1 CVE-3? CVE-4?"},
		"Node's": {suppliers.Place{List: "node"}, map[string]string{nodeList: `{"1":{"cve":["CVE-1"],"vulnerable":"22.x || 24.x","patched":"^22.23.4 || ^24.22.1","overview":"What is wrong.\nAnd more."},
			"2":{"cve":["CVE-2"],"vulnerable":"22.x","patched":"^22.1.0"},"3":{"vulnerable":"24.x","patched":""}}`,
		}, "24.19.0", "CVE-1 Node 3?"},
		"Tailscale's": {suppliers.Place{List: "tailscale"}, map[string]string{tailscaleList: `<rss><channel>
			<item><title>TS-2</title><pubDate>Wed, 02 Dec 2026 00:00:00 GMT</pubDate><description>&lt;p&gt;&lt;em&gt;Description&lt;/em&gt;: Wrong.&lt;/p&gt; Fixed in version 1.106.3 or newer.</description></item>
			<item><title>TS-1</title><description>Mended in the service.</description></item></channel></rss>`,
		}, "1.104.0", "TS-2"},
	} {
		flaws, err := announced(says(c.answers), c.place)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := bears(t, flaws, c.v); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestWhatAnAnnouncementSaysIsKept(t *testing.T) {
	flaws, err := announced(says(map[string]string{tailscaleList: `<rss><channel><item><title>TS-2</title><link>https://t/2</link><pubDate>Wed, 02 Dec 2026 00:00:00 GMT</pubDate>` +
		`<description>&lt;p&gt;Description: Wrong.&lt;/p&gt;` + "\n" + `Fixed in 1.6.3 or later.</description></item></channel></rss>`}), suppliers.Place{List: "tailscale"})
	if err != nil || len(flaws) != 1 {
		t.Fatalf("%v, %v", flaws, err)
	}
	if f := flaws[0]; f.On != "2026-12-02" || f.Summary != "Wrong." || f.Page != "https://t/2" || f.By != "Tailscale" || fmt.Sprint(f.Fixed) != "[1.6.3]" {
		t.Errorf("%+v", f)
	}
	flaws, err = announced(says(map[string]string{osvPage: `{"vulns":[{"id":"CVE-1","published":"2026-12-02T01:00:00Z","details":"First.\nSecond.","database_specific":{"severity":"HIGH"}}]}`}),
		suppliers.Place{Ecosystem: "npm", Names: []string{"p"}})
	if err != nil || len(flaws) != 1 {
		t.Fatalf("%v, %v", flaws, err)
	}
	if f := flaws[0]; f.On != "2026-12-02" || f.Summary != "First." || f.Severity != "high" || !strings.HasSuffix(f.Page, "/CVE-1") {
		t.Errorf("%+v", f)
	}
}

// A place that is down, or that is written another way now, looks the same as
// one with nothing to say. It is an error, and never silence.
func TestAPlaceThatCannotBeReadIsAnError(t *testing.T) {
	for name, c := range map[string]struct {
		place   suppliers.Place
		answers map[string]string
		says    string
	}{
		"a project that is not there":     {suppliers.Place{Project: "o/r"}, map[string]string{osvPage: "{}"}, "404"},
		"OSV that is down":                {suppliers.Place{Project: "o/r"}, map[string]string{projectsPage: "[]"}, "in OSV"},
		"a project that is no list":       {suppliers.Place{Project: "o/r"}, map[string]string{projectsPage: "{}", osvPage: "{}"}, "security-advisories"},
		"OSV that answers something else": {suppliers.Place{Ecosystem: "npm", Names: []string{"p"}}, map[string]string{osvPage: "<html>"}, "p in OSV"},
		"Kubernetes' list, gone":          {suppliers.Place{List: "kubernetes"}, nil, "404"},
		"Kubernetes' list, no list":       {suppliers.Place{List: "kubernetes"}, map[string]string{kubernetesList: "<html>"}, kubernetesList},
		"Kubernetes' list, empty":         {suppliers.Place{List: "kubernetes"}, map[string]string{kubernetesList: `{"vulnerabilities":[]}`}, "written another way"},
		"Node's, gone":                    {suppliers.Place{List: "node"}, nil, "404"},
		"Node's, no list":                 {suppliers.Place{List: "node"}, map[string]string{nodeList: "<html>"}, nodeList},
		"Node's, empty":                   {suppliers.Place{List: "node"}, map[string]string{nodeList: "{}"}, "written another way"},
		"Tailscale's, gone":               {suppliers.Place{List: "tailscale"}, nil, "404"},
		"Tailscale's, no list":            {suppliers.Place{List: "tailscale"}, map[string]string{tailscaleList: "{"}, tailscaleList},
		"Tailscale's, in other words":     {suppliers.Place{List: "tailscale"}, map[string]string{tailscaleList: "<rss><channel><item><title>TS-1</title><description>Update.</description></item></channel></rss>"}, "written another way"},
		"a list nobody reads":             {suppliers.Place{List: "elsewhere"}, nil, `"elsewhere"`},
	} {
		if _, err := announced(says(c.answers), c.place); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// GitHub is asked with a token and nobody else is. An organisation that
// refuses whoever is signed in from here still shows anybody what it publishes.
func TestATokenIsForGitHubAlone(t *testing.T) {
	var signed []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signed = append(signed, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		switch {
		case r.URL.Path == "/api/walled" && r.Header.Get("Authorization") != "":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/api/gone":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.Header().Set("Link", `<https://next>; rel="next", <https://last>; rel="last"`)
			fmt.Fprint(w, "yes")
		}
	}))
	defer server.Close()
	ask := asker(server.Client(), server.URL+"/api", "a-token")
	for _, path := range []string{"/api/open", "/elsewhere", "/api/walled"} {
		if said, next, err := ask(server.URL+path, ""); err != nil || string(said) != "yes" || next != "https://next" {
			t.Errorf("%s: %s, %s, %v", path, said, next, err)
		}
	}
	if _, _, err := ask(server.URL+"/elsewhere", "a question"); err != nil {
		t.Error(err)
	}
	if _, _, err := ask(server.URL+"/api/gone", ""); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a page that is gone: %v", err)
	}
	want := "GET /api/open Bearer a-token|GET /elsewhere |GET /api/walled Bearer a-token|GET /api/walled |POST /elsewhere |GET /api/gone Bearer a-token"
	if got := strings.Join(signed, "|"); got != want {
		t.Errorf("asked\n%s\nwant\n%s", got, want)
	}
	server.Close()
	if _, _, err := ask(server.URL+"/api/open", ""); err == nil {
		t.Error("a server that is not there is no error")
	}
}
