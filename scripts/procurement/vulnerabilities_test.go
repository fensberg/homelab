package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

func aFlaw(t *testing.T, name, below, severity string) flaw {
	t.Helper()
	flaws, err := announced(says(map[string]string{osvPage: `{"vulns":[{"id":"` + name + `","published":"2026-12-02T00:00:00Z","summary":"Wrong","database_specific":{"severity":"` + severity + `"},
		"affected":[{"package":{"name":"p"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"}` + map[bool]string{true: `,{"fixed":"` + below + `"}`}[below != ""] + `]}]}]}]}`}),
		suppliers.Place{Ecosystem: "npm", Names: []string{"p"}})
	if err != nil || len(flaws) != 1 {
		t.Fatalf("%v, %v", flaws, err)
	}
	return flaws[0]
}

func TestAVersionIsLookedUpWhereItRuns(t *testing.T) {
	for name, c := range map[string]struct {
		p    pinned
		want bool
	}{
		"a tool":                  {pinned{Version: "1.0.0", Datasource: deliveries.GitHubReleases, Manager: "regex"}, true},
		"what a lock holds":       {pinned{Version: "^1", Locked: "1.0.0", Datasource: "npm", Manager: "npm"}, true},
		"a range":                 {pinned{Version: "~> 1.0", Datasource: deliveries.TerraformProvider, Manager: "terraform"}, false},
		"a chart":                 {pinned{Version: "1.0.0", Datasource: "helm", Manager: "regex"}, false},
		"an image of a chart's":   {pinned{Version: "1.0.0", Datasource: "docker", Manager: "flux"}, false},
		"the Go a module needs":   {pinned{Version: "1.26.0", Datasource: deliveries.GoVersions, Manager: "gomod"}, false},
		"the Go a tool is run by": {pinned{Version: "1.26.0", Datasource: deliveries.GoVersions, Manager: "regex"}, true},
	} {
		if got := c.p.lookedInto(); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Renovate reads allowedVersions as a pattern, and a version is written in as
// many ways as there are publishers.
func TestAFixIsNamedExactly(t *testing.T) {
	for _, c := range []struct {
		now     string
		to      []string
		yes, no string
	}{
		{"1.0.0", []string{"1.2.3"}, "1.2.3 v1.2.3", "1.2.30 11.2.3 1x2.3 1.2.3-rc.1"},
		{"v1.0.0", []string{"v1.2.3", "2.0.0"}, "v1.2.3 v2.0.0", "v1.2.4"},
		{"3.0.0-distroless", []string{"3.1.0"}, "3.1.0-distroless", "3.1.0"},
		{"1.0.0-rc.1", []string{"1.0.0"}, "1.0.0", "1.0.0-rc.1"},
	} {
		is := regexp.MustCompile(strings.Trim(exactly(c.now, c.to...), "/"))
		for _, v := range strings.Fields(c.yes) {
			if !is.MatchString(v) {
				t.Errorf("%s to %v: %s is not let", c.now, c.to, v)
			}
		}
		for _, v := range strings.Fields(c.no) {
			if is.MatchString(v) {
				t.Errorf("%s to %v: %s is let", c.now, c.to, v)
			}
		}
	}
}

// What decides anything is in force: Renovate puts these rules before the ones
// in .github/renovate.json, which would win.
func TestAFixIsToldAsRenovateTellsItsOwn(t *testing.T) {
	p := pinned{Name: "o/tool", Version: "v1.0.0", File: versionsPath}
	rule := ruleFor(p, []string{"1.2.0"}, []flaw{aFlaw(t, "CVE-1", "1.2.0", "MODERATE"), aFlaw(t, "CVE-2", "1.1.0", "HIGH")}, "tool", []string{"It waits."})
	body, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"minimumReleaseAge":null`) {
		t.Errorf("the week is not lifted: %s", body)
	}
	if f := rule.Force; f.Slug != "security-tool" || f.GroupName != "tool security" || f.On == nil || !*f.On || !rule.Alert || rule.Severity != "HIGH" || strings.Contains(string(body), "addLabels") ||
		fmt.Sprint(rule.Files, rule.Names) != "["+versionsPath+"] [o/tool]" {
		t.Errorf("%s", body)
	}
	notes := strings.Join(rule.Notes, "\n")
	if !strings.HasPrefix(notes, "It waits.") || strings.Index(notes, "CVE-2") > strings.Index(notes, "CVE-1") ||
		!strings.Contains(notes, "medium: Wrong. Announced by") || !strings.Contains(notes, " on 2026-12-02.") {
		t.Errorf("%s", notes)
	}
}

// Only a critical flaw is worth a label, whatever else the update mends.
func TestOnlyACriticalFixIsLabelled(t *testing.T) {
	p := pinned{Name: "o/tool", Version: "v1.0.0", File: versionsPath}
	for severity, want := range map[string]string{"CRITICAL": "[severity:critical]", "HIGH": "[]", "MODERATE": "[]", "": "[]"} {
		rule := ruleFor(p, []string{"1.2.0"}, []flaw{aFlaw(t, "CVE-1", "1.2.0", "LOW"), aFlaw(t, "CVE-2", "1.1.0", severity)}, "tool", nil)
		if got := fmt.Sprint(rule.Force.Labels); got != want {
			t.Errorf("%q is labelled %s, want %s", severity, got, want)
		}
	}
}

// An announcement is anybody's words, in a pull request of ours.
func TestSomebodyElsesWordsAreOnlyWords(t *testing.T) {
	got := plain("see [this](https://x) @somebody {{{env.TOKEN}}} <img> `run`\n#1 " + strings.Repeat("a", 300))
	if strings.ContainsAny(got, "[]@{}<>`#\n") || len(got) > 170 {
		t.Errorf("%q", got)
	}
}

func TestAFixComesInAPullRequestOfItsOwn(t *testing.T) {
	settings := []deliveries.Rule{{Names: []string{"o/talos"}, Slug: "talos"}, {Names: []string{"o/kube"}, Files: []string{"a.env"}, Slug: "kubernetes"}, {Names: []string{"o/each"}, Slug: "x-{{depName}}"}}
	for name, c := range map[string]struct {
		p       pinned
		group   string
		closest int
	}{
		"a part":                      {pinned{Name: "o/talos"}, "talos", sameMinor},
		"a part, in its file":         {pinned{Name: "o/kube", File: "a.env"}, "kubernetes", sameMinor},
		"a provider":                  {pinned{Name: "proxmox", Manager: "terraform"}, "proxmox-provider", sameMinor},
		"a chart":                     {pinned{Name: "ghcr.io/o/thing", Manager: "flux"}, "thing", sameMinor},
		"a tool":                      {pinned{Name: "o/tool"}, "tool", sameMajor},
		"a second tool":               {pinned{Name: "o/other"}, "other", sameMajor},
		"the same tool, as an image":  {pinned{Name: "docker.io/o/tool"}, "tool", sameMajor},
		"a part, in another's file":   {pinned{Name: "o/kube", File: "b.env"}, "kube", sameMajor},
		"by a slug Renovate fills in": {pinned{Name: "o/each"}, "each", sameMajor},
	} {
		if group, closest := groupOf(c.p, settings); group != c.group || closest != c.closest {
			t.Errorf("%s is in %s, as near as %d. Want %s and %d", name, group, closest, c.group, c.closest)
		}
	}
}

func TestAFixThatDoesNotFitSaysWhatItWaitsFor(t *testing.T) {
	root := anEstate(t, nil)
	ask := says(map[string]string{gitHubAPI + "/repos/" + talosProject + "/releases?per_page=100": `[{"tag_name":"v1.3.0-beta.1"},{"tag_name":"v1.2.1"},{"tag_name":"v1.2.0"},{"tag_name":"v1.1.0"}]`})
	read := func(url string) (string, error) {
		if !strings.Contains(url, "/v1.2.1/") {
			return "", errors.New("read " + url)
		}
		return `DefaultEtcdVersion = "v3.1.0"` + "\n" + `MinimumKubernetesVersion = semver.MustParse("1.30.0")` + "\n" + `MaximumKubernetesVersion = semver.MustParse("1.31.0")`, nil
	}
	waits, err := blocked(root, ask, read)
	if err != nil {
		t.Fatal(err)
	}
	kubernetes := pinned{Name: kubernetesProject, Version: "v1.30.1", File: versionsPath}
	for name, c := range map[string]struct {
		p        pinned
		to, want string
	}{
		"one Talos runs":         {kubernetes, "1.30.9", ""},
		"one a later Talos runs": {kubernetes, "1.31.2", "Talos 1.2.1 runs it"},
		"one none runs":          {kubernetes, "1.32.0", "No Talos released so far"},
		"one that follows":       {pinned{Name: "etcd-io/etcd", Version: "3.0.0", File: versionsPath}, "3.0.1", "waits for " + talosProject},
		"another kubectl":        {pinned{Name: kubernetesProject, Version: "v1.29.0", File: versionsPath}, "1.32.0", ""},
		"a tool":                 {pinned{Name: "o/tool", Version: "1.0.0", File: versionsPath}, "1.1.0", ""},
		"another file's":         {pinned{Name: kubernetesProject, Version: "v1.30.1", File: "a.yaml"}, "1.32.0", ""},
	} {
		said, err := waits(c.p, versionsOf(t, c.to))
		if got := strings.Join(said, "\n"); err != nil || (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if waits, err = blocked(root, says(nil), read); err != nil {
		t.Fatal(err)
	}
	if _, err := waits(kubernetes, versionsOf(t, "1.31.2")); err == nil {
		t.Error("Talos' releases cannot be asked for, and that is no error")
	}
}

// aLibrary has what OSV and the projects say of o/tool, o/quiet and the
// images of a chart.
func aLibrary() *library {
	advisory := func(id, below, fixed string) string {
		return `[{"ghsa_id":"` + id + `","summary":"Wrong","severity":"high","vulnerabilities":[{"vulnerable_version_range":"` + below + `","patched_versions":"` + fixed + `"}]}]`
	}
	page := func(project string) string {
		return gitHubAPI + "/repos/" + project + "/security-advisories?state=published&per_page=100"
	}
	others := says(map[string]string{
		page("o/tool"): advisory("GHSA-tool", "< 1.2.0", "1.2.0"),
		page("o/twice"): `[{"ghsa_id":"GHSA-first","vulnerabilities":[{"vulnerable_version_range":"< 1.2.1","patched_versions":"1.2.1"}]},` +
			`{"ghsa_id":"GHSA-of-the-fix","vulnerabilities":[{"vulnerable_version_range":">= 1.2.1, < 1.3.1","patched_versions":"1.3.1"}]}]`,
		page("o/quiet"):    "[]",
		page("o/open"):     advisory("GHSA-open", ">= 0", ""),
		page("o/unsaid"):   advisory("GHSA-unsaid", "some", ""),
		page("o/front"):    advisory("GHSA-front", "< 1.2.0", "1.2.0"),
		page(talosProject): "[]", page(kubernetesProject): "[]", page("etcd-io/etcd"): "[]", page(fluxProject): "[]",
		osvPage: "{}",
	})
	return &library{
		ask: func(url, asked string) ([]byte, string, error) {
			if url == osvPage && strings.Contains(asked, `"brought"`) {
				return []byte(`{"vulns":[{"id":"GHSA-brought","affected":[{"package":{"name":"brought"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.2.0"}]}]}]}]}`), "", nil
			}
			return others(url, asked)
		},
		entries: []suppliers.Announced{{Of: "docker.io/a/front", Project: "o/front"}, {Of: "docker.io/a/quiet", Project: "o/quiet"}, {Of: "docker.io/a/down", Project: "o/down"}},
	}
}

func TestAVersionIsLookedUp(t *testing.T) {
	never := func(pinned, []version) ([]string, error) { return []string{"It waits."}, nil }
	for name, c := range map[string]struct {
		p          pinned
		rule, says string
		fails      string
	}{
		"with a fix":        {pinned{Name: "o/tool", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, "1\\.2\\.0", "", ""},
		"with a flawed fix": {pinned{Name: "o/twice", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, "1\\.3\\.1", "", ""},
		"with nothing":      {pinned{Name: "o/tool", Version: "1.2.0", Datasource: deliveries.GitHubReleases}, "", "", ""},
		"with no fix":       {pinned{Name: "o/open", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, "", "::warning title=A vulnerability with no fix announced::o/open 1.0.0: GHSA-open", ""},
		"in unread words":   {pinned{Name: "o/unsaid", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, "", "::notice title=Announced, and not clear about this version::", ""},
		"by another name":   {pinned{Name: "tool", Package: "o/tool", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, "1\\.2\\.0", "", ""},
		"one GitHub tells":  {pinned{Name: "github.com/o/tool", Version: "v1.0.0", Datasource: "go", Manager: "gomod"}, "", "", ""},
		"brought by a tool": {pinned{Name: "brought", Version: "1.0.0", Datasource: "pypi", File: lockPath}, "", "brings::brought 1.0.0: GHSA-brought", ""},
		"nowhere":           {pinned{Name: "a/b", Version: "1.0.0", Datasource: "docker"}, "", "", "Replace it"},
		"a place down":      {pinned{Name: "o/down", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, "", "", "404"},
	} {
		got, err := lookUp(c.p, aLibrary(), "tool", sameMajor, never)
		if (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if (got.rule == nil) != (c.rule == "") || got.rule != nil && (!strings.Contains(got.rule.Force.AllowedVersions, c.rule) || got.rule.Notes[0] != "It waits.") {
			t.Errorf("%s: %+v", name, got.rule)
		}
		if said := strings.Join(got.notes, "\n"); (said == "") != (c.says == "") || !strings.Contains(said, c.says) {
			t.Errorf("%s: says %q", name, said)
		}
	}
	broken := func(pinned, []version) ([]string, error) { return nil, errors.New("unsaid") }
	if _, err := lookUp(pinned{Name: "o/tool", Version: "1.0.0", Datasource: deliveries.GitHubReleases}, aLibrary(), "tool", sameMajor, broken); err == nil {
		t.Error("what a fix waits for cannot be told, and that is no error")
	}
}

func TestWhatACarrierRunsIsLookedUp(t *testing.T) {
	of := func(at string, runs map[string]string) carrier {
		return carrier{Name: "chart", At: at, File: "a.yaml",
			holds: func(v string) ([]reference, error) {
				if runs[v] == "" {
					return nil, errors.New("no chart " + v)
				}
				return imagesRunBy("image: " + strings.ReplaceAll(runs[v], " ", "\nimage: ")), nil
			},
			later: func() ([]string, error) {
				var out []string
				for v := range runs {
					out = append(out, v)
				}
				return out, nil
			}}
	}
	for name, c := range map[string]struct {
		carrier           carrier
		rule, says, fails string
	}{
		"mended in a later one": {of("1.0.0", map[string]string{"1.0.0": "a/front:1.0.0 a/quiet:1.0", "1.1.0": "a/front:1.1.0", "2.0.0": "a/front:1.2.0 a/new:1.0"}), "2\\.0\\.0", "", ""},
		"mended in none":        {of("1.0.0", map[string]string{"1.0.0": "a/front:1.0.0", "1.1.0": "a/front:1.1.0"}), "", "no later version of it carries a fix", ""},
		"nothing to mend":       {of("1.0.0", map[string]string{"1.0.0": "a/quiet:1.0.0 ghcr.io/us/ours:1.0"}), "", "", ""},
		"nowhere to look":       {of("1.0.0", map[string]string{"1.0.0": "a/new:1.0.0"}), "", "", "docker.io/a/new"},
		"a place that is down":  {of("1.0.0", map[string]string{"1.0.0": "a/down:1.0.0"}), "", "", "404"},
		"a later one unread":    {of("1.0.0", map[string]string{"1.0.0": "a/front:1.0.0", "1.1.0": ""}), "", "", "no chart 1.1.0"},
	} {
		got, err := lookInto(c.carrier, aLibrary(), "chart", "ghcr.io/us/")
		if (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if (got.rule == nil) != (c.rule == "") || got.rule != nil && !strings.Contains(got.rule.Force.AllowedVersions, c.rule) {
			t.Errorf("%s: %+v", name, got.rule)
		}
		if said := strings.Join(got.notes, "\n"); (said == "") != (c.says == "") || !strings.Contains(said, c.says) {
			t.Errorf("%s: says %q", name, said)
		}
	}
}

// One place that cannot be asked fails the lookup, and every fix the others
// announced is given all the same.
func TestAPlaceThatIsDownHoldsUpNoOtherFix(t *testing.T) {
	list := "advisories:\n  - of: docker.io/a/front\n    project: o/front\n    why: It is built there.\n"
	report := func(names ...string) string {
		var deps []string
		for _, name := range names {
			deps = append(deps, `{"depName":"`+name+`","currentValue":"1.0.0","datasource":"`+deliveries.GitHubReleases+`"}`)
		}
		file := filepath.Join(t.TempDir(), "report.json")
		if err := os.WriteFile(file, []byte(`{"repositories":{"r":{"packageFiles":{"regex":[{"packageFile":"`+versionsPath+`","deps":[`+strings.Join(deps, ",")+`]}]}}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	render := func(r helmRelease) (string, error) {
		return "image: a/front:" + map[bool]string{true: "1.2.0", false: "1.0.0"}[r.Version == "2.0.0" || r.Chart != "thing"], nil
	}
	lists := func(string, string) ([]string, error) { return []string{"2.0.0"}, nil }
	read := func(string) (string, error) { return "image: a/front:1.2.0", nil }
	t.Chdir(anEstate(t, map[string]string{suppliers.Path: list}))
	rules, notes, err := vulnerabilities(report("o/tool", "o/tool", "o/down", "o/open"), "", aLibrary().ask, read, render, lists)
	if err == nil || !strings.Contains(err.Error(), "o/down") {
		t.Errorf("a place that is down: %v", err)
	}
	var names []string
	for _, r := range rules {
		names = append(names, r.Names[0]+" "+r.Force.Slug)
	}
	if got := strings.Join(names, ", "); got != "o/tool security-tool, thing security-thing" {
		t.Errorf("told of %s", got)
	}
	if said := strings.Join(notes, "\n"); !strings.Contains(said, "GHSA-open") || !strings.Contains(said, "Looked up 3 versions") {
		t.Errorf("says %s", said)
	}
	if rules, _, err := vulnerabilities(report("o/quiet"), "", aLibrary().ask, read, func(helmRelease) (string, error) { return "image: a/front:1.2.0", nil }, lists); err != nil || rules == nil || len(rules) != 0 {
		t.Errorf("nothing to fix: %v, %v", rules, err)
	}
	// A Python tool is in the lock as well, and is looked up once, by its pin.
	both := filepath.Join(t.TempDir(), "report.json")
	tool, bring := `{"depName":"brought","currentValue":"1.0.0","datasource":"pypi"}`, `{"depName":"shared","currentValue":"1.0.0","datasource":"pypi"}`
	if err := os.WriteFile(both, []byte(`{"repositories":{"r":{"packageFiles":{"regex":[{"packageFile":"`+versionsPath+`","deps":[`+tool+`]},{"packageFile":"`+lockPath+`","deps":[`+tool+`,`+bring+`,`+bring+`]}]}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if rules, notes, err := vulnerabilities(both, "", aLibrary().ask, read, func(helmRelease) (string, error) { return "image: a/front:1.2.0", nil }, lists); err != nil || len(rules) != 1 || rules[0].Names[0] != "brought" || !strings.Contains(strings.Join(notes, "\n"), "Looked up 2 versions") {
		t.Errorf("a tool in both files: %v, %v, %v", rules, notes, err)
	}
	if rules, _, err := vulnerabilities(report("homelab/ours"), "", aLibrary().ask, read, render, lists); err == nil || rules != nil {
		t.Errorf("nothing was looked up: %v, %v", rules, err)
	}
	if got := vulnerabilitiesVerb([]string{"-versions", "nothing-here.json"}); got == 0 {
		t.Error("no report is no error")
	}
	if got := vulnerabilitiesVerb([]string{"-no-such-flag"}); got != 2 {
		t.Errorf("an unknown flag exits %d", got)
	}
}
