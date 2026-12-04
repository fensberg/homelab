# Epoch 01 — Ignition

- **Tier / path:** `management/`
- **Branch:** `epoch/01-ignition`
- **PR:** #9 and successors (pre-dates this log; recorded retroactively)
- **Status:** Signed off, 2026-09-03

## Goal

Bring a management Kubernetes cluster into existence from bare metal, from a
Windows workstation, with one command. At the end, a three-node Talos control
plane runs on Proxmox with Flux bootstrapped against this repo — enough of a
platform that later epochs can deploy through CI instead of locally.

## Scope

In scope:

- Ansible baseline for the Proxmox host: repos, SDN, Tailscale, RBAC.
- OpenTofu: Talos ISO from the Image Factory, three control-plane VMs,
  machine config, bootstrap, kubeconfig, Flux.
- Codified Tailscale tailnet policy and route auto-approval.
- Cloudflare R2 bucket and encrypted off-site state backup.
- A single phased PowerShell entrypoint that orchestrates all of it.

Explicitly out of scope:

- Reusable modules — epoch 02. Staging/production overlays — epoch 03.

## Decisions

### Ignition runs locally, never in CI

**Chose:** one PowerShell entrypoint on the workstation.
**Because:** this epoch builds the cluster that the self-hosted runner and
Flux will later live on. Bootstrapping it from CI would be circular.

### The button is phased, and phases are individually runnable

**Chose:** nine named phases, with `-Phase` to run one and `-From` to resume.
**Rejected:** a single `tofu apply -auto-approve`, which is what the original
`deploy-local.sh` did.
**Because:** a monolithic apply reports every failure identically — as
"still creating…" — with no signal about whether the problem is Proxmox,
the network, or Talos. Phases turn a twenty-minute silent hang into a
targeted error in seconds.

### The Verify phase gates OpenTofu on network reachability

**Chose:** ping the SDN gateway and probe the Proxmox API before any apply.
**Because:** the historical failure mode of this project was Talos sitting in
maintenance mode, unreachable, while the console showed no useful error. The
cause is always one of two network problems, and both are cheap to test for.

### Failure destroys before it sterilizes

**Chose:** on error, run `tofu destroy` first, then wipe local state.
**Because:** the workspace is sterilized on every exit by design. Deleting
state without destroying first leaves VMs running that nothing tracks. The
ordering makes an aggressive cleanup policy safe. `-KeepOnFailure` opts out.

### Ansible runs inside WSL2

**Chose:** the PowerShell entrypoint shells into WSL for the playbook phase.
**Because:** Ansible has no supported Windows control node. WSL is set up by
`Install-Dependencies.ps1` with mirrored networking, so it inherits the
Windows host's Tailscale routes rather than sitting behind its own NAT.

**Superseded by "The entrypoint moves from PowerShell to Go" below**, once
`workstation/` made a Linux dev machine the norm. Left here rather than
deleted - it documents a real problem this project actually had, and the
WSL-specific gotchas later in this record explain failures anyone using an
old clone or old habits could still hit.

### The entrypoint moves from PowerShell to Go

**Chose:** port `Start-Homelab.ps1` and `Install-Dependencies.ps1` to a Go
program (`scripts/contractor`) plus a plain bash bootstrap
(`scripts/install-dependencies.sh`), run from the Linux devbox
`workstation/` provisions rather than from Windows.
**Rejected:** Python, which needed no new toolchain (the devbox already runs
it for Ansible) and would have been less code to write.
**Because:** the project's purpose is learning production-grade patterns,
not shipping the least-effort implementation. Every other tool this root
depends on - OpenTofu, Talos, Flux, kubectl - is a Go binary, and so is the
rest of the ecosystem this project's choices already model themselves on
(Helm, Argo CD, cluster-api, Vault). That is the same reasoning that picked
CloudNativePG over a plain StatefulSet: the operator pattern, not the
shortest path, is the transferable skill. Go was the closer match to what
this project is actually for.

Moving off Windows also deleted a whole layer rather than porting it: the
WSL2 hop, its path translation, and the `ANSIBLE_CONFIG` workaround for a
world-writable `/mnt/c` all existed solely because Ansible has no supported
Windows control node. Ansible now runs natively, and `ansible.cfg` is picked
up by the same ambient discovery `check-hypervisor` already relied on.

The bootstrap script stayed bash on purpose: `scripts/contractor` needs Go to
run, so whatever installs Go cannot itself depend on Go already being
present.

While reading the original script to port it, two live bugs surfaced and
were fixed in the same pass, independent of the language: `.gitignore`
excluded a file named `tailscale.auto.yml`, but the Overlay phase has always
written the Tailscale auth key to `overlay-network.auto.yml` - that file was
never actually gitignored. And `config/management.tpl.json`'s
`overlay_network.domain` field was missing the `{{ }}` template braces
`op inject` requires, so it would never have been substituted on a real
render.

### `task start` builds ignite but does not run it

**Chose:** `task start` runs `go build` and then prints the command to run
`./toolshed/contractor` directly. Every other ignite-invoking task
(`render-secrets`, `verify`, `configure-hypervisor`, `backup-state`,
`clean-secrets`) still execs the binary through `task` as normal.
**Rejected:** the original design, where `task start` ran ignite directly,
same as every other phase task.
**Because:** discovered the hard way, on the second real hardware run.
Ignite's whole safety model - destroy before sterilize, on any failure -
depends on catching Ctrl-C and running that cleanup. It had never been
signal-aware at all (fixed in the same pass: `main.go` now races phase
execution against `os/signal.Notify(syscall.SIGINT, syscall.SIGTERM)` and
treats an interrupt exactly like a returned error). But adding that turned
out not to be enough on its own: `task` itself intercepts SIGINT for its own
purposes and does not proxy it to the subprocess it's supervising - a
confirmed, currently-open upstream limitation
(`github.com/go-task/task/issues/1408`). Verified directly: a signal-aware
binary invoked straight from a shell catches Ctrl-C and runs its cleanup
every time; the identical binary invoked through `task` does not - the
child dies before its handler ever runs. No amount of code in `ignite` can
fix a signal that `task` never delivers.

The blast radius of skipping this: a Ctrl-C during a `task start` run left
three real VMs orphaned - Terraform's state believed their Talos machine
config had applied successfully; the live nodes had no network config at
all and never joined etcd. State and reality had diverged in a way that
was not safe to reconcile forward, only to destroy and rebuild.

Every other ignite-invoking task stays wrapped in `task` because none of
them can reach the Compute phase on their own, so the same failure mode
just leaves stale secrets on disk - recoverable with `task clean-secrets`,
never an orphaned VM. Only the one command that can create real
infrastructure needed to change.

### EmergencyDestroy waits for the interrupted step to actually exit first

**Chose:** on interrupt, block on the phase goroutine's result a second time
before calling `EmergencyDestroy` - not just react to the signal and proceed
immediately. `EmergencyDestroy` itself now reports whether the destroy
actually succeeded, and `main` only runs Sterilize when it did.
**Rejected:** the first version of the interrupt fix (above), which reacted
to the signal and called `EmergencyDestroy` right away.
**Because:** proven wrong on the very next real interrupt. `tofu` runs its
own graceful shutdown after SIGINT ("Gracefully shutting down... Stopping
operation...") that takes real time to release its state lock. Racing
straight to a fresh `tofu destroy` hit "Error acquiring the state lock"
every time, because the original interrupted apply still held it. Worse,
the old code ran Sterilize regardless of whether destroy succeeded - so a
failed destroy was immediately followed by deleting the only state that
could have retried it. That combination orphaned three real VMs with no
state left to destroy them through; recovering meant destroying them by
hand directly against the Proxmox API, bypassing Terraform entirely.
Waiting for the original subprocess to genuinely exit before attempting
anything, and refusing to sterilize after a destroy that failed, closes
both halves of that failure at once.

### The persisted Talos machine config had no network section

**Chose:** three separate multi-document config patches - `LinkConfig` for
the static address and default route, `ResolverConfig` for nameservers, and
`HostnameConfig` (`auto: "off"` plus `hostname`) for the hostname - none of
them touching the legacy `machine.network` block at all.
**Rejected, in order:**

1. Leaving networking entirely to Proxmox cloud-init, which is what every
   prior version of this config did.
2. Setting `hostname` inside a monolithic `machine.network` block. Talos
   1.12+ generates its own `HostnameConfig` document by default
   (`auto: stable`), and a `machine.network.hostname` field collides with it
   outright: "static hostname is already set in v1alpha1 config."
3. Setting the address/routes/nameservers the same monolithic way, believing
   they were fine because they produced no error anywhere in the pipeline -
   generation or apply. They were not fine: `NetworkConfig`, the struct
   backing all of `machine.network.*`, is fully deprecated
   (`pkg/machinery/config/types/v1alpha1/v1alpha1_types.go`, this pinned
   tag: "all fields in NetworkConfig are deprecated, use corresponding
   multi-doc config types instead"). It accepted the config and silently
   didn't apply the address. A node that never gets a real address is
   indistinguishable, from the outside, from one that's just slow to
   reboot - the second real hardware attempt burned a full cycle on exactly
   that ambiguity.

**Because:** cloud-init's `ip_config`/`dns` (in `compute.tf`) only feeds
Talos's ephemeral nocloud network bring-up before any real machine config
exists - it has no bearing on what Talos actually persists. A node would
boot with a correct address from cloud-init, then lose it permanently the
moment the real machine config applied, because nothing it understood as
current API described a replacement. This subnet's DHCP pool is pinned to
`.50-.99` (see the SDN gotcha below), which does not cover the `.100+`
control-plane range, so the failure mode was never "gets a different
address" - it was silent, permanent, total loss of connectivity.

Getting `HostnameConfig` right took two attempts on its own: patches merge
field-by-field into the generator's own document rather than replacing it,
so adding `hostname` alone left the generator's `auto: stable` sitting right
next to it - rejected as "'auto' and 'hostname' cannot be set at the same
time." `auto = false` (tried next) isn't a valid enum member - `Validate()`
in `pkg/machinery/config/types/network/hostname.go` only accepts `"stable"`
and `"off"`, and the "conflict" only actually fires when `auto` is anything
other than exactly `"off"` - the two aren't mutually exclusive the way the
prose docs imply.

**The process failure worth recording alongside the technical one:** every
wrong guess above except the last was made by triangulating web search
summaries and third-party blog posts - some of which directly contradicted
each other - against a live Talos node, at the cost of a full VM
provisioning cycle each time. The actual answer, both times, was sitting in
`github.com/siderolabs/talos` at the exact pinned tag, one `gh api` /
GitHub code search away, and unambiguous the moment it was read. `talosctl`
(already on the workstation) generates and validates real multi-document
configs completely offline via `talosctl gen config` /
`talosctl validate` - every patch in this decision was proven against that,
against source, before it ever touched hardware again.

### The Tailscale login retries itself

**Chose:** wrap the `tailscale up` task in Ansible's own `until`/`retries: 2`/
`delay: 15`, so a control-plane blip is absorbed inside the same playbook run.
**Rejected:** the original design, which bounded the login with `--timeout`
and then treated a failure as the operator's problem to notice and fix by
re-running the whole start button.
**Because:** discovered on the first real run against hardware - the
coordination server hiccuped, `--force-reauth` fired mid-login, and the fix
really was just "run it again," but making a human be the retry loop is not
what "safe to re-run" was supposed to mean in practice. The retry is safe
specifically because of the recoverable-logout property already documented
above: a logged-out host takes the plain login path next attempt, so retrying
in place is never worse than the failure it is recovering from. Bounded at 3
attempts total rather than retried forever, so a genuinely unreachable
coordination server still fails loudly with the existing diagnostics instead
of hanging the playbook indefinitely.

### Route approval is codified, but the policy is not managed per site

**Chose:** the tailnet policy (`tagOwners`, `autoApprovers`) is set up once per
tailnet, out of band, and documented in `docs/tailnet-setup.md`. Each
deployment only mints a tagged auth key with `tailscale_tailnet_key`.
**Rejected:** managing the policy with `tailscale_acl` from this root, which is
what the first implementation did.
**Because:** `tailscale_acl` replaces the policy file wholesale, so every site
deployment would clobber the policy every other site depends on. The policy is
a property of the tailnet, not of any one deployment. Route approval is still
codified - it just lives at the layer that owns it.

**Chose:** an OAuth client rather than a stored auth key.
**Because:** auth keys expire after 90 days at most, so a pre-baked one turns
into an expired-credential failure at a client site. An OAuth client does not
expire and mints a fresh key on every run.

### State is encrypted with an age _recipient_, not a passphrase

**Chose:** encrypt the R2 backup to an age public key; keep the private
identity in 1Password, offline.
**Because:** the automation only ever needs to encrypt. Giving it a
passphrase would let anything that can run the backup also read every
backup. With a recipient key, a compromised workstation can write backups
but cannot decrypt them.

### Talos pinned to an exact version _and_ schematic ID

**Because:** the Factory schematic encodes the system extensions. The boot
ISO and the `installer` image must agree, or the node reboots into a
different image than it booted.

### Config is named by function, not by vendor

**Chose:** `source_control`, `overlay_network`, `object_storage`, `state` as
config keys and 1Password paths, with no `provider` field.
**Rejected:** `git`/`github_pat_reference`, `tailscale`/`tailnet`, `r2`.
**Chose:** a sibling `provider` field on each vendor-locked concern, asserted
at plan time in `registry.tf`.
**Rejected, then reinstated:** it was first dropped as documentation that
nothing reads and that drifts out of sync. That was wrong. As an _assertion_
it earns its place: the code in this root speaks to exactly one vendor per
concern, and without the check, pointing the vault at S3 credentials while the
code still calls Cloudflare produces an opaque authentication failure instead
of "this config declares `cloudflare`". A declaration the code verifies cannot
drift, because drifting fails the plan.

It is added only where the code is genuinely vendor-locked - hypervisor,
overlay network, object storage. `source_control` has none, because
`flux_bootstrap_git` speaks plain git over HTTPS and works against GitHub,
GitLab or Gitea alike; asserting a vendor the code does not depend on would be
noise rather than a guard.
**Because:** swapping a vendor should change a value, not a schema. The limit
is honest: Terraform resource names are irreducibly vendor-specific, so this
keeps the blast radius of a swap to one `.tf` file rather than eliminating it.

### The overlay network is remote access, not cluster plumbing

**Chose:** the overlay network is optional. `-SkipOverlay` drops the Overlay
phase and tells the playbook to leave Tailscale alone; the SDN, its gateway
and its SNAT are configured either way.
**Rejected:** the original arrangement, where the playbook always configured
Tailscale and the Verify phase always reached the SDN across it.

**Because:** the two are unrelated and welding them together made a remote
access problem block cluster provisioning outright. The SDN is entirely local
to the hypervisor - the cluster does not care whether anyone can reach it from
elsewhere. The overlay exists so an operator who is _not_ on that LAN can.
Tying them meant a wedged tailnet stopped VMs being created, which is
backwards.

On the hypervisor's own LAN the overlay buys nothing for provisioning: one
static route on the workstation, pointing at the hypervisor, reaches the SDN
directly and depends on nothing but the LAN.

    route -p add 10.10.0.0 mask 255.255.0.0 <hypervisor LAN address>

**Only on the same subnet.** A static route's next hop must be on-link. Name a
gateway that is not, and Linux creates an implicit on-link entry for it - so
the workstation starts ARPing for an address nobody answers and loses the
routed path it already had to that host. It breaks reachability rather than
adding it. From another subnet, use the overlay network, or add the route on
the router that joins them.

This is also the shape client work wants. Provision on site over the LAN; the
overlay is how you get back in afterwards. If it is down you have lost remote
access, not the ability to build anything.

### The SDN zone is EVPN from the start, not simple

**Chose:** an EVPN zone with a BGP controller, from the first deployment,
with peers and exit nodes derived from the inventory.
**Rejected:** a `simple` zone, which is what the first implementation used and
what shipped for several iterations.
**Because:** a simple zone is node-local. Every hypervisor gets its own
isolated bridge carrying the same subnet, so VMs on different nodes cannot
reach each other. It works for exactly one box and breaks silently when a
second joins - the Proxmox cluster forms and then fails to talk to itself.

That was known and written down as a gotcha rather than fixed, which was the
wrong call. Recording a landmine is not the same as not laying one, and the
migration only ever gets more expensive: a zone's type cannot be changed in
place, so converting after VMs exist means deleting the vnet and zone,
detaching every VM attached to them. Doing it while the fleet is empty costs
nothing.

`vxlan` was rejected as the replacement because it provides L2 across nodes
but no gateway and no SNAT, both of which this design depends on. EVPN is the
like-for-like substitute.

The identifiers - ASN, VRF VNI and vnet VNI - are derived from the site's
octet, so two sites cannot collide on BGP or VXLAN any more than they can on
addressing. EVPN also needs FRR, which a simple zone does not, so the playbook
installs and starts it.

**The cost:** an EVPN zone does not support Proxmox's built-in dnsmasq DHCP -
the API rejects the property outright. Nothing here needed it. Talos nodes take
static addresses from cloud-init and pods get theirs from the CNI, so the
subnet exists for its gateway and SNAT. The dnsmasq package and the DHCP pool
were removed along with it rather than left as decoration.

### CloudNativePG for the state database

**Chose:** CloudNativePG, deployed by Flux, backing up to object storage via
`barmanObjectStore`.
**Rejected:** a plain StatefulSet or a Bitnami chart, which would have been
less work.
**Because:** the operator pattern is the transferable skill — CRDs and
reconciliation loops are how organizations actually run stateful workloads on
Kubernetes. CloudNativePG is CNCF-governed and has the broadest adoption of
the Postgres operators, so the knowledge carries outside this homelab. It also
brings replication, failover, and point-in-time recovery without hand-rolling
any of them.

### Longhorn for cluster storage

**Chose:** Longhorn, deployed by Flux like every other controller, backing
CloudNativePG's PersistentVolumeClaims. Talos's disk image gained two system
extensions for it (`siderolabs/iscsi-tools`, `siderolabs/util-linux-tools`,
both Longhorn's own documented Talos prerequisites), each control-plane node
gained a second disk, and a `UserVolumeConfig` mounts it at
`/var/mnt/longhorn`, matching Longhorn's documented Talos data path.
**Rejected:** Rook/Ceph, the more traditionally "enterprise" answer for
distributed on-prem Kubernetes storage. **Rejected:** a hypervisor-level CSI
(a Proxmox CSI plugin backed by `local-zfs`), which is also a legitimate,
common production pattern.
**Because:** both are real, and the choice is about which one fits a fleet
that is one hypervisor today and heading toward several, run without a
dedicated storage team. Ceph is proven at large scale but wants a real
minimum node count and a non-trivial resource footprint before it is worth
running - overkill here. A hypervisor CSI ties every PersistentVolume to
`local-zfs` on whichever single Proxmox host provisioned it, which is no
better than what CNPG's PVC already had - it does not gain real redundancy
until Proxmox's own storage layer (Ceph or ZFS replication) is also built,
a separate and larger undertaking. Longhorn replicates across whichever
Kubernetes nodes it schedules to, entirely independent of which physical
hypervisor they live on - the property that actually matters the moment a
second hypervisor exists, which is the direction this fleet is already
headed. `defaultReplicaCount: 2` reflects the honest current state: two
replicas is what three control-plane nodes on one hypervisor supports
without every replica landing on the same underlying disk regardless; raise
it once a second hypervisor is real.

### Secrets are written by OpenTofu, not committed to git

**Chose:** OpenTofu creates the namespace and secrets; Flux reconciles
everything else. Non-secret-but-not-in-git values (bucket name, account
endpoint) reach the manifests through Flux `postBuild.substituteFrom`.
**Because:** Flux reconciles from git, so a password cannot live in a
manifest. SOPS and External Secrets are each their own epoch of work. Until
then OpenTofu already holds the 1Password-rendered values and ignition is a
local, human-run operation, so it is the natural place for this.

### The vendor is attested by the vault, not just declared in git

**Chose:** each vendor-locked concern carries two provider values - `provider`
declared in git, and `vault_provider` read from the 1Password item - plus a
shape check on the object-storage access key. `registry.tf` asserts the code's
requirement, the config's declaration and the vault's attestation all agree.
**Rejected:** the first version, which compared only the config's declaration
against what the code implements.
**Because:** those are both in git and both change in the same commit, so the
check could never fail in a way that mattered. It could not see the failure it
was written for: someone replacing a 1Password item's contents with another
vendor's credentials while every file in the repository stays untouched. The
plan would pass and the credentials would be thrown at the wrong API.

Putting the attestation in the vault makes the declaration travel with the
thing it describes. Swapping the item's contents without updating its provider
field is then the only way through - so a shape check covers that too: an
access key beginning `AKIA` or `ASIA` is an AWS credential, while R2 issues 32
hex characters, which is positive identification rather than a heuristic.

### The octet is declared, not computed

**Chose:** each site carries an explicit `octet`. It picks the site's network
(`10.<octet>.0.0/16`), names the site (`site10`), names its VMs
(`site10-cp-100`) and bands its VM IDs (10100-10199).
**Rejected:** deriving the octet from the array index, which the previous
attempt did.

Deriving it made collisions inexpressible, which sounds strictly better and is
not. It bought that guarantee by making array position load-bearing: reordering
`sites[]` silently repointed an estate at a different network, retiring a site
meant renumbering every site after it, and reading the config told you nothing
about the network without doing arithmetic first.

Declaring it costs one assertion - `registry.tf` checks uniqueness and range
across every site, not just the selected one - and buys a config you can read,
gaps you can leave, and an array you can safely reorder. For a structure meant
to be obvious at a glance, that is the better trade.

Names follow the octet rather than the array position for the same reason:
`site10-cp-100` lives at `10.10.10.100` as VM `10100`, which lines up when
reading Proxmox or
debugging a route, and stays stable however the array is ordered.

### Vendor and credentials live inside the site

**Chose:** `hypervisor`, `overlay_network`, `object_storage` and `state` all
sit inside each `sites[]` entry, each carrying its own asserted `provider`.
Only `organization` and `source_control` stay fleet-wide.
**Because:** the test is whether the thing describes one estate or the whole
fleet. A hypervisor obviously belongs to a site. So does the overlay network,
once sites can join different tailnets depending on the engagement. So does
object storage, when a client's backups belong in a client's bucket. And so
does state: each site runs its own cluster with its own Postgres, so a shared
database password would mean compromising one site reaches every other.

One repository drives every cluster through Flux, so `source_control` is
genuinely fleet-wide and stays at the top.

**Note:** `sites[].name` is a vault reference. The human label for a site -
which may be a client's name - never reaches git, while the positional
identity (`site0`) that drives addressing stays visible and reviewable.

**Amended by "The object storage account plane is not the site plane" below**,
which applies this same test to two `object_storage` fields that fail it.

### The object storage account plane is not the site plane

**Chose:** split `object_storage` across both planes rather than leaving it
whole inside the site. `account_id` and `admin_token` move up to the fleet;
`bucket`, `access_key_id`, `secret_access_key` and the vendor attestation stay
in the site.

The attestation staying put is narrower than this decision first said, and the
implementation is what corrected it: `provider`/`vault_provider` attests the
credentials it travels with, and those are exactly the fields that did not
move. Duplicating it onto a two-field account block would assert the same
vendor twice from within one commit, which is the failure mode "Declare the
vendor three times" already warns about - two declarations that always change
together prove nothing.
**Because:** the rule above is right and was applied too coarsely. The test is
whether a thing describes one estate or the whole fleet, and applying it field
by field rather than block by block splits `object_storage` in two:

| Field                                | Describes              | Plane |
| ------------------------------------ | ---------------------- | ----- |
| `account_id`                         | the Cloudflare account | fleet |
| `admin_token`                        | the Cloudflare account | fleet |
| `bucket`                             | one estate's backups   | site  |
| `access_key_id`, `secret_access_key` | access to that bucket  | site  |

**What made this visible** rather than theoretical: the admin token was
re-issued with `Account API Tokens Write` so that per-run R2 credentials can
be minted, and the Cloudflare console names its own scope plainly - "Entire
Fensberg / Lemberg account". A credential that says _entire account_ on its
face, filed under `sites.site0`, claims a blast radius it does not have.

That misfiling is not cosmetic. The whole reason the database password sits
inside the site is that compromising one site must not reach every other. An
account-scoped token stored on the site plane inverts exactly that: reading
`op://homelab/site0/object_storage/admin_token` yields the account, and with
it every other site's bucket - and now the ability to mint further tokens.
Filing it at the fleet level does not reduce its power, but it stops the
layout implying a containment that was never there, and it puts one item in
front of anyone deciding how far to trust it.

**Rejected:** narrowing the token instead of moving it. There is no
site-scoped or bucket-scoped form of `Account API Tokens Write` - it is
account-scoped by construction, because minting tokens is an account
operation. The choice is to hold that power or to give up generated
credentials, not to hold a smaller version of it. Given that the credential it
generates is the one that lands in OpenTofu state, and a leaked state file is
this estate's worst case, holding it is the better trade - see
[`state-and-secret-rotation.md`](../state-and-secret-rotation.md).

**Account-owned, not user-owned, and that is the right choice.** The token is
`cfat_`-prefixed; Cloudflare's user tokens are `cfut_`. An account-owned token
is a service principal in its own right, so the integration keeps working
after the person who created it loses access - which is what a token driving
unattended ignition runs has to do. The prefix is also deliberately scannable,
so a leak is detectable by credential scanners, which is why the shape check
below is worth having.

**Two weakenings accepted knowingly.** The token has no expiry and no IP
filter. IP filtering is not workable - ignition runs from a workstation and
later from a self-hosted runner, neither on a stable address - but the absence
of an expiry is a real gap rather than an unavoidable one, and it makes this
the highest-value credential in the estate. It belongs in the rotation
runbook, not in a comment.

**Consequence for the shape check.** `registry.tf` already positively
identifies a wrong-vendor object storage key by its `AKIA`/`ASIA` prefix. The
same trick now applies to the admin token: it must begin `cfat_`. That catches
two mistakes the vendor attestation cannot - a user-owned `cfut_` token pasted
in, which would silently reintroduce the durability problem account-owned
tokens exist to solve, and a legacy-format token with no prefix at all.

**Migration, in this order.** The template must not reference a vault path
that does not exist yet, so the vault moves first:

1. Move the item to `op://homelab/object_storage/{account_id,admin_token}` and
   leave the per-site `bucket`, `access_key_id`, `secret_access_key` alone.
2. Move the two fields in `config/management.tpl.json`, `config.go` and every
   fixture; `registry.tf` and `contract_test.go` are the pair that must agree.
3. `contractor check-inventory` confirms the new references resolve before any run
   commits to anything - which is the case this check was built for.

**Buckets stay per-site, and gain a human step.** One bucket per site is the
isolation boundary that survives all of this, and an Object-scoped R2
credential can only name a bucket that already exists - while OpenTofu is what
creates it. So the bucket-scoped credential is minted after its bucket, not
before, whether by hand or eventually by the automation this token unblocks.

### The connection string is derived, not stored

**Chose:** build `state_conn_str` in OpenTofu from the owner, database name,
NodePort and address already declared in `variables.tf`, plus the password
from 1Password.
**Rejected:** a `state-database/conn_str` item in the vault.
**Because:** storing it invents a chicken-and-egg problem - you cannot record
a connection string for a database that has not been created yet - and buys
nothing, since every component is known in advance. The password is the only
part that is genuinely secret, so it is the only part stored.

### Local state first, Postgres second, object storage third

**Chose:** apply on local state; migrate into cluster Postgres; back up an
encrypted copy off-site.
**Because:** the Postgres backend runs _on_ the cluster this code creates, so
it cannot exist at first apply. R2 covers the circular dependency that
creates — losing the cluster would otherwise lose the state describing it.

### The restore path was exercised, not assumed

**Drilled 2026-08-30, on the first ignition of `site0`.** The Backup phase
reports `[ok]` on rclone's exit code, and `pruneOldBackups` independently
re-lists the bucket to confirm the object arrived. Neither answers the question
the backup exists for, which is whether the bytes in the bucket can be turned
back into state by the people who would need them. That was checked directly:

    rclone copyto R2:<bucket>/management-cluster/latest.tfstate.age <drill>/latest.age
    op read op://homelab/state_backup/identity                    > <drill>/id.key
    age -d -i <drill>/id.key <drill>/latest.age                   > <drill>/state.json
    jq -r '.version, .serial, (.resources | length)' <drill>/state.json

Result: `4`, `1`, `19` - a schema version, a serial, and nineteen resources.
That is the whole chain in one pass: the object is in the bucket, the private
identity is in the vault at the path `-restore` expects, `age` accepts the
pair, and what falls out is state describing a real estate rather than bytes
that merely decoded.

**Three things make this worth repeating rather than recording once.** The
identity is deliberately absent from `config/management.tpl.json`, so
`-check-inventory` cannot see it and a clean 20-of-20 says nothing about it. The
Secrets phase only warns when the recipient exists without the identity, so a
run that has already lost the private half still ends in `Ignition complete`.
And the pair is stored by hand, once, for the whole estate, which means
nothing in this repository would notice the two halves drifting apart.

**Do not use `contractor restore` as the drill.** It pushes what it recovers
through the encrypted backend, and after the Migrate phase that backend is the
live cluster's Postgres. The drill above is read-only by construction: it never
runs `ignite` and it touches nothing the estate is using. Decrypt into a
`mktemp -d` under a home directory rather than `/tmp`, since the plaintext is
every secret in the estate for as long as it exists, and `shred -u` it
afterwards.

## Compute boots from a pre-installed disk image, not an installer ISO

**Status: resolved.** Every control-plane node was losing network
connectivity permanently, within seconds, the moment Talos actually
installed itself to disk - independent of which config was being applied,
independent of Talos version, independent of everything this epoch tried in
`talos.tf`.

**What's ruled out, each confirmed directly rather than assumed:**

- The `LinkConfig`/`ResolverConfig`/`HostnameConfig` patches this epoch
  settled on (see the decision above) - field-for-field identical to Talos's
  own official "Static Addressing" documentation, decoded correctly by
  `talosctl validate --strict` offline.
- Interface name (`eth0`) and disk name (`/dev/vda`) - both confirmed live
  against real hardware via `talosctl get links` / `talosctl get disks`, not
  assumed from convention.
- Reboot/install timing - the address is still missing even after a
  _verified complete_ disk-boot cycle (uptime reset to seconds, `TYPE:
controlplane` confirmed, meaning it genuinely booted from the installed
  disk, not the ISO).
- A `DHCPv4Config` workaround some users report needing alongside
  `LinkConfig` - tested directly, no effect.
- Talos version - reproduced identically, on a from-scratch VM with a single
  `apply-config` call, on both currently-supported minors: `v1.13.8` and
  `v1.13.9`.

**What's confirmed, by direct isolation:** applying the exact same
`LinkConfig` to a node where install _cannot_ succeed (an intentionally
invalid disk/image target) leaves the address stable indefinitely. Applying
it where install _does_ succeed destroys it within seconds, every time. The
install process itself is what's corrupting the network state - not
anything specific to how this project configures networking. Talos's own
`block.VolumeManagerController` fails repeatedly during this with `error
evaluating disk locator: no such attribute(s): system_disk`, an internal CEL
expression evaluation bug, not anything user-configurable.

**Why, structurally:** Talos 1.13.0 introduced a `LifecycleService` API for
installs, with an explicit disk argument and proper sequencing (pull
installer, install, drain, reboot). Per Sidero's own Omni changelog, Omni
`v1.9.0`/`v1.10.0` deliberately moved _away_ from letting a plain config
apply implicitly trigger install - which is exactly the mechanism this
project's `talos_machine_configuration_apply` resource (and every manual
`talosctl apply-config` test run here) depends on. Confirmed directly:
there is no way to invoke the modern path against an unmanaged,
maintenance-mode node through plain `talosctl` - `--insecure`, required to
reach maintenance mode at all, explicitly forces the deprecated fallback
(`talosctl upgrade --insecure` prints its own deprecation warning saying
so). That orchestration currently appears to live inside Omni, Sidero's
commercial control-plane product, not in the open CLI/Terraform surface
this epoch uses.

**Resolved:** `compute.tf` now builds VMs from a pre-installed disk image
(`nocloud-amd64.raw.xz`) instead of the installer ISO, the same pattern
`workstation/provision.yml` already uses for its Debian cloud image. Talos
is already installed the moment the VM boots, so there is no install-time
transition left to corrupt anything, and `talos.tf`'s `config_patches` carry
no `machine.install` section any more - there is nothing left for it to do.
Proven first as a throwaway VM outside Terraform entirely (`qm importdisk`

- a single `apply-config` with no install section): address stable, node
  fully reachable and authenticated, confirmed repeatedly over time - before
  touching real code.

Two things worth knowing about the Terraform side of this:

- Image Factory serves the disk image `xz`-compressed. The `bpg/proxmox`
  provider's own docs are explicit that a compressed image cannot use
  `import_from` - it needs `file_id` with `content_type = "iso"`, and
  Proxmox's zstd decompressor transparently handles the `xz` stream despite
  the mismatched name.
- `proxmox_virtual_environment_download_file` is deprecated in favor of
  `proxmox_download_file` as of this pinned provider version (`~> 0.111.0`)
  - already renamed here rather than knowingly building on something flagged
    for removal before v1.0.

### EmergencyDestroy migrates state back to local before destroying

**Chose:** when state currently lives in Postgres, `EmergencyDestroy`
reconstructs the connection string from the rendered config (not by reading
it back as a Terraform output - that requires the backend already reachable,
which cannot be assumed here) and runs `tofu init -migrate-state` back to
local before attempting the actual destroy.
**Rejected:** destroying directly against the pg backend, which is what this
function did until a real destroy hit exactly the failure this predicts:
Terraform destroys in dependency order, so the Kubernetes-hosted resources
(including the database backing this very state) are torn down before the
VMs are reached. The moment that database disappears, Terraform can no
longer record the destroy's own progress, and the run is stranded with
infrastructure still running and no way for the tool to see it.
**Because:** a state backend that lives inside the infrastructure it
describes has to leave that infrastructure before destroying it, or the
destroy cannot outlive its own bookkeeping. This was found by hand once (a
manual `tofu destroy` against a live pg-backed cluster left four VMs running
with no state anywhere) and is now something `EmergencyDestroy` does before
every full-run teardown that needs it, not something a human has to remember
to do first.

### Self-healing import blocks for orphan-prone resources

> **Superseded.** This decision described `import` blocks on both orphan-prone
> resources. That can never work for the one in the Compute phase, and the
> reasoning below survives only as the description of a problem that still
> needs solving. See the entry after it.

**Chose:** `import` blocks on `proxmox_download_file.talos_disk_image` and
`cloudflare_r2_bucket.homelab`, adopting whatever already exists at their
deterministic path/name instead of failing to create a duplicate.
**Rejected:** leaving both resources to fail loudly on the next apply if a
prior run's teardown left either one behind - which is exactly what happened
twice in one session (the Proxmox ISO with "created outside of Terraform",
then the R2 bucket with "already exists, and you own it"), each requiring a
human to diagnose and intervene by hand.
**Because:** "tear down is not always reliable" is a real, recurring
property of this project's own automation, not a hypothetical - two
independent resource types hit the identical failure mode in the same day.
Both blocks are no-ops once the resource is already in state, so they cost
nothing on a normal run; they only matter on the one that would otherwise
need a person to notice and fix it by hand.

### Correction: import cannot run before the cluster exists

**Chose:** delete the orphaned Talos disk image and let the apply re-download
it; keep adopting the R2 bucket, but materialise
`talos_cluster_kubeconfig.this` with a targeted apply first.
**Because:** `tofu import` configures **every** provider in the root, not only
the one owning the resource being imported. `versions.tf` configures the
kubernetes provider from `talos_cluster_kubeconfig` attributes that do not
exist until the cluster is built, so an import during Compute fails with
"Invalid provider configuration" pointing at `versions.tf` - before it ever
reaches the resource in question. Confirmed against the real estate: a
`-target`ed plan of that same resource succeeds, because targeting configures
only the providers the target needs; an import of it does not.
**Rejected:** leaving apply to tolerate the pre-existing file - tested, and it
fails with "refusing to override existing file", which is exactly why the
adopt existed. And deleting the R2 bucket the way the disk image is deleted,
because one is derived data worth two minutes of download and the other holds
the backups.
**Note:** the underlying cause is a provider configured from a resource in its
own root, which is the design constraint recorded in
[`02-abstraction.md`](02-abstraction.md).

### Storage: OpenEBS Local PV, not a replicated engine

**Chose:** OpenEBS Local PV Hostpath on the dedicated second disk, one copy per
volume, with the CloudNativePG request cut from 10Gi to 4Gi.
**Because:** CloudNativePG already replicates at the database layer - three
Postgres instances with streaming replication. A replicated storage engine
underneath stored a second copy of each, so the cluster held six copies of a
dataset whose entire encrypted backup is under 200KB. That amplification was
not theoretical: Longhorn could not schedule the third replica (3 x 10Gi x 2
against 34GB disks, minus its own 25% reserve), the state database sat at 2/3
for half an hour, and ignition reported success anyway.
**Rejected:** Longhorn, but not for being proprietary - it is CNCF and Apache
2.0, exactly like OpenEBS. Rejected for storing redundancy in the wrong layer
at this scale. Also rejected: a bigger disk, which buys the same waste with
more hardware.
**Gives up:** ReadWriteMany, storage-level snapshots, and volume survival when
a node dies. All acceptable - CNPG rebuilds a replica from the primary, and
the age-encrypted backup in object storage answers the case where more than
one node is lost. A workload that genuinely needs RWX wants OpenEBS Replicated
PV (Mayastor), which can be enabled alongside this later.
**Corrected 2026-12-04:** CNPG rebuilds a replica only when told to. By
default it waits for the lost machine to return, which stalled every converge
once the roll replaced a worker. The state database now declares
`nodeMaintenanceWindow` with `reusePVC: false`, and
`policy/conftest/rules/database_instances_move` refuses its removal.

### The agent's boundary is enforced, not agreed

**Chose:** Run Claude as an unprivileged OS user with no vault access and a
GitHub identity that can push a branch and nothing else. Every limit is
enforced by a system that refuses, not by an instruction the agent is asked to
respect.
**Because:** an instruction is a request; a 403 is an answer. The agent writes
the OpenTofu that can destroy the estate, so the interesting question is not
whether it behaves but what it is still able to do when it does not - after a
bad prompt, a confused session, or a prompt injection arriving through a file
it was asked to read. Everything below survives all three, because none of them
changes what the token is permitted to do.
**Rejected:** restricting capability by removing tools. The agent needs `tofu`,
`git` and the repository to be useful at all, and an agent that cannot act is
just a worse editor. The scope that actually matters is **time**: credentials
are handed over for a session and taken back, rather than sitting in the
environment permanently at reduced power.

Three layers, each independent of the others:

| Layer       | Enforced by                                                                                                                     |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------- |
| Workstation | OS user `claude` (uid 1002). Not in `sudo`, `docker`, `adm`. `/home/dev` is `0750 dev:dev`. `/tmp` is polyinstantiated per user |
| Vault       | No 1Password account configured, no `OP_SERVICE_ACCOUNT_TOKEN`                                                                  |
| Forge       | Fine-grained PAT: push on `fensberg/homelab` only, no admin, no `workflow`                                                      |

The consequence is the working model: **the agent proposes, the human
disposes.** Claude opens a pull request; `main protection` requires an
approving review it cannot give - GitHub refuses a self-approval outright -
and `require_last_push_approval` closes the case where it pushes again after
one. Nothing merges without a person.

**The asymmetry is deliberate and worth keeping.** The agent can _read_
rulesets, environments and protection rules, and cannot _write_ any of them.
That is what lets it audit the estate's own configuration - confirming
`staging`, `production` and `integration` all carry required reviewers, say -
while being unable to weaken what it just inspected. A boundary that blocked
reading too would have made the agent useless for exactly the work it is best
suited to.

**Commits are signed** with an SSH key generated on the workstation and
registered against the bot account, and `main` carries `required_signatures`.
That is provenance rather than authorisation: it does not grant the agent
anything, it makes what the agent did attributable and forgery-resistant. The
private half never leaves the workstation, and the agent cannot register keys
itself - `POST /user/ssh_signing_keys` is 403 - so a human is in that loop too.

#### Verify it rather than believing this table

The boundary is only true until somebody widens a token. Re-checking it is
cheap, and every check below is read-only except the two marked, which are
safe because they are _expected to fail_:

    # Workstation
    id; sudo -n true; docker ps; ls /home/dev
    ls /tmp-inst/; ls /tmp-inst/dev          # both must be Permission denied

    # Vault
    op whoami; op vault list; env | grep -c '^OP_'

    # Forge - all of these must 403
    gh api repos/fensberg/homelab/branches/main/protection
    gh api repos/fensberg/homelab/actions/secrets
    gh api -X PUT repos/fensberg/homelab/environments/probe          # write, must fail
    gh api -X PUT repos/fensberg/homelab/rulesets/<id> -f enforcement=disabled  # write, must fail

    # Workflow scope: commit a change under .github/workflows/ and push to a
    # throwaway branch. The push must be rejected server-side.

**Test the wall, do not infer it.** The first attempt at the `main` check used
`git push --dry-run`, which reported success - `--dry-run` skips the ref update,
so branch protection is never evaluated. Taken at face value it would have
concluded `main` was writable by the agent. The real answer came from reading
the ruleset. A privilege check that has only ever been reasoned about is not a
privilege check.

### `/tmp` was the hole in the workstation layer

**Found while writing a manual procedure around it, which is the tell.** The
Workstation row above was true and incomplete: `/home/dev` is `0750`, but `/tmp`
is `1777` and both accounts live in it. It was the one path the privilege wall
did not cover, and three things were crossing it.

The Backup phase wrote the estate's encrypted state there under a predictable
name, at the caller's umask, so every ignition run left `claude` a readable copy
of the whole estate's state - fixed in the commit this record accompanies. Agent
scratchpad directories were mutually visible: `claude` could not read
`/tmp/claude-1000` but could see that it existed, who owned it and when it was
touched. And the VS Code servers for both accounts kept their sockets there.

**Chose:** polyinstantiate `/tmp` and `/var/tmp` per user with `pam_namespace`,
so the two accounts share no filesystem path at all.
**Rejected:** telling the operator to prefer a home directory over `/tmp` when
handling secrets. That is a workaround, and a workaround has to be remembered
every time; this does not.

    # /etc/security/namespace.conf
    /tmp       /tmp-inst/       user   root
    /var/tmp   /var/tmp-inst/   user   root

    # session required pam_namespace.so             -> /etc/pam.d/sshd, /etc/pam.d/login
    # session required pam_namespace.so unmnt_remnt -> /etc/pam.d/su

**`unmnt_remnt` on `su` is load-bearing.** It unmounts the caller's instance and
mounts the target's. Without it, `su - dev` from a terminal running as `claude`
leaves dev inside _claude's_ `/tmp`, writing dev's temporary files into a
directory claude owns - strictly worse than the shared `/tmp` it replaced.

**The instance directories are `1777`, and that is correct.** `pam_namespace`
copies the polydir's own mode, and `/tmp` is sticky and world-writable by
convention. The enforcement is the parent: `/tmp-inst` is `0000 root:root`, so
nothing but root has search permission on it and the instances underneath are
reachable only through each user's own bind mount. Tightening the instances
would break software that expects a normal `/tmp` and would protect nothing.

**Verified from both sides rather than from the config.** As `claude`,
`/tmp/claude-1000` went from visible to `No such file or directory` and the
mount namespace id changed; `ls /tmp-inst/` and `ls /tmp-inst/dev` both return
`Permission denied`. As `dev`, `/tmp` contains only dev-owned entries. Same
path, two disjoint directories.

**Gotcha, and it costs an hour if it is not written down.** The VS Code server
keeps its socket in `/tmp`. A server started before this change holds a socket
in the old shared `/tmp`, so the next connection fails with
`CodeError(AsyncPipeFailed(... NotFound))` - an error that points nowhere near
its cause. Both accounts need their server killed once, and the kill only
sticks after the client has disconnected: killing a server with a client still
attached just makes the client rebuild it.

### An agent held `dev` for at least two sessions, and nothing noticed

**What happened:** connecting VS Code to the devbox with Remote-SSH as `dev`
makes `dev` the window's remote user, so the extension host and everything in
it runs as `dev`. Two artefacts showed it had happened more than once: a
`dev`-owned agent scratchpad at `/tmp/claude-1000` dated the previous
afternoon, and a second from that evening, alongside a bundled GitHub Copilot
process running headless as `dev`. None of the three layers in the table above
is violated by this - and none of them detects it either, because the
boundary describes what the `claude` account can reach, not which account an
agent happens to be running as.

**The property that actually matters is narrower than "no VS Code as `dev`".**
An editor running as `dev` is ordinary administration. An autonomous coding
agent holding `dev` is the thing the wall exists to prevent. So the fix is to
control what runs inside a `dev` window rather than to give the window up:
uninstall agent extensions from that remote, and disable the AI components
bundled into the server build itself, which cannot be uninstalled:

    # ~/.vscode-server/data/Machine/settings.json, on dev - scoped to this host only
    { "chat.disableAIFeatures": true }

**Check it the same way as everything else here.** The brackets stop the
pattern matching its own command line, which is a false positive worth
avoiding when the answer is meant to be reassuring:

    ps -u dev -o pid,cmd --no-headers | grep -Ei "[c]opilot|[c]laude"

No output is the pass. Re-run it after a VS Code update, which is exactly when
a bundled AI component can come back.

### Every secret scanner here is blind to a name

**What happened:** this estate's site and hypervisor names reached test
fixtures, a comment in `variables.tf` and this record - past a pre-commit hook,
a secrets-detection hook, a TruffleHog lane, a Semgrep lane, Checkov's entropy
checks and a repository test suite. None of them was broken. None of them could
have caught it.

**Because every one of those looks for the _shape_ of a secret.** gitleaks and
TruffleHog match credential formats and, in TruffleHog's case, verify a
candidate against the issuing vendor's API. Checkov's `CKV_SECRET_*` checks
score entropy. `detect-private-key` looks for a PEM header. A hostname has none
of those properties: `north-street-office-cp-01` is low-entropy, matches no
credential format, and no vendor can be asked whether it is real. It is
sensitive by policy, not by structure - and a scanner cannot infer a policy.

**The first fix was worse than the problem.** A list of the specific words is
the only thing that can catch this - so the check held the names, in plaintext,
in the file whose job was keeping them out of the repository. A denylist of
secrets cannot live in the thing it protects, and writing one down permanently
in order to search for it is not a redaction.

**So the check is split along the line this project already draws.** The
hermetic tier gets a shape with no names in it: control-plane VM names are
derived from the site's own name, which makes them the likeliest thing to be
pasted out of a terminal into a fixture, so anything of that shape must use a
documented placeholder. The complete check - every real name, read at runtime
from the vault-backed rendered config and searched for across the tree - lives
in the integration tier, where credentials already exist and nothing has to be
committed. It does not print the name it matched, because CI logs on a public
repository are public.

**Two narrower lessons, both worth more than the fix.**

The `op://` discipline created a false sense of completeness. Every reference in
`config/management.tpl.json` is asserted to be vault-backed, and that check is
good - but it covers one file, and it reads like "no values in git". Nothing
extended the idea to code, because nobody expected code to contain estate
values.

And tests are where the temptation is strongest. A fixture wants realistic
data, realistic data is sitting in the terminal scrollback of the run you just
did, and pasting it makes the test read better. The first version of this guard
was scoped to Go sources for that reason - and that scoping was itself the
hole, since it covered the place somebody had just looked rather than the
places nobody had. Documentation is where the real names actually were.

### The agent's identity was a single point of failure, and it failed

**What happened:** GitHub suspended the `claude-bot-fensberg` machine account
mid-session, without warning. Every push and every API call began returning 403.
The boundary had been audited that same afternoon and held perfectly - the
failure was not that the agent could do too much, it was that a third party
revoked its ability to do anything, and no part of the design had considered
that direction.

**Chose:** replace the machine account with a GitHub App
(`fensberg-claude-bot`), authenticating with one-hour installation tokens
minted from a private key held on the workstation.
**Because:** the ToS permits machine accounts - "we do permit machine
accounts", one free machine account alongside a personal one - so the previous
setup was not against the rules. But GitHub's own documentation recommends
Apps for automation and scopes personal access tokens to "API testing or
short-lived scripts", which is exactly what a PAT driving every push was not.
An App is also structurally immune to what happened: there is no user account
to suspend.

It matches something the user had already asked for and the PAT had quietly
failed to deliver - credentials scoped by time rather than by capability. An
installation token expires in an hour by construction; the PAT expired never
and was revoked only by hand.

**Three things this cost, worth knowing before trusting any single identity:**

- **Everything the suspended account authored became invisible**, including to
  the API. Seven merged pull requests vanished from the list entirely. The
  _code_ survived because it was merged, and so did the reasoning - but only
  because this project writes long commit messages and epoch records. A pull
  request description is the ephemeral half of the record. This is the
  strongest argument yet for the convention that was already here.
- **Commit signing had to be rebuilt on a different mechanism.** An App cannot
  hold a signing key, since SSH and GPG signing keys are user-account
  resources. GitHub signs on the App's behalf instead, for commits created
  through the Git Data API - see `scripts/signedpush`. Registering the key to
  the human's account was rejected: it would make the agent's commits appear
  to be theirs.
- **An App installs on _all repositories_ by default.** The first installation
  reached eight, including a private one, until it was checked and narrowed to
  `homelab` alone. Nothing warned; the widening was silent. The rule that
  keeps recurring in this record applies to the replacement as much as to the
  thing it replaced: verify the wall, do not assume it.

**What did not change:** the read-but-not-write asymmetry. The App can read
rulesets and environments and cannot write either, so it can still audit the
estate's own protection settings without being able to weaken what it just
inspected. That property was worth deliberately preserving through the
migration rather than rediscovering afterwards.

### The self-hosted runner belongs in this epoch, not the next one

**Chose:** build the runner here, before the epoch closes.
**Because:** the goal of this epoch is "enough of a platform that later epochs
can deploy through CI instead of locally", and without a runner that sentence
is not true. `deploy-infrastructure.yml` and `integration-tests.yml` both
declare `runs-on: self-hosted`, and `tests/go/repo/selfhosted_test.go` already
enforces rules about how a pull request may reach it. All three describe a
machine that does not exist: the workflows cannot run at all, and the guard
protects nothing. Closing the epoch in that state would sign off a promise the
estate cannot keep.
**Rejected:** opening epoch 02 with it. Epoch 02 is about reusable modules, and
its first act would be to finish 01's goal - which is how an epoch boundary
stops meaning anything.

**It follows the shape everything else here follows.** OpenTofu creates only
what Flux cannot hold - the namespace and the credential - and the controller
and scale set are declared in `clusters/management/` and reconciled from git,
exactly as CloudNativePG and the state database are. The credential sits in
the account plane rather than the site plane, for the same reason the object
storage account does: it is one GitHub App for the estate, and a runner is a
site-level deployment of an estate-level identity.

**A GitHub App, not a PAT.** A PAT carries a person's identity and outlives
whoever created it; an App is scoped, independently revocable, and its
installation token is short-lived by construction. This estate already runs one
App for the agent's own pushes, and the same reasoning applies twice over to a
credential that lives inside the cluster.

### The runner build, and the order it goes in

**The identity.** One GitHub App installed on the organization, not on the
repository. Estate-scoped by construction - the organization is what bounds the
estate - and narrowed twice over: the permission is `Organization Self-hosted
runners: read & write` plus `Metadata: read`, which can add and remove runners
and nothing else, and the scale set is placed in a runner group restricted to
this repository so the App's reach does not silently widen when a second
repository joins the organization.

That scoping is the fail-closed invariant applied. A repository-scoped App
would carry `Administration: read & write`, which includes branch protection -
the mechanism that makes "the agent proposes, the human disposes" true. Same
key, same storage, same likelihood of theft; one worst case is a compromised
review requirement and the other is a runner list that needs tidying.

**The scale set keeps the name `self-hosted`.** With runner scale sets
`runs-on` matches the installation name exactly, so this is a naming decision
rather than a label decision, and the existing `runs-on: self-hosted` in
`deploy-infrastructure.yml` and `integration-tests.yml` stays untouched along
with the guard in `tests/go/repo/selfhosted_test.go`. The reasoning is that the
App is restricted to this repository, so within this repository `self-hosted`
resolves to exactly one thing and cannot be ambiguous. A second estate has its
own organization and its own App, so the word means nothing there rather than
meaning the wrong thing - which is the failure a more specific name would have
been protecting against. Verify at build time that ARC accepts `self-hosted` as
a scale set name, since it is also GitHub's implicit label for every
self-hosted runner; if it refuses, that is the moment to revisit, not before.

**What builds what.** The division of labour is the one already used for the
state database, unchanged: OpenTofu creates only the namespace and the
credential secret, rendered from the vault; the controller and the scale set
are declared in `clusters/management/` and reconciled by Flux.

1. Vault items, then the config template entries that reference them - in that
   order, because every `op://` reference must resolve.
2. `management/cluster/runner.tf`: the namespaces and the App credential.
3. `clusters/management/infrastructure/controllers/`: the controller.
4. `clusters/management/infrastructure/configs/`: the scale set.
5. Network isolation between the two namespaces - which does not exist yet,
   for the reason below.

**Controller and runners live in separate namespaces**, and the App secret is
mounted only in the controller's. A compromised job is then not in the same
namespace as the credential, which is what makes the low likelihood in the
threat model actually low rather than asserted.

### The NetworkPolicy this design asked for would not have done anything

**Corrected before it shipped.** The plan above called for a deny-by-default
`NetworkPolicy` in both runner namespaces, and that was written without
checking what enforces one here. Nothing does. This cluster runs Talos's
default CNI, Flannel - no `cni` override appears anywhere in `talos.tf` or the
machine config patches - and Flannel does not implement `NetworkPolicy` at all.
The API server accepts the object, stores it, and reports it happily. Nothing
ever evaluates it.

That is the same failure this epoch already found once, in a different place: a
guard that protects nothing, indistinguishable from a guard that works right up
until the day it matters. Shipping it would have been worse than shipping
nothing, because the record would then say the namespaces are isolated.

**So the separation that exists today is the namespace boundary and the
credential's scope, and no more than that.** The controller and the runners
hold separate copies of the same secret rather than sharing a mount, and the
App can do nothing but register and remove runners. Neither of those depends on
network enforcement. What is genuinely absent is any restriction on what a
runner pod may talk to.

**And the policy as drafted was wrong on its own terms, separately from being
inert.** It would have denied runner pods the Proxmox management network and
the vault - which is precisely what `integration-tests.yml` needs, since it
renders config from 1Password and plans against real state. A policy that
worked would have broken the workflows the runner exists to run.

**The shape that is actually right is two scale sets, not one policy.** Jobs
that touch the estate need estate access and get it; pull request lanes, when
they move here, need the opposite and should run in a second scale set with a
different label and no route to anything. That distinction is enforceable by
policy only once a CNI that implements policy is installed, which makes the CNI
the real prerequisite for moving pull request lanes - ahead of the tool cache,
and ahead of the worker node.

### Pull request lanes stay on hosted runners for now

The eight lanes in `pr-validation.yml` all run on `ubuntu-latest`, and moving
them here is wanted - a long-lived runner can keep a warm tool cache, which is
what the persistent tool-cache entry in Deferred is about. It is a separate
change from building the runner, and it has three prerequisites that are not
free.

**The fork approval setting is the one that unblocks it, and it is done.** The
organization now requires approval for all outside collaborators before any
workflow runs, across every repository. Anyone may still open a pull request;
nothing executes until a maintainer approves it. That is what makes running
untrusted code on estate hardware a decision rather than an exposure, and
combined with ephemeral per-job pods it closes the persistence attack that
makes a long-lived self-hosted runner on a public repository dangerous.

**`harden-runner` does not survive the move unchanged.** This repository's
egress posture is deny-by-default, enforced by pinning `harden-runner` to
`egress-policy: block` in every job. That works by manipulating the runner
host's networking and does not hold the same way inside a container. The
replacement is a `NetworkPolicy`, which is arguably the stronger form - the
cluster enforces it rather than a process inside the job it is policing - but
it is a migration to perform, not a property that carries over on its own.

**CI does not belong on the control plane.** Eight concurrent jobs, several
pulling large images, on the same nodes as etcd is a way to make the control
plane intermittently unwell. Runners want a dedicated worker node, which is
also where the tool-cache volume belongs.

**And "hermetic" starts doing more work.** Today the Test lane's hermeticity is
what makes a fork's pull request safe to run in full. Once it runs on estate
hardware, hermetic is a property being asserted rather than one a disposable
virtual machine was enforcing on our behalf.

### The button was a first-run tool, and nothing said so

**Found by asking what a second run would do.** After a successful ignition
Sterilize deletes both the local state file and `backend_pg.tf`, which is
correct - a workstation should hold nothing afterwards. The consequence nobody
had traced is that the next `ignite` run starts from an empty workspace. It
would plan to create every VM from scratch against an estate where they already
exist, and if it reached Migrate, `init -migrate-state -force-copy` would copy
that empty state over the real one. Only `destroy` and `sterilize` ever
reconnected to the Postgres backend.

So there was no supported way to apply a `management/` change to a running
estate. `deploy-infrastructure.yml` could not cover it either: it is
path-filtered to `environments/**` and `modules/**` deliberately, so ignition
changes never trigger it.

**Chose:** `contractor converge`, a second sequence rather than a flag on the
first.
**Because:** the two runs differ in what they may assume. Ignition may assume
nothing exists; convergence may assume everything does. Expressing that as

> **Naming note.** This phase was called `attach` until 2026-09-23 and is now
> `take-over` - a contractor takes over a site, it does not attach to one. Run
> transcripts quoted in this record still print `PHASE 4 : ATTACH`, and are left
> exactly as they were: they are evidence of what happened, not documentation of
> what the phase is called.

`ConvergePhases` - `take-over` in front, no `migrate`, no `hypervisor` - makes the
difference reviewable in one place instead of scattered across conditionals
inside phases that would then have to be read twice.
**Rejected:** detecting the situation automatically. "Is there state in
Postgres?" is answerable, but the two wrong answers are a duplicate estate and
an overwritten state file, and neither is worth risking to save typing a flag.

**Take-over carries three refusals, and the third is the one that matters.** It
refuses when local state exists, because that is an ignition that stopped
before Migrate and this workspace already holds the authoritative copy. It uses
`init -reconfigure` rather than `-migrate-state`, because migration is the verb
that copies one state over another. And it refuses when the backend it just
took over is **empty** - because an init against an empty backend succeeds
exactly as loudly as one against a populated backend, and applying afterwards
would build a second estate beside the first with the same names, VM ids and
addresses. Nothing inside the process can distinguish "new estate" from "lost
state", so it stops and says which two situations it cannot tell apart.

**A converge never destroys on failure.** Ignition's failure path destroys what
it built, because a half-finished ignition leaves VMs nothing is tracking and
destroying them is the safe end. A converge begins from an estate that was
already running, so answering an unreachable hypervisor or a slow Flux
reconcile by tearing down production would be precisely wrong. `-converge`
therefore implies the no-destroy path, rather than relying on anyone
remembering `-keep-on-failure`.

**This does not weaken "ignition is local-only".** Ignition still cannot run in
CI, because it builds the cluster CI runs on. Convergence has no such
circularity - the cluster is already there, holding the state - so it may run
anywhere that can reach the estate, including on the self-hosted runner inside
it. That is the remaining half of this epoch: the runner exists now, and
`deploy-infrastructure.yml` has to learn to converge `management/**` on merge,
at which point changing `control_plane_count` and merging is the whole
operation.

### Rebuilding from a total loss is a plan, not yet a capability

**The question that produced this:** if there were zero existing
infrastructure, does the estate build itself back out of R2?

**No, and two separate things are in the way.** The first is the honest floor
this epoch already records - the Hypervisor phase needs a reachable Proxmox
host with credentials in the vault, and a credential issued by a third-party
console cannot be automated into existence. So a rebuild starts with a human
installing Proxmox. The claim worth making is "install Proxmox, put its
credentials in the vault, run two commands", and it is a good claim; it is just
not "out of nothing".

The second is that `restore` puts state back and stops, by design - what to do
next is a judgement call. That leaves the actual rebuild sequence unwritten
anywhere, which is how a recovery path rots. It is now a runbook in
[`docs/state-and-secret-rotation.md`](../state-and-secret-rotation.md).

**Restore before ignition, and the reason is `talos_machine_secrets`.** A clean
ignition on fresh hardware works and produces a functioning cluster - a
different one. That resource's value _is_ the cluster's PKI, it lives in state
and nowhere else, and losing it means every kubeconfig, machine certificate and
prior backup belongs to a cluster that no longer exists. Restoring first adopts
the identity rather than minting a new one. The bucket and the tailnet key make
the same argument more mildly.

**None of it has been run.** The sequence follows from what the code does and
that is all it does. Ignition has also never run against a factory-fresh
Proxmox host - the same gap seen from the other side, already in Deferred. The
drill is epoch 01 scope rather than a later nicety, because the estate is
disposable exactly once and that property expires the moment something worth
keeping is on it.

### A node's identity is the machine, not its position

**Chose:** `for_each` over a map keyed by host octet, replacing `count`.
**Because:** with `count` the key is a position. Removing a node renumbers
every node after it, and OpenTofu resolves that as destroying and recreating
each one - a running etcd member torn down for being third instead of fourth,
with nothing calling `talosctl etcd remove-member` first. That is the same root
cause as the placement re-deal already recorded in
[`02-abstraction.md`](02-abstraction.md): positional identity, wearing a
different hat.

**What it buys is the thing that was actually missing.** Keyed by host octet,
adding `"105"` is one create and removing `"102"` is one destroy, and nothing
else moves. That is the precondition for replacing a node one at a time -
which is how an immutable control plane is patched, resized, moved to new
hardware, or recovered from a dead box. Before this, the only answer to any
node-level change was to rebuild the cluster, which is a strange property for a
platform meant to host production workloads.

**It is not the whole of rolling replacement.** This makes a single-node change
_expressible_; something still has to drive it in the right order - create,
wait for Ready and etcd healthy at the new quorum, cordon, drain, reset, remove
the member, next. That is scoped separately.

**Placement is still a re-deal.** Keying by host octet fixes identity churn,
not placement churn: `vm_placement` still recomputes `i % length(hypervisors)`,
so adding a hypervisor still reassigns nodes. Fixing that needs the assignment
recorded rather than derived, which is its own change and belongs with the
epoch that adds a second hypervisor.

**Asserted at plan time, not in a test.** The keying and the one-number rule
are preconditions in `registry.tf`, so they hold for whatever config is
actually being deployed rather than for the fixtures somebody wrote. Writing
them turned up a real regression immediately: indexing `local.hypervisors` for
placement aborts evaluation on a site with no hypervisors, before the
precondition that reports that in words can fire. The corpus caught it.

### One node, one number

**Chose:** the host octet is the only number, and the address, the name and the
VM id all carry it - `10.10.10.100` is `<site>-cp-100` is VM `10100`.
**Because:** they used to be three different numbers for one machine. The
address was host `100 + i`, the name was `i + 1`, and the VM id was
`octet * 100 + i`, so the first node was simultaneously `.100`, `cp-01` and
`1000`. Each was defensible on its own and together they meant every
cross-reference between Proxmox, kubectl and the network needed arithmetic -
during an incident, by whoever is least equipped to do it.
**Rejected:** aligning on `01` and renumbering the addresses, which would have
moved the subnet for cosmetics; and leaving it, which is what three defensible
choices always look like from the inside.

**It cannot be applied by a converge.** The VM name is the Talos hostname
(`talos.tf`, the HostnameConfig patch), so it is also the Kubernetes node name
and the etcd member identity - renaming every node at once is a cluster
rebuild, not an update. `vm_id` forces replacement besides. So this lands on
the next ignition, and `contractor plan` will refuse to plan it for the reason it
refuses any control-plane resize.

**The invariant is asserted rather than described.** `config_test.go` checks
that each node's name ends in the last octet of its address, so the three
cannot drift apart again quietly.

## Known driver: the first Scorecard triage, and what is deliberately not fixed

Fourteen open Scorecard alerts, read for the first time on 2026-09-07. Recorded
because roughly half of them are things this repository will never fix, and a
list of permanent alerts with no stated reason is indistinguishable from a
backlog nobody has looked at.

**The headline is unflattering and useful. "Pin everything" was not true in
four places**, and it is this repository's loudest invariant.

| Alert                     | What was unpinned                                                    |
| ------------------------- | -------------------------------------------------------------------- |
| `PinnedDependenciesID`    | `.github/runner-image/Dockerfile` took its base image by **tag**     |
| `PinnedDependenciesID`    | `task` installed by `curl \| sudo sh` from an unpinned remote script |
| `PinnedDependenciesID` x2 | `ansible-core` and `pre-commit` installed by `pip` with no version   |

The runner Dockerfile is the sharpest of those. `runner-scale-set.yaml` argues
at length that "a tag is a pointer someone can move" and that "a mutable tag is
the one pin that silently is not one" - about the image that Dockerfile
_produces_, while the image it _consumes_ was pinned by tag. The argument was
made and then not applied one line up.

The `task` install is the same shape. `install-dependencies.sh` already refuses
rclone's official installer in a comment that says piping an unpinned remote
script into `sudo bash` is "both a real supply-chain risk and unpinned,
contrary to this project's own rule" - and then installs `task` with exactly
that. Both now take the pinned `.deb` from the same GitHub release.

**Four Go vulnerabilities, all in the test module and none in the program.**
`klauspost/compress` and `golang.org/x/crypto` are indirect dependencies of
Terratest in `tests/go`. `scripts/contractor`, `signedpush`, `gatehouse` and
`clerk` have no `go.sum` at all - zero third-party dependencies is a deliberate
property of everything that can touch the estate, and it is why this finding is
a test-harness bump rather than an incident. Three had fixes and were taken.
`GO-2026-5932` has none: `golang.org/x/crypto/openpgp` is unmaintained by
declaration, so the alert cannot be cleared by upgrading and will persist.

### What is deliberately not fixed, and why

**`BranchProtectionID` (high), in part.** Scorecard raises four sub-warnings and
one of them must stay: _"'up-to-date branches' is disabled on branch main"_.
Requiring branches to be up to date deadlocks against the epoch topology, where
the epoch branch is normally both ahead of and behind `main` - see the
epoch-branch topology recorded in [`02-abstraction.md`](02-abstraction.md).
Turning it on would make the "Update branch" button mandatory and resolve
nothing. The other three were open until 2026-10-02 (#278), and none changes a
setting:

- **A second required reviewer** is not available to a one-person estate.
- **Protection applying to administrators** stays off. The administrator
  bypass is the last way to repair a mistake that `non_fast_forward` on
  every branch otherwise makes permanent, and this repository has needed
  it.
- **Last-push approval** stays off. A workflow change arrives as a patch the
  operator applies and pushes, so on that pull request the operator is the
  last pusher and the only approver: the setting would deadlock every
  patch. What it is for is already covered, because a push after an
  approval dismisses the approval.

**`TokenPermissionsID` on `pr-validation.yml`.** The `analyze` job holds
`statuses: write`, and that is load-bearing: Super-Linter's `MULTI_STATUS`
defaults on and is what produces the per-linter check rows (`Linted: CHECKOV`,
`Linted: YAML` and the rest) that this repository actually reads. Dropping the
permission would mean setting `MULTI_STATUS: false` and losing a working
surface to satisfy a heuristic. The other two are genuine and were moved from
the workflow to the job that needs them.

**`MaintainedID` (high)** says only _"project was created within the last 90
days"_. Time fixes it; nothing else can.

**`FuzzingID`** - no fuzz targets. The plausible one is the config parser, and
it is not worth the harness today.

**`CIIBestPracticesID`** - an OpenSSF badge, which is an application process
rather than a code change, for a personal estate.

**`CodeReviewID` (high)** says _"Found 0/3 approved changesets"_, and that one
is worth a second look rather than a dismissal: this repository's own
convention is that the operator approves and then merges. If merges are landing
without a recorded approving review, Scorecard is reporting something true
about the process rather than about the code.

### What the exercise says about Scorecard here

Two thirds of the alerts by count were either genuine and small, or structural
and permanent. Nothing in the middle. That is a decent signal-to-noise ratio for
a tool nobody configured, and the permanent ones are worth dismissing with these
reasons attached rather than left to accumulate - an alert list nobody clears
stops being read, which is the failure this estate refuses everywhere else.

## Acceptance tests

Two, and both must pass before this epoch is signed off:

1. **Nothing to three.** A bare hypervisor becomes a three-node cluster from
   one local run of the button. This is ignition, and it is the tier's
   original reason to exist.
2. **Three to five, by merging.** The test below.

**Five back to three is deliberately not here.** It moved to
[`05-node-lifecycle.md`](05-node-lifecycle.md) as a hard acceptance criterion
of that epoch, and the reason is worth keeping: removing a node needs a cordon,
a drain that honours PodDisruptionBudgets, an etcd member removal, and a
guarantee that the machine being destroyed is not the one running the thing
doing the destroying. None of that exists yet, and a bare `tofu apply` has none
of it. Adding a node needs none of it, which is why the two directions separate
cleanly and why this one can be proven now.

That asymmetry is not a limitation of Kubernetes - scaling nodes in both
directions is ordinary practice, and Cluster API does exactly this. It is a
limitation of what this estate has built, which is what epoch 05 is for.

## Acceptance test: change 3 to 5 and watch it land

The epoch is signed off when this works, end to end, with no manual step in
the middle:

> Change `control_plane_count` from `3` to `5` in the config. **Merge it.**
> Two more machines exist, joined to the cluster - with nobody having run
> anything.

The wording used to say "run the button", and that was the weaker test. A
human running a command after a merge is the step this tier exists to remove;
if it survives, the estate is still operated by hand and only its
configuration is in git. The test is what it is because passing it means
`management/` is genuinely reconciled rather than merely codified.

It is the right test because it exercises the whole chain in one edit rather
than any single layer. The count drives addressing (`10.10.10.100-104`),
naming (`REDACTED-cp-01..05`), VM ids (`1000-1004`), placement, the Talos
machine configuration applied to each new node, and the wait that proves each
one answered. If any of those is hardcoded, hand-maintained, or quietly
assumes three, this fails and names the place.

### Why 5 and not 4

Worth stating, because this epoch already records that
`control_plane_count` is a provisioning input and **not** an autoscaler, and
that etcd quorum is fixed at creation. Those are not in conflict with this
test.

Going 3 -> 5 is odd to odd: quorum moves from 2-of-3 to 3-of-5 and the cluster
gains fault tolerance. Going 3 -> 4 adds a member without adding a tiebreaker,
which is the thing that must never happen. The rule the earlier decision is
protecting is "never scale etcd automatically, and never to an even number" -
not "never change the count deliberately".

### What to check before running it

- **Hypervisor capacity.** Five control-plane VMs at 4 cores and 4GiB each is
  20 cores and 20GiB, alongside the devbox. Confirm the host has it, because
  the failure mode otherwise is two VMs that create and never boot.
- **Datastore capacity.** Each node carries a 64GiB OS disk and a 32GiB
  storage disk, so five nodes is ~480GiB on `local-zfs` before the template
  and the devbox.
- **Placement stays put.** With one hypervisor the round-robin is a no-op -
  every node lands on it either way - so the re-deal hazard recorded in
  [`02-abstraction.md`](02-abstraction.md) does not bite here. It would the
  moment a second hypervisor exists, which is exactly why that entry says
  adding a hypervisor to a running site has no safe meaning yet.

## The runbook for proving this epoch from near-zero

Written down because it existed only in a conversation, and the ordering
constraints in it were each learned by being bitten.

**Step 0 - land the hypervisor fixes first.** Ignition re-runs the Hypervisor
phase, so a rebuild on a playbook without the IPv6-disable and the local-table
routing rule recreates the exact fault that cost a night. Merge those, then
`task configure-hypervisor SITE=<site>` to persist them on the running host -
they were applied by hand and do not survive a reboot until the playbook has
run. Confirm with `ip rule list | grep 5200` and `tailscale netcheck`, wanting
`UDP: true` and a relay.

**Step 0.5 - never reduce the count by merging while the estate is up.**
Merging a lower `control_plane_count` fires a converge, and that converge is an
uncontrolled scale-down: `tofu apply` destroys the surplus VMs with no cordon,
no drain honouring PodDisruptionBudgets, and no etcd member removal. The
destroyed members stay registered in etcd, and the machine being destroyed
might be the one running the job doing the destroying. That is the operation
epoch 05 exists to build and this estate does not have.

It became a live hazard only once a converge actually worked end to end, which
is why it is not in the older notes below. The safe order is always **destroy
first, then lower the count** - a merge against an estate that no longer exists
fails at take-over, which costs a red run and touches nothing.

**Step 1 - match the config to reality before destroying.** `demolish`
evaluates `data.talos_cluster_health` against the _config's_
`control_plane_count`. If the config says five and three machines are running,
it asks whether a three-node cluster is a healthy five-node cluster, which can
never be true, and spins the full ten-minute read timeout before failing. Set
the count to what is actually running first.

**Step 2 - know what the teardown takes with it.** `demolish` empties the
object storage bucket, because the vendor will not delete a non-empty one, so
the age-encrypted state backups go too. Acceptable when starting fresh
deliberately; not something to discover afterwards.

**Step 3 - tear down, directly rather than through the task runner.**

    ./toolshed/contractor demolish -site <site> -confirm <site>

`-confirm` names the site a second time on purpose. Run it directly because the
task runner intercepts Ctrl-C without proxying the signal, and an interrupted
teardown is how VMs get orphaned.

**Step 4 - ignite, also directly, for the same reason.**

    task start SITE=<site>
    ./toolshed/contractor break-ground -site <site>

`-from <phase>` resumes rather than restarting if a phase fails.

**Step 5 - prove it came up healthy rather than merely finished.** The Health
phase gates this internally; check independently that every node is Ready, that
every Flux Kustomization and HelmRelease has reconciled, and - the check nothing
had before - that the overlay carries traffic rather than merely showing members
online. `scripts/contractor/internal/survey` on the hypervisor answers the last
one.

**Step 6 - the acceptance test.** Everything above is setup. Change
`control_plane_count` from three to five and **merge it**; two more machines
must exist and join with nobody having run anything.

**What this does and does not prove.** It proves the second acceptance test and
the "nothing to three" half of the first, from a hypervisor that keeps its SDN,
tailnet membership, API token and disk-import account. It does **not** close the
factory-fresh gap recorded in Deferred below, which waits for a second
hypervisor, and a successful run should not be written up as though it had.

## The first attempt at acceptance test 2, and the retraction it produced

Kept as written rather than tidied away, because a hypothesis that was measured
and disproved is worth as much as one confirmed - and this one was used to
argue that the epoch could not close at all.

**It failed.** Which was a better position than not having run it, because it
named the thing in the way.

`control_plane_count` moved from 3 to 5 and was merged (#98). The converge
fired on the merge, with nobody running anything, which is the half of the test
this tier exists to prove. It reached PHASE 3 : VERIFY and halted:

    [FAIL] HALTED: cannot reach site site0's hypervisor on the Proxmox API port.

The estate was untouched - Verify runs before anything applies, which is what
that phase is for - so the failure cost nothing but the answer.

**Why it halted is not a bug in the button.** The converge runs on the
self-hosted runner, which is a pod on this cluster. A pod cannot reach a tailnet
address, even though the nodes it runs on are tailnet members: see
[`02-abstraction.md`](02-abstraction.md), "node tailnet membership does not give
pods a path". Every layer of the chain the test is meant to exercise - the
count, the addressing, the naming, the VM ids, the machine config - is
downstream of a Verify that never passed, so none of it has been exercised
either. The test failed at the first hop, not at the thing it was written to
measure.

**That was read as "this epoch cannot close on its own", and it was wrong.**
The entry above concluded that epoch 01 could not sign off until pod egress to
the tailnet existed, and named the Tailscale Kubernetes operator's egress proxy
or the Cilium move in epoch 03 as the things that would deliver it. Neither has
happened, and the prerequisite is met anyway.

The pod could not reach the hypervisor because **the hypervisor was carrying no
traffic at all** - the IPv6 half-stack and the VRF/mark routing collision
recorded further down, both since fixed in `hypervisor-prep.yml`. The absence of
a path was read as a property of pods on this cluster, when it was a property of
one host. A second, smaller error sat on top of it: Verify proved the path with
ICMP, which Pod Security Admission makes impossible from a pod regardless of
reachability, so the pre-flight would have failed even once the overlay worked.
The converge asks with TCP instead as of #114.

Measured on 2026-09-02, from a job on the self-hosted runner - a pod on this
cluster - during the plan lane of the scale-up pull request:

    PHASE 3 : VERIFY
      [ok] Proxmox API reachable
      [ok] node subnet reachable - the path to this estate works
    PHASE 4 : ATTACH
      [ok] attached to existing state: 31 resource(s)

**Epoch 01 does not need pod egress to the tailnet.** It needed the overlay to
work and the pre-flight to ask a question a pod can answer.

The alternative - run the converge from the workstation instead and call the
epoch done - is not available. The wording of the test was deliberately
strengthened from "run the button" to "merge it" precisely because a human
running a command after a merge is the step this tier exists to remove. Passing
a weaker test would leave the estate operated by hand with its configuration in
git, which is the condition the test was written to detect.

What follows is what exists, written now while it is fresh, so that signing off
is a matter of confirming rather than reconstructing.

**Built.** A phased Go entrypoint (`scripts/contractor`) that renders secrets from
1Password, prepares a Proxmox host with an idempotent Ansible playbook,
provisions a Talos control plane, bootstraps Flux, migrates its own state into
cluster Postgres, backs that state up encrypted to object storage, and wipes
the workstation on the way out. Storage is OpenEBS Local PV; the state database
is CloudNativePG, reconciled by Flux, streaming to object storage.

**Proven, rather than assumed.** The estate came up end to end on 2026-08-30.
The recovery path was drilled the same night rather than inferred: the R2
object was fetched, decrypted with the identity from the vault, and confirmed
to be state describing a real estate (schema version 4, serial 1, nineteen
resources). The privilege boundary was re-verified from the unprivileged side,
and the `/tmp` hole found in the process was closed rather than documented
around.

**The honest limit.** Ignition has never run against a factory-fresh Proxmox
host. Every run so far met a hypervisor that already carried the SDN, the
tailnet membership, the API token and the disk-import account from an earlier
run. The playbook is idempotent so those runs pass, but the epoch's promise is
"install Proxmox, run the button, get a cluster" and what has actually been
demonstrated is "start from an almost-fresh Proxmox". That gap closes when a
second hypervisor exists, and it should not be quietly upgraded at sign-off.

**Deliberately left for later epochs.** `modules/` and `environments/` - the
abstraction and workload tiers - are epochs 02 and 03. Everything else this
epoch chose not to do is in Deferred below, each with the trigger that should
bring it back.

## Acceptance test 2: passed, 2026-09-02

> Change `control_plane_count` from `3` to `5` in the config. **Merge it.** Two
> more machines exist, joined to the cluster - with nobody having run anything.

Merged as #134. The converge fired on the merge and completed all eight phases.
Two machines were created, took their Talos configuration, joined etcd and were
Ready, and the run backed up the state and sterilized itself. **Nobody ran
anything.**

What made it possible, after the first attempt failed at Verify:

- The overlay's data path was repaired - the IPv6 half-stack and the VRF/mark
  routing collision, both now in the playbook with tests.
- #114 taught Verify who is calling it, so a converge proves the path to the
  node subnet with TCP rather than ICMP, which Pod Security Admission makes
  impossible from a pod.
- #124 removed a stopgap that refused to plan a scale change, left in front of
  the #118 fix that made the plan possible.
- #129 removed the Overlay phase from the converge sequence. It ran `tofu init`
  in the cluster directory, which writes local state, which is precisely the
  condition take-over refuses - so the first converge ever to get past Verify
  halted on a state file its own second phase had written.

### What was measured afterwards, rather than inferred

"The machines exist and Kubernetes calls them Ready" and "the machines are
usable" are different claims. The second was checked by hand and is recorded
here because it is the evidence the sign-off rests on.

Five nodes Ready, the two new ones nineteen minutes old, all on the same Talos
and Kubernetes versions as the original three.

    NAME             STATUS   ROLES           AGE   VERSION
    site0-cp-100     Ready    control-plane   39h   v1.31.1
    ...
    site0-cp-103     Ready    control-plane   19m   v1.31.1
    site0-cp-104     Ready    control-plane   19m   v1.31.1

Every per-node workload spread to them. This is the answer to "usable": a node
that cannot run the CNI is Ready and carries nothing.

    NAMESPACE     NAME           DESIRED   CURRENT   READY   AVAILABLE
    kube-system   kube-flannel   5         5         5       5
    kube-system   kube-proxy     5         5         5       5

And both new machines are full voting members of etcd - `LEARNER` false on all
five, so quorum genuinely moved from 2-of-3 to 3-of-5 and the cluster gained
fault tolerance rather than losing it. That distinction matters: two members
that had joined and were unhealthy would leave three good members against a
quorum of three, which is _less_ fault-tolerant than the three-node cluster was,
and every other signal in the run would still have been green.

Only two DaemonSets exist, which is worth writing down because it bounds what
that check proves. OpenEBS Local PV ships its provisioner as a Deployment, so
nothing above says a new node can serve a volume.

This was one of the two acceptance tests. The other is below.

## Acceptance test 1: passed, 2026-09-03

> **Nothing to three.** A bare hypervisor becomes a three-node cluster from one
> local run of the button.

`./toolshed/contractor break-ground -site site0`, from the workstation, ten
phases, no manual step in the middle. Three control-plane nodes on Kubernetes
**1.36.3** and Talos **v1.13.9**, state migrated into cluster Postgres and
backed up encrypted to object storage, workspace sterilized on the way out.

Checked independently rather than taken from the banner, because the first
ignition of this project reported success over a two-of-three database:

    NAME              STATUS   ROLES           VERSION   INTERNAL-IP
    site0-cp-100      Ready    control-plane   v1.36.3   10.10.10.100
    site0-cp-101      Ready    control-plane   v1.36.3   10.10.10.101
    site0-cp-102      Ready    control-plane   v1.36.3   10.10.10.102

No pod outside Running. All three Flux Kustomizations and all four HelmReleases
reconciled. Three PVCs bound on `openebs-hostpath`. Every warning in the events
stream older than the nodes themselves - scheduling failures from before the
nodes registered, and Flux controllers' readiness probes during their own
startup.

**Three attempts, and the first two are the useful part.** Both halted at
Verify on an unreachable SDN gateway with the SDN provably healthy. The first
was a queued CI run the survey refused to start beside - correctly, and after I
had twice called it harmless. The second was a `tailscaled` restart this
playbook had triggered on a false `changed`, which is recorded above. The third
was the real one: `--accept-routes` on a workstation sitting on the
hypervisor's own bridge, sending traffic into a VRF that cannot answer.

Each was found by measuring rather than by reasoning, and each of my three
preceding diagnoses was wrong. That is the entry worth keeping from this test.

## Outcome

**Signed off, 2026-09-03.** Both acceptance tests pass.

|                           |                                                        |
| ------------------------- | ------------------------------------------------------ |
| Nothing to three          | passed 2026-09-03, from a local run, evidence above    |
| Three to five, by merging | passed 2026-09-02, nobody ran anything, evidence above |

**What exists.** A phased Go entrypoint that renders secrets from 1Password,
prepares a Proxmox host with an idempotent playbook, provisions a Talos control
plane, bootstraps Flux, migrates its own state into cluster Postgres, backs that
state up encrypted to object storage, and wipes the workstation on the way out.
A converge applies a merged change to the running estate with nobody at a
terminal. A demolish takes it down. A survey refuses to start beside work that
would collide with it.

**What is honest about it.** Ignition has still never run against a
factory-fresh Proxmox host - every run has met a hypervisor that already
carried the SDN, the tailnet membership, the API token and the disk-import
account. The playbook is idempotent so those runs pass, but the epoch's promise
is "install Proxmox, run the button, get a cluster" and what is demonstrated is
"start from an almost-fresh Proxmox". That gap closes when a second hypervisor
exists, and it should not be quietly upgraded at sign-off. It is in Deferred
with that trigger.

**Every epoch-01 issue is closed.** Fifteen were opened against this tier and
all fifteen are resolved; what remains open carries a later epoch's label and a
reason on the issue for why it belongs there.

**What this epoch learned about itself**, in one line each, because the
findings above are long: a status surface that reports on itself rather than
on the world will lie; a guard nothing requires you to use is a rule, not a
law; a version pinned where nothing watches it goes five minors stale; and
three of my four network diagnoses this epoch were wrong until somebody ran a
command.

## Deferred

- **`insecure = true` on the Proxmox provider** — trigger: a trusted cert.
- **Recovering a converge that failed after it began applying.** Epoch 01 ships
  the narrow half: destroy the machines the failed run created that never
  joined the cluster, which needs no drain, no etcd member removal and cannot
  touch the node the runner is on. Anything that did join is refused, because
  removing it is a scale-down and this estate has no way to do one. Trigger:
  epoch 05, whose acceptance criterion is exactly that operation. See #130 and
  the decision "A failed converge does not get to pull this epoch forward" in
  [`05-node-lifecycle.md`](05-node-lifecycle.md).
- **QEMU guest agent** is off deliberately; Talos will not report ready
  without the extension in the Factory schematic.
- **The total-loss drill: restore, then ignite, on a wiped host.** The
  sequence is written up in `docs/state-and-secret-rotation.md` and has never
  been executed. It is the other half of the backup drill already recorded
  here: that one proved the object decrypts, this one proves it rebuilds.
  Trigger: **now, while the estate is still disposable** - this is epoch 01
  scope, not a later nicety.
- **A CNI that implements `NetworkPolicy`.** Talos's default is Flannel,
  which does not, so a policy object here is accepted and never evaluated.
  This is the prerequisite for isolating runner workloads from the estate,
  and therefore for moving pull request lanes onto the self-hosted runner at
  all. Cilium or Calico; the choice is its own decision. Trigger: before any
  workload that should not reach the hypervisor runs on this cluster.
- **Self-hosted Renovate, replacing Dependabot rather than complementing
  it.** Dependabot is a stopgap here and should be described as one: it is
  what the estate uses until Renovate has somewhere to run, not a tool the
  estate chose. Trigger: once the cluster is up and running - **fired**:
  site0 is up, so this is actionable rather than blocked. Owned by epoch 06,
  where it is an acceptance criterion.

  Two things it cannot cover at all, which is why the replacement is needed
  rather than merely tidier: a Flux `HelmRelease`'s chart version (Longhorn's
  is a manual bump today) and a digest-pinned container image embedded in a
  workflow's `container:` block (Semgrep's is too).

  A third cost showed up later and is the one worth recording, because it is
  the kind that accumulates rather than announcing itself. Dependabot commits
  through GitHub's API and so never runs this repository's own hooks, which
  means anything the hooks normalise, it un-normalises. `pnpm-lock.yaml` was
  the concrete case: prettier and pnpm each rewrite that file in their own
  style, every human commit hid the disagreement by running prettier last,
  and Dependabot's pull requests were the only place it was visible - as a
  1700-line reformat on top of a one-line version bump, red on the Format
  lane every time until somebody ran `task fix` by hand.

  The fix was a `.prettierignore` entry, which is correct on its own terms
  (a lockfile's format belongs to the package manager, not to a code
  formatter) and would still be correct with Renovate in place. But it is
  also the shape to watch: a tool that cannot run our checks produces
  exceptions to our checks, and exceptions are cheaper to add than to
  remove. Renovate self-hosted runs where we can make it run the same hooks
  a human does, which removes the reason for that whole class of entry.
  Recorded as a de-bloat driver in
  [`02-abstraction.md`](02-abstraction.md).

- **A persistent tool-cache on a self-hosted runner**, so pinned binaries
  this repo already downloads-and-verifies fresh every run (tofu,
  kubeconform, the trufflehog CLI) don't repeat that fetch on every job -
  a long-lived runner can keep them warm across runs instead. The
  verification step doesn't go away, it just stops repeating on every run
  for a version that hasn't changed. Actions Runner Controller with a
  persistent volume backing the runner's tool-cache directory is the
  natural mechanism, since `deploy-infrastructure.yml` already targets
  `self-hosted`. Trigger: once self-hosted runners exist.

- **Ignition has never been run against a factory-fresh Proxmox host.** Every
  run so far has been against a hypervisor that already had the SDN, the
  tailnet membership, the API token and the disk-import SSH account from an
  earlier run. The playbook is idempotent, so those runs pass - but "install
  Proxmox, run the button, get a cluster" is the epoch's actual promise and it
  is currently unproven. What has been proven is "start from an almost-fresh
  Proxmox", which is a weaker claim and the honest one to make until then.
  Trigger: buying a second hypervisor. That is the first machine that can be
  wiped without taking the estate down with it, and the first genuine test of
  the client-onboarding story in
  [`02-abstraction.md`](02-abstraction.md).

## Deferred (Ansible)

- **`apt_repository` is deprecated** in favour of `deb822_repository` and is
  removed in ansible-core 2.25. Migrating means supplying `signed_by` keyrings
  explicitly for both the Proxmox and Tailscale repositories, which is not a
  change worth making untested against a live hypervisor. The warning is muted
  in `ansible.cfg` so it does not bury real output. Trigger: an ansible-core
  upgrade approaching 2.25, or the next time that playbook is exercised
  against a disposable host.
- **The Hypervisor phase authenticates as `root@pam` over SSH, for every run,
  not just the first one.** Necessarily true on a factory-fresh Proxmox
  install - there is no non-root account to use yet - but every re-run after
  that still goes over root SSH too. A harder setup would have the first run
  create a dedicated non-root admin user with sudo, install this SSH key for
  that user, and have every task after that - including the rest of that
  same first run - use it via `become: true`, ideally disabling
  `PermitRootLogin` once it exists. Deferred deliberately: get ignition
  working end to end first, harden the bootstrap identity after. Trigger:
  once the MVP cluster is up and the project moves from MVP to V1.

## Gotchas

### A destroy waits ten minutes on a health check it can never pass

`demolish` evaluates `data.talos_cluster_health`, whose `control_plane_nodes`
comes from `control_plane_count`. Tearing down an estate whose real node count
differs from the config asks "is this a healthy N-node cluster?" of a cluster
with a different number of members, which can never be true, so it spins the
full `read = "10m"` timeout and fails.

That is backwards on its face: you tear an estate down precisely when it is
unhealthy. A destroy has no business depending on the cluster being well. The
workaround used on the night was to make the config match reality first; the
fix is for the destroy path not to read that data source at all.

Interrupting does not help either. OpenTofu's first interrupt stops it starting
new work but waits out the in-flight read, so Ctrl-C appears to hang for the
remainder of the ten minutes. A second interrupt exits immediately, which is
safe during a _read_ - nothing is being created or destroyed - and would not be
during an apply.

### The destroy banner reads the config where it should read state

The warning listing what is about to be destroyed is built from the rendered
config, not from state. On a mismatch it under-reports: with the config at three
and five machines running, it named three while `tofu destroy` would take all
five. It is wrong in the reassuring direction at exactly the moment somebody is
deciding whether to type the confirmation.

### An image change cannot reach a running estate

`proxmox_download_file` is identified by its datastore path, and that path
contains the Talos version but not the schematic. Changing the schematic
therefore produces **no plan diff at all** - a local plan against a live estate
after re-minting the schematic showed one to add and one to destroy, both of
them the tailnet key, and nothing about the nodes.

`compute.tf` already documents half of this: it carries a `replace_triggered_by`
so the template's materialised disk rebuilds when the download resource changes.
But the download resource itself never changes, so the trigger never fires. The
practical consequence is that **no Talos version or extension change can be
delivered by a converge**; the estate has to be rebuilt. That is the same family
of gap as nothing removing an etcd member, and it belongs to epoch 05.

### The change that lets the estate reach outward cannot be applied from inside it

Putting the nodes on the overlay is what allows a converge to reach the
hypervisor. But a converge halts at Verify - which runs _before_ the phase that
would apply it - so the fix can never be delivered by the mechanism it fixes.

This is not a defect so much as a bootstrap property, and it is the existing
"ignition is local-only" invariant one step further out: the change that gives
the estate a path outward has to arrive from outside it. Worth stating
explicitly, because it looks like a deadlock until it is named.

### A queued job holds its concurrency slot indefinitely, and then becomes dangerous

`deploy-infrastructure.yml` groups concurrency per ref with
`cancel-in-progress: false`, which is correct for a converge - nothing should
cancel an apply mid-flight. The consequence is that a run queued for a runner
that does not exist blocks every later run on that ref, permanently.

Five refs were blocked this way. Worse, the oldest was pinned to a commit from
two days earlier: had a runner appeared while it was still queued, it would have
converged the estate to that old commit's config, with nobody asking for it.

`timeout-minutes` does not help, because it only counts once a job is _running_.
GitHub cancels a stale queued run after roughly a day, silently. The guard that
would catch this is the queue-stall canary; the guard that would make it safe is
a converge that refuses to run when its commit is not the tip of `main`.

- **`tailscale up` blocks forever if the control plane is unreachable.** It
  waits for the coordination server to confirm the login and prints nothing
  while it does, so a wedged or disconnected `tailscaled` presents as a hung
  playbook rather than an error. Every invocation carries `--timeout`.
- **`--force-reauth` logs the node out before logging it back in.** A timeout
  firing in between leaves the host logged out and worse off than before the
  run - which is why the timeout is 180s rather than something tight. The
  state is recoverable: a logged-out host takes the plain login path on the
  next attempt, with no `--force-reauth`. Originally that "next attempt"
  meant a human noticing the failure and re-running the whole start button -
  discovered too manual on the first real hardware run, so the login task now
  retries itself in place (`until`/`retries: 2`/`delay: 15`) rather than
  surfacing this as something the operator has to catch and fix by hand. See
  "The Tailscale login retries itself" below.
- **The overlay network is load-bearing for ignition only because the
  workstation is remote.** The Verify phase reaches the SDN gateway across the
  tailnet, so a Tailscale outage blocks provisioning entirely. Running the
  button from a machine on the hypervisor's own LAN removes that dependency
  and leaves the overlay network for remote access, which is what it is
  actually for.
- **Enabling IPv6 forwarding silently destroys IPv6 connectivity on a SLAAC
  host.** The kernel stops honouring router advertisements unless `accept_ra`
  is also set to 2, so the host loses its global address and default route the
  moment forwarding is switched on. This playbook enabled it for a while and
  broke exactly that.

  The symptom does not look like IPv6. `tailscaled` keeps selecting IPv6 DERP
  relays and failing with `network is unreachable`, while every IPv4 test
  passes - control plane reachable, relays reachable, MTU intact, firewall
  clear. It reads as a wedged daemon, and restarting it appears to help for a
  moment because a fresh netcheck retries IPv4 first.

  When `tailscaled` cannot reach the coordination server, check
  `ip -6 route show default` before anything else.

- **A targeted apply only writes outputs that depend on the targeted
  resource.** The phased design applies with `-target`, so an output built from
  a bare local depends on nothing, is never written to state, and
  `tofu output` reports it as not found - even though `tofu validate` and the
  plan are perfectly happy. Any output the start button reads between phases
  must derive from a resource that phase actually creates.

- **"tailscaled is running" does not mean "logged in the way this needs".** A
  host logged in manually is user-owned and carries no tags, so `autoApprovers`

  - which is keyed on the router tag - never applies to it and every route it
    advertises waits for a human. The playbook checks for the tag, not for the
    service, and re-authenticates with `--force-reauth` when it is absent;
    converting a user-owned node to a tagged one cannot be done any other way.

- **Applying the SDN config does not bring the bridge up.**
  `pvesh set /cluster/sdn` writes the interface definition and stops, leaving
  the vnet DOWN with its gateway address assigned - existing, addressed, and
  reachable from nowhere. The web UI finishes the job with `ifreload -a`,
  which reloads every interface on a live hypervisor and can drop the
  management link, so the playbook brings up only the one interface instead.

- **Proxmox privilege names change between major versions.** `VM.Monitor`
  existed in PVE 8 and does not in PVE 9. `pveum` rejects the whole role with a
  bare "400 Parameter verification failed" naming only the first offender, so
  the playbook validates the requested list against the built-in Administrator
  role - which holds every privilege the running version defines - and names
  all of them at once.

- **Ansible reaches the hypervisor over SSH from inside WSL**, not from
  Windows, so it is WSL's key and WSL's `known_hosts` that matter. A key
  installed for the Windows user does nothing here.
- **Host keys are accepted on first use, not blindly.**
  `StrictHostKeyChecking=accept-new` trusts a host the first time and pins it,
  but still refuses one whose key has changed. `no` would silently accept a
  substituted host forever, and the default fails outright because Ansible
  runs `ssh` without a TTY to answer the prompt.

- **Renaming a site renames its VMs.** Everything nameable derives from
  `sites.<key>.name`, so changing it in the vault makes OpenTofu see different
  VMs and destroy and recreate them. Rename deliberately, not casually.
- **The WSL command is written to a file, not passed as `bash -lc`.** WSL
  inherits the Windows PATH, which contains `Program Files (x86)`, and an
  unquoted assignment of it is a `bash` syntax error at the parenthesis. A
  script file sidesteps every layer of quoting between PowerShell, wsl.exe
  and `bash`.

- **Tailscale auth key descriptions reject punctuation.** The API returns
  "description had invalid characters (400)" for parentheses; the field is
  also capped at 50 characters. Letters, digits and spaces only.

- **The age private key is never referenced by the automation, and must not
  be.** The config contract carries only `state_backup.recipient`, the public
  half, so the start button can write backups and cannot read them. Putting the
  identity in `management.tpl.json` would render it to disk on every run and
  hand every historical backup to anyone who compromised the workstation. It
  lives in 1Password at `op://homelab/state_backup/identity` and is fetched by
  a human, by hand, only when restoring. This is no longer a matter of
  remembering: `tests/go/repo/breakglass_test.go` fails if any `.tf` file or
  the config template so much as names it.
- **The keypair is one per estate, not one per site.** It sits at the top level
  of the config, outside `sites`, because the recipient is a public key —
  sharing it across sites costs nothing, while a key per site would multiply
  the number of private halves a restore has to find. The per-site database
  password is the opposite case and stays inside the site.
- **Rotating the age key orphans every existing backup.** Backups are
  encrypted to a recipient, so a new key pair cannot read anything written
  under the old one. Rotate before real backups exist, or decrypt and
  re-encrypt the archive deliberately.

- **The tailnet policy is not managed by this code.** If ignition hangs on an
  unreachable node, confirm `docs/tailnet-setup.md` has actually been applied
  to the tailnet you are deploying into. A missing `autoApprovers` entry looks
  identical to a broken network.
- **Retire an octet, never recycle it.** Routes for a decommissioned site can
  linger on the tailnet, and reissuing its octet points them at the new estate.
  Leave gaps; the range is 1-95 and you will not run out.
- **`kubernetes_version` in `talos.tf` is hardcoded** with no Renovate
  annotation, unlike `talos_version`. Confirm the pairing is inside the
  Talos release's supported range; it will otherwise drift silently.
- **The Proxmox role needs `Datastore.AllocateTemplate`** to download the
  Talos ISO into a datastore. Without it the ISO task fails with a 403. If
  ISO downloads work but the role lacks it, you are authenticating as
  `root@pam` rather than the service account.
- **`ifreload -a` is deliberately absent** from the playbook. It reloads
  every interface on a live hypervisor and can drop the management link.
  `pvesh set /cluster/sdn` is sufficient to commit SDN changes.
- **The SDN DHCP pool is pinned to .50–.99** so it cannot collide with the
  static control-plane addresses at .100–.102.
- **`datastore_id = "local-iso"`** is not a stock Proxmox datastore name.
  Confirm it exists with `iso` in its content types.
- **The deploy workflow never fires for this epoch.** Its path filters cover
  only `environments/**` and `modules/**`. Expected, not broken.
- **`git push --dry-run` does not evaluate branch protection.** It skips the
  ref update, so a push that would be rejected reports success. It is the
  wrong tool for "can I write here"; read the ruleset instead. See "The
  agent's boundary is enforced, not agreed".
- **A commit made in the GitHub web editor can be unfixable.** The editor does
  not wrap a body, so `body-max-line-length` rejects it, and it does not
  prepend a Conventional Commits type, so `type-empty` rejects a plain subject
  like "Add workflow to monitor sensitive paths". Either failure is permanent:
  `non_fast_forward` has no bypass actors, so nobody - the repository admin
  included - can amend the commit afterwards. The only exit is a new branch,
  which cost two pull requests to learn twice. Write the subject as
  `type: summary` and wrap the body at 72 before committing from a browser, or
  commit from a terminal where the `commit-msg` hook catches it first.
- **`non_fast_forward` applies to feature branches too, not just `main`.** So
  commits on an open pull request cannot be amended or rebased once pushed -
  no force-push is possible for anybody, agent or human. Fixing a bad commit
  message means a new commit, or closing the branch and starting over.

  **Tried and refused, so nobody builds it twice.** A `-force` flag was added
  to `signedpush` on the reasoning that refusing a force does not prevent a
  rewrite - the rewrite has already happened locally - so the refusal only
  chooses the destructive route of deleting the ref, which closes the pull
  request and which GitHub then will not reopen. Four pull requests were lost
  that way in two days, and the reasoning was sound.

  It cannot work. The `all branches` ruleset targets `~ALL` and carries
  `non_fast_forward`, so a `PATCH` with `force: true` returns _"Cannot
  force-push to this branch"_ on every branch, for every actor. `deletion` is
  scoped to `~DEFAULT_BRANCH` and `refs/heads/epoch/**` only, which is why
  delete-and-recreate is available and rewriting is not: on a feature branch
  you may destroy history but never revise it.

  **And the ruleset should stay.** Immutable published history is what stops a
  reviewer approving commit A and commit B being merged in its place. Losing a
  pull request to a deliberate rebase is that property working, not a defect
  in the publisher - so the fix is to need the rewrite less often, which is
  what the `commit-msg` hook and the stacked-branch refusal are for, rather
  than to route around the control.

  The bullet above already said all this before it was built against.

- **With `required_signatures` on `main`, squash-merge a branch holding
  unsigned commits.** GitHub creates and signs the squash commit with its own
  key, so it satisfies the rule; a **rebase** merge replays the original
  unsigned commits and is rejected. This bites any branch that predates
  signing being switched on, and `non_fast_forward` above means those commits
  cannot be retroactively signed.
- **Merging `main` into a PR branch does not dismiss an approval**, even with
  `dismiss_stale_reviews_on_push` enabled. GitHub only dismisses on a
  _reviewable_ push - one that changes the contribution - and carries the
  approval forward onto the new merge commit, which is visible as the review's
  `commit_id` changing to a commit that did not exist when it was given. This
  is intended behaviour and the required status checks re-run on the merge
  commit, which is the compensating control; what it does not re-review is a
  semantic conflict that merges cleanly.
- **A missing GitHub environment is created on first use with no protection
  rules**, silently. Naming `environment:` in a workflow therefore proves
  nothing about whether a gate exists -
  `tests/go/repo/selfhosted_test.go` can only check the file, and says so in
  its failure message. Confirm the environment in Settings as well.
- **`op` has no existence check that does not also return the value.** Any
  "does this reference resolve" test necessarily reads the secret. The
  handling is to make the value unreachable rather than to be careful with it:
  `onepassword.Probe` returns a status and never the value, so
  `contractor check-inventory` cannot print one. See "The agent's boundary is
  enforced, not agreed" for the same reasoning applied to credentials.
- **The agent cannot run `task lint` at all**, because Super-Linter is a
  Docker image and the `claude` user is deliberately not in the `docker`
  group. `fix`, `validate` and `test` all run locally; **Analyze is the one
  gate that only ever fails in CI** for an agent-authored change. That is a
  cost of the boundary rather than a defect in it - the alternative is docker
  group membership, which is root on the host - but it means a pull request
  written by the agent can be locally clean and still fail Analyze. It has:
  MD046 below. Anyone reviewing agent work should expect that lane to be the
  one that catches things, and not read a green local run as a green CI run.
- **markdownlint's MD046 is `consistent`, so the first code block in a file
  fixes the style for the whole file.** `01-ignition.md` has had an indented
  block since the Windows route command, which makes a fenced block added
  anywhere later in it an error - while `tests/README.md`, fenced throughout,
  is equally correct. The rule is per-file, not per-repository, so match the
  file you are editing rather than the last one you looked at.

### The runner that converges the estate lives inside the estate it converges

This epoch already records that _ignition_ is local-only, and that the reason is
circularity: the button builds the cluster the runner will later live on, so it
cannot run on it. The converge was assumed to have escaped that, because by then
the cluster exists.

It has not escaped it, only moved it. The self-hosted runner is a pod on this
cluster, so a converge asks the estate to reach its own hypervisor from inside
itself - and a pod has no path to the tailnet, which is where the hypervisor is.
The dependency is not "the cluster must exist" but "the cluster must be able to
reach outward", and the second is strictly stronger and was never checked.

Two consequences worth keeping. The estate cannot fix this about itself, for the
reason recorded above under "the change that lets the estate reach outward
cannot be applied from inside it" - the repair has to arrive from outside.
And a converge that halts at Verify is the good failure: it stops before
touching anything, so the cost of being wrong here is one job, not an estate.

### The hypervisor was off the tailnet, and every test aimed at it was void

The single most expensive hour of this epoch was spent diagnosing why a pod
could not reach the hypervisor. The answer was that the hypervisor was not on
the tailnet at the time, so the destination did not exist. Recorded at length
because the cost was not the bug, it was everything that got built on top of a
measurement nobody checked the preconditions of.

**The signature, because it does not look like what it is.** The admin console
showed the host offline. The host itself disagreed - `systemctl status
tailscaled` reported `active (running)` with a `Status:` line reading
`Connected;` and the correct addresses, because that line is written once and
goes stale. Only `tailscale status` admitted it, in a health note rather than
in the status column:

    100.64.0.1  the hypervisor  <hypervisor>.<tailnet>.ts.net  linux  offline

    # Health check:
    #   - Unable to connect to the Tailscale coordination server to
    #     synchronize the state of your tailnet.

The journal then names the cause four times a minute:

    control: controlhttp: failed dialing using DialPlan, falling back to DNS;
      errs=all connection attempts failed (HTTP: TLS forced: no port 80
      dialed, HTTPS: dial tcp [2001:db8::102]:443: connect: cannot assign
      requested address)
    derp.Recv(derp-12): dial tcp6 [2001:db8::811]:443: connect: cannot
      assign requested address
    netcheck: UDP is blocked, trying HTTPS
    netcheck: UDP is blocked, trying ICMP

`cannot assign requested address` on an IPv6 dial means the host has no global
IPv6 source address to dial from. Confirmed in one line:

    root@hypervisor:~# ip -6 route show default
    root@hypervisor:~#

Empty. This is the failure already recorded above under "Enabling IPv6
forwarding silently destroys IPv6 connectivity on a SLAAC host" - the entry
that says the symptom does not look like IPv6 and that `ip -6 route show
default` is the first thing to check. It was recorded, and it still cost an
hour, because nobody checked the recorded thing first.

Two aggravating factors made it total rather than degraded. `tailscaled`
resolves the coordination server and the DERP relays to IPv6 first and fails
instantly there; and `netcheck` reports **UDP is blocked**, so there is no
direct path either and everything depends on a DERP relay that is only being
dialled over the broken family.

**What this invalidates.** Every reachability test aimed at that address during
the outage answered a question about a machine that was not there:

- The converge that halted at Verify with "cannot reach site site0's
  hypervisor on the Proxmox API port". Correct message, and it was read as a
  statement about pod networking. It was a statement about the host being
  offline.
- The pod-versus-host comparison run to decide whether pods have a path to the
  tailnet. Both halves are void; one of them was refused by Pod Security
  Admission before it ran at all.
- The finding recorded in [`02-abstraction.md`](02-abstraction.md) that node
  tailnet membership does not give pods a path. See the correction there.

**The estate could not see this about itself.** The canary watches whether
GitHub Actions is running jobs; nothing watches whether the site's own
hypervisor is a member of the overlay that every other component depends on.
The host was off the tailnet for hours and the only thing that noticed was a
human looking at a vendor's web console. That belongs to
[`04-observability.md`](04-observability.md), and it is a better argument for
that epoch than anything written in it so far.

**Verify should say which of the two it is.** "Cannot reach the hypervisor on
the Proxmox API port" is true whether the API is down, the host is off the
overlay, or the address is wrong, and those have entirely different remedies.
Checking tailnet membership before the port, and saying which failed, would
have ended this in seconds.

### The same symptom, a second cause: IPv6 half-off is worse than either end

The entry above pointed at the recorded cause - IPv6 forwarding breaking
`accept_ra` on a SLAAC host. Measured, it is not that:

    net.ipv6.conf.all.forwarding = 0
    net.ipv6.conf.default.accept_ra = 1

    root@hypervisor:~# ip -o -6 addr show scope global
    root@hypervisor:~#

Forwarding is off, so nothing suppressed the router advertisements, and yet
there is no global IPv6 address and no default route. The recorded mechanism
produces this state; it is not the only thing that does, and the record should
not be read as if it were.

**What the error actually tells us.** `cannot assign requested address` is
`EADDRNOTAVAIL`: the socket was created, so the kernel's IPv6 stack is up, and
then there was no source address to send from. That is a different failure from
IPv6 being disabled, which yields `EAFNOSUPPORT` and makes a client skip the
family. The distinction decides the remedy, because it says the host is in
neither of the two working states:

- **IPv6 fully working:** clients use it and it succeeds.
- **IPv6 fully disabled:** clients see no IPv6 and use IPv4 immediately.
- **What this host is:** clients believe IPv6 is available, prefer it, dial it,
  and fail - spending every attempt on a family that cannot work.

`tailscaled` resolves the coordination server and the DERP relays to IPv6
first, so it lands in the third state on every single connection attempt. Half
a stack is worse than no stack, and it is the state nothing warns about.

**Established, and then fixed.** IPv4 was never the problem:

    ping -4 -c2 1.1.1.1           0% loss, 7ms
    curl -4 https://controlplane.tailscale.com/health
                                  control: 404 in 0.36s

A 404 is a completed TLS handshake with the coordination server. DNS resolved
an A record, TCP connected, the certificate verified. Every layer worked the
moment the address family was forced.

The state of the stack was the whole story, and it was more extreme than
"missing default route":

    root@hypervisor:~# ip -6 addr show
    root@hypervisor:~#

Empty. Not one address on the host, not even a link-local - while
`net.ipv6.conf.all.disable_ipv6` was still `0`. That combination is what
produces `EADDRNOTAVAIL` rather than `EAFNOSUPPORT`: the kernel offers the
family, `getaddrinfo` returns AAAA records for it, a client prefers them, and
the socket then has no source address in existence to send from.

Turning the stack off resolved it in one step, confirmed both ways:

    sysctl -w net.ipv6.conf.all.disable_ipv6=1 && systemctl restart tailscaled

    # before: the hypervisor ... offline, plus a coordination-server health warning
    # after:  the hypervisor ... (no offline marker, health check clear)

    # and resolution changed with it
    getent ahosts controlplane.tailscale.com
    192.200.0.102   STREAM controlplane.tailscale.com

The same name that answered with sixteen AAAA records and no A records now
answers with IPv4. Nothing about DNS was broken; the resolver was correctly
reporting what a host claiming IPv6 capability should be told.

**A running tailscaled does not recover on its own.** It keeps the address
family it chose at startup, so the host stays off the tailnet until the daemon
is restarted - while `systemctl status` reports `active (running)` and a
`Status:` line that still says `Connected`. The restart is part of the fix, not
a courtesy.

### The overlay has no data path at all: UDP blocked and no reachable relay

`netcheck` on the hypervisor, after the IPv6 fault was fixed and the daemon
restarted:

    * UDP: false
    * IPv4: (no addr found)
    * IPv6: no, unavailable in OS
    * Nearest DERP: unknown (no response to latency probes)

    # Health check:
    #   - Tailscale could not connect to the 'Chicago' relay server.

Read together, those lines say the overlay has **no transport of any kind**:

- **`UDP: false`** - no direct peer-to-peer path is possible. Every peer pair
  must fall back to a relay.
- **`IPv4: (no addr found)`** - a consequence rather than a second fault.
  Discovering one's own public address is done by STUN, which is UDP, so a
  blocked-UDP network cannot answer that question.
- **No reachable relay** - and this is the fatal one. Blocked UDP alone is
  survivable and common; Tailscale is designed for it and relays over HTTPS
  instead. A blocked-UDP network _and_ no reachable relay leaves nothing.
- **`IPv6: no, unavailable in OS`** - the intended result of the fix above,
  confirming it took effect cleanly rather than half-way.

**This is why the nodes answer nothing, and the nodes were never the problem.**
Everything on them is correct - the interface, the addressing, the per-peer
routes, the control-plane session. They have a peer they agree with and no
medium to reach it through. Every hypothesis this session that placed the fault
inside the cluster was looking at the wrong end of the connection.

It also explains the shape of the original fault rather than just its cause.
The IPv6 problem broke the _control_ plane, which is what made the hypervisor
show as offline. Fixing it restored control-plane connectivity over IPv4 and
the host came back online in the console - which looked like a full recovery
and was not. Registration and transport are separate, and the console reports
only the first.

**What is not yet known** is why the relay is unreachable. Reaching the
coordination server over IPv4 works - a forced `curl -4` returned in 0.36s -
and a relay is the same kind of connection to a different hostname, so "TCP 443
is blocked" does not obviously fit. Whether a relay answers on TCP at all is
one command and has not been run. The failure could be egress filtering
specific to those hosts, something local to the daemon, or a consequence of
the blocked UDP that is not yet understood; guessing between them is what this
epoch has repeatedly paid for.

### Correction: the nodes' overlay works. Only the hypervisor has no transport

The node's own log, read once it could be filtered, says the opposite of
everything assumed about it:

    magicsock: 2 active derp conns: derp-12=cr2m0s,wr255ms derp-21=cr898ms,wr897ms
    post-rebind ping of DERP region 12 okay
    magicsock: endpoints changed: 203.0.113.42:41322 (stun), 10.10.10.100:41322 (local)
    magicsock: disco: node [07B/u] d:dbdb... now using 10.10.10.102:36013 mtu=1360

    open-conn-track: flow TCP (TCP 100.64.0.10:47130 => 100.64.0.12:6443)
      got RST by peer

Line by line, that is a healthy overlay member:

- **Two live relay connections.** The nodes reach the relays the hypervisor
  cannot.
- **STUN worked.** The node discovered its own public address, which means UDP
  leaves the site network successfully - from inside the cluster, through the
  hypervisor, to the internet and back.
- **Direct peer paths.** Nodes negotiated direct disco paths to each other on
  the site network rather than relaying.
- **`got RST by peer` is the strongest evidence of all.** A reset is a reply.
  Those packets crossed the tailnet between two nodes, arrived, and were
  refused by a closed port. Node-to-node overlay traffic _works_.

**So the fault is not in the cluster, not in the CNI, and not in the extension.
It is the hypervisor, and only the hypervisor.** It is the one peer with no
transport, which is why every peer pair involving it fails and every pair not
involving it succeeds.

That inverts the framing this whole investigation ran on. "The nodes are not
really on the overlay" was wrong in the same way "pods do not inherit node
membership" was wrong: both placed the fault at the end that was working.

### The hypervisor reaches the relay from a shell but not from the daemon

Measured on the hypervisor after the IPv6 fix:

    curl -4 https://derp12.tailscale.com/     derp tcp: 200 in 0.138s
    pvesh get /nodes/<host>/firewall/options  (empty - nothing set)

A relay answers over TCP in 138 milliseconds, and no firewall policy is
configured. Meanwhile `tailscale netcheck` on the same host at the same time
reports `UDP: false`, no public address found, and no relay answering probes.

**The shell can reach the relay and the daemon cannot.** That rules out egress
filtering and the host firewall, which were the two leading candidates, and
moves the question inside `tailscaled` or its sockets.

A specific suspicion follows and is recorded as a suspicion. The fix applied
earlier disabled IPv6 at the stack, and `tailscaled` binds its UDP listener on
the IPv6 wildcard by default in order to serve both families from one socket.
If that bind now fails, the daemon has no UDP at all - which is exactly
`UDP: false`, no STUN result, and no relay latency probes, while TCP-based
control-plane traffic continues to work. That would mean the earlier fix
resolved the control plane and broke the data plane in the same step, and the
host's apparent recovery in the admin console was the misleading half of it.

It is untested. `nc -u -z` reporting success proves nothing here, because UDP
is connectionless and that check returns success without a reply.

### The daemon cannot reach a relay the same host reaches in 138ms

The socket hypothesis above is disproved. `tailscaled` holds both UDP
listeners, and the host's UDP egress works:

    UNCONN  0.0.0.0:41641   users:(("tailscaled",pid=...,fd=29))
    UNCONN     [::]:41641   users:(("tailscaled",pid=...,fd=20))

    dig +short @1.1.1.1 example.com     104.20.23.154
                                        172.66.147.243

So disabling IPv6 did not break the bind, and UDP leaves this host
successfully on port 53. What remains is a contradiction on one machine, at
one moment, to one destination:

    # from a shell
    curl -4 https://derp12.tailscale.com/          200 in 0.138s

    # from the daemon, continuously
    derphttp.Client.Recv: connecting to derp-12 (ord)
    derp.Recv(derp-12): ... connect to region 12 (ord): context deadline exceeded
    netcheck: UDP is blocked, trying HTTPS
    netcheck: UDP is blocked, trying ICMP

Same host, same destination, same protocol and port. The shell completes a TLS
handshake in 138 milliseconds; the daemon times out, every ten seconds,
indefinitely. Note also that the error has _changed_: before the IPv6 fix these
failed instantly with `cannot assign requested address`, and now they time out.
That is a different failure, not the same one persisting.

**What this rules out.** Not the network - a shell on this host reaches the
relay. Not egress filtering or the host firewall - same reason, and no firewall
policy is configured. Not the UDP stack - `dig` proves otherwise. Not the
socket bind - both listeners are present. Not the nodes - their relay
connections work.

**What is left is between the daemon and the wire on this host**, and the
candidates worth testing rather than choosing between are: a proxy environment
variable applied to the service but not to an interactive shell; policy routing
or firewall marks installed by `tailscaled` itself having gone stale, so its
own marked packets are routed differently from everything else; or something
in its own resolution path. Each is a command, and this epoch's record is
mostly the cost of preferring the most plausible-sounding one.

### Correction: the shell and the daemon were not dialling the same host

The "shell reaches the relay, daemon cannot" contradiction recorded above was
never established. It compared two different destinations.

The shell test used `derp12.tailscale.com`. The daemon connects to the actual
relay nodes in that region, which are `derp12d`, `derp12e` and `derp12f`. A 200
from the first says nothing about the second, and the comparison was mine to
get right.

`tailscale debug derp 12` shows what it really tries:

    Warnings:
      Node "derp12x.tailscale.com" did not return a IPv4 STUN response
      Node "derp12x.tailscale.com" did not return a IPv4 STUN response
      Node "derp12x.tailscale.com" did not return a IPv4 STUN response
    Errors:
      Error connecting to node "derp12d..." @ "[2001:db8::811]:443" over
        IPv6: dial tcp6 ...: connect: cannot assign requested address
      Error connecting to node "derp12d..." @ try 0: ... context deadline exceeded
      Error connecting to node "derp12d..." @ try 3: dial tcp6 [2001:db8::811]:443:
        connect: cannot assign requested address

Two things there matter more than the contradiction that dissolved.

**Disabling IPv6 at the stack did not stop the daemon dialling IPv6.** It is
still attempting literal IPv6 addresses and still failing with
`cannot assign requested address`. That is not a contradiction of the earlier
fix, it is the limit of it, and the distinction is worth keeping:

- The **control plane** is reached by resolving a hostname. Disabling IPv6
  made the resolver return IPv4 only, so that path was repaired - which is why
  the host came back online in the console.
- The **relays** are reached from a DERP map that carries literal addresses of
  both families. No resolver is involved, so nothing about the resolver
  changed them, and the daemon goes on dialling IPv6 addresses this host can
  never source from.

That is the honest account of what the earlier fix did and did not do. It
repaired registration and left the data plane exactly where it was.

**And the IPv4 attempts fail too**, by timeout rather than instantly, along
with no STUN response over IPv4 from any of the three relay nodes. So both
families fail for different reasons, and only one of them has been explained.

Which leaves one unmeasured thing: whether this network can reach a real relay
node at all. Everything else is now ruled out.

### Established: the network reaches the relay; the daemon on that host does not

Re-run against the hostname the daemon actually dials:

    curl -4 https://derp12x.tailscale.com/     derp12d: 200 in 0.029s

Twenty-nine milliseconds to a completed TLS handshake with the exact relay
node `tailscaled` reports it cannot reach, from a shell on the same machine, at
the same time, over the same protocol, port and address family.

So the contradiction is real this time, and it is now a small one. Everything
between this host and that relay works. What does not work is one process on
it.

**The full elimination, for whoever picks this up.** Each of these was a
hypothesis, and each is now closed by a measurement rather than an argument:

| Suspected                             | Ruled out by                                            |
| ------------------------------------- | ------------------------------------------------------- |
| The CNI / Flannel                     | a pod reached the public internet                       |
| Pods not inheriting node membership   | peer-to-peer ping failed with no pod involved           |
| The nodes' overlay                    | two live relay connections, STUN, and node-to-node RSTs |
| Userspace networking on the nodes     | `tailscale0` exists and is a `tun`                      |
| Node addressing or routing            | the address and per-peer routes are present             |
| The local (non-overlay) path          | a VRF cannot deliver to the host's own address          |
| Egress filtering or the host firewall | a shell reaches the relay; no firewall policy set       |
| The UDP stack                         | `dig` over UDP answers                                  |
| The socket bind                       | both UDP listeners are present                          |
| The network path to the relay         | 200 in 29ms to the exact node                           |

**What is left is between `tailscaled` and the wire on the hypervisor**, with
the network, the kernel and the peers all cleared. Two candidates fit and
neither has been tested: packet filtering that treats the daemon's traffic
differently from a shell's - this host runs a hypervisor whose own firewalling
uses a different backend from the one `tailscale` may be programming, which is
a known class of conflict - or something internal to the daemon's dialling.

The measurement that separates them is whether its packets leave the host at
all. If SYNs go out and nothing returns, something on the path is dropping
them selectively. If nothing leaves, the failure is inside the process and no
amount of network work will find it.

### The handshake is never completed: SYN out, SYN-ACK in, no ACK

A capture on the hypervisor while the daemon retried, filtered to the relay
node's address on port 443. Reading one of its attempts in order:

    07:38:10.217  vmbr0 Out  198.51.100.10.48136 > 198.51.100.246.443  [S]
    07:38:10.223  nic0  In   198.51.100.246.443 > 198.51.100.10.48136  [S.]
    07:38:11.220  vmbr0 Out  198.51.100.10.48136 > 198.51.100.246.443  [S]   <- retransmit
    07:38:11.225  nic0  In   198.51.100.246.443 > 198.51.100.10.48136  [S.]
    07:38:12.260  nic0  In   198.51.100.246.443 > 198.51.100.10.48136  [S.]

**The SYN leaves. The SYN-ACK comes back. The ACK is never sent.** The host
retransmits its SYN instead, as though the reply had never arrived, and the
relay retransmits its SYN-ACK until it gives up. The same pattern repeats on
five separate source ports in twenty-five seconds.

That is decisive about _where_ the fault is. The packets are on the wire in
both directions, so this is not routing, not the relay, not the network and not
the daemon failing to try. **The SYN-ACK is being dropped between the network
interface and the socket** - inside this host's own input path.

**And forwarded traffic to the same relay, at the same moment, works
perfectly.** The capture is full of established flows belonging to the cluster
nodes, translated to the hypervisor's address:

    07:38:13.860  vmbr0 Out  198.51.100.10.50430 > 198.51.100.246.443  [.] ack ...
    07:38:13.866  nic0  In   198.51.100.246.443 > 198.51.100.10.50430  [.] ack ...
    07:38:13.866  vrf_internal Out  198.51.100.246.443 > 10.10.10.102.50430

Those are the nodes' own relay connections, crossing this host through the VRF
and out, exchanging data normally. So the host forwards to that relay while
being unable to complete its own connection to it. **Locally originated and
forwarded traffic are being treated differently**, which is what makes this a
filtering or connection-tracking problem rather than a routing one.

It also explains the earlier contradiction cleanly. `curl` completes its
handshake; the daemon does not. Both send from the same address to the same
destination, and the one difference between them is that `tailscaled` marks its
own packets with a firewall mark so they bypass the tunnel. A rule that treats
marked traffic differently on the way in would produce exactly this.

**Candidates, none tested:** the host firewall backend and the rules
`tailscale` programs disagreeing - this is a hypervisor whose own firewalling
uses a different mechanism, and both write rules; connection tracking failing
to create or associate an entry so the reply is classed invalid and dropped;
or a policy or reverse-path check applying to input. What they have in common
is that all three live in netfilter, and none of them is visible from anywhere
except this host.

### The SDN's VRF moved the local routing table, and the overlay's marks now miss it

The mechanism, and it is an interaction between two things this estate does
deliberately rather than a defect in either.

**What the overlay installs.** A mangle rule pair that carries a firewall mark
across a connection:

    PREROUTING  -m conntrack --ctstate RELATED,ESTABLISHED
                -m connmark ! --mark 0x0/0xff0000
                -j CONNMARK --restore-mark
    OUTPUT      -m conntrack --ctstate NEW -m mark ! --mark 0x0/0xff0000
                -j CONNMARK --save-mark

The daemon marks its own outbound packets so they bypass the tunnel. OUTPUT
saves that mark onto the connection; PREROUTING restores it onto every reply
that comes back. So **an inbound reply to a connection the daemon opened
arrives carrying the mark.**

**What the routing rules then do with it.** Note the priorities:

    1000:   from all lookup [l3mdev-table]
    5210:   from all fwmark 0x80000/0xff0000 lookup main
    5230:   from all fwmark 0x80000/0xff0000 lookup default
    5250:   from all fwmark 0x80000/0xff0000 unreachable
    5270:   from all lookup 52
    32765:  from all lookup local
    32766:  from all lookup main

**The `local` table is at 32765, not at 0 where it normally sits.** Moving it is
the standard recipe for VRF support - the `l3mdev` rule at 1000 has to be
consulted before local delivery, so the local rule is deleted from priority 0
and re-added high. This host runs an EVPN VRF for the site network, which is
this repository's own design decision, so that move is ours.

The overlay's rules were then inserted at 5210-5250, which is **before** 32765.

So a marked packet destined for this host's own address is matched by rule 5210
and looked up in `main` - which has no local route for it - and then 5230, and
then 5250, which is `unreachable`. It never reaches the `local` table at all,
and is therefore never delivered to the socket waiting for it.

**Every observation follows from that.** The SYN leaves normally, because the
output path is unaffected. The SYN-ACK arrives at the interface, gets the mark
restored in PREROUTING, and is routed by rules that cannot deliver locally - so
the socket never sees it and the daemon retransmits its SYN. `curl` is
untouched because it sets no mark. The nodes' relay connections through this
host are untouched because they are _forwarded_, which is the case the mark was
designed for and which never needs the local table. And connection tracking
reports a steady count of invalid packets across every CPU, which is what a
reply that cannot be associated looks like from that side.

**Neither component is misconfigured on its own.** The VRF needs the local rule
moved. The overlay needs its marks. They are only incompatible in combination,
and only for traffic the host originates itself - which is the smallest and
least-tested slice of what either was set up to handle.

**Confirmed.** One rule, inserted ahead of the overlay's, letting marked packets
consult the local table first:

    ip rule add pref 5200 from all fwmark 0x80000/0xff0000 lookup local

Fifteen seconds later, on a host that had had no transport for hours:

    * UDP: true
    * IPv4: yes, <public address>:43628

    site0-cp-101  tagged-devices  linux  active; relay "ord", tx 828 rx 2388

`UDP: false` became `true`, the host discovered its own public address for the
first time, and a peer went from silence to an active relayed session with
traffic counted in both directions. Nothing else was changed.

That is the whole fault. Everything else this session chased - the CNI, pod
egress, node membership, userspace networking, the socket bind - was a
consequence of a marked reply packet being routed to a table that could not
deliver it locally.

### A node's tailnet address does not survive a reboot

The cluster nodes join as **ephemeral** devices, which is what the auth key
mints. An ephemeral device is deregistered when it goes offline, so a node that
reboots comes back as a new device with a **different tailnet address**.

That is the right default - it stops dead nodes accumulating in the tailnet -
but it means no tailnet address of a node may be written down, pinned in
config, or referenced by anything that outlives a reboot. The hypervisor is
the opposite case: it is not ephemeral, and its address is stable enough that
the config holds it today. Noticed while reading the device list for another
reason, not by anything failing yet.

### A fix landed, and the workaround it replaced stayed in front of it

The scale-up plan was blocked twice by the same defect, once genuinely and once
by its own stopgap.

`data.talos_cluster_health` was scoped to `local.node_ips` - the nodes the
config _asks for_ - which is fully known at plan time, so raising
`control_plane_count` made it read against two addresses with no machine behind
them and spend the full ten-minute read timeout producing nothing. The stopgap
was a check at the top of `contractor plan` that compared the config's count
against the state's and refused immediately, so a wasted ten minutes became a
fast, explanatory failure.

That was the correct trade at the time. #118 then fixed the cause - the gate
depends on the VMs, and OpenTofu defers a data source read to apply time when
something it depends on has pending changes - and **the stopgap was not
removed**. So `contractor plan` still refused before `tofu` was ever invoked,
which meant the fix was never exercised: the first pull request that raised the
count got the old refusal from a repository that could already answer.

The refusal also carried a claim in its error text - that this was "the one case
where a plan genuinely cannot answer the question" - which was repeated in
`CLAUDE.md`. It was never a property of the tool, only of one line of scoping,
and it is exactly the kind of confident sentence that discourages anyone from
looking. Both are corrected.

**The generalisation.** A workaround is written to be conspicuous and a fix is
written to be invisible, so the fix is the half that gets landed and the
workaround is the half that gets left. When something is added because a defect
exists, the entry that records the defect should name the workaround too, so
closing one is a prompt to delete the other. Nothing here catches it
mechanically: the two lived in different files, both tested, both passing, and
between them the estate had a capability it refused to use.

### Converge could not take over, because its own second phase wrote local state

The scale-up was merged and the converge fired on the merge, which is the half
of the acceptance test this tier exists to prove. It reached take-over and halted:

    PHASE 2 : OVERLAY
      [ok] auth key minted; the tailnet policy auto-approves this subnet
    PHASE 3 : VERIFY
      [ok] Proxmox API reachable
      [ok] node subnet reachable - the path to this estate works
    PHASE 4 : ATTACH
      [FAIL] HALTED: local state already exists at .../terraform.tfstate,
             so this workspace is mid-ignition rather than detached.

The state file was written thirty seconds earlier by the Overlay phase in the
same run. `tofu init` in the cluster directory configures the local backend,
the apply writes `terraform.tfstate` beside it, and take-over then refuses -
correctly, since local state normally means an ignition that never reached
Migrate and attaching on top of it would leave two states describing one
estate. **Nothing before take-over may touch tofu at all**, and `ConvergePhases`
ran Overlay second.

Three things kept this invisible.

**Converge had never reached take-over.** Every previous attempt failed at Verify,
for the unrelated overlay-transport reasons recorded above. The ordering was
wrong from the moment take-over was introduced and no run had ever got far enough
to find out.

**Each phase was correct alone.** Overlay works, take-over works, and their tests
pass. The defect existed only in the order, which nothing asserted.

**The comment describing `ConvergePhases` had drifted onto `PlanPhases`.** It
said, accurately, that a converge "begins with attach". It sat above the wrong
variable, and the variable it described had no comment of its own, so the
sequence and its stated contract disagreed in plain sight.

**Overlay does not belong in a converge at all**, which is the fix rather than
a reordering. The tailnet key it mints is consumed by exactly one thing - the
vars file the hypervisor playbook reads - and a converge deliberately does not
run the hypervisor phase. So every converge minted a live credential nothing
would use. `PlanPhases` already omitted it, with the reason written down:
minting a key is a side effect, and that sequence has none.

**That is also the answer to a plan reporting `1 to add` every single time.**
The key was created in a local state file that take-over then refused to touch and
Sterilize deleted, so it was never recorded anywhere that outlived the run.
Every converge saw an empty state and planned to create it for the first time.
It looked like noise worth suppressing. It was the symptom, and suppressing it
would have hidden a converge minting an orphan credential on every merge - the
reason to keep reporting a thing that always happens is that the day it stops,
or changes shape, is the day it matters.

**And it leaked.** Overlay applied through `run.Tofu`, which streams whatever
tofu prints; the resource's `description` is built from the site's name, so a
vault value went into a public Actions log. `run.TofuApply` had the discipline
already and this call did not use it. Third distinct path for the same class -
after a resource description in a converge and `for_each` keys in a plan - and
the first two fixes were both to the caller rather than to the helper that made
the wrong thing possible.

**The building code that follows from this**, in
`tests/go/repo/converge_order_test.go`: nothing may run tofu before take-over in
any sequence that contains one; `run.Tofu` may only ever run `init`; and every
phase a sequence names must have a source file named after it, so no phase can
be silently exempt from the first two.

The second of those was written wrongly first. It searched each `run.Tofu` call
for a literal `"apply"` argument - and the call that caused the leak passes
`args...`, built elsewhere, so the check passed against the unfixed code. It was
only caught by breaking the fix and watching for red, which is the whole reason
that step is not optional.

### The gate stood behind the delivery, in the one place nothing else guards

`pre-commit` installs a hook repository - clones it and builds its environment,
which executes setup code - **before it runs any hook**. So a guard implemented
as a hook always reports after the download it exists to prevent, however early
it is ordered and whatever `fail_fast` says. That is why the guard moved to
`githooks/pre-commit`, which git invokes before pre-commit exists in the
picture at all.

The CI half was missed. The Format lane's first act was `pre-commit run
--all-files`, so seven third-party repositories were fetched and their setup
code executed on the runner before anything could object - and the only thing
that could have objected was a hook, which by then was too late by
construction. A pull request adding an unapproved supplier would have run it
before any check said no.

The lane now runs `security guard-deliveries -before-install` first, which
answers only the question that can be answered with no cache - is every
configured repository approved - and refuses before `pipx` is installed.

Two things worth keeping from this. **Ordering was the whole property**, and a
test asserting the step exists would not have noticed it moving; the committed
test asserts it comes before everything that fetches or executes. And the guard
was correct on a workstation and absent in CI for the same reason it was
written - the reasoning was about one machine, and nobody asked the same
question about the other.

### The role was named after a department, not a place

`security` was three programs collapsed into one role, and the name came from
the org chart rather than from the site. It is `gatehouse` now: a place where
things are checked in and out, which is what the program actually is.

The verbs stayed verb phrases and the program became a noun, which is the
distinction worth keeping - a gatehouse is somewhere, guarding a delivery is
something done there. `guard-suppliers` became `guard-deliveries` for the same
reason: a supplier is a party, a delivery is the thing that turns up at the
gate and gets refused. The list of who may deliver keeps its name,
`approved-suppliers.yml`, because that one really is about the parties.

Renaming an established component is normally its own deliberate piece of work
and never folded into unrelated changes. This one was folded in on purpose: the
component had not been merged yet, so the cost was a `git mv` and a `sed`
rather than a rename across the history of a thing people already reference.

The rename missed one file: `.github/workflows/estate-canary.yml` kept its old
name and job id (`canary:`) through the whole `security` -> `gatehouse` change,
because the workflow content was updated by patch (the agent cannot write
`.github/workflows/`) while the file's own identity was not part of that diff -
nobody was looking at the filename, only at what it invoked. Caught by the
user, not by anything automated, which is worth saying plainly rather than
folding into the paragraph above: nothing here checks that a file's name still
describes what it does after a rename, and this is the second time in one
epoch that gap has let something through - the `signedpush`/`security`/
`survey`/`contractor` split had the same shape with build artifacts instead of
names.

Renamed to `gatehouse-patrol.yml`, job id `patrol`, matching the verb the
workflow actually invokes. "Canary" stays in the header comment as the name for
the PATTERN - a dead-man's-switch watched from outside - because it is a real
term of art and the rule that a theme must never obscure one cuts both ways:
it protects "converge" and "kubeconfig" from being renamed away, and it
equally means "canary" should not vanish from the prose just because the noun
naming the workflow changed underneath it.

### The gate only worked from one directory, and the test said it was fine

The delivery gate reads `.pre-commit-config.yaml` and
`scripts/approved-suppliers.yml` by relative path. The git hook runs it from
the repository root, so that worked and nothing recorded that the working
directory was an input.

CI runs it as `go run -C scripts/gatehouse .` - each program is its own module,
so there is nothing at the root to resolve a package path against - which puts
the working directory inside the module. The gate failed with "no such file or
directory" instead of a verdict, on the pull request that introduced it.

The test written to keep that step wired asserted the step exists and comes
before anything that downloads. Both were true. Neither says the command can
run, which is the third time in a week that distinction has cost something. The
guard now finds the checkout itself and stops caring where it was invoked from,
and the test for that is in the program's own package, where a counterexample -
running outside a checkout at all - is an ordinary case.

### GitHub's squash trailer tripped the rule against self-attribution

`no-self-co-authorship` refuses a `Co-Authored-By` trailer naming the model,
because the harness adds one by default and Claude is the author here rather
than a co-author.

Squash-merging a pull request whose commits have more than one author makes
GitHub author the squash as whoever merged and record every other contributor
as a co-author. So the squash of #163 carried
`Co-authored-by: fensberg-claude[bot]`, which the rule read as
self-attribution. It is not: the App is being credited for commits it really
did write, on a commit it did not author, which is what the trailer is for.

The cost is what makes it worth recording. `non_fast_forward` applies to every
branch here, so that commit cannot be rewritten by anybody - the rule failed on
every branch containing it, with no way to fix the commit. A rule that can be
tripped by something nobody can edit has to be right the first time.

A `[bot]` account is exempt now. That does not reopen what the rule is for: the
harness's trailer names a user-shaped identity, never a `[bot]` account, and
the test suite asserts both directions.

### Three answers to "which Kubernetes is this", none of them agreeing

`kubernetes_version` sat inline in `talos.tf` as a bare `"1.31.1"` - no
comment, no `renovate:` annotation, not in `versions.env`. The line directly
above it, `talos_version`, carries an essay and a renovate line, which is what
made the omission look deliberate rather than forgotten.

It was five minors stale. Talos v1.13.9 defaults to Kubernetes 1.36.3 and
supports six minors back, so 1.31 was the oldest version the platform carrying
it would install at all, and outside upstream Kubernetes' own patch window
entirely - confirmed from `constants.go` at the pinned tag rather than assumed.

Two more numbers disagreed with it. `versions.env` said `KUBECTL_VERSION=v1.34.11`,
and `install-dependencies.sh` sourced that file and then threw the value away:

    KUBECTL_VERSION="$(curl -fsSL https://dl.k8s.io/release/stable.txt)"

So the workstation installed whatever upstream called stable that day, the
runner image honoured the pin, and the cluster ran a third number. kubectl
supports one minor of skew; no two of the three were within one. The block
immediately below it is titled `talosctl (pinned)` and always did it correctly,
which is the tell that this was an oversight rather than a decision. Recorded
as #178.

**The timing is the part worth keeping.** #97 means a Talos image change cannot
reach a running estate, and changing a control plane's Kubernetes version is an
upgrade rather than an apply - epoch 05's work, which does not exist. So the
only cheap moment to move either number is between a demolish and a
break-ground. That is exactly the window the Talos v1.13.8 -> v1.13.9 bump used,
for the same reason, and this one follows it. Igniting on 1.31 would have meant
the estate carried an out-of-support control plane until epoch 05 was built to
move it - a cost measured in epochs, incurred to save one line.

Three guards, each verified by reintroducing the defect: kubectl stays within a
minor of the cluster, `kubernetes_version` has to be findable in the locals
where versions are read, and no `*_VERSION` in the installer may be reassigned
from a command substitution after `versions.env` has been sourced. The last one
is the general form: sourcing a pin and then overwriting it is worse than not
pinning, because the file still claims to be the single declaration.

### The epoch-01 defect batch, and what each one taught

Seven issues closed together before the ignition acceptance test, on the
reasoning that a rebuild is the only free moment for anything that cannot reach
a running estate. What follows is what each cost to find, not what each was -
the issues carry that.

**The banner read the config; the teardown reads state (#93).** `demolish`
named three machines while five would have gone, because the banner was built
from the rendered config and `tofu destroy` works from state. It under-reported
in the reassuring direction, at the moment somebody decides whether to proceed
with something irreversible - and config and state disagreeing is not an edge
case here, it is the situation a teardown is most often reached for. The banner
now says which source it is from, and the machine list is re-stated from
`tofu state list` immediately before anything is destroyed. Deliberately
non-fatal: being wrong about the count is worth reporting, not worth stranding
an estate mid-teardown for.

**Proxmox appends its own SNAT rule on every apply (#96).** There is no
iptables task in the playbook - `--snat 1` on the subnet is what installs the
rule, and applying the SDN configuration again adds another copy. Ten runs, ten
identical rules. The fix is a task that collapses them to one rather than a
conditional apply, because the apply has to stay unconditional and a rule set
that converges is true regardless of which layer appended the copies.

**Setting a sysctl and never checking it held (#151).** The playbook set
`net.ipv4.ip_forward=1` and the estate advertised a subnet route it could not
serve. Only Tailscale's own health output knew. The value now goes to a
playbook-owned file under `/etc/sysctl.d/` rather than the shared
`/etc/sysctl.conf`, and - the part that actually closes it - the playbook reads
`/proc/sys/net/ipv4/ip_forward` afterwards and fails if it is not 1. Which file
wins stops being a question worth reasoning about once the answer is checked.

**A converge minted a route-approving key nothing would read (#138).** The
hypervisor's tailnet key expires in an hour, which is what makes a leak
survivable; the consequence was that every untargeted apply saw it as gone and
replaced it. A converge never runs the hypervisor phase, so every converge
created a reusable, pre-authorized, `tag:homelab-router` key and dropped it.
It is conditional now - `count` driven by a variable only the Overlay phase
sets - so it exists across the window that needs it and the next untargeted
apply **revokes** it. Revoked is a state Tailscale enforces; expired is one it
merely records. Lengthening the expiry would also have stopped the churn, by
trading away the property that made the leak survivable, which is the wrong
direction.

**The Health phase never asked etcd anything (#137).** The three-to-five
scale-up passed every check it has while nothing asked whether the two new
members voted. Three to five moves quorum from 2-of-3 to 3-of-5, which is a
gain in fault tolerance only if all five are healthy voting members - two that
are registered and unwell leave three good members against a quorum of three,
so the next single failure loses quorum permanently. A cluster _less_
fault-tolerant than the one it replaced, reported as a successful scale-up.

The converge had no way to ask: `talosctl` was pinned in `versions.env` and
installed on a workstation, and the runner image carried op, tofu, age, rclone,
kubectl and jq. It carries talosctl now, from the same pin.

Two things worth keeping from writing the check. `talosctl etcd members` has no
structured output mode, so the table is the interface - and the first parser
counted whitespace-separated fields, which puts `LEARNER` at index 7 in a
header containing `PEER URLS` and `CLIENT URLS` and at index 5 in every row. It
matched nothing and reported "a header and no members" against perfectly good
output: a check that fails a healthy cluster, which is a worse defect than the
one it was written to fix. It parses by header offset now. And a missing
`LEARNER` column is refused rather than read as "no learners", because not
knowing and nothing being wrong must not look the same.

**`main` stops being wrong after a failed converge (#130).** Branch protection
cannot fix this - required checks run before a merge and the converge runs
after it - so the answer is not to prevent the merge but to stop `main` being
wrong afterwards. The contractor already knew which case it was in and exits 2
when the estate is provably untouched and 1 when something was written or it
could not tell. That verdict is now recorded per site and read by a separate
`aftermath` job: exit 2 everywhere opens a revert as a pull request, anything
else opens a P1 issue and reverts nothing.

The asymmetry is the point. A blind revert is a machine that destroys
infrastructure in response to a flaky failure: fail while creating the fourth
of five machines and reality is four, so reverting the config to three makes
`main` wrong in the other direction and the next converge plans a destroy. A
missing verdict counts as "not known" for the same reason.

The job is separate and GitHub-hosted deliberately. The converge job holds the
vault token and reaches real infrastructure; it stays at `contents: read`. The
job that can write a branch cannot reach the estate.

**A change can merge with no plan, and now says so (#156).** Making `Plan
site0` required would deadlock this estate: the runner is a pod inside the
cluster, so no plan can be produced precisely when the pull request rebuilding
it needs to merge. That is the same circularity epoch 01 is built around,
applied to the gate rather than the tooling. So this is visibility - a comment
when the plan job ended as anything other than success - because an absent
comment currently looks identical to a change nobody thought needed one.

**One more, found by the guard rather than by looking.** `intendedWorkflow` in
`tests/go/repo/patches_test.go` built its scratch tree from the single workflow
being asked about, so a patch touching two workflows failed with "No such file
or directory" for the other and was reported as stale. The patch was fine; the
helper was incomplete. A helper that blames the thing it is checking is worse
than no helper.

### A changed file is not a changed kernel, and the difference bounced the overlay

The first ignition attempt after the defect batch halted at Verify on an
unreachable SDN gateway. The SDN was fine - `ip -br addr show vnetint` showed
it UP with the gateway address, and the playbook's own check three tasks
earlier had confirmed the gateway answered on the host itself. The path over
the overlay was what had gone.

The cause was the sysctl change made in the same batch. `ansible.posix.sysctl`
reports `changed` when it writes an entry to `sysctl_file`, whether or not the
live value moved - and moving these entries to a playbook-owned file under
`/etc/sysctl.d/` meant the first run on any host wrote three entries into a
file that did not exist yet. All three reported changed, on a host whose kernel
was already exactly right.

Two things were keyed off that:

- the report **"IPv6 forwarding was on and has been turned off"**, which was
  simply untrue, and
- a **`tailscaled` restart**, which withdrew the advertised subnet route
  seconds before Verify probed across it with two ICMP packets and no
  patience.

So the playbook bounced the overlay for no reason and the next phase failed on
the consequence. The estate was never in a bad state; the run tore down cleanly
and sterilized, which is the failure path working.

**Two fixes, and the second is the more general one.** The live value is read
from `/proc` before anything is set, and the report and the restart are keyed
off that rather than off the module's `changed` - so the file is just where the
value is persisted, and only a kernel that was actually wrong triggers
anything. And when a restart genuinely is warranted, the playbook now waits for
`tailscaled` to report `Running` before finishing, bounded at a minute. That
sentence already existed in the report's own text - "restart tailscaled ...
before expecting the overlay network to recover" - and nothing enforced it.

The shape is worth naming, because it is the second time in one batch: a
mechanism that reports on itself rather than on the world. The `#151`
assertion added in the same change reads `/proc` for exactly this reason and
passed correctly on this run. The IPv6 tasks beside it were still trusting a
module's opinion of its own file.

### Three laws, and what each one can see that the others cannot

Asked how to stop "stupid tests", the honest starting point was that the
existing checks were all sound and still left a hole. Each catches a specific
shape - a helper tested while its wiring is deleted, an assertion satisfied by
prose, a test reading machine state - and nothing asked whether a new test had
been examined at all. That is how six guards went in unproven.

**Law 1, `tests/coverage-exemptions.yml`.** Every uncovered function is
declared, per file, with the count exact rather than a ceiling, and naming the
tier that reaches it. The coverage baseline is one number over a growing
program: it catches a collapse and misses drift, which is how it came to sit at
24.5 while the real figure was 34.1.

**Law 2, ledger completeness.** Every guard in `tests/go/repo` is either proved
by `tests/mutations.yml` or declared unprovable with a reason. The ledger
worked and was useless, because nothing required anything to be in it.

**Law 3, `tests/logic-mutations.yml`.** Break a decision in the shipped
program; something must go red, and it must be the named test.

The third is the one that is not redundant, and the reason is worth stating
precisely. **Coverage proves a line ran. It proves nothing about whether
anything looked at the result.** A test that calls a function, ignores what it
returns and asserts nothing gives full coverage and no protection, and every
other check here is blind to it: the baseline sees an unchanged total, the
exemptions file sees a covered function - which it is - the repository-file
ledger covers guards over files rather than Go logic, and the change detector
sees a function reachable from non-test code.

Demonstrated rather than argued. `TestJudgeEtcdRefusesALearner` was replaced
with a version that parses the members, calls `judgeEtcd`, and asserts nothing:

    _ = judgeEtcd(members, 5)

It passes on its own. Coverage is unchanged, so Law 1 is satisfied. Law 3
fails, naming the decision and what breaks in the estate if nothing notices -
a member that joined and does not vote, reported as a successful scale-up.

Two things deliberately left out as redundant. Per-line or per-diff coverage is
finer than Law 1 but has the same blind spot at higher resolution: it still
only proves execution. And "every test must contain an assertion" is real but
near-zero yield, because a test with no assertion survives every mutation and
Law 3 already catches it.

Scoped to the decisions rather than the whole program. Most of
`scripts/contractor` shells out to tofu, ansible and kubectl - plumbing, mapped
to the e2e and integration tiers by Law 1, and mutating it would prove nothing
a real run does not. What Law 3 covers is the logic that was extracted so it
_could_ be tested hermetically, which makes it the check that confirms the
extraction was worth doing.

### The audit: proofs that lived in a terminal, and a floor ten points low

Asked at the end of the epoch whether the work had actually been test-first,
the honest answer was no. Code first, every time. Three specific findings, and
the second is the one worth keeping.

**Where writing the test second cost something.** The `talosctl etcd members`
parser was written counting whitespace-separated fields, which cannot work
against a header containing `PEER URLS` and `CLIENT URLS`. The test caught it
on the first run, so nothing shipped - but written from the real output shape
first, that parser would never have existed at all. The cost was an iteration
rather than a defect, which is the cheap end of this and not an argument that
the ordering does not matter.

**The mutation ledger was built in this epoch to stop proofs being lost, and
then six were lost.** Six guards were verified by hand - written, then the
thing they guard broken, the failure read, the break undone - and none of those
proofs was committed. The ledger had seven entries and not one of them came
from the session that built it. Five have been added retroactively; the sixth
arrives with the branch that carries its guard.

The lesson is not "remember to add ledger entries". It is that a mechanism
which depends on the person who built it remembering to use it has the same
failure mode as the rule it replaced. Recorded as such rather than as an
oversight.

**The SNAT dedupe had no committed test at all.** Its logic was proved against
a stub `iptables` in a scratch directory - ten rules to one, idempotent on
re-run, unrelated rules untouched - and thrown away. It now runs the task's own
`cmd`, extracted from the playbook rather than copied, so a test that passes
against a copy while the playbook ships something else is not possible.

**The coverage floor was ten points below the measured figure**, 24.5 against
34.1. A third of the coverage could have gone without the gate saying anything.
Raised to 34. A floor that far below the floor you are standing on is not a
ratchet, it is a number.

**What none of this enforces is ordering.** Nothing observable distinguishes a
test written before its code from one written after, once both are in the same
commit. What is enforceable is that code arrives covered, or arrives with a
declared reason why it cannot be - which is the property that actually prevents
a regression, and the one the next epoch should make law rather than habit.

### The workstation took a door into a sealed room

Three ignition attempts halted at Verify on an unreachable SDN gateway, with
the SDN provably fine: `vnetint` UP with the gateway address, and the
playbook's own check confirming the gateway answered on the hypervisor itself.

The cause was `--accept-routes` on the workstation, added with this reasoning:

> so the node subnet is reachable over the overlay rather than only from the
> hypervisor's own LAN

**That premise is false.** The node subnet lives in an EVPN VRF - a separate
routing table - and it has no route back to the tailnet. Three measurements,
each one settling a hypothesis the previous one had failed to:

    ip route get 10.10.10.1 from <workstation> iif tailscale0
      -> dev vrf_internal        not "local ... dev lo": handed into the VRF,
                                 never offered to the local table at 32765

    ping -I 10.10.10.1 <workstation tailnet address>
      -> bind: Cannot assign requested address
                                 the address cannot be a source outside the VRF

    ip vrf exec vrf_internal ping -I 10.10.10.1 <workstation tailnet address>
      -> binds, 0 received       inside the VRF there is no route to the tailnet

So traffic sent over the overlay arrives at the hypervisor, is handed into the
VRF, and nothing comes back. The advertised route is a door into a sealed room.

Accepting it did not add a path, it **replaced** the working one. tailscaled's
table is consulted at rule 5270, ahead of the main table at 32766, so the
overlay route won over the LAN route this workstation already had by sitting on
`vmbr0`. Turning `--accept-routes` off restored a 0.1ms LAN path immediately -
the workstation is a VM on the hypervisor's own bridge, so the door was next
door the whole time.

The record already contained the right instinct, one section away, and nobody
joined it up: "Running the button from a machine on the hypervisor's own LAN
removes that dependency and leaves the overlay network for remote access, which
is what it is actually for."

**Three wrong diagnoses preceded the right one**, and the pattern in them is
worth more than the answer. Each was reasoning from what the code implied
rather than from what the machine reported: that a queued CI run was harmless
because its steps were gated; that a `tailscaled` restart had caused it; that
the devbox had never accepted the route. The three commands above took a minute
and settled what an hour of inference had not. When the question is "what is
the network doing", ask the network.

The workstation still joins the tailnet. That is what makes the hypervisor's
API reachable when the LAN is not, and a direct peer address is not a subnet
route, so none of the above applies to it.
