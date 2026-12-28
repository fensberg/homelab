package repo

import (
	"slices"
	"testing"

	"github.com/hashicorp/hcl/v2/hclsyntax"

	"homelab/contractor/steps"
	"homelab/tests/parsed"
)

// blocksIn is a block's own blocks of one type.
func blocksIn(body *hclsyntax.Body, kind string) []*hclsyntax.Block {
	var found []*hclsyntax.Block
	for _, b := range body.Blocks {
		if b.Type == kind {
			found = append(found, b)
		}
	}
	return found
}

// saysTrue is whether an attribute is written as true.
func saysTrue(body *hclsyntax.Body, name string) bool {
	a, ok := body.Attributes[name]
	if !ok {
		return false
	}
	v, known := parsed.Literal(a.Expr)
	return known && v.True()
}

// A template is replaced by a new one and never leaves the site without: the
// new one is made first, under a number the hypervisor picks so that two can
// stand, and again whenever its image is another. And a machine that stands
// ignores which it was cloned from, or every new template would rebuild every
// machine (#741). None of it is in a plan: OpenTofu's plan says what will be
// done and not how it was told to.
func TestATemplateIsReplacedWithoutTouchingAMachine(t *testing.T) {
	light(t)
	templates, clones := 0, 0
	for _, b := range repository(t).Blocks(t, "resource", steps.MachineResource) {
		lifecycle := &hclsyntax.Body{}
		if l := blocksIn(b.Body, "lifecycle"); len(l) == 1 {
			lifecycle = l[0].Body
		}
		if saysTrue(b.Body, "template") {
			templates++
			if !saysTrue(lifecycle, "create_before_destroy") {
				t.Errorf("%s: %s is destroyed before the next one is made, so one that fails to build leaves the site with none", b.File, b.Address())
			}
			if _, fixed := b.Body.Attributes["vm_id"]; fixed {
				t.Errorf("%s: %s has a number of its own, so the next one cannot be made while it stands", b.File, b.Address())
			}
			if _, again := lifecycle.Attributes["replace_triggered_by"]; !again {
				t.Errorf("%s: %s is not made again for another image: the provider ignores a change to import_from", b.File, b.Address())
			}
		}
		if len(blocksIn(b.Body, "clone")) > 0 {
			clones++
			var ignored []string
			if a, ok := lifecycle.Attributes["ignore_changes"]; ok {
				for _, v := range a.Expr.Variables() {
					ignored = append(ignored, v.RootName())
				}
			}
			if !slices.Contains(ignored, "clone") {
				t.Errorf("%s: %s does not ignore which template it was cloned from, so the next template rebuilds it", b.File, b.Address())
			}
		}
	}
	if templates == 0 || clones == 0 {
		t.Fatalf("found %d templates and %d machines cloned from one, so this saw too little", templates, clones)
	}
}

// Nothing we run can log in to a hypervisor (#741). The provider does two
// things over SSH, given an ssh block: it imports a disk named by file_id, and
// it uploads files of its own. So neither the block nor such a disk is
// written, anywhere.
func TestNothingLogsInToAHypervisor(t *testing.T) {
	light(t)
	tree := repository(t)
	providers, disks := 0, 0
	for _, b := range tree.Blocks(t, "provider", "proxmox") {
		providers++
		if len(blocksIn(b.Body, "ssh")) > 0 {
			t.Errorf("%s: the hypervisor's provider is given SSH, which is as good as root there. Ask its API", b.File)
		}
	}
	for _, b := range tree.Blocks(t, "resource", steps.MachineResource) {
		for _, disk := range blocksIn(b.Body, "disk") {
			disks++
			if _, over := disk.Body.Attributes["file_id"]; over {
				t.Errorf("%s: a disk of %s is named by file_id, which the provider imports over SSH. Use import_from", b.File, b.Address())
			}
		}
	}
	if providers == 0 || disks == 0 {
		t.Fatalf("found %d providers and %d disks, so this saw too little", providers, disks)
	}
}
