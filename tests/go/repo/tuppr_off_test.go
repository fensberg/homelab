package repo

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"homelab/details/applications"
	"homelab/details/capacity"
	"homelab/details/deliveries"
	"homelab/details/flux"
	"homelab/tests/parsed"
)

// Tuppr's key may do anything to every machine, so main declares it switched
// off: no pod of it, and no key asked of Talos. And main can still order an
// upgrade, though Kubernetes asks Tuppr of every order and nothing answers.
//
// Read off what Flux applies: the chart's objects with our settings, and then
// with what the release changes of them.
func TestTupprIsOffAndAnOrderIsStillTaken(t *testing.T) {
	heavy(t, "renders a chart with helm and kustomize")
	t.Parallel()
	pods, asked := 0, 0
	for _, doc := range asFluxApplies(t, "tuppr") {
		metadata, _ := doc["metadata"].(map[string]any)
		switch kind, _ := doc["kind"].(string); kind {
		case "Deployment":
			pods++
			if replicas := within(doc, []string{"spec"})["replicas"]; replicas != 0 {
				t.Errorf("%v runs %v of it, and main declares it off", metadata["name"], replicas)
			}
		case capacity.KindServiceAccount:
			if doc["apiVersion"] != "v1" {
				t.Errorf("%v asks Talos for a key to the machines, and Tuppr is off", metadata["name"])
			}
		case "ValidatingWebhookConfiguration", "MutatingWebhookConfiguration":
			hooks, _ := doc["webhooks"].([]any)
			for _, h := range hooks {
				asked++
				hook, _ := h.(map[string]any)
				if hook["failurePolicy"] != "Ignore" {
					t.Errorf("%v refuses what Tuppr does not answer for, and it is off: main can order no upgrade, and Flux's layer stands refused", hook["name"])
				}
			}
		}
	}
	if pods == 0 || asked == 0 {
		t.Errorf("the chart makes %d Deployments and has Kubernetes ask Tuppr of %d things, so one of the two was not looked at", pods, asked)
	}
}

// asFluxApplies is what Flux makes of a release: the chart with our settings,
// and what the release's postRenderers change of that.
func asFluxApplies(t *testing.T, name string) []map[string]any {
	t.Helper()
	tree := repository(t)
	kubernetes := settingsOf(t, tree, versionPins)[deliveries.KubernetesVersion]
	all := chartReleases(t)
	at := slices.IndexFunc(all, func(r chartRelease) bool { return r.Name == name })
	if at < 0 {
		t.Fatalf("Flux applies no release called %s", name)
	}
	docs := fluxDocuments(t)
	of := slices.IndexFunc(docs, func(doc map[string]any) bool {
		metadata, _ := doc["metadata"].(map[string]any)
		return doc["kind"] == flux.HelmRelease && metadata["name"] == name
	})
	var release struct {
		Spec struct {
			PostRenderers []struct{ Kustomize map[string]any } `yaml:"postRenderers"`
		}
	}
	if err := as(docs[of], &release); err != nil {
		t.Fatal(err)
	}
	made := madeOf(t, tree, all[at], kubernetes)
	for _, step := range release.Spec.PostRenderers {
		dir, with := t.TempDir(), map[string]any{"resources": []string{"made.yaml"}}
		maps.Copy(with, step.Kustomize)
		written, err := yaml.Marshal(with)
		if err != nil {
			t.Fatal(err)
		}
		for file, body := range map[string]string{"made.yaml": made, applications.Kustomization: string(written)} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		built, errs, err := tree.Invoke(parsed.Run{In: dir}, "kustomize", "build", ".")
		if err != nil {
			t.Fatalf("what the release %s changes of its chart: %v\n%s", name, err, errs)
		}
		made = string(built)
	}
	var out []map[string]any
	for _, doc := range fixtureDocuments(t, made) {
		if m, ok := doc.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
