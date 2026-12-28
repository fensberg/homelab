package phases

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
)

// aTemplate is one template in a plan, and what the plan does to it.
func aTemplate(address string, actions ...string) string {
	return fmt.Sprintf(`{"address": %q, "change": {"actions": ["%s"]}}`, address+`["node0"]`, strings.Join(actions, `", "`))
}

// A converge that would build a template, for the first time or in place of
// one that is there, is refused where the hypervisor's SSH does not answer,
// says which template and where to run it, and has written nothing. Where SSH
// answers there is nothing to find out, so nothing is planned.
func TestAConvergeWithATemplateToBuildIsForTheWorkstation(t *testing.T) {
	cfg := &config.Config{Sites: map[string]config.Site{"site0": {
		Hypervisor: config.Hypervisor{Nodes: map[string]config.Node{"node0": {IP: "192.0.2.10"}}},
	}}}
	for name, c := range map[string]struct {
		changes []string // what the plan does to the templates
		zones   bool
		answers bool
		refused string
	}{
		"every template stands":                      {[]string{aTemplate(steps.Template, "no-op"), aTemplate(steps.ZoneTemplate, "no-op")}, true, false, ""},
		"one changed in place":                       {[]string{aTemplate(steps.Template, "update")}, false, false, ""},
		"only something else made":                   {[]string{aTemplate(steps.Template+"_of_another_name", "create")}, false, false, ""},
		"one to replace, from the workstation":       {[]string{aTemplate(steps.Template, "delete", "create")}, true, true, ""},
		"one to replace, from inside the cluster":    {[]string{aTemplate(steps.Template, "delete", "create")}, false, false, "the site's"},
		"replaced the other way round, from inside":  {[]string{aTemplate(steps.Template, "create", "delete")}, false, false, "the site's"},
		"a zone's to build, from inside the cluster": {[]string{aTemplate(steps.Template, "no-op"), aTemplate(steps.ZoneTemplate, "create")}, true, false, "an untrusted zone's"},
		"both to build, from inside":                 {[]string{aTemplate(steps.Template, "create"), aTemplate(steps.ZoneTemplate, "create")}, true, false, "an untrusted zone's, the site's"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, calls := aSiteWhosePlanIs(t, `{"format_version": "1.2", "resource_changes": [`+strings.Join(c.changes, ", ")+`]}`)
			awaitTCP = func(addr string, _, _ time.Duration) bool {
				if addr != "192.0.2.10:22" {
					t.Errorf("asked whether %s answers", addr)
				}
				return c.answers
			}
			err := templatesCanBeBuiltFromHere(ctx, cfg, c.zones)

			ran := calls()
			if c.answers && ran != "" {
				t.Errorf("SSH answers, and it planned all the same:\n%s", ran)
			}
			if !c.answers {
				if !strings.Contains(ran, "-target="+steps.Template) {
					t.Errorf("the site's template was not planned:\n%s", ran)
				}
				if strings.Contains(ran, "-target="+steps.ZoneTemplate) != c.zones {
					t.Errorf("a zone's template planned, for a site with zones = %v:\n%s", c.zones, ran)
				}
			}
			if _, err := os.Stat(ctx.AsBuiltDir); !os.IsNotExist(err) {
				t.Errorf("the copy of the state was left behind: %v", err)
			}
			var elsewhere *NotFromHereError
			switch {
			case c.refused == "" && err != nil:
				t.Errorf("refused: %v", err)
			case c.refused != "" && !errors.As(err, &elsewhere):
				t.Errorf("was not refused as a converge for the workstation: %v", err)
			case c.refused != "":
				said := err.Error()
				for _, want := range []string{"(" + c.refused + ")", "task converge SITE=site0", "Nothing has been changed"} {
					if !strings.Contains(said, want) {
						t.Errorf("the refusal does not say %q:\n%s", want, said)
					}
				}
			}
		})
	}
}

// A plan that cannot be made or read is not a plan with no template in it.
func TestATemplateThatCannotBePlannedStopsTheConverge(t *testing.T) {
	cfg := &config.Config{Sites: map[string]config.Site{"site0": {
		Hypervisor: config.Hypervisor{Nodes: map[string]config.Node{"node0": {IP: "192.0.2.10"}}},
	}}}
	for name, plan := range map[string]string{"refused": "", "not a plan": "not JSON"} {
		t.Run(name, func(t *testing.T) {
			ctx, _ := aSiteWhosePlanIs(t, plan)
			awaitTCP = func(string, time.Duration, time.Duration) bool { return false }
			err := templatesCanBeBuiltFromHere(ctx, cfg, false)
			var elsewhere *NotFromHereError
			if err == nil || errors.As(err, &elsewhere) {
				t.Errorf("want the plan's own failure, got: %v", err)
			}
		})
	}
}

// aSiteWhosePlanIs is a site whose tofu shows this plan, or refuses to plan
// when there is none, and what tofu was asked.
func aSiteWhosePlanIs(t *testing.T, plan string) (*run.Context, func() string) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	mustWriteFile(t, filepath.Join(bin, "shown"), plan)
	script := `#!/bin/sh
echo "$*" >> ` + log + `
case "$1 $2" in
  "state pull") echo '{"serial": 4}' ;;
  "show -json") cat ` + filepath.Join(bin, "shown") + ` ;;
  "plan "*) [ -s ` + filepath.Join(bin, "shown") + ` ] || { echo 'Error: refused' >&2; exit 1; } ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "tofu"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	before := awaitTCP
	t.Cleanup(func() { awaitTCP = before })
	ctx := run.NewContext(t.TempDir(), "site0")
	mustWriteFile(t, filepath.Join(ctx.Dir, "main.tf"), "terraform {}\n")
	return ctx, func() string {
		body, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(body)
	}
}
