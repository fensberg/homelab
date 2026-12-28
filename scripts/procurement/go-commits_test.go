package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/details/suppliers"
)

// goShop is Go's own index of packages, with one package in it.
func goShop(at, newest, module string) asking {
	return func(address, _ string) ([]byte, string, error) {
		switch address {
		case goPackages + at + "/@latest":
			return []byte(newest), "", nil
		case goPackages + at + "/@v/v0.0.0-new.mod":
			return []byte(module), "", nil
		}
		return nil, "", fmt.Errorf("%s: %w", address, errAbsent)
	}
}

func TestAGoCommitThatNeedsANewerGoIsLeftOut(t *testing.T) {
	const named = `{"Version":"v0.0.0-new"}`
	ours, _ := versionOf("1.26.12")
	for name, c := range map[string]struct {
		pkg, at, newest, module string
		out                     bool
		fails                   string
	}{
		"a newer minor":         {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n\ngo 1.27.0\n", true, ""},
		"a newer patch":         {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n\ngo 1.26.13\n", true, ""},
		"ours":                  {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n\ngo 1.26.12\n", false, ""},
		"an older one":          {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n\ngo 1.23\n", false, ""},
		"the one it is made by": {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n\ngo 1.23\n\ntoolchain go1.27.0\n", false, ""},
		"none said":             {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n", false, ""},
		"a name with capitals":  {"github.com/Azure/A", "github.com/!azure/!a", named, "module x\n\ngo 1.27.0\n", true, ""},
		"one that is no Go":     {"k8s.io/a", "k8s.io/a", named, "module k8s.io/a\n\ngo next\n", false, "no version"},
		"one that is not there": {"k8s.io/a", "k8s.io/b", named, "", false, "the newest commit of k8s.io/a"},
		"an answer in no form":  {"k8s.io/a", "k8s.io/a", "<html>", "", false, "the newest commit of k8s.io/a"},
		"nothing of what it is": {"k8s.io/a", "k8s.io/a", `{"Version":"v0.0.0-other"}`, "", false, "the Go k8s.io/a needs"},
	} {
		rule, said, err := waitsForGo(pinned{Name: c.pkg, Manager: "gomod"}, ours, goShop(c.at, c.newest, c.module))
		if (err != nil) != (c.fails != "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%s: %v, want an error about %q", name, err, c.fails)
		}
		if (rule != nil) != c.out || (len(said) == 1) != c.out {
			t.Errorf("%s: left out by %+v, saying %q, and it was to be: %v", name, rule, said, c.out)
		}
	}
}

// What Renovate reads: that commit is left out, and no release of the package
// is, nor anything of another package.
func TestOnlyTheCommitIsLeftOut(t *testing.T) {
	ours, _ := versionOf("1.26.12")
	rule, said, err := waitsForGo(pinned{Name: "k8s.io/a", Manager: "gomod"}, ours, goShop("k8s.io/a", `{"Version":"v0.0.0-new"}`, "go 1.27.0\n"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(rule)
	want := `{"description":"The newest commit of k8s.io/a left out","matchManagers":["gomod"],"matchDepNames":["k8s.io/a"],"matchUpdateTypes":["digest"],"force":{"enabled":false}}`
	if string(body) != want {
		t.Errorf("Renovate is told %s, want %s", body, want)
	}
	if want := "Left out until Go moves: the newest commit of k8s.io/a needs Go 1.27.0, and ours is 1.26.12"; strings.Join(said, "") != want {
		t.Errorf("says %q, want %q", said, want)
	}
}

// goCommits is a whole look at the versions here, with two Go packages known
// by a commit, one with a release, and the Go we run where it is not empty.
func goCommits(t *testing.T, ours string) (*told, []string, error) {
	t.Helper()
	dep := func(name, version, datasource string) string {
		return `{"depName":"` + name + `","currentValue":"` + version + `","datasource":"` + datasource + `"}`
	}
	pins := dep("o/quiet", "1.0.0", deliveries.GitHubReleases)
	const module = "a/go.mod"
	report := `{"repositories":{"r":{"packageFiles":{"regex":[{"packageFile":"` + versionsPath + `","deps":[` + pins + `]}],"gomod":[{"packageFile":"` + module + `","deps":[` +
		strings.Join([]string{
			dep("go", "1.20.0", deliveries.GoVersions),
			dep("k8s.io/ahead", "v0.0.0-20260721132016-d427ff9ee9ad", "go"),
			dep("k8s.io/fits", "v0.0.0-20260626114624-be93311217bd", "go"),
			dep("k8s.io/released", "v1.0.0", "go"),
		}, ",") + `]}]}}}}`
	ask := func(address, body string) ([]byte, string, error) {
		switch address {
		case goPackages + "k8s.io/ahead/@latest", goPackages + "k8s.io/fits/@latest":
			return []byte(`{"Version":"v0.0.0-new"}`), "", nil
		case goPackages + "k8s.io/ahead/@v/v0.0.0-new.mod":
			return []byte("go 1.27.0\n"), "", nil
		case goPackages + "k8s.io/fits/@v/v0.0.0-new.mod":
			return []byte("go 1.26\n"), "", nil
		}
		return chartsDated(aLibrary().ask)(address, body)
	}
	t.Chdir(anEstate(t, map[string]string{"report.json": report,
		suppliers.Path: "advisories:\n  - of: docker.io/a/front\n    project: o/front\n    why: It is built there.\n"}))
	versions, err := os.ReadFile(versionsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(versionsPath, []byte(strings.Replace(string(versions), deliveries.GoVersion+"=1.26.12", deliveries.GoVersion+"="+ours, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	still := func(helmRelease) (string, error) { return "image: a/front:1.2.0", nil }
	return vulnerabilities("report.json", "", []string{"go"}, ask, func(string) (string, error) { return "image: a/front:1.2.0", nil }, still,
		func(string, string) ([]published, error) { return undated("2.0.0"), nil }, today)
}

func TestTheGoCommitsHereAreHeldToTheGoWeRun(t *testing.T) {
	rules, notes, err := goCommits(t, "1.26.12")
	if rules == nil || err != nil && strings.Contains(err.Error(), "Go") {
		t.Fatalf("nothing was told: %v", err)
	}
	if rules.Held == nil || rules.Held.To[goNeeded] != "<=1.26.12" {
		t.Errorf("Renovate is not told which Go we run: %+v", rules.Held)
	}
	if said := strings.Join(notes, "\n"); !strings.Contains(said, "Held to what we run: Go 1.26.12") || !strings.Contains(said, "1 of "+deliveries.GitHubReleases) {
		t.Errorf("nobody is told what is held and what is not:\n%s", said)
	}
	var names []string
	for _, r := range rules.Choices {
		// Renovate reads .github/renovate.json after these, and a rule there
		// that turns every Go package on turned this one on again (#1254).
		if r.On != nil {
			t.Errorf("%q is on or off outside force, so a rule in .github/renovate.json wins over it", r.Description)
		}
		if r.Force != nil && r.Force.On != nil && !*r.Force.On {
			names = append(names, r.Names...)
		}
	}
	if got := strings.Join(names, " "); got != "k8s.io/ahead" {
		t.Errorf("left out %q, and only what needs a newer Go than ours was to be:\n%s", got, strings.Join(notes, "\n"))
	}
	if got := fmt.Sprintf("%v %s %s", rules.HeldBack, rules.Ours["Go"], rules.Ours["Talos"]); got != "[{Go the newest commit of k8s.io/ahead}] 1.26.12 1.1.0" {
		t.Errorf("hands on %s", got)
	}
	if !strings.Contains(strings.Join(notes, "\n"), "Left out until Go moves: the newest commit of k8s.io/ahead") {
		t.Errorf("nobody is told why it is left out:\n%s", strings.Join(notes, "\n"))
	}

	// The Go a go.mod asks for is not the one the tools are built with.
	if _, _, err := goCommits(t, ""); err == nil || !strings.Contains(err.Error(), "which Go we run is not in") {
		t.Errorf("with no Go of ours to hold them to, it says %v", err)
	}
}
