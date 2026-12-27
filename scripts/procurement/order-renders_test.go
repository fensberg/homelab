package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab/details/deliveries"
)

const (
	ciliumsDefinition = "kind: CustomResourceDefinition\n"
	definitionsAt     = "https://example.com/v2/policies.yaml"
	gatewaysAt        = "https://example.com/v2/install.yaml"
	aGateway          = "# why\n---\n#\n# one\n#\nkind: CustomResourceDefinition\nmetadata: {name: one}\ntext: |\n  spaced  \n"
	anotherGateway    = "---\nkind: CustomResourceDefinition\nmetadata: {name: two}\n"
	aPolicy           = "---\nkind: ValidatingAdmissionPolicy\n---\nkind: ValidatingAdmissionPolicyBinding\n"
	gateways          = aGateway + aPolicy + anotherGateway
)

// lockOrdering is a lock with Cilium's definitions in it, at a hash.
func lockOrdering(sum string) string {
	return "# [schema: cilium CILIUM_VERSION=2.0.0]\n" + definitionsAt + " --hash=sha256:" + sum + "\n# [end]\n"
}

// gatewaysOrdered is the section of one with the Gateway API's.
func gatewaysOrdered(body string) string {
	return "# [schema: gateway-api GATEWAY_API_VERSION=2.0.0]\n" + gatewaysAt + " --hash=sha256:" + sumOf(body) + "\n# [end]\n"
}

// Each thing rendered is rendered when its version moved and left alone when
// it did not, and the schemas that come with it are drawn from what it moved
// to: Cilium's from the file the new lock orders, Flux's from its new install,
// the Gateway API's from the file written out of the one ordered.
func TestWhatMovedIsRenderedAndNothingElse(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		file := filepath.Join(root, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(body), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	keys := []string{deliveries.CiliumVersion, deliveries.MachinesChart, deliveries.CertificatesChart, deliveries.FluxVersion, deliveries.GatewayVersion}
	pins := func(moved ...string) string {
		out := ""
		for _, key := range keys {
			version := "1.0.0"
			if slices.Contains(moved, key) {
				version = "2.0.0"
			}
			out += key + "=" + version + "\n"
		}
		return out
	}
	write(versionsPath, pins())
	write(deliveries.FluxInstallPath, "as it was\n")
	write(deliveries.GatewayPath, "as it was\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=an order", "-c", "user.email=renders@example.invalid", "commit", "-qm", "x"}} {
		if said, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, said)
		}
	}
	const (
		cni         = deliveries.RenderNetwork
		controllers = deliveries.RenderControllers
		flux        = deliveries.RenderFlux
		ciliums     = "schemas of delivery cilium CILIUM_VERSION=2.0.0"
	)
	fluxs := "schemas of file " + deliveries.FluxInstallPath + " at SHA256 " + sumOf("rendered\n")
	const written = "---\n#\n# one\n#\nkind: CustomResourceDefinition\nmetadata: {name: one}\ntext: |\n  spaced\n" + anotherGateway
	applied := gatewayHeader + "# " + gatewaysAt + " --hash=sha256:" + sumOf(gateways) + "\n" + written
	theirs := "schemas of file " + deliveries.GatewayPath + " at SHA256 " + sumOf(applied)
	lock := lockOrdering(sumOf(ciliumsDefinition)) + gatewaysOrdered(gateways)
	files := map[string]string{definitionsAt: ciliumsDefinition, gatewaysAt: gateways}
	for name, c := range map[string]struct {
		moved, want []string
	}{
		"nothing":         {nil, nil},
		"Cilium":          {[]string{deliveries.CiliumVersion}, []string{cni, ciliums}},
		"one controller":  {[]string{deliveries.MachinesChart}, []string{controllers}},
		"the other":       {[]string{deliveries.CertificatesChart}, []string{controllers}},
		"both, and once":  {[]string{deliveries.MachinesChart, deliveries.CertificatesChart}, []string{controllers}},
		"Flux":            {[]string{deliveries.FluxVersion}, []string{flux, fluxs}},
		"the Gateway API": {[]string{deliveries.GatewayVersion}, []string{theirs}},
		"everything here": {keys, []string{cni, ciliums, controllers, theirs, flux, fluxs}},
	} {
		write(versionsPath, pins(c.moved...))
		write(deliveries.FluxInstallPath, "as it was\n")
		var ran, asked []string
		in := func(checkout string) {
			if checkout != root {
				t.Errorf("%s: rendered in %s, and the branch is %s", name, checkout, root)
			}
		}
		with := renderer{
			cluster: func(checkout, what string) error {
				in(checkout)
				if what == flux {
					write(deliveries.FluxInstallPath, "rendered\n")
				}
				ran = append(ran, what)
				return nil
			},
			schemas: func(checkout, source, from string) error {
				in(checkout)
				ran = append(ran, "schemas of "+source)
				if from == deliveries.FluxInstallPath || from == deliveries.GatewayPath {
					return nil
				}
				if got, _ := os.ReadFile(filepath.Join(from, "policies.yaml")); string(got) != ciliumsDefinition {
					t.Errorf("%s: Cilium's schemas were drawn from %q", name, got)
				}
				return nil
			},
		}
		if err := orderRenders(root, lock, publishes(files, &asked), with); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(ran, c.want) {
			t.Errorf("%s moved, and what ran was\n%s\nwant\n%s", name, strings.Join(ran, "\n"), strings.Join(c.want, "\n"))
		}
	}

	// A step that fails ends the order, whichever it is.
	write(versionsPath, pins(keys...))
	for _, stops := range []string{cni, ciliums, controllers, theirs, flux, fluxs} {
		var asked []string
		stop := func(at string) error {
			if at == stops {
				return errors.New("stopped at " + stops)
			}
			return nil
		}
		err := orderRenders(root, lock, publishes(files, &asked), renderer{
			cluster: func(_, what string) error {
				if what == flux {
					write(deliveries.FluxInstallPath, "rendered\n")
				}
				return stop(what)
			},
			schemas: func(_, source, _ string) error { return stop("schemas of " + source) },
		})
		if err == nil || err.Error() != "stopped at "+stops {
			t.Errorf("%s failed, and the order said %v", stops, err)
		}
	}
}

// Cilium's definitions are drawn from the file that was ordered and no other.
func TestCiliumsSchemasAreDrawnOnlyFromWhatWasOrdered(t *testing.T) {
	for says, c := range map[string]struct {
		lock  string
		files map[string]string
	}{
		"orders no definition of cilium": {"", nil},
		"no such file":                   {lockOrdering(sumOf(ciliumsDefinition)), nil},
		"when it was ordered":            {lockOrdering(sumOf(ciliumsDefinition)), map[string]string{definitionsAt: "kind: SomethingElse\n"}},
		"is never closed":                {"# [schema: cilium CILIUM_VERSION=2.0.0]\n", nil},
	} {
		var asked []string
		err := ciliumsSchemas(t.TempDir(), c.lock, publishes(c.files, &asked), renderer{schemas: func(string, string, string) error {
			t.Errorf("%s: schemas were drawn", says)
			return nil
		}})
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want a refusal saying %q, got %v", says, err)
		}
	}
}

// The Gateway API's definitions are written from the file that was ordered,
// and from nothing in it that nobody has looked at.
func TestTheGatewaysDefinitionsAreWrittenOnlyFromWhatWasOrdered(t *testing.T) {
	two := strings.Replace(gatewaysOrdered(gateways), "# [end]", "https://example.com/v2/more.yaml --hash=sha256:"+sumOf(gateways)+"\n# [end]", 1)
	for says, c := range map[string]struct{ lock, body string }{
		"orders no definition of gateway-api": {"", gateways},
		"when it was ordered":                 {gatewaysOrdered(aGateway), gateways},
		"orders 2 files":                      {two, gateways},
		`holds a "Deployment"`:                {gatewaysOrdered(gateways + "---\nkind: Deployment\n"), gateways + "---\nkind: Deployment\n"},
		"holds no definition":                 {gatewaysOrdered(aPolicy), aPolicy},
		"reads as 2 documents":                {gatewaysOrdered("kind: A\n--- # next\nkind: B\n"), "kind: A\n--- # next\nkind: B\n"},
		"is not YAML":                         {gatewaysOrdered("a: [\n"), "a: [\n"},
	} {
		root := t.TempDir()
		file := filepath.Join(root, deliveries.GatewayPath)
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte("as it was\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{gatewaysAt: c.body, "https://example.com/v2/more.yaml": c.body}
		err := gatewaysDefinitions(root, c.lock, publishes(files, new([]string)), renderer{schemas: func(string, string, string) error {
			t.Errorf("%s: schemas were drawn", says)
			return nil
		}})
		if err == nil || (says != "is not YAML" && !strings.Contains(err.Error(), says)) {
			t.Errorf("want a refusal saying %q, got %v", says, err)
		}
		if got, _ := os.ReadFile(file); string(got) != "as it was\n" {
			t.Errorf("%s: it stopped, and wrote\n%s", says, got)
		}
	}
}

// The scripts are this checkout's own, started from it and told which
// checkout to render in, and one that fails says what it said.
func TestTheRendersAreMadeByThisCheckoutsOwnScripts(t *testing.T) {
	tools, asked := t.TempDir(), filepath.Join(t.TempDir(), "asked")
	script := `#!/bin/sh
[ -f "$1" ] || exit 1
echo "$*" >> "` + asked + `"
[ "$2" != refused ] || { echo "why it was refused"; exit 1; }
`
	if err := os.WriteFile(filepath.Join(tools, "bash"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(t.TempDir())
	if err := errors.Join(ownScripts.cluster("/branch", "thing"), ownScripts.schemas("/branch", "file a at b", "a")); err != nil {
		t.Fatal(err)
	}
	if err := ownScripts.cluster("/branch", "refused"); err == nil || !strings.Contains(err.Error(), "why it was refused") {
		t.Errorf("a script that refused was reported as %v", err)
	}
	want := "./scripts/tasks/render/cluster.sh thing /branch\n./scripts/tasks/render/crds.sh --again file a at b a /branch\n./scripts/tasks/render/cluster.sh refused /branch\n"
	if got, _ := os.ReadFile(asked); string(got) != want {
		t.Errorf("asked\n%s\nwant\n%s", got, want)
	}
}
