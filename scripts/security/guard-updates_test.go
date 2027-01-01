package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/details/suppliers"
)

const (
	oneHash     = "1111111111111111111111111111111111111111111111111111111111111111"
	anotherHash = "2222222222222222222222222222222222222222222222222222222222222222"
)

func from(manager, file string, d dependency) dependency {
	d.Manager, d.File = manager, file
	return d
}

// A version is found wanting when Renovate leaves it, cannot read it, moves it
// without its fingerprint, or moves a fingerprint with no version to go by.
func TestAVersionRenovateDoesNotMoveIsListed(t *testing.T) {
	no, yes := false, true
	image := func(d dependency) dependency { d.Datasource = "docker"; return from("flux", "a.yaml", d) }
	plain := image(dependency{Name: "r/a", Version: "1"})
	pinned := image(dependency{Name: "r/a", Version: "1", Digest: "sha256:" + oneHash})
	unread := from("dockerfile", "Dockerfile", dependency{Skipped: "contains-variable", Datasource: "docker", Written: "a:${V}@sha256:" + oneHash})
	indirect := from("gomod", "go.mod", dependency{Name: "g/x", Version: "v1.0.0", Kind: "indirect", Datasource: "go", On: &no})
	provider := from("terraform", "root.tf", dependency{Name: "p", Package: "maker/p", Version: "~> 1", Datasource: deliveries.TerraformProvider})
	unsaid := from("terraform", "module.tf", dependency{Name: "p", Package: "hashicorp/p", Datasource: deliveries.TerraformProvider, Skipped: "unspecified-version"})
	at := func(file, hash string) []fingerprint { return []fingerprint{{file, "3", hash, "digest: " + hash}} }
	for name, c := range map[string]struct {
		everything, moved reading
		rules             []rule
		found             []fingerprint
		want              string
	}{
		"moved with its fingerprint":            {reading{pinned}, reading{pinned}, nil, at("a.yaml", oneHash), ""},
		"left out by the settings":              {reading{provider}, nil, nil, nil, "root.tf: p ~> 1: .github/renovate.json leaves it out"},
		"moved with no fingerprint":             {reading{plain}, reading{plain}, nil, nil, "a.yaml: r/a 1: not locked to a fingerprint"},
		"locked by a manager of our own":        {reading{plain}, reading{plain, from("regex", "a.yaml", pinned)}, nil, at("a.yaml", oneHash), ""},
		"a pin whose lock is another file":      {reading{from("regex", versionsPath, plain)}, reading{from("regex", versionsPath, plain)}, nil, nil, ""},
		"unread":                                {reading{unread}, nil, nil, nil, "Renovate cannot read it (contains-variable)"},
		"unread, and moved by our own":          {reading{unread}, reading{from("regex", "Dockerfile", pinned)}, nil, at("Dockerfile", oneHash), ""},
		"a fingerprint nothing reads":           {nil, reading{pinned}, nil, at("b.sh", oneHash), "b.sh:3: Renovate does not move this fingerprint"},
		"another file's fingerprint":            {nil, reading{pinned}, nil, at("a.yaml", anotherHash), "a.yaml:3: Renovate does not move"},
		"a fingerprint with no version":         {nil, reading{image(dependency{Name: "r/a", Digest: "sha256:" + oneHash})}, nil, at("a.yaml", oneHash), "a.yaml:3: Renovate does not move"},
		"left alone by Renovate itself":         {reading{indirect}, reading{indirect}, nil, nil, "unless a rule in .github/renovate.json switches it on"},
		"switched on":                           {reading{indirect}, reading{indirect}, []rule{{Rule: deliveries.Rule{Managers: []string{"gomod"}, Kinds: []string{"indirect"}, On: &yes}}}, nil, ""},
		"switched on for something else":        {reading{indirect}, reading{indirect}, []rule{{Rule: deliveries.Rule{Managers: []string{"npm"}, On: &yes}}}, nil, "unless a rule"},
		"switched on for some, by another word": {reading{indirect}, reading{indirect}, []rule{{Rule: deliveries.Rule{On: &yes}, narrower: true}}, nil, "unless a rule"},
		"a module, which its root's covers":     {reading{provider, unsaid}, reading{provider}, nil, nil, ""},
		"a module no root says a version for":   {reading{unsaid}, nil, nil, nil, "module.tf: p: Renovate cannot read it"},
		"no token of GitHub's":                  {reading{provider}, reading{func() dependency { d := provider; d.Skipped = "github-token-required"; return d }()}, nil, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := strings.Join(immovable(c.everything, c.moved, c.rules, c.found, "r/ours/runner:latest", func(string) string { return "" }), "\n")
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) || strings.Contains(got, "\n") {
				t.Errorf("lists %q, want one line of %q", got, c.want)
			}
		})
	}
}

// Two versions that move in pull requests of their own are never on lines that
// touch: git reads those as one change, and whichever is merged second would be
// in conflict.
func TestVersionsThatMoveApartAreNotOnLinesThatTouch(t *testing.T) {
	commit, anotherCommit := oneHash[:40], anotherHash[:40]
	at := func(line, hash, text string) fingerprint { return fingerprint{"a/Dockerfile", line, hash, text + hash} }
	uses := func(manager string, names ...string) reading {
		var all reading
		for i, name := range names {
			all = append(all, from(manager, "a.yml", dependency{Name: name, Digest: []string{commit, anotherCommit}[i]}))
		}
		return all
	}
	for name, c := range map[string]struct {
		everything reading
		found      []fingerprint
		text, want string
	}{
		"two images":               {nil, []fingerprint{at("10", anotherHash, "FROM b:1@sha256:"), at("9", oneHash, "FROM a:1@sha256:")}, "", "a/Dockerfile:9: a:1@sha256: and b:1@sha256:, on the next line, move in pull requests of their own"},
		"a line between":           {nil, []fingerprint{at("9", oneHash, "FROM a:1@sha256:"), at("11", anotherHash, "FROM b:1@sha256:")}, "", ""},
		"one thing's two":          {nil, []fingerprint{at("9", oneHash, "x64) A_SHA256="), at("10", anotherHash, "arm64) A_SHA256=")}, "", ""},
		"another file's next line": {nil, []fingerprint{at("9", oneHash, "FROM a:1@sha256:"), {"b/Dockerfile", "10", anotherHash, "FROM b:1@sha256:" + anotherHash}}, "", ""},
		"two actions":              {uses("an-actions-reader", "o/a", "o/b"), nil, "steps:\n  - uses: o/a@" + commit + "\n  - uses: o/b@" + anotherCommit + "\n", "a.yml:2: o/a@ and o/b@, on the next line"},
		"two actions apart":        {uses("an-actions-reader", "o/a", "o/b"), nil, "steps:\n  - uses: o/a@" + commit + "\n\n  - uses: o/b@" + anotherCommit + "\n", ""},
		"a list a tool writes":     {uses("gomod", "o/a", "o/b"), nil, "o/a " + commit + "\no/b " + anotherCommit + "\n", ""},
	} {
		got := strings.Join(touching(c.everything, c.found, func(string) string { return c.text }), "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) || strings.Contains(got, "\n") {
			t.Errorf("%s: lists %q, want one line of %q", name, got, c.want)
		}
	}
}

// A version written in two files is moved in the one and not the other, and an
// update of either reads as an update of both.
func TestAVersionWrittenInTwoFilesIsListed(t *testing.T) {
	const pins, manifest = "a.env", "b.yaml"
	tool := from("regex", pins, dependency{Name: "o/tool", Version: "1.2.0", Datasource: deliveries.GitHubReleases})
	image := func(file, name, version string) dependency {
		return from("kubernetes", file, dependency{Name: name, Version: version, Datasource: "docker"})
	}
	entries := []suppliers.Announced{{Of: "r.example/o/tool", Project: "o/tool"}, {Of: "r.example/pause", Project: "o/tool"}}
	for name, c := range map[string]struct {
		rules string
		read  reading
		want  string
	}{
		"a tool, and its image":         {"", reading{tool, image(manifest, "r.example/o/tool", "1.2.0")}, "o/tool is written in a.env and b.yaml"},
		"at another version":            {"", reading{tool, image(manifest, "r.example/o/tool", "v1.3.0-rc.1")}, "o/tool is written in a.env and b.yaml"},
		"an image in two manifests":     {"", reading{image(manifest, "ghcr.io/a/b", "1.0"), image("c.yaml", "ghcr.io/a/b", "1.0")}, "ghcr.io/a/b is written in b.yaml and c.yaml"},
		"twice in one file":             {"", reading{tool, tool}, ""},
		"another thing of its project":  {"", reading{tool, image(manifest, "r.example/pause", "3.10")}, ""},
		"written by what moves the one": {`{"matchManagers":["kubernetes"],"matchDepNames":["r.example/o/tool"],"enabled":false}`, reading{tool, image(manifest, "r.example/o/tool", "1.2.0")}, ""},
		"what it has to be at least":    {"", reading{tool, image(manifest, "r.example/o/tool", ">=1.2.0")}, ""},
		"the newest there is":           {"", reading{tool, image(manifest, "r.example/o/tool", "latest")}, ""},
		"a module's own requirement":    {"", reading{from("gomod", "a/go.mod", dependency{Name: "x/y", Version: "v1.2.0", Datasource: "go"}), from("gomod", "b/go.mod", dependency{Name: "x/y", Version: "v1.2.0", Datasource: "go"})}, ""},
		"an action": {"", reading{from(deliveries.ReadsActions, "a.yml", dependency{Name: "a/b", Version: "v1.2.0", Datasource: "github-tags"}),
			from(deliveries.ReadsActions, "b.yml", dependency{Name: "a/b", Version: "v1.2.0", Datasource: "github-tags"})}, ""},
	} {
		rules, err := rulesIn([]byte(`{"packageRules":[` + c.rules + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(writtenTwice(c.read, rules, entries, "r/ours/runner:latest", func(string) string { return "" }), "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) || strings.Contains(got, "\n") {
			t.Errorf("%s: lists %q, want one line of %q", name, got, c.want)
		}
	}
}

// A version nobody announces a flaw of is one to replace, and there is no list
// of those let off.
func TestAVersionWithNowhereToLookIsListed(t *testing.T) {
	docker := func(name string) dependency {
		return from("flux", "a.yaml", dependency{Name: name, Version: "1", Datasource: "docker"})
	}
	entries := []suppliers.Announced{{Of: "docker.io/a/known", Project: "a/known"}}
	for name, c := range map[string]struct {
		d    dependency
		want string
	}{
		"an image with no project": {docker("docker.io/a/b"), "a.yaml: docker.io/a/b: nowhere its vulnerabilities are announced is known. Replace it"},
		"an image with one":        {docker("docker.io/a/known"), ""},
		"by the name it is had by": {from("regex", "a.yaml", dependency{Name: "known", Package: "docker.io/a/b", Version: "1", Datasource: "docker"}), "docker.io/a/b"},
		"a project's own release":  {from("regex", "a.yaml", dependency{Name: "o/r", Version: "1", Datasource: deliveries.GitHubReleases}), ""},
		"a chart, by what it runs": {from("flux", "a.yaml", dependency{Name: "c", Version: "1", Datasource: "helm"}), ""},
		"the image main signs":     {from("flux", "a.yaml", dependency{Name: "r/ours/runner", Version: "latest", Datasource: "docker"}), ""},
	} {
		got := strings.Join(nowhere(reading{c.d, c.d}, entries, "r/ours/runner:latest", func(string) string { return "" }), "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) || strings.Contains(got, "\n") {
			t.Errorf("%s: lists %q, want one line of %q", name, got, c.want)
		}
	}
}

// An image a Dockerfile starts from at a version of versions.env has its
// fingerprint written where that version is ordered, so it moves when the
// version does and Renovate has it ordered.
func TestABaseMovesWithTheVersionItIsAt(t *testing.T) {
	const versions = "# renovate: datasource=x depName=tool\n# why\nA_VERSION=1\n"
	const orders = `{"matchFileNames":["scripts/versions.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`
	const inDocker, elsewhere = "a/Dockerfile", "a.sh"
	tool := reading{from("regex", versionsPath, dependency{Name: "tool", Version: "1", Datasource: "x"})}
	for name, c := range map[string]struct {
		rules, file, key string
		moved            reading
		gap              bool
	}{
		"moved, and ordered":           {orders, inDocker, "A_VERSION", tool, false},
		"moved, and nothing orders it": {`{"matchManagers":["flux"]}`, inDocker, "A_VERSION", tool, true},
		"ordered for another file":     {`{"matchFileNames":["b.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`, inDocker, "A_VERSION", tool, true},
		"ordered for some of them":     {`{"matchFileNames":["scripts/versions.env"],"matchUpdateTypes":["major"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`, inDocker, "A_VERSION", tool, true},
		"switched off":                 {orders + `,{"matchFileNames":["scripts/versions.env"],"matchDepNames":["tool"],"enabled":false}`, inDocker, "A_VERSION", tool, true},
		"switched off by a pattern":    {orders + `,{"matchFileNames":["scripts/**"],"enabled":false}`, inDocker, "A_VERSION", tool, true},
		"a version nobody declares":    {orders, inDocker, "OTHER_VERSION", tool, true},
		"a version left out":           {orders, inDocker, "A_VERSION", nil, true},
		"in a file nothing orders":     {orders, elsewhere, "A_VERSION", tool, true},
	} {
		t.Run(name, func(t *testing.T) {
			rules, err := rulesIn([]byte(`{"packageRules":[` + c.rules + `]}`))
			if err != nil {
				t.Fatal(err)
			}
			at := []fingerprint{{c.file, "3", oneHash, "FROM r/tool:${" + c.key + "}-slim@sha256:" + oneHash}}
			got := immovable(nil, c.moved, rules, at, "r/ours/runner:latest", func(string) string { return versions })
			if (len(got) == 1) != c.gap {
				t.Errorf("lists %q, want a gap: %v", got, c.gap)
			}
		})
	}
}

// An image our manifests run at a version of versions.env is written by the
// order, tag and fingerprint, so Renovate leaves it there. Moved in both
// places it would be two updates of one thing.
func TestAnImageOfOursMovesWithItsVersion(t *testing.T) {
	var image, key string
	for image, key = range deliveries.Images {
	}
	const orders = `{"matchFileNames":["scripts/versions.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`
	versions := "# renovate: datasource=x depName=tool\n" + key + "=1\n"
	manifest, tool := flux.Core+"a.yaml", from("regex", versionsPath, dependency{Name: "tool", Version: "1", Datasource: "x"})
	itself := from("kubernetes", manifest, dependency{Name: image, Version: "1", Datasource: "docker", Digest: "sha256:" + oneHash})
	for name, c := range map[string]struct {
		rules, file, image, says string
		moved                    reading
	}{
		"moved, and ordered":           {orders, manifest, image, "", reading{tool}},
		"moved, and nothing orders it": {`{"matchManagers":["flux"]}`, manifest, image, "does not move", reading{tool}},
		"its version left out":         {orders, manifest, image, "does not move", nil},
		"another image":                {orders, manifest, image + "-more", "does not move", reading{tool}},
		"in a file nothing orders":     {orders, "a.yaml", image, "does not move", reading{tool}},
		"switched off by itself":       {orders + `,{"matchManagers":["kubernetes"],"matchDepNames":["` + image + `"],"enabled":false}`, manifest, image, "", reading{tool, itself}},
		"moved by itself as well":      {orders, manifest, image, "as well", reading{tool, itself}},
	} {
		t.Run(name, func(t *testing.T) {
			rules, err := rulesIn([]byte(`{"packageRules":[` + c.rules + `]}`))
			if err != nil {
				t.Fatal(err)
			}
			at := []fingerprint{{c.file, "3", oneHash, "- image: " + c.image + ":1@sha256:" + oneHash}}
			got := immovable(nil, c.moved, rules, at, "r/ours/runner:latest", func(string) string { return versions })
			if c.says == "" && len(got) != 0 || c.says != "" && (len(got) != 1 || !strings.Contains(got[0], c.says)) {
				t.Errorf("lists %q, want one saying %q", got, c.says)
			}
		})
	}
	for rule, passes := range map[string]bool{
		`{"matchManagers":["kubernetes"],"matchDepNames":["` + image + `"]}`:                              true,
		`{"matchManagers":["kubernetes"],"matchDepNames":["` + image + `","r/another"]}`:                  false,
		`{"matchManagers":["kubernetes"]}`:                                                                false,
		`{"matchDepNames":["` + image + `"]}`:                                                             false,
		`{"matchManagers":["kubernetes"],"matchDepNames":["` + image + `"],"matchUpdateTypes":["major"]}`: false,
	} {
		var read map[string]any
		if err := json.Unmarshal([]byte(rule), &read); err != nil {
			t.Fatal(err)
		}
		if got := movesWithItsPin(read, map[string]bool{key: true}); got != passes {
			t.Errorf("%s: may be switched off is %v, want %v", rule, got, passes)
		}
		if movesWithItsPin(read, map[string]bool{key: false}) {
			t.Errorf("%s: may be switched off while its version is held too", rule)
		}
	}
}

// The image a cloud controller runs is written by the same order, in the
// values its chart is rendered with, and moves with that chart alone.
func TestAControllersImageMovesOnlyWithItsOwnChart(t *testing.T) {
	const image = "tag: v1@sha256:" + oneHash
	var values, key string
	for values, key = range deliveries.Controllers {
	}
	versions := "# renovate: datasource=x depName=chart\n" + key + "=1\n# renovate: datasource=x depName=other\nOTHER_VERSION=1\n"
	rules, err := rulesIn([]byte(`{"packageRules":[{"matchFileNames":["scripts/versions.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		moves, file, text string
		gap               bool
	}{
		"its chart moves":         {"chart", values, image, false},
		"another version moves":   {"other", values, image, true},
		"in another file":         {"chart", "other-values.yaml", image, true},
		"what is no image's line": {"chart", values, "checksum: " + oneHash, true},
	} {
		moved := reading{from("regex", versionsPath, dependency{Name: c.moves, Version: "1", Datasource: "x"})}
		got := immovable(nil, moved, rules, []fingerprint{{c.file, "3", oneHash, c.text}}, "r/ours/runner:latest", func(string) string { return versions })
		if (len(got) == 1) != c.gap {
			t.Errorf("%s: lists %q, want a gap: %v", name, got, c.gap)
		}
	}
}

// The digests of Flux's controllers are written where Flux's version is
// ordered, in the one file its install is rendered from.
func TestFluxsControllersMoveWithItsVersion(t *testing.T) {
	const versions = "# renovate: datasource=x depName=flux\n" + deliveries.FluxVersion + "=1\n"
	const orders = `{"matchFileNames":["scripts/versions.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`
	flux := reading{from("regex", versionsPath, dependency{Name: "flux", Version: "1", Datasource: "x"})}
	for name, c := range map[string]struct {
		rules, file, by string
		gap             bool
	}{
		"moved, and ordered":           {orders, deliveries.FluxRenderPath, "digest: sha256:", false},
		"moved, and nothing orders it": {`{"matchManagers":["flux"]}`, deliveries.FluxRenderPath, "digest: sha256:", true},
		"switched off":                 {orders + `,{"matchDepNames":["flux"],"enabled":false}`, deliveries.FluxRenderPath, "digest: sha256:", true},
		"what is no image's line":      {orders, deliveries.FluxRenderPath, "checksum: ", true},
		"in another file":              {orders, "other/kustomization.yaml", "digest: sha256:", true},
	} {
		rules, err := rulesIn([]byte(`{"packageRules":[` + c.rules + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		at := []fingerprint{{c.file, "3", oneHash, c.by + oneHash}}
		if got := immovable(nil, flux, rules, at, "r/ours/runner:latest", func(string) string { return versions }); (len(got) == 1) != c.gap {
			t.Errorf("%s: lists %q, want a gap: %v", name, got, c.gap)
		}
	}
}

// What upgrades a machine to a Talos is written where that Talos is ordered,
// in the one file that holds its images.
func TestWhatUpgradesAMachineMovesWithItsTalos(t *testing.T) {
	const versions = "# renovate: datasource=x depName=talos\n" + deliveries.TalosVersion + "=v1\n"
	const orders = `{"matchFileNames":["scripts/versions.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`
	talos := reading{from("regex", versionsPath, dependency{Name: "talos", Version: "v1", Datasource: "x"})}
	const image, closes = `"r.example/theirs:v1.2.3": "sha256:`, `",`
	for name, c := range map[string]struct {
		rules, file, by string
		gap             bool
	}{
		"moved, and ordered":           {orders, deliveries.DiskImagesPath, image, false},
		"moved, and nothing orders it": {`{"matchManagers":["flux"]}`, deliveries.DiskImagesPath, image, true},
		"switched off":                 {orders + `,{"matchDepNames":["talos"],"enabled":false}`, deliveries.DiskImagesPath, image, true},
		"what names no version":        {orders, deliveries.DiskImagesPath, `"r.example/theirs": "sha256:`, true},
		"in another file":              {orders, "other/disk-images.json", image, true},
	} {
		rules, err := rulesIn([]byte(`{"packageRules":[` + c.rules + `]}`))
		if err != nil {
			t.Fatal(err)
		}
		at := []fingerprint{{c.file, "3", oneHash, c.by + oneHash + closes}}
		if got := immovable(nil, talos, rules, at, "r/ours/runner:latest", func(string) string { return versions }); (len(got) == 1) != c.gap {
			t.Errorf("%s: lists %q, want a gap: %v", name, got, c.gap)
		}
	}
}

// A rule may switch off the images charts ship for as long as each version it
// matches is moved by something else.
func TestImagesThatMoveWithTheirChartMayBeSwitchedOff(t *testing.T) {
	const off = `{"matchManagers":["flux"],"matchDatasources":["docker"],"enabled":false}`
	const brings = `{"matchManagers":["flux"],"postUpgradeTasks":{"commands":["/p/procurement render-image-digests {{{packageFile}}}"]}}`
	const on = `{"matchManagers":["flux"],"matchDepNames":["r/chart"],"enabled":true}`
	const pinned, tagged = "image:\n  repository: r/theirs\n  tag: v1\n  digest: sha256:" + oneHash + "\n", "image:\n  repository: r/theirs\n  tag: v1\n"
	chart := from("flux", "a.yaml", dependency{Name: "chart", Version: "1", Datasource: "helm", Kind: "HelmChart"})
	inRegistry := from("flux", "b.yaml", dependency{Name: "r/chart", Version: "1", Datasource: "docker", Kind: "HelmChart"})
	image := from("flux", "a.yaml", dependency{Name: "r/theirs", Version: "v1", Datasource: "docker"})
	elsewhere := from("flux", "c.yaml", dependency{Name: "r/theirs", Version: "v1", Datasource: "docker"})
	ours := from("flux", "c.yaml", dependency{Name: "r/ours/runner", Version: "latest", Datasource: "docker"})
	for name, c := range map[string]struct {
		rule, rules, text string
		moved             reading
		passes            bool
	}{
		"each moves another way":        {off, off + "," + on + "," + brings, pinned, reading{chart, inRegistry, image, ours}, true},
		"nothing brings the images":     {off, off + "," + on, pinned, reading{chart, image}, false},
		"an image with no fingerprint":  {off, off + "," + brings, tagged, reading{chart, image}, false},
		"an image with no chart":        {off, off + "," + brings, pinned, reading{chart, elsewhere}, false},
		"a chart nothing switches on":   {off, off + "," + brings, pinned, reading{chart, inRegistry}, false},
		"a chart switched off after it": {off, on + "," + off + "," + brings, pinned, reading{chart, inRegistry}, false},
		"it matches nothing":            {off, off + "," + brings, pinned, reading{chart}, false},
		"any reader's images":           {`{"matchDatasources":["docker"],"enabled":false}`, off + "," + brings, pinned, reading{chart, image}, false},
		"releases on GitHub as well":    {`{"matchManagers":["flux"],"matchDatasources":["docker","github-releases"],"enabled":false}`, off + "," + brings, pinned, reading{chart, image}, false},
		"only some of its updates":      {`{"matchManagers":["flux"],"matchDatasources":["docker"],"matchUpdateTypes":["major"],"enabled":false}`, off + "," + brings, pinned, reading{chart, image}, false},
	} {
		rules, err := rulesIn([]byte(`{"packageRules":[` + c.rules + `]}`))
		var rule map[string]any
		if err := errors.Join(err, json.Unmarshal([]byte(c.rule), &rule)); err != nil {
			t.Fatal(err)
		}
		if got := movesWithItsChart(rule, rules, c.moved, "r/ours/runner:latest", func(string) string { return c.text }); got != c.passes {
			t.Errorf("%s: may be switched off is %v, want %v", name, got, c.passes)
		}
	}
}

// What names no version of a publisher's is not asked for one, and what only
// looks like it is.
func TestOnlyWhatNamesAVersionIsHeldToOne(t *testing.T) {
	const drawn = "FROM base\nRUN --mount=type=bind,from=reads,target=/reads true\n"
	replaced := from("gomod", "go.mod", dependency{Name: "../beside", Skipped: "local-dependency"})
	for name, c := range map[string]struct {
		d    dependency
		none bool
	}{
		"a directory of ours":        {from("terraform", "a.tf", dependency{Skipped: "local"}), true},
		"a module beside it":         {from("gomod", "go.mod", dependency{Name: "ours/beside", Version: "v0.0.0"}), true},
		"a module that is not":       {from("gomod", "go.mod", dependency{Name: "theirs/far", Version: "v0.0.0-2026-abc"}), false},
		"a version said elsewhere":   {from(deliveries.ReadsActions, "a.yml", dependency{Name: "go", Version: "${{ env.GO_VERSION }}"}), true},
		"our own release":            {from("terraform", "a.tf", dependency{Name: "${var.a}/x", Datasource: "terraform-module"}), true},
		"a package of the base's":    {from("dockerfile", "Dockerfile", dependency{Name: "curl", Datasource: "deb"}), true},
		"a tool the order writes":    {from(deliveries.ReadsPython, deliveries.PythonProjectPath, dependency{Name: "semgrep", Version: "==1"}), true},
		"another Python project's":   {from(deliveries.ReadsPython, "elsewhere/"+deliveries.PythonProjectPath, dependency{Name: "semgrep", Version: "==1"}), false},
		"which versions to take":     {from(deliveries.ReadsRenovate, deliveries.UpdatesPath, dependency{Name: "python", Version: "3.12.0"}), true},
		"the image main signs":       {from("flux", "a.yaml", dependency{Name: "r/ours/runner", Version: "latest", Datasource: "docker"}), true},
		"that image by its digest":   {from("flux", "a.yaml", dependency{Name: "r/ours/runner", Digest: "sha256:" + oneHash, Datasource: "docker"}), false},
		"both at once":               {from("flux", "a.yaml", dependency{Name: "r/ours/runner", Version: "latest", Digest: "sha256:" + oneHash, Datasource: "docker"}), false},
		"another built here":         {from("flux", "a.yaml", dependency{Name: "r/ours/other", Version: "latest", Datasource: "docker"}), false},
		"another's image":            {from("flux", "a.yaml", dependency{Name: "r/theirs/runner", Datasource: "docker"}), false},
		"a build context":            {from("dockerfile", "Dockerfile", dependency{Name: "reads"}), true},
		"a base with no version":     {from("dockerfile", "Dockerfile", dependency{Name: "base"}), false},
		"a chart by a plain version": {from("flux", "a.yaml", dependency{Name: "c", Version: "1"}), false},
	} {
		if got := noVersion(c.d, reading{replaced}, "r/ours/runner:latest", func(string) string { return drawn }); got != c.none {
			t.Errorf("%s: names no version is %v, want %v", name, got, c.none)
		}
	}
}

// What the Python tools bring may be switched off one by one for as long as uv
// is told to make its lock again, and the order runs after it.
func TestThePythonPackagesMoveWhenUVLocksThemAgain(t *testing.T) {
	const off = `{"matchManagers":["pep621"],"matchDepTypes":["uv.lock"],"enabled":false}`
	const orders = `{"matchFileNames":["scripts/python/pyproject.toml"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`
	const again = `"pep621":{"lockFileMaintenance":{"enabled":true}},`
	for name, c := range map[string]struct {
		rule, settings, rules string
		moves, passes         bool
	}{
		"locked again, and ordered":  {off, again, off + "," + orders, true, true},
		"never locked again":         {off, "", off + "," + orders, false, false},
		"locked again, not ordered":  {off, again, off, false, false},
		"ordered for another file":   {off, again, off + `,{"matchFileNames":["scripts/versions.env"],"postUpgradeTasks":{"commands":["/p/procurement order"]}}`, false, false},
		"every update, the lock too": {`{"matchManagers":["pep621"],"enabled":false}`, again, orders, true, false},
		"only some of its updates":   {`{"matchManagers":["pep621"],"matchDepTypes":["uv.lock"],"matchUpdateTypes":["major"],"enabled":false}`, again, orders, true, false},
		"another reader's":           {`{"matchManagers":["npm"],"matchDepTypes":["uv.lock"],"enabled":false}`, again, orders, true, false},
	} {
		body := []byte("{" + c.settings + `"packageRules":[` + c.rules + "]}")
		var settings any
		var rule map[string]any
		rules, err := rulesIn(body)
		if err := errors.Join(err, json.Unmarshal(body, &settings), json.Unmarshal([]byte(c.rule), &rule)); err != nil {
			t.Fatal(err)
		}
		moves := locksPythonAgain(settings, rules)
		if passes := movesWithUVsLock(rule, moves); moves != c.moves || passes != c.passes {
			t.Errorf("%s: moves is %v and may be switched off is %v, want %v and %v", name, moves, passes, c.moves, c.passes)
		}
	}
}

// A version the settings hold still is read all the same, so they are read
// for it at any depth.
func TestWhatTheSettingsSwitchOffIsListed(t *testing.T) {
	var settings any
	if err := json.Unmarshal([]byte(`{"dependencyDashboard":false,"ignoreDeps":["i"],"major":{"enabled":false},
		"packageRules":[{"matchDepNames":["a","b"],"enabled":false},{"matchPackageNames":["c"],"allowedVersions":"<2"},{"enabled":true}]}`), &settings); err != nil {
		t.Fatal(err)
	}
	want := []string{
		".github/renovate.json: held to <2: c",
		".github/renovate.json: ignored: i",
		".github/renovate.json: switched off: a b",
		".github/renovate.json: switched off: everything it matches",
	}
	if got := switchedOff(settings, func(map[string]any) bool { return false }); !reflect.DeepEqual(got, want) {
		t.Errorf("lists %q, want %q", got, want)
	}
}

// Switching off what is no version leaves none behind. A rule that reaches
// one real version besides, or says more than is read here, does.
func TestARuleOverNoVersionHoldsNothingBack(t *testing.T) {
	ours := from("gomod", "go.mod", dependency{Name: "ours/beside", Version: "v0.0.0"})
	beside := from("gomod", "go.mod", dependency{Name: "../beside", Skipped: "local-dependency"})
	theirs := from("gomod", "go.mod", dependency{Name: "ours/far", Version: "v1.0.0"})
	for name, c := range map[string]struct {
		rule       string
		everything reading
		held       bool
	}{
		"our own modules":               {`{"matchManagers":["gomod"],"matchDepNames":["ours/*"],"enabled":false}`, reading{ours, beside}, false},
		"and one with a release":        {`{"matchManagers":["gomod"],"matchDepNames":["ours/*"],"enabled":false}`, reading{ours, beside, theirs}, true},
		"names nothing has":             {`{"matchManagers":["gomod"],"matchDepNames":["else/*"],"enabled":false}`, reading{ours, beside}, true},
		"every Go module":               {`{"matchManagers":["gomod"],"enabled":false}`, reading{ours, beside}, true},
		"the same names, of any kind":   {`{"matchDepNames":["ours/*"],"enabled":false}`, reading{ours, beside}, true},
		"majors through another":        {`{"matchManagers":["gomod"],"matchDepTypes":["indirect"],"matchUpdateTypes":["major"],"enabled":false}`, nil, false},
		"majors taken directly":         {`{"matchManagers":["gomod"],"matchDepTypes":["require"],"matchUpdateTypes":["major"],"enabled":false}`, nil, true},
		"patches through another":       {`{"matchManagers":["gomod"],"matchDepTypes":["indirect"],"matchUpdateTypes":["major","patch"],"enabled":false}`, nil, true},
		"majors through another, npm's": {`{"matchManagers":["npm"],"matchDepTypes":["indirect"],"matchUpdateTypes":["major"],"enabled":false}`, nil, true},
	} {
		var rule any
		if err := json.Unmarshal([]byte(c.rule), &rule); err != nil {
			t.Fatal(err)
		}
		if got := switchedOff(rule, func(r map[string]any) bool { return holdsNothing(r, c.everything) }); (len(got) > 0) != c.held {
			t.Errorf("%s: lists %q, want something listed to be %v", name, got, c.held)
		}
	}
}

// A version the order pins with another may be switched off, for as long as
// that other one moves and is ordered.
func TestAVersionPinnedWithAnotherMayBeSwitchedOff(t *testing.T) {
	var follower, leader string
	for follower, leader = range deliveries.Follows {
	}
	versions := "# renovate: datasource=x depName=leads\n" + leader + "=1\n# renovate: datasource=x depName=follows\n" + follower + "=1\n" +
		"# renovate: datasource=x depName=alone\nSOME_VERSION=1\n"
	for name, c := range map[string]struct {
		rule    string
		ordered map[string]bool
		passes  bool
	}{
		"what it comes with moves":       {`{"matchFileNames":["scripts/versions.env"],"matchDepNames":["follows"]}`, map[string]bool{leader: true}, true},
		"what it comes with is held too": {`{"matchFileNames":["scripts/versions.env"],"matchDepNames":["follows"]}`, map[string]bool{leader: false}, false},
		"with one that follows nothing":  {`{"matchFileNames":["scripts/versions.env"],"matchDepNames":["follows","alone"]}`, map[string]bool{leader: true}, false},
		"what the other comes with":      {`{"matchFileNames":["scripts/versions.env"],"matchDepNames":["leads"]}`, map[string]bool{leader: true}, false},
		"a name nothing here has":        {`{"matchFileNames":["scripts/versions.env"],"matchDepNames":["gone"]}`, map[string]bool{leader: true}, false},
		"every version there":            {`{"matchFileNames":["scripts/versions.env"]}`, map[string]bool{leader: true}, false},
		"the same name in any file":      {`{"matchDepNames":["follows"]}`, map[string]bool{leader: true}, false},
		"only some of its updates":       {`{"matchFileNames":["scripts/versions.env"],"matchDepNames":["follows"],"matchUpdateTypes":["major"]}`, map[string]bool{leader: true}, false},
	} {
		var rule map[string]any
		if err := json.Unmarshal([]byte(c.rule), &rule); err != nil {
			t.Fatal(err)
		}
		if got := movesWithAnother(rule, c.ordered, versions); got != c.passes {
			t.Errorf("%s: may be switched off is %v, want %v", name, got, c.passes)
		}
	}
}

func TestARuleThatMatchesOnMoreIsNotTakenToSwitchAKindOn(t *testing.T) {
	rules, err := rulesIn([]byte(`{"packageRules":[{"matchManagers":["gomod"],"enabled":true},{"matchUpdateTypes":["major"],"enabled":true},
		{"matchFileNames":["a/**"],"enabled":true},{"matchFileNames":["a"],"enabled":true}]}`))
	if err != nil || len(rules) != 4 || rules[0].narrower || !rules[1].narrower || !rules[2].narrower || rules[3].narrower {
		t.Errorf("read %+v, %v", rules, err)
	}
	if _, err := rulesIn([]byte(`{`)); err == nil {
		t.Error("settings that are no JSON were read")
	}
}

// The verb, on a repository of its own: a clean one passes, and one it could
// not read is no pass.
func TestTheVerbPassesOnlyWhatItRead(t *testing.T) {
	const has = `{"repositories":{"local":{"packageFiles":{"npm":[{"packageFile":"package.json","deps":[{"depName":"a","currentValue":"1","datasource":"npm"}]}],
		"flux":[{"packageFile":"a.yaml","deps":[{"depName":"i","currentValue":"1","datasource":"docker","currentDigest":"sha256:` + oneHash + `"}]}]}}}}`
	const less = `{"repositories":{"local":{"packageFiles":{"flux":[{"packageFile":"a.yaml","deps":[{"depName":"i","currentValue":"1","datasource":"docker","currentDigest":"sha256:` + oneHash + `"}]}]}}}}`
	unlisted := strings.ReplaceAll(has, `"npm"`, `"elsewhere"`)
	const none = `{"repositories":{"local":{"packageFiles":{}}}}`
	const line = "a.yaml:3:  image: i:1@sha256:" + oneHash + "\n"
	two := strings.Replace(has, `"flux":[{"packageFile":"a.yaml","deps":[`, `"flux":[{"packageFile":"a.yaml","deps":[{"depName":"j","currentValue":"1","datasource":"docker","currentDigest":"sha256:`+anotherHash+`"},`, 1)
	below := func(number string) string {
		return line + "a.yaml:" + number + ":  image: j:1@sha256:" + anotherHash + "\n"
	}
	for name, c := range map[string]struct {
		everything, moved, found, settings string
		want                               int
	}{
		"all of it moves":                 {has, has, line, `{}`, 0},
		"two, with a line between":        {two, two, below("5"), `{}`, 0},
		"two on lines that touch":         {two, two, below("4"), `{}`, 1},
		"one has nowhere to look":         {unlisted, unlisted, line, `{}`, 1},
		"one is left out":                 {has, less, line, `{}`, 1},
		"one is switched off":             {has, has, line, `{"packageRules":[{"enabled":false}]}`, 1},
		"nothing was read":                {none, none, line, `{}`, 1},
		"nothing is moved":                {has, none, line, `{}`, 1},
		"the first reading missed some":   {less, has, line, `{}`, 1},
		"no fingerprint was found":        {has, has, "", `{}`, 1},
		"a line of something else's":      {has, has, "words\n", `{}`, 1},
		"settings that are no JSON":       {has, has, line, `{`, 1},
		"a report that is no JSON":        {`{`, has, line, `{}`, 1},
		"rules that are not what is read": {has, has, line, `{"packageRules":[1]}`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for file, body := range map[string]string{"everything": c.everything, "moved": c.moved, "found": c.found, deliveries.UpdatesPath: c.settings, suppliers.Path: "advisories:\n  - of: i\n    project: o/i\n  - of: j\n    project: o/j\n", ".git/HEAD": ""} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(root)
			if got := guardUpdates([]string{"-everything", "everything", "-moved", "moved", "-fingerprints", "found"}); got != c.want {
				t.Errorf("exits %d, want %d", got, c.want)
			}
		})
	}
	if got := guardUpdates([]string{"-unknown"}); got != 2 {
		t.Errorf("exits %d on a flag it does not have", got)
	}
}

// The images a chart ships move with it, by our own command, so they are not
// Renovate's to move alone. Only where the command runs, only while the chart
// moves, and only what is locked: the command moves nothing else.
func TestAnImageMovesWithItsChartOnlyWhereOurCommandWritesIt(t *testing.T) {
	no, yes := false, true
	chart := from("flux", "a.yaml", dependency{Name: "thing", Version: "1", Datasource: "helm", Kind: "HelmChart"})
	taken := from("flux", "a.yaml", dependency{Name: "thing", Version: "1", Digest: "sha256:" + anotherHash, Datasource: "docker", Kind: "HelmChart"})
	image := from("flux", "a.yaml", dependency{Name: "reg/a/b", Version: "v1", Datasource: "docker"})
	locked := "values:\n  image:\n    repository: a/b\n    tag: v1\n    digest: sha256:" + oneHash + "\nother: 1\n"
	runs := rule{Rule: deliveries.Rule{Managers: []string{"flux"}, Kinds: []string{"HelmChart"}}}
	runs.After.Commands = []string{"/x/procurement render-image-digests {{{packageFile}}}"}
	another, narrower := runs, runs
	another.After.Commands = []string{"/x/procurement order"}
	narrower.narrower = true
	for name, c := range map[string]struct {
		rules []rule
		chart dependency
		text  string
		found string
		gaps  int
	}{
		"moved with its chart":             {[]rule{runs}, chart, locked, "digest: sha256:" + oneHash, 0},
		"no command":                       {nil, chart, locked, "digest: sha256:" + oneHash, 2},
		"another command":                  {[]rule{another}, chart, locked, "digest: sha256:" + oneHash, 2},
		"a command for some charts":        {[]rule{narrower}, chart, locked, "digest: sha256:" + oneHash, 2},
		"a chart switched off":             {[]rule{runs, {Rule: deliveries.Rule{Names: []string{"thing"}, On: &no}}}, chart, locked, "digest: sha256:" + oneHash, 2},
		"a chart from its own source":      {[]rule{runs}, taken, locked, "digest: sha256:" + oneHash, 0},
		"a chart switched off and on":      {[]rule{runs, {Rule: deliveries.Rule{On: &no}}, {Rule: deliveries.Rule{Names: []string{"thing"}, On: &yes}}}, chart, locked, "digest: sha256:" + oneHash, 0},
		"on for some charts alone":         {[]rule{runs, {Rule: deliveries.Rule{On: &no}}, {Rule: deliveries.Rule{Names: []string{"thing"}, On: &yes}, narrower: true}}, chart, locked, "digest: sha256:" + oneHash, 2},
		"a chart in another file":          {[]rule{runs}, from("flux", "b.yaml", chart), locked, "digest: sha256:" + oneHash, 2},
		"a version with no fingerprint":    {[]rule{runs}, chart, "image:\n  repository: a/b\n  tag: v1\ndigest: sha256:" + oneHash + "\n", "digest: sha256:" + oneHash, 1},
		"an image the file does not name":  {[]rule{runs}, chart, "image: reg/a/b:v1\n", "digest: sha256:" + oneHash, 1},
		"a fingerprint that is no image's": {[]rule{runs}, chart, locked, "checksum/sha256: " + oneHash, 1},
	} {
		moved := reading{c.chart, image}
		got := immovable(moved, moved, c.rules, []fingerprint{{"a.yaml", "5", oneHash, c.found}}, "", func(string) string { return c.text })
		if len(got) != c.gaps {
			t.Errorf("%s: %d gaps, want %d: %q", name, len(got), c.gaps, got)
		}
	}
}
