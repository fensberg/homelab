package phases

import (
	"strings"
	"testing"

	"homelab/contractor/config"
)

// The hypervisor's playbook is told the site's own storages by the names the
// cluster module and the driver use: one it was told wrongly is a storage
// nothing finds, and one left out is a playbook that stops.
func TestThePlaybookIsToldTheSitesOwnStorages(t *testing.T) {
	net := &config.SiteNetwork{Name: "north-street", DMZZones: []config.ResolvedZone{{Name: "games", VNet: "vnetz"}}}
	said := siteVariables("site7", net)
	for _, want := range []string{
		"\nimage_storage: \"site7-images\"\n", "\nvolume_storage: \"site7-volumes\"\n",
		"\nworker_pool: \"north-street-workers\"\n", "\ntemplate_pool: \"north-street-templates\"\n",
		"\ndmz_zones:\n  - name: \"games\"\n    vnet: \"vnetz\"\n",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the playbook is not told %q:\n%s", want, said)
		}
	}
	net.DMZZones = nil
	if said := siteVariables("site7", net); !strings.Contains(said, "\ndmz_zones: []\n") {
		t.Errorf("a site with no zone does not say so:\n%s", said)
	}
}
