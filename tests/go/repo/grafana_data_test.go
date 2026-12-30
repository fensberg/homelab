package repo

import (
	"strings"
	"testing"

	"homelab/details/deliveries"
)

// Grafana is told where its data is before it starts.
//
// It reads that once, at its start. The chart writes the file from a container
// that starts beside Grafana, which then signs in and has it read again. Nobody
// can sign in to this Grafana, so a file a moment late was never read, and every
// dashboard stayed empty until the next start (#1338).
//
// So the file is written by a container that runs first. That one has to end
// by itself, or Grafana never starts: it looks once and does not keep
// watching, and it does not call a Grafana that is not there yet.
func TestGrafanaIsToldWhereItsDataIsBeforeItStarts(t *testing.T) {
	light(t)
	const folder = "/etc/grafana/provisioning/datasources"
	tree := repository(t)
	kubernetes := settingsOf(t, tree, versionPins)[deliveries.KubernetesVersion]
	first := 0
	for _, r := range chartReleases(t) {
		for _, doc := range rendered(t, tree, r, kubernetes) {
			if doc["kind"] != "Deployment" {
				continue
			}
			var made struct {
				Spec struct {
					Template struct {
						Spec struct {
							First  []writer `yaml:"initContainers"`
							Beside []writer `yaml:"containers"`
						}
					}
				}
			}
			if err := as(doc, &made); err != nil {
				t.Fatal(err)
			}
			pod := made.Spec.Template.Spec
			for _, c := range pod.Beside {
				if c.set("FOLDER") == folder {
					t.Errorf("%s: %s writes where Grafana's data is while Grafana starts, so it can be too late to be read. Set sidecar.datasources.initDatasources.", r.Name, c.Name)
				}
			}
			for _, c := range pod.First {
				if c.set("FOLDER") != folder {
					continue
				}
				first++
				if c.set("METHOD") != "LIST" {
					t.Errorf("%s: %s goes on watching (%s) and never ends, so Grafana never starts. Set sidecar.datasources.watchMethod to LIST.", r.Name, c.Name, c.set("METHOD"))
				}
				// By what it is given and not by its name: the chart has moved the
				// call from REQ_URL to a script that reads RELOAD_URL.
				for _, e := range c.Env {
					if strings.HasPrefix(e.Value, "http://") || strings.HasPrefix(e.Value, "https://") {
						t.Errorf("%s: %s calls Grafana, which starts only after it (%s is %s). Set sidecar.datasources.skipReload.", r.Name, c.Name, e.Name, e.Value)
					}
				}
			}
		}
	}
	if first == 0 {
		t.Errorf("nothing writes %s before Grafana starts, so it has no data to show", folder)
	}
}

// writer is a container by its name and what it is told.
type writer struct {
	Name string
	Env  []struct{ Name, Value string }
}

func (w writer) set(name string) string {
	for _, e := range w.Env {
		if e.Name == name {
			return e.Value
		}
	}
	return ""
}
