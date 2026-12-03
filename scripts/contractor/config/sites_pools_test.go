package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A site's worker pools are read from a config template as it stands; a site
// with none says none, and a site the template does not have, or a template
// that is not JSON, is refused rather than read as having no workers.
func TestWorkerPoolsOfReadsASitesPoolsAndRefusesWhatItCannotTell(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.tpl.json")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"sites": {"north": {"worker_pools": {"workers": {"hypervisor": "node0", "first": 200, "count": 3, "num_cores": 6, "memory_mib": 8192}}}, "south": {}}}`)
	pools, err := WorkerPoolsOf(path, "north")
	if err != nil {
		t.Fatal(err)
	}
	if p := pools["workers"]; len(pools) != 1 || p.First != 200 || p.Count != 3 || p.Cores != 6 || p.MemoryMiB != 8192 || p.Hypervisor != "node0" {
		t.Errorf("read %+v", pools)
	}
	if none, err := WorkerPoolsOf(path, "south"); err != nil || none == nil || len(none) != 0 {
		t.Errorf("a site with no pools read as %v, %v", none, err)
	}
	if _, err := WorkerPoolsOf(path, "west"); err == nil || !strings.Contains(err.Error(), `no site "west"`) {
		t.Errorf("a site the template does not have was not refused: %v", err)
	}
	write("not json")
	if _, err := WorkerPoolsOf(path, "north"); err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Errorf("a template that is not JSON was not refused: %v", err)
	}
	if _, err := WorkerPoolsOf(filepath.Join(t.TempDir(), "absent.json"), "north"); err == nil {
		t.Error("a template that is not there was read")
	}
	if !strings.HasSuffix(TemplateRel, "management.tpl.json") {
		t.Errorf("TemplateRel is %q", TemplateRel)
	}
}
