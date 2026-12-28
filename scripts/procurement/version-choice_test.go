package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

func flawIn(t *testing.T, name, severity, ranges, fixed string) flaw {
	t.Helper()
	spans, ok := spansIn(ranges)
	if !ok {
		t.Fatalf("%q is not read", ranges)
	}
	return flaw{Names: []string{name}, Severity: severity, In: spans, Fixed: versionsIn(fixed), Page: "https://example.com/" + name}
}

// As npm writes a range. Only what comes after the version we have is said:
// Renovate goes to nothing older by itself.
func TestWhatIsLeftOutIsWrittenAsARange(t *testing.T) {
	v := aVersionOf(t, "1.0.0")
	for name, c := range map[string]struct {
		flaws []flaw
		want  string
	}{
		"mended in the next":       {[]flaw{flawIn(t, "A", "high", ">= 1.1.0, < 1.1.2", "1.1.2")}, "<1.1.0 || >=1.1.2"},
		"in one alone":             {[]flaw{flawIn(t, "A", "high", "= 1.1.0", "")}, "<1.1.0 || >1.1.0"},
		"to the last of a range":   {[]flaw{flawIn(t, "A", "high", ">= 1.1.0, <= 1.1.3", "")}, "<1.1.0 || >1.1.3"},
		"from one on":              {[]flaw{flawIn(t, "A", "high", "> 1.1.0", "")}, "<=1.1.0"},
		"in every later one":       {[]flaw{flawIn(t, "A", "high", "> 1.0.0", "")}, "<=1.0.0"},
		"two that overlap":         {[]flaw{flawIn(t, "A", "high", ">= 1.1.0, < 1.3.0", "1.3.0"), flawIn(t, "B", "high", ">= 1.2.0, < 1.4.0", "1.4.0")}, "<1.1.0 || >=1.4.0"},
		"two apart":                {[]flaw{flawIn(t, "A", "high", "= 1.1.0", ""), flawIn(t, "B", "high", ">= 1.2.0, < 1.2.1", "1.2.1")}, "<1.1.0 || >1.1.0 <1.2.0 || >=1.2.1"},
		"mended in one line first": {[]flaw{flawIn(t, "A", "high", ">= 1.1.0, < 2.0.0", "1.2.3")}, "<1.1.0 || >=1.2.3 <1.3.0 || >=2.0.0"},
		"by a fourth number":       {[]flaw{flawIn(t, "A", "high", ">= 1.1.0.1, < 1.1.0.4", "1.1.0.4")}, "<1.1.0 || >1.1.0"},
		"before the one we have":   {[]flaw{flawIn(t, "A", "high", "< 0.9.0", "0.9.0")}, ""},
	} {
		var bars []bar
		for _, f := range c.flaws {
			bars = append(bars, barOf(f))
		}
		if got := let(v, bars); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// aShop has two things in it, each with what is announced of it and the
// versions it comes in.
func aShop(advisories, versions string, more map[string]string) *library {
	answers := map[string]string{
		osvPage: "{}",
		gitHubAPI + "/repos/o/tool/security-advisories?state=published&per_page=100":                    advisories,
		gitHubAPI + "/repos/o/tool/releases?per_page=100":                                               versions,
		gitHubAPI + "/repos/o/terraform-provider-tool/security-advisories?state=published&per_page=100": advisories,
		gitHubAPI + "/repos/o/terraform-provider-tool/releases?per_page=100":                            versions,
		productsPage:                  `{"result":[{"identifier":"pkg:github/o/tool","product":{"name":"tool"}}]}`,
		endOfLife + "/products/tool/": `{"result":{"releases":[]}}`,
	}
	for at, body := range more {
		answers[at] = body
	}
	return &library{ask: says(answers), now: today}
}

func advisory(id, severity, in, fixed string) string {
	return fmt.Sprintf(`{"ghsa_id":%q,"html_url":"https://example.com/%s","summary":"Wrong","severity":%q,"vulnerabilities":[{"vulnerable_version_range":%q,"patched_versions":%q}]}`, id, id, severity, in, fixed)
}

func came(tags ...string) string {
	var out []string
	for _, tag := range tags {
		tag, on, dated := strings.Cut(tag, "@")
		if !dated {
			on = "2026-01-01"
		}
		out = append(out, fmt.Sprintf(`{"tag_name":%q,"published_at":"%sT00:00:00Z"}`, tag, on))
	}
	return "[" + strings.Join(out, ",") + "]"
}

func TestOneRulePicksTheVersion(t *testing.T) {
	tool := pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases, File: versionsPath}
	written := func(change func(*pinned)) pinned { p := tool; change(&p); return p }
	open := func(severity string) string { return "[" + advisory("GHSA-open", severity, ">= 1.5.0", "") + "]" }
	provider := written(func(p *pinned) { p.Name, p.Datasource, p.Manager = "o/tool", deliveries.TerraformProvider, "terraform" })
	yes, part := habits{group: "tool", closest: sameMajor, tool: true}, habits{group: "tool", closest: sameMinor}
	lines := habits{group: "tool", closest: sameMinor, byLines: true}
	over := map[string]string{endOfLife + "/products/tool/": `{"result":{"releases":[{"name":"2","isEol":false},{"name":"1.7","isEol":true},{"name":"1.5","isEol":false,"eolFrom":"2027-01-01"},{"name":"1.4","isEol":true}]}}`}
	for name, c := range map[string]struct {
		p                    pinned
		h                    habits
		advisories, versions string
		more                 map[string]string
		allowed, back, says  string
	}{
		"a later one with a serious flaw": {tool, yes, "[" + advisory("GHSA-new", "high", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came(), nil, "<1.6.0 || >=1.6.2", "", "Left out for o/tool 1.5.0, so that only <1.6.0 || >=1.6.2 is proposed: GHSA-new (high, https://example.com/GHSA-new)"},
		"a later one with a lesser flaw":  {tool, yes, "[" + advisory("GHSA-new", "medium", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came(), nil, "", "", ""},
		"a later one nobody rated":        {tool, yes, "[" + advisory("GHSA-new", "", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came(), nil, "", "", "Rated by nobody, so no version is left out for it. After o/tool 1.5.0: GHSA-new"},
		"one rated under another name": {tool, yes, "[" + advisory("GHSA-new", "", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came(),
			map[string]string{osvAPI + "/vulns/GHSA-new": `{"database_specific":{"severity":"HIGH"}}`}, "<1.6.0 || >=1.6.2", "", "GHSA-new (high"},
		"a malicious one": {tool, yes, "[]", came(), map[string]string{osvPage: `{"vulns":[{"id":"MAL-1","affected":[{"package":{"name":"https://github.com/o/tool"},"versions":["1.6.0"]}]}]}`},
			"<1.6.0 || >1.6.0", "", "MAL-1 (critical"},
		"a line that is over":         {tool, yes, "[]", came(), over, "<1.7.0 || >=1.8.0", "", "release line 1.7 is no longer supported"},
		"a provider":                  {provider, part, "[" + advisory("GHSA-new", "high", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came("v1.6.2", "v1.6.1", "v1.6.0", "v1.5.0"), nil, `!/^v?(?:1\.6\.1|1\.6\.0)$/`, "", "Left out"},
		"a provider with none out":    {provider, part, "[" + advisory("GHSA-new", "high", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came("v1.5.0"), nil, "", "", ""},
		"an image with its ending":    {written(func(p *pinned) { p.Version = "1.5.0-full" }), yes, "[" + advisory("GHSA-new", "high", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came("1.6.2", "1.6.1"), nil, `!/^v?(?:1\.6\.1)-full$/`, "", "Left out"},
		"held by Talos as well":       {tool, habits{group: "tool", closest: sameMinor, limits: runBy(pinned{Name: "o/tool", File: versionsPath}, map[string]string{"T": "o/tool"}, deliveries.Carried{Runs: map[string]deliveries.Range{"T": {Oldest: "1.5", Newest: "1.6"}}})}, "[" + advisory("GHSA-new", "high", ">= 1.6.0, < 1.6.2", "1.6.2") + "]", came(), nil, "<1.6.0 || >=1.6.2 <1.7.0", "", "Left out"},
		"a tool nothing newer mends":  {tool, yes, open("critical"), came("v1.6.0", "v1.5.0", "v1.4.9", "v1.4.8"), nil, "", "1.4.9", "GHSA-open"},
		"written with a v":            {written(func(p *pinned) { p.Version = "v1.5.0" }), yes, open("high"), came("v1.5.0", "v1.4.9"), nil, "", "v1.4.9", "GHSA-open"},
		"back over one too young":     {tool, yes, open("high"), came("v1.5.0", "v1.4.9@2026-12-24", "v1.4.8"), nil, "", "1.4.8", "GHSA-open"},
		"back over a line that ended": {tool, yes, open("high"), came("v1.5.0", "v1.4.9", "v1.3.0"), over, "<1.7.0 || >=1.8.0", "1.3.0", "supports until 2027-01-01"},
		"never to another major":      {tool, yes, open("high"), came("v1.5.0", "v0.9.0"), nil, "", "", "GHSA-open"},
		"a lesser one nothing mends":  {tool, yes, open("medium"), came("v1.5.0", "v1.4.9"), nil, "", "", "GHSA-open"},
		"the one left behind":         {written(func(p *pinned) { p.Version = "1.4.9" }), yes, open("high"), came("v1.5.0", "v1.4.9"), nil, "<1.5.0", "", "GHSA-open (high"},
		"a newer one free of it":      {tool, yes, "[" + advisory("GHSA-open", "high", ">= 1.5.0, <= 1.5.9", "") + "]", came("v1.6.0@2026-12-26", "v1.5.0", "v1.4.9"), nil, "", "", "GHSA-open"},
		"a part of the platform":      {tool, part, open("high"), came("v1.5.0", "v1.4.9"), nil, "", "", "v1.4.9 is the newest older version that is"},
		"by lines, our newest patch":  {tool, lines, "[]", came("v1.6.1", "v1.6.0", "v1.5.2", "v1.5.0"), nil, "<1.6.0", "", "a later line waits for the newest patch of 1.5"},
		"by lines, a young patch":     {tool, lines, "[]", came("v1.6.0", "v1.5.1@2026-12-26"), nil, "<1.6.0", "", "newest patch of 1.5"},
		"by lines, then the next":     {tool, lines, "[]", came("v1.8.0", "v1.6.1", "v1.6.0", "v1.5.0"), nil, "<=1.5.0 || >=1.6.0 <1.7.0", "", "one minor version at a time"},
		"by lines, a trial version":   {tool, lines, "[]", `[{"tag_name":"v1.5.1","prerelease":true},{"tag_name":"v1.5.2-rc.1"},{"tag_name":"v1.6.0"}]`, nil, "<=1.5.0 || >=1.6.0 <1.7.0", "", "one minor version at a time"},
		"by lines, and we are last":   {tool, lines, "[]", came("v1.5.0", "v1.4.9"), nil, "", "", ""},
		"by lines, ours is over":      {tool, lines, "[]", came("v1.7.0", "v1.6.0", "v1.5.1"), map[string]string{endOfLife + "/products/tool/": `{"result":{"releases":[{"name":"1.5","isEol":true}]}}`}, "<=1.5.0 || >=1.6.0 <1.7.0", "", "1.5, which its publisher no longer supports"},
		"by lines, the next is over":  {tool, lines, "[]", came("v1.8.0", "v1.7.0"), over, "<=1.5.0 || >=1.8.0 <1.9.0", "", "release line 1.7 is no longer supported"},
		"by lines, a flaw next door":  {tool, lines, "[" + advisory("GHSA-open", "high", ">= 1.5.0, < 1.6.0", "1.6.0") + "]", came("v1.6.0", "v1.5.1"), nil, "<=1.5.0 || >=1.6.0 <1.7.0", "", "one minor version at a time"},
		"by lines, a flaw in both":    {tool, lines, open("high"), came("v1.6.0", "v1.5.1"), nil, "<1.6.0", "", "newest patch of 1.5"},
		"by lines, and what Talos runs": {tool, habits{group: "tool", closest: sameMinor, byLines: true, limits: runBy(pinned{Name: "o/tool", File: versionsPath}, map[string]string{"T": "o/tool"}, deliveries.Carried{Runs: map[string]deliveries.Range{"T": {Oldest: "1.4", Newest: "1.5"}}})},
			"[]", came("v1.6.0", "v1.5.0"), nil, "", "", ""},
		"a provider nothing mends": {provider, part, open("high"), came("v1.5.0", "v1.4.9"), nil, "", "", "v1.4.9 is the newest older version that is"},
	} {
		waits := func(pinned, []version) ([]string, error) { return nil, nil }
		got, err := lookUp(c.p, aShop(c.advisories, c.versions, c.more), c.h, waits)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		allowed, back := "", ""
		if got.choice != nil && got.choice.Force == nil {
			allowed = got.choice.AllowedVersions
		} else if got.choice != nil {
			allowed = c.allowed
			m := regexp.MustCompile(got.choice.Force.Shown).FindStringSubmatch("v" + strings.TrimPrefix(c.back, "v"))
			if m == nil || !got.choice.Force.Back || got.choice.Force.Slug != "back-tool" {
				t.Errorf("%s: goes back to %+v", name, got.choice.Force)
				continue
			}
			back = m[1]
			for _, other := range []string{"v1.5.0", "1.5.0", "v1.6.0", "v1.4.90"} {
				if regexp.MustCompile(got.choice.Force.Shown).MatchString(other) {
					t.Errorf("%s: Renovate is shown %s, and would stay", name, other)
				}
			}
		}
		if allowed != c.allowed || back != c.back {
			t.Errorf("%s: lets %q and goes back to %q, want %q and %q", name, allowed, back, c.allowed, c.back)
		}
		if said := strings.Join(got.notes, "\n"); (said == "") != (c.says == "") || !strings.Contains(said, c.says) {
			t.Errorf("%s: says %q", name, said)
		}
	}
}

// Past the version that mends a flaw, the newest one that is safe is proposed,
// so that no second pull request follows the first. Those between are let as
// well, for when the newest needs more than we run. A fix waits for nothing.
func TestAFixIsTheLatestSafeVersion(t *testing.T) {
	tool := habits{group: "tool", closest: sameMajor, tool: true}
	part := habits{group: "tool", closest: sameMinor}
	mended := advisory("GHSA-old", "high", "< 1.5.2", "1.5.2")
	over := map[string]string{endOfLife + "/products/tool/": `{"result":{"releases":[{"name":"1.7","isEol":true}]}}`}
	limited := part
	limited.limits = []bar{{at: versionsOf(t, "1.5.4"), holds: func(v version) bool { return v.compare(aVersionOf(t, "1.5.4")) >= 0 }}}
	for name, c := range map[string]struct {
		h                    habits
		advisories, versions string
		more                 map[string]string
		want                 string
	}{
		"a tool, in its major":          {tool, mended, came("v2.0.0", "v1.7.1", "v1.6.0", "v1.5.2"), nil, "1.5.2 1.6.0 1.7.1"},
		"a part, in its minor":          {part, mended, came("v1.6.0", "v1.5.4", "v1.5.3", "v1.5.2"), nil, "1.5.2 1.5.3 1.5.4"},
		"past one too young":            {part, mended, came("v1.5.4@2026-12-15", "v1.5.3", "v1.5.2"), nil, "1.5.2 1.5.3"},
		"a week old to the day":         {part, mended, came("v1.5.4@2026-12-13", "v1.5.2"), nil, "1.5.2 1.5.4"},
		"the fix, when all are young":   {part, mended, came("v1.5.3@2026-12-20", "v1.5.2@2026-12-19"), nil, "1.5.2"},
		"the fix, when no list has it":  {part, mended, came(), nil, "1.5.2"},
		"past a trial version":          {part, mended, strings.ReplaceAll(`[{"tag_name":"v1.5.4","prerelease":true,ON},{"tag_name":"v1.5.5-rc.1",ON},{"tag_name":"v1.5.3",ON}]`, "ON", `"published_at":"2026-01-01T00:00:00Z"`), nil, "1.5.2 1.5.3"},
		"past one with a serious flaw":  {part, mended + "," + advisory("GHSA-new", "high", "= 1.5.4", ""), came("v1.5.4", "v1.5.3"), nil, "1.5.2 1.5.3"},
		"one with a lesser flaw":        {part, mended + "," + advisory("GHSA-new", "medium", "= 1.5.4", ""), came("v1.5.4", "v1.5.3"), nil, "1.5.2 1.5.3 1.5.4"},
		"with a flaw nothing mends":     {part, mended + "," + advisory("GHSA-open", "high", ">= 1.0.0", ""), came("v1.5.4", "v1.5.3"), nil, "1.5.2 1.5.3 1.5.4"},
		"past a line that is over":      {tool, mended, came("v1.7.1", "v1.6.0"), over, "1.5.2 1.6.0"},
		"past what it is held to":       {limited, mended, came("v1.5.4", "v1.5.3"), nil, "1.5.2 1.5.3"},
		"the next patch, going by line": {habits{group: "tool", closest: sameMinor, byLines: true}, mended, came("v1.6.0", "v1.5.4", "v1.5.3"), nil, "1.5.2 1.5.3 1.5.4"},
	} {
		waits := func(_ pinned, to []version) ([]string, error) { return []string{fmt.Sprint(to)}, nil }
		p := pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases, File: versionsPath}
		got, err := lookUp(p, aShop("["+c.advisories+"]", c.versions, c.more), c.h, waits)
		if err != nil || got.rule == nil {
			t.Errorf("%s: %+v, %v", name, got, err)
			continue
		}
		all := strings.Fields(c.want)
		if got.rule.Force.AllowedVersions != exactly("", all...) || got.rule.Notes[0] != "["+all[len(all)-1]+"]" || got.rule.Force.Strategy != "highest" {
			t.Errorf("%s: proposes %s and says %s, want %s", name, got.rule.Force.AllowedVersions, got.rule.Notes[0], c.want)
		}
	}
	// Its registry says when it got an image, and the project does not.
	image := aShop("["+mended+"]", came("v1.5.4"), nil)
	image.entries = []suppliers.Announced{{Of: "docker.io/a/tool", Project: "o/tool"}}
	none := func(pinned, []version) ([]string, error) { return nil, nil }
	if got, err := lookUp(pinned{Name: "docker.io/a/tool", Version: "1.5.0", Datasource: "docker"}, image, part, none); err != nil || got.rule == nil || got.rule.Force.AllowedVersions != exactly("", "1.5.2") {
		t.Errorf("an image: %+v, %v", got.rule, err)
	}
	broken := aShop("["+mended+"]", "{", nil)
	if _, err := lookUp(pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases}, broken, part, nil); err == nil {
		t.Error("its versions could not be read, and a fix was picked")
	}
}

// The same of a chart, by what each one runs.
func TestAChartsFixIsTheLatestSafeOne(t *testing.T) {
	runs := map[string]string{"1.0.0": "1.0.0", "1.1.0": "1.2.0", "1.2.0": "1.2.0", "1.3.0": "1.3.0", "1.4.0": "", "1.5.0": "1.2.0", "2.0.0": "1.2.0"}
	for name, c := range map[string]struct{ versions, want string }{
		"past a flawed, an unread and a young one": {came("2.0.0", "1.5.0@2026-12-19", "1.4.0", "1.3.0", "1.2.0", "1.1.0"), "1.2.0"},
		"the first, when nobody says when":         {"", "1.1.0"},
	} {
		later := undated("1.5.0", "1.4.0", "1.3.0", "1.2.0", "1.1.0")
		if c.versions != "" {
			if err := json.Unmarshal([]byte(c.versions), &later); err != nil {
				t.Fatal(err)
			}
		}
		l := aShop("["+advisory("GHSA-old", "high", "< 1.2.0", "1.2.0")+","+advisory("GHSA-new", "high", "= 1.3.0", "")+"]", came(), nil)
		l.entries = []suppliers.Announced{{Of: "docker.io/a/tool", Project: "o/tool"}}
		got, err := lookInto(carrier{Name: "chart", At: "1.0.0", File: "a.yaml",
			holds: func(v string) ([]reference, error) {
				if runs[v] == "" {
					return nil, errors.New("no chart " + v)
				}
				return imagesRunBy("image: a/tool:" + runs[v]), nil
			},
			later: func() ([]published, error) { return later, nil }}, l, "chart", "")
		if err != nil || got.rule == nil || got.rule.Force.AllowedVersions != exactly("", c.want) {
			t.Errorf("%s: proposes %+v, %v, want %s", name, got.rule, err, c.want)
		}
	}
}

// Of two versions that each mend something, one is proposed: ours first, and
// the next line's once there is no later patch of ours.
func TestOneFixIsProposedOfAThingThatMovesByLines(t *testing.T) {
	flaws := "[" + advisory("GHSA-a", "medium", ">= 1.5.0, < 1.5.2", "1.5.2") + "," + advisory("GHSA-b", "medium", ">= 1.5.0, < 1.6.1", "1.6.1") + "]"
	waits := func(pinned, []version) ([]string, error) { return nil, nil }
	for _, c := range []struct{ at, versions, want string }{
		{"1.5.0", came("v1.6.1", "v1.6.0", "v1.5.2"), "1.5.2"},
		{"1.5.2", came("v1.6.1", "v1.6.0", "v1.5.2"), "1.6.1"},
		// The later patch mends nothing, and comes as any other update does.
		{"1.5.2", came("v1.6.1", "v1.5.3"), ""},
	} {
		got, err := lookUp(pinned{Name: "o/tool", Version: c.at, Datasource: deliveries.GitHubReleases, File: versionsPath}, aShop(flaws, c.versions, nil),
			habits{group: "tool", closest: sameMinor, byLines: true}, waits)
		if err != nil {
			t.Fatal(err)
		}
		if (got.rule == nil) != (c.want == "") || got.rule != nil && got.rule.Force.AllowedVersions != exactly("", c.want) {
			t.Errorf("%s of %s: proposes %+v, want %q", c.at, c.versions, got.rule, c.want)
		}
	}
	shop := aShop("[]", "{", nil)
	if _, err := lookUp(pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases}, shop, habits{byLines: true}, waits); err == nil {
		t.Error("its versions could not be read, and one was picked")
	}
}

// Talos, Kubernetes and its client move by lines, and nothing else does.
func TestThePlatformsVersionsMoveByLines(t *testing.T) {
	names := map[string]string{deliveries.TalosVersion: talosProject, deliveries.KubectlVersion: kubernetesProject, "A_TOOLS": "o/tool"}
	for _, c := range []struct {
		name, file string
		want       bool
	}{{talosProject, versionsPath, true}, {kubernetesProject, versionsPath, true}, {"o/tool", versionsPath, false}, {talosProject, "a.tf", false}} {
		if got := movesByLines(pinned{Name: c.name, File: c.file}, names); got != c.want {
			t.Errorf("%s in %s: %v", c.name, c.file, got)
		}
	}
}

// A fix that leaves flaws is still taken, and its pull request says which.
func TestAFixSaysWhatItLeaves(t *testing.T) {
	l := aShop("["+advisory("GHSA-mended", "high", "< 1.6.0", "1.6.0")+","+advisory("GHSA-stays", "low", ">= 1.0.0", "")+"]", came("v1.5.0"), nil)
	waits := func(pinned, []version) ([]string, error) { return nil, nil }
	got, err := lookUp(pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases, File: versionsPath}, l, habits{group: "tool", closest: sameMajor, tool: true}, waits)
	if err != nil || got.rule == nil {
		t.Fatalf("%+v, %v", got, err)
	}
	if notes := strings.Join(got.rule.Notes, "\n"); !strings.Contains(notes, "**o/tool 1.6.0 still has 1:**\n\n- [GHSA-stays]") {
		t.Errorf("%s", notes)
	}
}

// The fix of one flaw is no fix when it was made to do harm.
func TestAMaliciousFixIsNotProposed(t *testing.T) {
	l := aShop("["+advisory("GHSA-mended", "medium", "< 1.6.0", "1.6.0")+"]", came("v1.5.0"),
		map[string]string{osvPage: `{"vulns":[{"id":"MAL-1","affected":[{"package":{"name":"https://github.com/o/tool"},"versions":["1.6.0"]}]}]}`})
	waits := func(pinned, []version) ([]string, error) { return nil, nil }
	got, err := lookUp(pinned{Name: "o/tool", Version: "1.5.0", Datasource: deliveries.GitHubReleases, File: versionsPath}, l, habits{group: "tool", closest: sameMajor}, waits)
	if err != nil || got.rule != nil || got.choice == nil {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestOnlyAToolGoesBack(t *testing.T) {
	names := map[string]string{deliveries.EtcdVersion: "etcd-io/etcd", "A_TOOL": "o/tool"}
	for name, c := range map[string]struct {
		p       pinned
		closest int
		want    bool
	}{
		"a tool":                 {pinned{Name: "o/tool", File: versionsPath}, sameMajor, true},
		"a part of the platform": {pinned{Name: "o/tool", File: versionsPath}, sameMinor, false},
		"another file's":         {pinned{Name: "o/tool", File: ".github/**"}, sameMajor, false},
		"what another brings":    {pinned{Name: "etcd-io/etcd", File: versionsPath}, sameMajor, false},
	} {
		if got := isATool(c.p, c.closest, names); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestALaterChartWithASeriousFlawIsLeftOut(t *testing.T) {
	of := func(runs map[string]string) carrier {
		return carrier{Name: "chart", At: "1.0.0", File: "a.yaml",
			holds: func(v string) ([]reference, error) {
				if runs[v] == "" {
					return nil, errors.New("no chart " + v)
				}
				return imagesRunBy("image: " + strings.ReplaceAll(runs[v], " ", "\nimage: ")), nil
			},
			later: func() ([]published, error) {
				var out []string
				for v := range runs {
					out = append(out, v)
				}
				return undated(append(out, "latest", "3.0.0-rc.1")...), nil
			}}
	}
	for name, c := range map[string]struct {
		runs          map[string]string
		allowed, says string
	}{
		"two of four":        {map[string]string{"1.0.0": "a/tool:1.0", "1.1.0": "a/tool:1.6.0", "1.2.0": "a/tool:1.6.1", "1.3.0": "a/tool:1.6.2"}, `!/^v?(?:1\.2\.0|1\.1\.0)$/`, "Left out for chart 1.0.0: 1.2.0, 1.1.0. They run what has GHSA-new (high"},
		"what we have too":   {map[string]string{"1.0.0": "a/tool:1.6.0", "1.1.0": "a/tool:1.6.1", "0.9.0": "a/tool:1.6.0", "0.8.0": "a/tool:1.5.0"}, "", "0.8.0 is the newest older version that is"},
		"free in a newer":    {map[string]string{"1.0.0": "a/tool:1.6.0", "1.1.0": "a/tool:1.6.2", "0.9.0": "a/tool:1.5.0"}, "", ""},
		"one that is unread": {map[string]string{"1.0.0": "a/tool:1.0", "1.1.0": ""}, "", "Not looked into: chart 1.1.0"},
		"too far back":       {map[string]string{"1.0.0": "a/tool:1.6.0", "0.9.0": "a/tool:1.6.0", "0.8.0": "a/tool:1.6.0", "0.7.0": "a/tool:1.6.0", "0.6.0": "a/tool:1.6.0", "0.5.0": "a/tool:1.6.0", "0.4.0": "a/tool:1.5.0"}, "", "no later version of it carries a fix"},
	} {
		l := aShop("["+advisory("GHSA-new", "high", ">= 1.6.0, < 1.6.2", "1.6.2")+"]", came(), nil)
		l.entries = []suppliers.Announced{{Of: "docker.io/a/tool", Project: "o/tool"}}
		got, err := lookInto(of(c.runs), l, "chart", "")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		allowed := ""
		if got.choice != nil {
			allowed = got.choice.AllowedVersions
		}
		if allowed != c.allowed {
			t.Errorf("%s: lets %q, want %q", name, allowed, c.allowed)
		}
		if said := strings.Join(got.notes, "\n"); (said == "") != (c.says == "") || !strings.Contains(said, c.says) || strings.Contains(said, "0.4.0") {
			t.Errorf("%s: says %q", name, said)
		}
	}
}

func TestVersionsAreListedWhereAThingIsPublished(t *testing.T) {
	ask := says(map[string]string{
		pypiRegistry + "thing/json":                    `{"releases":{"1.1.0":[{"upload_time_iso_8601":"2026-01-02T00:00:00Z"}],"1.0.9":[{"upload_time_iso_8601":"2026-01-01T00:00:00Z","yanked":true}],"1.0.8":[]}}`,
		pypiRegistry + "broken/json":                   "{",
		gitHubAPI + "/repos/o/r/releases?per_page=100": came("v2"),
	})
	for name, c := range map[string]struct {
		place suppliers.Place
		want  string
	}{
		"a project":        {suppliers.Place{Project: "o/r"}, "v2"},
		"a package":        {suppliers.Place{Ecosystem: "PyPI", Names: []string{"thing"}}, "1.1.0"},
		"one unread":       {suppliers.Place{Ecosystem: "PyPI", Names: []string{"broken"}}, ""},
		"one out of reach": {suppliers.Place{Ecosystem: "PyPI", Names: []string{"gone"}}, ""},
		"no list read":     {suppliers.Place{Ecosystem: "npm", Names: []string{"thing"}}, ""},
	} {
		got, err := releasesAt(ask, c.place)
		if (err == nil) != (c.want != "") || err == nil && (len(got) != 1 || got[0].Tag != c.want || got[0].On.IsZero()) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// Rated under another of its names, and by nobody.
func TestAFlawIsRatedUnderAnyOfItsNames(t *testing.T) {
	rated := flawIn(t, "GHSA-1", "high", "< 1.0", "1.0")
	unrated := flawIn(t, "CVE-1", "", "< 1.0", "1.0")
	unrated.Names = append(unrated.Names, "GHSA-1")
	for _, both := range [][]flaw{{rated, unrated}, {unrated, rated}} {
		if got := once(both); len(got) != 1 || got[0].Severity != "high" {
			t.Errorf("%+v", got)
		}
	}
	for name, c := range map[string]struct {
		body  string
		fails bool
	}{"no JSON": {"{", true}, "none there": {"", false}} {
		answers := map[string]string{}
		if c.body != "" {
			answers[osvAPI+"/vulns/GHSA-1"] = c.body
		}
		if got, err := ratedAs(says(answers), "GHSA-1"); (err != nil) != c.fails || got != "" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	down := func(string, string) ([]byte, string, error) { return nil, "", errors.New("down") }
	if _, err := (&library{ask: down}).rated([]flaw{unrated}, func(flaw) bool { return true }); err == nil {
		t.Error("a rating that cannot be asked for is no error")
	}
}

// The fixes come last, because the last rule wins, and a rule that only leaves
// versions out says nothing of the week they wait.
func TestAFixIsToldAfterWhatIsLeftOut(t *testing.T) {
	body, err := json.Marshal(told{Choices: []choiceRule{{AllowedVersions: "<1.0.0"}}, Fixes: []fixRule{{Alert: true}}})
	if err != nil {
		t.Fatal(err)
	}
	var rules []struct {
		choiceRule
		Alert bool `json:"isVulnerabilityAlert"`
	}
	if err := json.Unmarshal(body, &rules); err != nil || len(rules) != 2 || rules[0].AllowedVersions != "<1.0.0" || rules[0].Alert || !rules[1].Alert {
		t.Errorf("%s, %v", body, err)
	}
	if strings.Contains(strings.SplitN(string(body), "isVulnerabilityAlert", 2)[0], "minimumReleaseAge") {
		t.Errorf("a version left out has its week lifted: %s", body)
	}
	if none, _ := json.Marshal(told{}); string(none) != "[]" {
		t.Errorf("nothing to tell is %s", none)
	}
}
