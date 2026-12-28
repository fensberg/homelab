package repo

import (
	"strings"
	"testing"

	"homelab/details/deliveries"
)

// The committed Gateway API definitions are the ones the pinned version is,
// and are the Gateway API's and nothing else.
//
// The order writes them from the project's own file, and they are committed
// so that Flux applies what was reviewed. A generated file nobody can prove
// is current becomes the truth while claiming to be a copy, so it is held to
// its pin twice: the file it was made from is in its header, by the address
// and hash the lock orders, and the version is on every definition, as the
// annotation the project puts there, which cannot be changed without
// changing what is applied.
//
// And nothing else. The front door is told what to route by the Gateway API
// alone (docs/epochs/04-observability.md): a definition of another group
// here is a second way of telling it.
func TestTheRenderedGatewayAPIDefinitionsMatchTheirPins(t *testing.T) {
	heavy(t, "semgrep reads the rendered file's header, a few seconds")
	const group = "gateway.networking.k8s.io"
	path, body := fluxObject(t, deliveries.DefinitionKind, "gateways."+group)

	if path != deliveries.GatewayPath {
		t.Errorf("the Gateway API is defined in %s, and the order writes it in %s", path, deliveries.GatewayPath)
	}
	api, ordered := pinned(t, deliveries.GatewayVersion), repository(t).DeliveriesLock(t)["schema:"+deliveries.Gateway].Lines
	if len(ordered) != 1 || !strings.Contains(header(t, path), "\n# "+ordered[0]+"\n") {
		t.Errorf("%s: its header does not name the file the lock orders, %v.\n\nWrite it with `task order-deliveries`.", path, ordered)
	}

	found := map[string]bool{}
	for _, decoded := range body {
		var doc struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name        string            `yaml:"name"`
				Annotations map[string]string `yaml:"annotations"`
			} `yaml:"metadata"`
			Spec struct {
				Group string `yaml:"group"`
			} `yaml:"spec"`
		}
		if err := as(decoded, &doc); err != nil {
			t.Fatalf("%s has a document that does not read as an object: %v", path, err)
		}
		if doc.Kind == "" {
			continue
		}
		switch {
		case doc.Kind != deliveries.DefinitionKind || doc.Spec.Group != group:
			t.Errorf("%s holds the %s %s, which is not a definition of the Gateway API's.\n\n"+
				"The front door is told what to route by the Gateway API alone. The order leaves out what else the project's file holds.", path, doc.Kind, doc.Metadata.Name)
		case doc.Metadata.Annotations[group+"/bundle-version"] != "v"+api:
			t.Errorf("%s: the definition %s says it is of Gateway API %s, and scripts/versions.env pins %s.\n\n"+
				"The pin moved without the order. Run `task order-deliveries`, which writes the file.",
				path, doc.Metadata.Name, doc.Metadata.Annotations[group+"/bundle-version"], api)
		default:
			found[doc.Metadata.Name] = true
		}
	}
	// What the manifests here are written in. A file that left one out
	// would be applied cleanly and every object of that kind refused.
	for _, kind := range []string{"gatewayclasses", "gateways", "httproutes"} {
		if !found[kind+"."+group] {
			t.Errorf("%s does not define %s, which this site's own manifests are written in.", path, kind)
		}
	}
}
