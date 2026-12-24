package repo

import (
	"regexp"
	"strings"
	"testing"

	"homelab/details/deliveries"
	"homelab/tests/parsed"
)

// The cloud controllers the cluster module applies (#1073) are rendered from
// charts pinned in scripts/versions.env, and committed. Each render is held
// to its pin, and each image it runs to a digest: the files are applied
// before Flux exists, by kubectl, and nothing later checks what they run.
func TestTheRenderedCloudControllersMatchThePinnedChartVersions(t *testing.T) {
	heavy(t, "semgrep reads each rendered file's header, a few seconds")
	digested := regexp.MustCompile(`^ghcr\.io/[a-z0-9-]+/[a-z0-9-]+:v[0-9][^@]*@sha256:[0-9a-f]{64}$`)
	for _, c := range []struct{ deployment, chart, version string }{
		{"cloud-controller", "proxmox-cloud-controller-manager", deliveries.MachinesChart},
		{"kubelet-certificate-approver", "talos-cloud-controller-manager", deliveries.CertificatesChart},
	} {
		path, docs := builtObject(t, "Deployment", c.deployment)
		want := pinned(t, c.version)
		if !strings.Contains(header(t, path), c.chart+" "+want) {
			t.Errorf("%s: its provenance header does not name %s %s, which %s pins.\n\n"+
				"Re-render it with `task render-cloud-controllers`.", path, c.chart, want, c.version)
		}
		images := 0
		for _, v := range parsed.Scalars(docs) {
			if v.Key() != "image" {
				continue
			}
			images++
			if !digested.MatchString(v.Value) {
				t.Errorf("%s: image %s is not pinned by digest. Set the tag as <version>@sha256:<digest> in its values and re-render.", path, v.Value)
			}
		}
		if images == 0 {
			t.Errorf("%s runs no image, so this test proves nothing about it", path)
		}
	}
}
