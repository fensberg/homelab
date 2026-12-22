package phases

import (
	"encoding/json"
	"fmt"
	"homelab/details/tcp"
	"io"
	"net/http"
	urlpkg "net/url"
	"os"
	"strings"
	"time"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/contractor/steps"
	"homelab/details/hypervisorapi"
	"homelab/details/onepassword"
)

// Compute creates the Talos VMs, then waits for them to answer.
func Compute(ctx *run.Context) error {
	run.WritePhase("Compute", "Create the Talos VMs, then wait for them to answer.")

	// Resolved directly with a single op read per value, not through
	// config/management.rendered.json's whole-template inject. The
	// Hypervisor phase is what creates this credential (hypervisor-prep.yml
	// generates it and writes it to 1Password), and that phase runs after
	// Render - templating it alongside everything else would make Render
	// depend on a phase that has not run yet on a brand new site. By the
	// time Compute runs, Hypervisor already has, so this always resolves.
	// See versions.tf for the provider side.
	//
	// The Proxmox API token itself stays in the ordinary rendered config
	// (versions.tf), not this pattern, even though hypervisor-prep.yml can
	// also rotate it (deleting and replacing an orphaned token). Unlike the
	// SSH credential, the token is needed by the Overlay phase too, which
	// runs before Hypervisor - resolving it here would leave Overlay's own
	// tofu apply with no credential at all. The token is meant to already
	// exist before a full run starts; a rotation happening mid-run is a
	// recovery-path edge case; re-running ignite once picks up the
	// now-stable value from a fresh Render.
	run.Info("resolving the disk-import SSH credential")
	sshUser, err := onepassword.Read(fmt.Sprintf("op://%s/hypervisor/ssh_username", ctx.Site))
	if err != nil {
		return fmt.Errorf("resolving disk-import SSH credential (run the Hypervisor phase first): %w", err)
	}
	keyRef := fmt.Sprintf("op://%s/hypervisor/ssh_private_key", ctx.Site)
	sshKey, err := onepassword.Read(keyRef)
	if err != nil {
		return fmt.Errorf("resolving disk-import SSH credential (run the Hypervisor phase first): %w", err)
	}
	if err := sshKeyUsable(sshKey, keyRef); err != nil {
		return err
	}
	if err := os.Setenv("PROXMOX_VE_SSH_USERNAME", sshUser); err != nil {
		return err
	}
	if err := os.Setenv("PROXMOX_VE_SSH_PRIVATE_KEY", sshKey); err != nil {
		return err
	}

	// Every root, here: this is the first phase of every verb that applies
	// anything, and a build started from it skips Overlay. The platform root
	// is not applied until the Cluster phase, and a root that was never
	// initialised fails there, after the machines are built.
	for _, root := range ctx.Roots() {
		run.Info("tofu init (" + root.Name + ")")
		if err := run.TofuInit(ctx.In(root)); err != nil {
			return err
		}
	}

	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		return err
	}
	net, err := config.ResolveSiteNetwork(cfg, ctx.Site)
	if err != nil {
		return err
	}
	// A worker asked to be replaced is one the site has, refused before
	// anything is written, on the hypervisor or in the state.
	if err := refuseAWorkerTheSiteHasNot(ctx, net); err != nil {
		return err
	}
	// And a worker the config no longer has is deleted only once the roll
	// has drained it.
	if ctx.TakenOverOK {
		if err := refuseAnUndrainedWorkerDeletion(ctx, net); err != nil {
			return err
		}
	}

	// What vouches for the hypervisor's API. Read here, like the SSH
	// credential above and for the same reason: the Hypervisor phase is what
	// puts it in the vault, and on a new site that is after Render.
	//
	// Refused when it is not there, and not worked around: without it the
	// only way to reach the API is to believe whatever answers, which is how
	// this used to be done.
	authority, err := onepassword.Read(hypervisorapi.AuthorityRef(ctx.Site))
	if err != nil {
		return fmt.Errorf(`the vault does not hold the authority this site's hypervisor answers under (%s).

The Hypervisor phase reads it off the host and stores it. Run that first:

    task configure-hypervisor SITE=%s

Nothing has been changed. (%w)`, hypervisorapi.AuthorityRef(ctx.Site), ctx.Site, err)
	}
	site := cfg.Sites[ctx.Site]
	site.Hypervisor.Authority = authority
	cfg.Sites[ctx.Site] = site

	if err := reclaimOrphanedDiskImage(ctx, cfg, net); err != nil {
		return err
	}

	// Before the first targeted apply, and this is the only place it can go.
	//
	// OpenTofu refuses to build a targeted plan while a `moved` block is
	// pending, so one rename anywhere in the configuration stops the converge
	// at the very next line and everything after it - see run/moved.go. It
	// belongs here rather than in TakeOver because TakeOver is shared with
	// `contractor plan`, which must change nothing, and settling a move writes
	// state.
	//
	// Gated on TakenOverOK so it runs on a converge and not on an ignition,
	// which starts from an empty state where there is nothing to rename.
	//
	// And the hardware is held against the site BEFORE it: settling writes
	// state, and a site its hypervisor cannot hold is refused having changed
	// nothing. Asked after, the refusal was true and the converge's own
	// verdict said otherwise - "it had already written to the estate's
	// state" - because the settling had moved the state's serial. So no
	// revert was offered for a merge that could never be built.
	if err := handOverHardware(ctx); err != nil {
		return err
	}
	// And whether this converge can be done from here at all, asked before
	// anything is written for the same reason.
	if ctx.TakenOverOK {
		if err := templatesCanBeBuiltFromHere(ctx, cfg, len(net.DMZIPs) > 0); err != nil {
			return err
		}
	}
	if ctx.TakenOverOK {
		if err := forgetReadsAndMeasureFromHere(ctx); err != nil {
			return err
		}
		if err := run.SettleMoves(ctx); err != nil {
			return err
		}
	}

	// The applies are declared in homelab/contractor/steps, which the plans
	// walk as well, so what a plan checks is what this does (#497).
	if err := applySteps(ctx, "compute", siteHas{workers: len(net.WorkerIPs) > 0, zones: len(net.DMZIPs) > 0}); err != nil {
		return err
	}
	run.Ok("VMs created")
	if err := handOverHardwareAsBuilt(ctx); err != nil {
		return err
	}

	// The provider returns as soon as Proxmox defines the VM. Talos still
	// has to boot. Poll its API port rather than guessing at a sleep.
	for _, node := range net.AllMachineIPs() {
		run.Info(fmt.Sprintf("waiting for the Talos API on %s:50000 ...", node))
		if !awaitTCP(tcp.Addr(node, 50000), 5*time.Minute, 10*time.Second) {
			return fmt.Errorf(`Talos on %s never came up within 5 minutes.

Open that VM's console in the Proxmox web UI. Talos prints its IP on the
maintenance-mode banner:

  - No IP shown    -> the SDN bridge is down or absent (see the Verify phase).
  - A different IP -> cloud-init did not apply your static address.
  - The correct IP -> the VM is fine and this is a routing problem.`, node)
		}
		// Not that it is in maintenance mode: a machine that is configured and
		// running answers here as well, and every converge said so of all of
		// them (#1116).
		run.Ok(node + " answers on the Talos API")
	}
	return nil
}

// reclaimOrphanedDiskImage deletes a Talos disk image left behind by a prior
// run's incomplete teardown, so the apply that follows can download it fresh.
//
// It used to import it instead, and that could never have worked. `tofu
// import` configures EVERY provider in the root, not just the one owning the
// resource being imported - and the kubernetes provider here is configured
// from talos_cluster_kubeconfig attributes that do not exist until the cluster
// is built. So an import during Compute fails with "Invalid provider
// configuration ... depends on values that cannot be determined until apply",
// pointing at versions.tf, before it ever reaches the resource in question.
//
// Confirmed by running both against the real estate: `tofu plan -target` of
// this same resource succeeds, because targeting configures only the providers
// the target needs, while `tofu import` of it does not.
//
// Deleting rather than adopting is a fair trade for this resource specifically
// and would not be for others. The image is derived data: re-downloading costs
// a couple of minutes, and compute.tf already accepts an adopt-then-replace
// cycle whenever the stored image came from a different talos_version. A
// bucket holding backups, by contrast, must be adopted rather than recreated,
// which is why buckets are the estate's: the lawyer adopts them on every build.
//
// The expected file name embeds talos_version, which lives only in
// variables.tf; matching by pattern instead avoids keeping a second copy of
// that value in step.
func reclaimOrphanedDiskImage(ctx *run.Context, cfg *config.Config, net *config.SiteNetwork) error {
	site := cfg.Sites[ctx.Site]
	hv := net.Hypervisors[0]
	// By the node's key, which is what the resource is keyed by. Asked by
	// anything else, this finds no image in state on every run, and deletes
	// the one the state is tracking as though a failed run had left it.
	address := fmt.Sprintf(steps.DiskImage+"[%q]", hv.Key)

	// Already tracked: this is an ordinary re-run and the image is ours.
	if run.InState(ctx, address) {
		return nil
	}

	volID, err := storedImage(site.Hypervisor, hv, clusterImage)
	if err != nil {
		return fmt.Errorf("checking whether a disk image already exists outside Terraform: %w", err)
	}
	if volID == "" {
		return nil
	}

	run.Info(volID + " exists outside Terraform - a prior run left it behind")
	run.Info("deleting it so this run can download a known-good copy")
	if err := removeImage(site.Hypervisor, hv, volID); err != nil {
		return fmt.Errorf(`could not delete the orphaned disk image %s: %w

Delete it by hand and re-run:

    ssh root@%s "pvesm free %s"`, volID, err, hv.IP, volID)
	}
	run.Ok("orphaned disk image removed")
	return nil
}

// deleteDatastoreFile removes one volume from a Proxmox datastore. The API
// answers with a task id and does the work asynchronously, so this polls until
// the file is actually gone rather than trusting the acknowledgement - a
// download started while the delete is still running fails exactly the way the
// orphan did.
func deleteDatastoreFile(hv config.Hypervisor, node config.Node, volID string) error {
	client, err := hypervisorapi.Client(hv.Authority, node.Hostname, 30*time.Second)
	if err != nil {
		return err
	}

	url := datastoreFileURL(node, volID)
	req, err := http.NewRequest(http.MethodDelete, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", hv.TokenID, hv.TokenSecret))

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		present, err := datastoreHasVolume(hv, node, volID)
		if err == nil && !present {
			return nil
		}
		time.Sleep(3 * time.Second)
	}
	return fmt.Errorf("the delete was accepted but %s is still in the datastore two minutes later", volID)
}

// datastoreContentURL lists what is in a node's image datastore.
func datastoreContentURL(node config.Node) string {
	return fmt.Sprintf("https://%s:8006/api2/json/nodes/%s/storage/%s/content", node.IP, node.Hostname, node.Datastores.Images)
}

// datastoreFileURL addresses one volume in that datastore.
//
// PathEscape, not QueryEscape and not raw. A Proxmox volume id looks like
// "<images>:iso/talos-v1.13.9.iso" - it carries both a colon
// and a slash, and it occupies a single path segment. Left raw, that slash
// would split the segment and address a URL that does not exist; QueryEscape
// would turn the spaces-as-plus rule loose on a path, which is a different
// encoding entirely.
func datastoreFileURL(node config.Node, volID string) string {
	return datastoreContentURL(node) + "/" + urlpkg.PathEscape(volID)
}

// The two images compute.tf stores, by the start of their file names.
//
// They differ at the FRONT rather than by a qualifier on the end, and that is
// what makes deciding which image a stored volume is a matter of reading its
// first characters. A suffix test cannot do it safely: every one of these ends
// in ".iso", so a check for the cluster image would match the untrusted one
// too - and adopting the wrong one would put the overlay-carrying image under
// the machine whose whole purpose is not to have it.
//
// The version segment is the one part not spelled out, and deliberately: an
// orphan left by an older run carries an older version, and finding it is the
// entire job. Go does not hold that pin - it lives in management/cluster/
// variables.tf - so the prefix is as explicit as this side can be.
const (
	clusterImage = "talos-"
	dmzImage     = "dmz-"
)

// imagePrefix is how every volume id of one image starts on a node: its
// image datastore, the iso content type, and the image's name.
func imagePrefix(node config.Node, image string) string {
	return node.Datastores.Images + ":iso/" + image
}

// listDatastoreVolumes lists a node's image datastore directly via the
// Proxmox API - not through Terraform, which cannot answer "does this exist"
// without already having it in state.
func listDatastoreVolumes(hv config.Hypervisor, node config.Node) ([]string, error) {
	// Verified against the hypervisor's own authority. This used to skip
	// verification, as the provider still does, and sent the API token to
	// whatever answered at the address.
	client, err := hypervisorapi.Client(hv.Authority, node.Hostname, 15*time.Second)
	if err != nil {
		return nil, err
	}

	url := datastoreContentURL(node)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", hv.TokenID, hv.TokenSecret))

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("querying the %s datastore: %w", node.Datastores.Images, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("querying the %s datastore: HTTP %d: %s", node.Datastores.Images, resp.StatusCode, body)
	}

	var parsed struct {
		Data []struct {
			VolID string `json:"volid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parsing the datastore content response: %w", err)
	}

	vols := make([]string, 0, len(parsed.Data))
	for _, item := range parsed.Data {
		vols = append(vols, item.VolID)
	}
	return vols, nil
}

// findStoredImage returns the volid of the stored image, or "" if none is
// there.
//
// One prefix per call rather than "any Talos image": the two images live in the
// same datastore, and a search that could return either would let a run adopt
// or delete the wrong one.
func findStoredImage(hv config.Hypervisor, node config.Node, image string) (string, error) {
	vols, err := listDatastoreVolumes(hv, node)
	prefix := imagePrefix(node, image)
	if err != nil {
		return "", err
	}
	for _, vol := range vols {
		if strings.HasPrefix(vol, prefix) {
			return vol, nil
		}
	}
	return "", nil
}

// datastoreHasVolume reports whether exactly this volume is still stored.
//
// Named by volid rather than by prefix on purpose. The delete below polls until
// the file it removed is gone, and asking "is any image still there" would be a
// different question with a worse answer: with two images in one datastore it
// stays true after a successful delete, so the poll would run to its deadline
// and report a failure that did not happen.
func datastoreHasVolume(hv config.Hypervisor, node config.Node, volID string) (bool, error) {
	vols, err := listDatastoreVolumes(hv, node)
	if err != nil {
		return false, err
	}
	for _, vol := range vols {
		if vol == volID {
			return true, nil
		}
	}
	return false, nil
}

// sshKeyUsable refuses a private key the Proxmox provider would silently
// ignore.
//
// The provider does not say it cannot parse the key it was given. It falls
// back to the methods it has left and reports "attempted methods [none
// password], no supported methods remain" part way through the template
// apply, after the disk image is downloaded - which reads as a host refusing
// a key rather than a key nobody offered. That is how the first build after
// the scope split failed: the key had been pasted into a vault field that
// kept it on one line. A PEM or OpenSSH key without its line breaks cannot be
// parsed, so the check is the shape, not the key.
func sshKeyUsable(key, ref string) error {
	lines := strings.Split(strings.TrimSpace(key), "\n")
	if len(lines) >= 3 && strings.HasPrefix(lines[0], "-----BEGIN ") && strings.HasPrefix(lines[len(lines)-1], "-----END ") {
		return nil
	}
	return fmt.Errorf(`the SSH private key at %s is not a key the Proxmox provider can read (%d line(s)).

A private key has a BEGIN line, its body, and an END line. One pasted into a
vault field often arrives on one line, and the provider then offers no key at
all and fails part way through Compute blaming the host. Do not re-paste it:
delete the ssh_username and ssh_private_key fields from the hypervisor item,
and the Hypervisor phase generates a new key, authorizes it on the host and
stores it, reading it back to check`, ref, len(lines))
}
