package phases

import (
	"fmt"
	"os"
	"strings"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
	"homelab/details/onepassword"
	"homelab/details/vaults"
)

// Render pulls secrets out of 1Password into gitignored files.
func Render(ctx *run.Context) error {
	run.WritePhase("Render", "Pull secrets from 1Password into gitignored files.")

	if err := EnsureVaultSession(ctx.Site); err != nil {
		return err
	}

	// Before the inject, not after: the template resolves the site's
	// database password and the estate's backup recipient, so anything this
	// generates has to be in the vault by the time op reads it.
	if err := ensureGeneratedSecrets(ctx); err != nil {
		return err
	}

	run.Info("rendering config/management.rendered.json")
	if err := onepassword.Inject(ctx.ConfigTpl, ctx.ConfigRendered); err != nil {
		return err
	}

	// The inventory is generated, not templated: op inject substitutes into
	// a fixed file and cannot loop over sites[].hypervisor.nodes. Generating
	// it is what makes appending a node genuinely sufficient.
	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		// Say which field, if a value is why: the error is otherwise an offset
		// into a file this run is about to wipe.
		if why := whichValuesBreakTheConfig(ctx.ConfigTpl, onepassword.Probe); why != "" {
			return fmt.Errorf("%w\n\n%s", err, why)
		}
		return err
	}
	net, err := config.ResolveSiteNetwork(cfg, ctx.Site)
	if err != nil {
		return err
	}

	// Checked here rather than at the Cluster phase that consumes it. The
	// runner credential is fleet-level, so it is wrong for every site the
	// moment it is wrong at all, and the failures it causes are all remote
	// from their cause - a 401 naming no field, a base64decode inside a
	// plan, a secret full of the wrong bytes. Render is the first moment the
	// value exists, which makes it the cheapest moment to refuse it.
	if err := config.ValidateRunner(cfg); err != nil {
		return err
	}

	// The site KEY, never net.Name. The name comes from the vault and this
	// line lands in a world-readable Actions log; the key is in git already.
	run.Info(fmt.Sprintf("generating inventory for %s (%d hypervisor(s))", ctx.Site, len(net.Hypervisors)))
	var inv strings.Builder
	inv.WriteString("---\nall:\n  children:\n    hypervisors:\n      hosts:\n")
	for _, h := range net.Hypervisors {
		fmt.Fprintf(&inv, "        %q:\n", h.Hostname)
		fmt.Fprintf(&inv, "          ansible_host: %q\n", h.IP)
		// The datastore this node keeps machines' disks in: the storage
		// for the driver's volumes is made beside it, on the same pool.
		fmt.Fprintf(&inv, "          machine_disks: %q\n", h.Datastores.Disks)
		// The storage this node keeps images in, beneath which the playbook
		// makes the site's own (#741).
		fmt.Fprintf(&inv, "          machine_images: %q\n", h.Datastores.Images)
		inv.WriteString("          ansible_user: root\n")
	}
	if err := os.WriteFile(ctx.InventoryOut, []byte(inv.String()), 0o644); err != nil {
		return err
	}

	// Not a secret, but it lives beside the rendered files and is wiped
	// with them, so the playbook only ever sees one site's values.
	run.Info("writing per-site network values for Ansible")
	siteVars := siteVariables(ctx.Site, net)
	if err := os.WriteFile(ctx.SiteVars, []byte(siteVars), 0o644); err != nil {
		return err
	}

	if err := config.AssertRenderedConfigComplete(ctx.ConfigTpl, ctx.ConfigRendered); err != nil {
		return err
	}
	run.Ok("secrets rendered")

	// And the credential its roots fetch the platform's release with. Here
	// because Render is the first phase of every verb that runs tofu against
	// an estate, so no root is ever initialised before it can fetch.
	return fetchCredential(ctx)
}

// siteVariables is what the hypervisor's playbook is told of one site.
func siteVariables(site string, net *config.SiteNetwork) string {
	// The untrusted zones, as a list Ansible loops over.
	//
	// A list rather than a count and a set of scalars, because looping over it
	// IS the off switch: an empty list creates nothing, with no `when:` for
	// somebody adding a task to forget. The values are derived from the site's
	// octet and the zone's name rather than chosen, so a zone comes back at the
	// same addresses if it ever returns.
	var zones strings.Builder
	for _, z := range net.DMZZones {
		fmt.Fprintf(&zones, "  - name: %q\n    vnet: %q\n    vni: %d\n    subnet: %q\n    gateway: %q\n",
			z.Name, z.VNet, z.VNI, z.CIDR, z.Gateway)
	}
	zoneBlock := "dmz_zones: []\n"
	if zones.Len() > 0 {
		zoneBlock = "dmz_zones:\n" + zones.String()
	}

	return fmt.Sprintf(`---
sdn_subnet: %q
sdn_gateway: %q
advertise_routes: %q
sdn_asn: %d
sdn_vrf_vni: %d
sdn_vnet_vni: %d
sdn_vnet: %q
control_plane_pool: %q
worker_pool: %q
untrusted_pool: %q
template_pool: %q
volume_storage: %q
image_storage: %q
`, net.NodeCIDR, net.Gateway, net.SiteCIDR, net.ASN, net.VRFVNI, net.VNetVNI, net.VNet,
		net.ControlPlanePool(), net.WorkerPool(), net.UntrustedPool(), net.TemplatePool(), config.VolumeStorage(site), config.ImageStorage(site)) + zoneBlock
}

// EnsureVaultSession makes sure `op` is present and signed in, and that the
// token reaches this site's vaults and nothing else (vaults.CheckSite): its
// own, what the estate grants it, and what the estate shares with every site.
// A token that can see the estate's vault or a sibling's is refused before a
// single secret is read, because a site holding it could harm what it cannot
// see today.
//
// Signing in here rather than failing and making the operator do it: an
// unsigned CLI otherwise surfaces as `op inject` emitting a half-rendered
// file, which is a far worse failure than a prompt. Shared with
// EnsureStateEncryption, which needs a session before the first phase runs and
// therefore before Render has had a chance to establish one.
func EnsureVaultSession(site string) error {
	if !onepassword.Available() {
		return onepassword.ErrNoCLI
	}
	if !onepassword.SignedIn() {
		// A token that is set and still not signed in is a token 1Password
		// refused - revoked, deleted, or belonging to an account that no
		// longer exists. Signing in interactively cannot help that, and in
		// CI there is nobody to do it: the answer is to replace the token.
		if tokenSet() {
			return refusedToken()
		}
		run.Info("not signed in to 1Password - starting sign-in")
		_ = onepassword.SignIn()
		if !onepassword.SignedIn() {
			return fmt.Errorf(`still not signed in to 1Password after attempting sign-in.

If the desktop app is installed, enable Settings > Developer > Integrate with
1Password CLI, unlock the app, and re-run. Otherwise sign in manually:

    op signin`)
		}
	}
	if email, err := onepassword.WhoamiEmail(); err == nil && email != "" {
		run.Ok("signed in to 1Password as " + email)
	}
	names, err := onepassword.Vaults()
	if err != nil {
		return err
	}
	if err := vaults.CheckSite(site, names); err != nil {
		return err
	}
	run.Ok("the token reaches this site's vaults and nothing else")
	return nil
}

// tokenSet reports whether a service account token was handed to this run.
func tokenSet() bool { return os.Getenv(onepassword.TokenVariable) != "" }

// refusedToken says what a refused service account token means and where it
// is replaced, rather than suggesting a sign-in that cannot help (#557).
func refusedToken() error {
	return fmt.Errorf(`1Password refused the service account token in OP_SERVICE_ACCOUNT_TOKEN.

It is set, so this is not a missing sign-in: the token was revoked, deleted,
or belongs to a service account that no longer exists. Replace it where it is
kept - on a workstation, the file you source it from; in CI, the
OP_SERVICE_ACCOUNT_TOKEN secret of the environment this job names`)
}
