# homelab

Infrastructure-as-code for a self-hosted homelab: Proxmox hypervisor -> Talos
Linux control plane -> Flux-managed workloads. Provisioned with OpenTofu and
Ansible, secrets brokered by 1Password.

## How this project is organized

Work happens in **epochs** — bounded phases with their own branch, PR, and
written record. Before starting or resuming work, read
[`docs/epochs/README.md`](docs/epochs/README.md) for the current state of the
world and links to every prior epoch's decisions.

The three tiers below are also the epoch boundaries:

| Tier        | Path                                                            | Executed by                      |
| ----------- | --------------------------------------------------------------- | -------------------------------- |
| Ignition    | `management/`                                                   | Locally, by a human (the button) |
| Abstraction | `modules/`                                                      | Consumed by the tiers below      |
| Workload    | `modules/applications/`, and a block in each site that runs one | GitHub Actions + Flux            |

## Node, site, estate

Three words that get used precisely here, smallest to largest. They are not
interchangeable, and the boundaries between them are where isolation decisions
get made.

| Term       | Is                                                                                                                   | Shares                                              |
| ---------- | -------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| **Node**   | One Proxmox machine                                                                                                  | Everything with its site                            |
| **Site**   | One cluster, one `/16` picked by its `octet`, its own control plane and its own database                             | The fleet plane with every other site in the estate |
| **Estate** | Every repository under one GitHub organization, and the vault, break-glass key and object storage account they share | Nothing with another estate                         |

**A site is an isolation boundary; an estate is a blast radius.** Sites do not
share a database password, precisely so that compromising one does not reach
the others - the backup recipient is the exception because it is a public key
and sharing it costs nothing. But every site in an estate does share the fleet
plane: one repository drives them all through Flux, one vault holds their
secrets, one break-glass key decrypts their backups.

**So a second estate is not a bigger version of a second site.** It is a second
copy of the whole apparatus - its own organization, its own repositories, its
own vault, its own break-glass key - and it is what you want when the isolation
has to be total rather than merely per-cluster. Adding a client is normally a
new _site_, which is the cheaper model and the one
[`02-abstraction.md`](docs/epochs/02-abstraction.md) is designed around.

Anything scoped to the estate rather than to one site is **organization-scoped**
by construction, because the organization is what bounds the estate. That is
the rule that decides where a shared credential belongs: `organization`,
`source_control` and `state_backup` sit at the top of the config for the same
reason the runner's GitHub App is installed on the organization rather than on
a repository.

## Tiers, and the one cluster they share

The three tiers are directories and epoch boundaries. They are **not**
deployment stages, and conflating the two is a mistake this repository has
already made once in CI.

| Tier        | Path                    | What it is                        | Staged? |
| ----------- | ----------------------- | --------------------------------- | ------- |
| Ignition    | `management/`           | The cluster itself - the platform | **No**  |
| Abstraction | `modules/`              | Reusable definitions              | n/a     |
| Workload    | `modules/applications/` | What runs on the platform         | **Yes** |

**`site0` is one cluster, and it hosts both staging and production
workloads.** It is a development platform being built so that real production
workloads can be deployed onto it. An application keeps its settings for each
environment in its own directory (`modules/applications/<name>/staging/`,
`.../production/`), and a site's block for it says which of them that site
runs: two sets of settings landing on the same hardware, separated by
configuration rather than by cluster.

**The management tier therefore has no staging or production form.** There is
one platform. A converge either changes it or does not; there is no staging
copy of it to change first. Anything that labels a management operation
"staging" or "production" is borrowing a word from the tier above and will be
wrong the moment a production workload lands on the same cluster - a job
labelled `staging` would be the one restarting a control plane that production
depends on.

### The three GitHub environments

Each holds the credential for one thing, and none overlaps another:

| Environment   | Holds the credential for                         | Triggered by                 |
| ------------- | ------------------------------------------------ | ---------------------------- |
| `management`  | the platform itself - `contractor converge-site` | merge touching `management/` |
| `integration` | the test tiers that need a real estate           | nightly, or dispatch         |
| `estate`      | the estate itself - `lawyer converge-estate`     | merge touching it, nightly   |

Each is declared in `management/estate/repository/environments.tf` and handed
to a job on `main` and on no other branch;
`policy/conftest/rules/plan_environments` refuses one that is not, and a
workflow that names one nobody declared (#829).

`management` is an environment of its own deliberately: it holds the job with
the largest blast radius in the repository. Its secret is scoped to match:
the site's own service account, with read and write on `site0` and read on
`site0-shared` and `estate-shared`, and nothing else. The contractor refuses a
token that can see more (`scripts/details/vaults`).

**None of them needs a reviewer.** Every job naming an environment runs from
`main` or on a schedule, never from a pull request: a pull request's plan runs
on GitHub's runner against the as-built record and holds no credential (#554).
So the only thing that reaches the estate is a merge, and the pull request's
approval is the only gate.
`policy/conftest/rules/pull_request_runners/pull_request_runners.rego` refuses
any pull-request job on the estate's runner, and
`policy/conftest/rules/pull_request_keys` any job a pull request or the
merge queue runs that holds more than read access: a permission that
writes, a secret, an environment (#1104). What such a job reports goes in
its run's summary, which needs no token.

## Invariants

These hold across all epochs. Changing one is an epoch-level decision that
belongs in an epoch record.

- **No secret ever lands in git.** Secrets live in 1Password, one vault per
  scope (`estate`, `estate-shared`, `<site>-shared`, `<site>`; see epoch 02),
  and are materialized at runtime by `op inject` into gitignored files.
  Everything rendered is wiped by the Sterilize phase.
- **No ClickOps, with one honest floor.** Anything a human would otherwise
  click — Proxmox SDN, overlay route approval, storage buckets — is codified.
  The floor is that credentials issued by third-party consoles (source control
  token, overlay OAuth client, object storage tokens) cannot themselves be
  automated, and the tailnet policy is set up once per tailnet rather than per
  deployment. The age backup keypair sits on that floor for a different
  reason: it _could_ be automated, and must not be. Its whole job is to
  survive this automation being compromised, so a key this program generated
  and stored somewhere this program can read would foreclose the property in
  the same breath as creating it. Generated once for the estate with
  `age-keygen -pq` — one post-quantum break-glass key, not one per site — and
  never referenced by OpenTofu, which `policy/semgrep/breakglass-opentofu.yml`
  enforces.

  Everything below that floor is generated: the state database password is
  created by build-site and written to 1Password, because the rule that decides
  is where a secret ends up. A secret that becomes a resource attribute is
  written into OpenTofu state, so a leaked state file yields a live credential;
  those are ours to generate. A secret that only configures a provider never
  reaches state at all. See `docs/tailnet-setup.md`. Everything past that floor
  is code.

- **Ignition is local-only; convergence is not.** These are two different
  operations and conflating them is what made the button a first-run tool
  without anyone noticing.

  _Ignition_ builds the cluster that later runs CI-driven deploys, so it
  cannot depend on that cluster. It stays local. Do not move it into GitHub
  Actions.

  _Convergence_ applies a config change to an estate that already exists. The
  circular dependency ignition has does not apply - the cluster is already
  there, holding the state - so a converge may run wherever it can reach the
  estate, including on the self-hosted runner inside it. `contractor converge-site`
  attaches to the state in Postgres instead of starting from an empty
  workspace, never runs Migrate, and never destroys on failure.

  The distinction is load-bearing rather than pedantic. After a successful
  ignition, Sterilize removes both the local state file and `backend_pg.tf`,
  so a second `build-site` run starts empty, plans to create every VM again, and
  would copy that empty state over the real one with `-force-copy`. Changing
  `management/` had no supported path at all until converge existed.

- **Declare the vendor three times, and make them agree.** The code implements
  one vendor per concern; the config declares one in `provider`, where it is
  reviewable in git; and the 1Password item attests one in `vault_provider`,
  travelling with the credentials themselves. `registry.tf` asserts all three
  match. Checking only the first two compares files that always change in the
  same commit, and cannot see the failure that matters - a vault item whose
  contents were swapped for another vendor's credentials. A shape check on the
  access key catches the careless version of that, where nobody updated any
  declaration at all. Portable concerns, like source control over plain git,
  carry none of this.
- **Name things by function, never by vendor.** Config keys, 1Password paths,
  and file names describe what a thing does; the vendor lives in the value or in
  a file header. `source_control.repo_url`, not `git.github_repo_url`. The one
  place this cannot reach is Terraform resource names — `tailscale_tailnet_key`
  is irreducibly vendor-specific — so the abstraction lives at the config and
  secrets layer. That keeps the _OpenTofu_ half of a vendor swap small: 60 lines
  in `overlay-network.tf` plus a provider block. It does **not** make the swap
  small overall — `hypervisor-prep.yml` carries ~50 Tailscale-specific
  references (repo key, install, `tailscale up`, route advertisement, re-auth
  handling), and that is where a real overlay migration would be spent. See
  `docs/epochs/02-abstraction.md`.
- **Fail closed: prefer worthless over unreachable.** Wherever there is a
  choice between making a compromise unlikely and making what is compromised
  worthless, take worthless. A safeguard that lowers the probability of theft
  is the weaker answer; one that lowers the value of the thing stolen is the
  stronger, because it keeps holding after the safeguard has failed and after
  whoever was relying on it has stopped paying attention.

  This is the general form of the two rules below it, which are the same idea
  applied to specific cases: state is encrypted at rest so a leaked state file,
  WAL archive or base backup is ciphertext rather than credentials, and backups
  are encrypted to an age _recipient_ rather than a passphrase so the
  automation can write backups it is unable to read. Neither tries to prevent
  the file being obtained. Both make obtaining it achieve nothing.

  In practice this decides design arguments in a specific direction. Narrow
  what a credential is permitted to do before hardening where it is kept: a
  token whose worst use is noisy, reversible and contained is a better answer
  than a better-guarded token that can do real damage. When two designs are
  being compared, state each one's worst case and its actual likelihood rather
  than asserting that either is secure - a worst case nobody has written down
  is a worst case nobody has weighed.

- **A rendered credential is transient, and that is the safeguard.** The
  kubeconfig is written on demand and removed by Sterilize. Its short life is
  the protection, not an inconvenience around it, so nothing may trade that
  away for convenience: do not keep it between uses, do not reuse an existing
  copy rather than regenerating one, and do not put `KUBECONFIG` in a shell
  profile or anything else that assumes it persists. A command that prefers a
  stale credential on disk over minting a fresh one has swapped the safeguard
  for two saved seconds.

  The supported form is `contractor kubeconfig -site <site> -- <command>`,
  which renders into a mode-0600 file outside the repository, runs the command
  with `KUBECONFIG` pointing at it, and removes it on every exit path including
  a signal. `contractor kubeconfig` with no command still writes into the
  workspace for the cases that need a file, and says so.

- **Deletion is not the security property; being worthless is.** Sterilizing
  the workspace assumes the delete happened and that nothing copied the file
  first. So the Backup phase never writes plaintext state to disk at all - it
  pipes `tofu state pull` straight into `age` and wipes the buffer - and state
  is encrypted at rest with OpenTofu's own state encryption, keyed from
  1Password. The whole `encryption` block is carried in `TF_ENCRYPTION`, set by
  build-site before the first phase, so nothing in git reveals the scheme or the
  key and a bare `tofu` run cannot read state at all. That is the lock, not a
  side effect - and it matters more than protecting the local file, because the
  state _is_ the Postgres database, which CloudNativePG streams to object
  storage continuously under nothing but gzip. Encrypting the state makes the
  WAL archive and the base backups ciphertext too. See
  [`docs/state-and-secret-rotation.md`](docs/state-and-secret-rotation.md) for
  what a leaked state file exposes, the manual cutover for an estate that
  already has unencrypted state, and the rotation runbooks for everything
  encryption cannot cover.
- **State migrates local -> Postgres, and is backed up twice.** The first
  apply runs on local state; once the cluster hosts Postgres, state moves
  there and the local copy is destroyed. CloudNativePG streams WAL and base
  backups to object storage for point-in-time recovery, and the Backup phase
  writes a standalone age-encrypted state dump **to a bucket of its own**. Both
  are needed: the database backups restore into a running cluster, but
  rebuilding that cluster needs the state held in the database. The standalone
  dump is what breaks that circle after a total loss.

  They are two buckets rather than one prefix because R2 tokens scope per
  bucket and cannot separate write from delete, so sharing a bucket meant
  sharing a credential - and the credential that lives permanently in a cluster
  Secret could delete the copy that exists to survive that cluster being lost.
  It also meant `demolish-site` destroyed the state dumps, because it empties the
  bucket it is about to delete (#94). The bucket layout, and what belongs at
  the estate, site and node levels, is in
  [`02-abstraction.md`](docs/epochs/02-abstraction.md).

- **A run proves the cluster converged before it trusts it.** The Health
  phase sits between Cluster and Migrate and refuses to continue unless every
  node is Ready and counted, every Flux Kustomization and HelmRelease has
  reconciled, and the state database has all the instances it asked for. It is
  there because the first successful ignition was not one: it reported success
  over a database running two of its three instances, because every phase had
  done its own job and nothing was asking the question the phases together
  were supposed to answer. A port that answers is the weakest evidence
  available - it is true from the moment one instance is up. Migrate is the
  point of no return, so the gate goes before it, not at the end.

- **The workspace is sterilized on every exit.** Success or failure, no
  secrets and no state are left on the workstation. On failure the run
  destroys infrastructure _before_ wiping state, so nothing is orphaned.
- **Pin everything.** Actions to commit SHAs, providers to `~>` ranges, Talos
  to an exact version plus Factory schematic ID. Tools with no lockfile of
  their own ecosystem are pinned by version in `scripts/versions.env` and by
  hash in `scripts/deliveries.lock` - a Python tool's whole dependency closure,
  a fetched file itself - and installed only by `scripts/take-delivery.sh`.
  `uv` chooses what the Python tools bring, in `scripts/python/uv.lock`, and
  the lock's Python part is written from that.
  `task order-deliveries` writes the lock (procurement); `security
guard-deliveries` refuses one that disagrees (#416). A `tools:` entry
  whose version `versions.env` does not set yet is approved and not ordered:
  it gets no lock section, so nothing can install it.
  pnpm is pinned there too and nowhere else: `package.json` names no
  `packageManager`, and `pmOnFail: error` in `pnpm-workspace.yaml` makes pnpm
  refuse a version named later rather than download it.

## The button

One entrypoint, a Go program, run from the Linux workstation:

```sh
./scripts/install-dependencies.sh   # once; each commit then keeps the tools at their pins
task start SITE=site0               # builds the contractor and prints the command to run it
GH_TOKEN=$(gh auth token) ./toolshed/contractor build-site -site site0 # the actual run - always run this directly, never through task
```

The token is for the registry: a site's roots fetch the release of the
platform its line in `management/versions.json` names, and the registry wants
a token even for a public package. `task` hands every wrapped verb the one
your GitHub sign-in holds; a direct run has only what the shell has.

**`task start` deliberately does not run build-site itself.** `task` intercepts
Ctrl-C for its own purposes but does not proxy the signal to the process it's
supervising - a confirmed, currently-open upstream limitation
(`go-task/task#1408`). Ignite's own destroy-then-sterilize cleanup on interrupt
only runs if something actually delivers it the signal, so the real ignition run
has to be invoked directly. Every other `task`-wrapped build-site phase
(`render-secrets`, `verify`, `configure-hypervisor`, `backup-state`,
`kubeconfig`, `clean-secrets`) stays safe to wrap regardless, because none of
them can reach the Compute phase - an interrupted one leaves stale secrets at
worst, recoverable with `task clean-secrets`, never an orphaned VM.

**Changing a running estate is `contractor converge-site`** (`task converge`). It
renders, attaches to the state already in the cluster, and applies - the same
phases as ignition minus `hypervisor` and `migrate`, plus `take-over` in front.

Take-over is where the safety lives. It refuses if local state exists, because
that means an ignition stopped before Migrate and this workspace already holds
the authoritative copy. It uses `init -reconfigure`, never `-migrate-state`,
because migration is the verb that copies one state over another. And it
refuses if the backend it took over is **empty**: an init against an empty
backend succeeds exactly as loudly as one against a populated backend, and
applying afterwards would build a second estate beside the first, with the same
names, VM ids and addresses. Nothing can tell those two situations apart from
inside, so it stops.

A converge waits for its own state database to be at rest before it applies
anything. The state is in a database the estate runs, and a merge that
changes that database's manifest restarts it and starts a converge from the
same commit, seconds apart: the converge was mid-apply when the database went
down under it (#690). So after take-over it asks the cluster two things -
unattended, whether Flux has applied the commit it is of in the layer that
holds the database and the layers that one depends on, and then whether
the database has every instance ready with nothing being rolled out, looked
at twice. Take-over's own wait is for a port, which answers while an
instance is on its way down. It does not wait on the layer Flux starts
from: the converge sets that layer's path, and waiting on it once left the
two waiting on each other (#956).

A converge also never destroys on failure. Ignition's failure path tears down
what it built because a half-finished ignition leaves VMs nobody tracks; a
converge starts from an estate that was already running, so answering a
transient failure by destroying production would be exactly wrong.

**Seeing what a change would do is `contractor plan`** (`task plan`). It renders,
copies the estate's state into an encrypted scratch copy, and plans the
converge's own steps against it - settling pending renames first, then one
targeted plan per step, in the converge's order - and prints what would
change, then sterilizes. The steps are declared once, in
`scripts/contractor/steps`, and a pull request's plan against the as-built
record walks the same list, so neither plan can pass a change the converge
would refuse (#497). It is the half of the review a pull request could not
give: approving a diff of HCL used to mean finding out what it meant
afterwards.

**A pull request's plan is made twice when the two differ.** A site runs the
modules of the release its line names, so a change to a module changes
nothing a site runs, and planned as the site runs today it says so. That put
the decision on one pull request and its evidence on another, the one-line
change that moves the site to the new release. So `plan-as-built` plans
again with the modules as they are in the checkout, and the run's summary
shows both: what merging does now, and the whole plan once the site runs this.

**A machine that stands is changed with its release.** The root is read from
`main` and names each provider's version, so a provider's bump alone would
reach the machines ahead of the modules it is for (#1101).
`plan_machines_change_with_the_release` refuses a plan that alters one unless
the same pull request moves the site's line (#1103).

**A plan shows a change to the control plane's size, and it did not always.**
`data.talos_cluster_health` is scoped to the nodes the config _asks for_, which
is fully known at plan time, so raising `control_plane_count` once made it wait
for machines that did not exist yet and time out producing nothing. The gate now
depends on the VMs themselves, and OpenTofu defers a data source read to apply
time when something it depends on has pending changes - so the read moves to
where the machines exist and the plan completes.

The stopgap was a check in `contractor plan` that compared the config's count
against the state's and refused up front, on the stated ground that this was the
one question a plan could not answer. That was never true of the tool, only of
one line of scoping - and the claim outlived the defect. The refusal stayed after
the fix landed, so the fix was never exercised and the estate's own acceptance
test could not get a plan. Describe a limitation as current and name what would
change it; `docs/epochs/01-ignition.md` records both halves.

**It reports structure and never a value.** A plan holds every attribute of
every resource it touches; this repository keeps hostnames, addresses and
credentials out of git on purpose, and the repository is public, which makes an
Actions job summary world-readable by anyone. So the
output is addresses and verbs and nothing else - the same line `check-inventory`
draws between "the reference resolves" and "here is what it resolved to", for
the same reason: the output is most useful exactly when somebody wants to paste
it somewhere. The saved plan file is removed by the phase that made it, and
listed in Sterilize for the run that dies first.

**Tearing it down is `GH_TOKEN=$(gh auth token) ./toolshed/contractor
demolish-site -site site0 -confirm site0`**, run directly for the same
signal-handling reason `start` is. It renders the config first, which is the
credential check rather than a formality - no 1Password session means no
Proxmox token and no hypervisor endpoint, so the command is inert in the
hands of anyone without vault access. `-confirm` must name the site's key a
second time, and the command then asks for the site's real name, which is a
vault value: it is typed at the prompt, never passed as a flag, and a wrong
answer is refused. The key is in every log; knowing the name is knowing
which site this is.
**It does not start if it would lose something.** A teardown is total and
stays total; what protects anything worth keeping is that the teardown is
refused. Before the confirmation, every workload takes a fresh backup, and
then the safety officer (`scripts/safety-officer`) is asked: a program of its
own, which reads what the site holds that should outlive it
(`holds` in an application's `application.json`, and `modules/infrastructure/core.json`),
looks at each copy with a key that can read a bucket and change nothing, and
refuses by name when the newest is older than the asset says it may be. It
has no flag that skips it. A new volume that no `holds` entry names is
refused by `tests/go/repo`.

Interrupting a destroy deliberately does _not_ sterilize: wiping state
part-way through a teardown is how VMs get orphaned, so it waits for tofu to
release its lock and leaves everything in place to be re-run.

**Getting state back is `contractor restore`.** It takes the break-glass
identity on stdin, piped from the estate's vault by the person restoring,
decrypts the latest age backup from object storage, checks that what came back
is state describing something, and pushes it through the encrypted backend. It
refuses if local state already exists. It is the only place in the program
that holds the private half, and no program here reads it from a vault
(`policy/semgrep/breakglass-contractor.yml`). It restores state and stops -
what to do with it afterwards is a judgement call, not a next step.

**Checking the vault is `contractor check-inventory`** (`task check-inventory`).
It proves every `op://` reference in `config/management.tpl.json` resolves and
is non-empty, and reports each one as `ok` / `empty` / `missing` — structure
only, never a value, so the output is safe to paste into an issue or a pull
request.

It is `AssertRenderedConfigComplete` shifted as far left as it goes. That check
compares the template against an already-rendered config, so it can only speak
after Render has pulled every secret in the estate onto disk — correct, and the
most expensive possible moment to learn a field was misspelled. This asks the
same question having written nothing. It earned its place: the template carried
a reference to `op://homelab/source-control/token`, an item that did not exist,
which would have failed every run at Render.

`empty` is the quieter half and the reason the check is not just an existence
test. `op inject` treats a blank field as success and writes an empty string,
so an empty field does not fail Render at all — it surfaces much later inside a
provider as something like "credentials are empty", naming no field.

**Agent commits are published with `task push`** (`scripts/signedpush`), which
is beside build-site and never inside it — different job, different blast radius,
and a bug in a push tool has no business living in the binary that can destroy
the estate. Both are zero-dependency Go for the same reason: this one reads
the GitHub App private key, so a supply chain that reaches it can mint tokens
for this repository.

A GitHub App cannot hold a signing key — SSH and GPG signing keys are
user-account resources, and the agent deliberately has no user account. What
an App can do is have GitHub sign for it: a commit created through the Git
Data API with an installation token comes back signed with GitHub's own key.
A plain `git push` is refused by the `pre-push` hook (`scripts/superintendent`),
because it produces unsigned commits attributed to whatever local git config
says. That used to be documented and left to discipline, and discipline was not
enough — a session pushed twice with plain git before anyone noticed, and
`non_fast_forward` meant the commits could not be repaired by anybody
afterwards. The guard is structural rather than a flag: signedpush pushes to
`refs/signing/<tmp>`, a plain push updates `refs/heads/<branch>`, and only the
latter is refused.

The naive form uploads a blob per changed file. This does not: `git push`
moves the objects as one packfile to a ref outside `refs/heads/`, and since
git and GitHub compute identical SHAs the tree is then already addressable, so
the API work is a constant three calls at any diff size.

**`workstation/` provisions the Linux machine this runs from.** It is
deliberately independent from `management/` - no shared config, no
1Password, and nothing in the cluster lifecycle can touch it, so a failed
ignition cannot take your development environment with it. See
[`workstation/README.md`](workstation/README.md). Ignition was originally a
PowerShell entrypoint run from Windows, with Ansible hopping into WSL2
because it has no supported Windows control node; once `workstation/` made a
Linux dev machine the norm rather than a stopgap, that whole layer became
unnecessary and the entrypoint moved to Go - see the epoch record for why Go.

`-site` selects a key in the config's `sites` map. Each site declares its own
`octet`, which picks its `/16`, names the site and its VMs, and bands its VM
IDs - so `site10-cp-100` lives at `10.10.10.100` as VM `10100`. Octets are
asserted unique and
within 1-95 across every site, at plan time and again in the start button.

Scaling is three edits, each in one place:

| To add               | Do                                         |
| -------------------- | ------------------------------------------ |
| A control-plane node | Raise that site's `control_plane_count`    |
| A hypervisor         | Append to that site's `hypervisor.nodes[]` |
| A site               | Append to `sites[]`                        |

`control_plane_count` is a provisioning input, not an autoscaler. etcd quorum
is fixed at creation; see `docs/epochs/02-abstraction.md` for what actually
autoscales here and what cannot.

**What sits where.** Anything describing one estate lives inside the site -
`hypervisor`, `overlay_network`, `object_storage` (each with its own asserted
`provider`) and `database`. Anything describing the whole fleet stays at the
top: `organization` and `source_control`, because one repository drives every
cluster through Flux, and `state_backup`, because one break-glass key covers
the estate. Each site runs its own cluster with its own database, so sharing
that password across sites would mean compromising one reaches all - the
backup recipient is the exception precisely because it is a public key, and
sharing it costs nothing.

Hostnames, credentials and even the site's human name are `op://` references, so
the file shows the shape of the estate without revealing what or where anything
is. Every one of them must be wrapped in `{{ }}` - `op inject` substitutes
nothing else, and a bare `op://` string is valid JSON that reaches the reader
verbatim. `policy/conftest/rules/config_template/config_template.rego` asserts
it.

**Every `op://` reference in the template must resolve.** There is no way to
leave a placeholder site or node, so add the vault items first, then the
config entry.

## What lives where

| Path                                | Holds                                                                                                                                                           |
| ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `management/hypervisor/`            | Ansible: bare-metal Proxmox preparation                                                                                                                         |
| `management/cluster/`               | A site's cluster root: providers, credentials and state. Calls the cluster module                                                                               |
| `management/platform/`              | A site's platform root: the kubernetes provider and state. Calls the platform module                                                                            |
| `modules/infrastructure/`           | OpenTofu modules: `cluster` (machines, Talos, Cilium), `platform` (what Flux cannot create, then Flux), `address-plan`                                          |
| `management/versions.json`          | Which release of the platform each site runs: one line per site, a version and the digest it was published as                                                   |
| `infrastructure/`                   | The core every site runs, one copy: Flux's install (`flux-system/`), the controllers and their configuration                                                    |
| `clusters/<site>/`                  | One site's entry, the path its Flux reconciles: its sync, which layers of the core it runs, and its work. Every declared site has one                           |
| `modules/applications/<name>/`      | One application, whole: `application.json` (what it declares it needs), its image, its base, its settings per environment, its pins, its tests and their proofs |
| `clusters/<site>/applications.yaml` | One block per application the site runs: the release it pins and the Kustomization that runs it                                                                 |
| `config/management.tpl.json`        | The one config: sites, topology and every secret reference                                                                                                      |
| `tests/`                            | Everything above the unit tier — see `tests/README.md`                                                                                                          |

OpenTofu creates only what Flux cannot — namespaces and secrets. The operator
and the database itself are declared in `infrastructure/` and reconciled
by Flux, in two layers each site's `infrastructure.yaml` names:
`infra-controllers` installs CRDs, `infra-configs` depends on it and uses
them. Only Flux reads what Flux applies; a file a module or a program reads
lives beside its reader (#962).

## CI

- `pr-validation.yml` — one lane per check, all running in parallel, Format
  included. The count is deliberately not written here: it was "eleven" and
  had been thirteen since #408 added the two egress proofs, and a number in
  prose goes stale the moment a lane is added (#429). Formatting is enforced
  locally first (the git hook `./scripts/install-dependencies.sh` wires up via
  `pre-commit install`) - shift left, catch it in seconds on the machine that
  wrote it. **lint / format**, the CI lane, running the same
  `.pre-commit-config.yaml` as that hook, exists as the backstop for whoever's
  local hook is missing or bypassed: a fresh clone that skipped setup, or a
  bot/outside PR that never touches a git hook at all. It does not gate the
  other lanes - a formatting slip no longer delays or blocks the lanes that
  actually check correctness and security, and every lane's result lands for
  every PR at roughly the same time, not staggered behind however long Format
  took. **lint / shell** runs ShellCheck directly, its own lane for the same
  one-owner-per-check reason as Go and Trivy below. **validate /
  infrastructure** proves the code resolves: `tofu validate` against a
  placeholder config, and `kustomize build` piped through `kubeconform` with
  the Flux substitutions applied, against the schemas of the Kubernetes a
  site runs and of the definitions the estate installs
  (`task render-crds`), refusing a kind with none. **lint / vet** vets and
  builds every Go module. **test / mutation** kills the mutants a change
  could alter on a pull request and in the queue: every one it touches or
  reaches, in the shards **test / shards** counts, each sized to fit ten
  minutes. The same job counts the shards of **test / policy**, dealt by guard,
  and **test / unit**, dealt by whole Go module. `mutation-tests.yml` kills
  every mutant at night, and a night a mutant survives keeps one issue open
  until a night kills it; it holds no merge
  (epoch 16, decision 20). **test / app
  removal** runs only on `main` after the merge. A lane failing on `main` is
  owed by every pull request until one clears it
  (`scripts/tasks/gate/main-failing.sh`), which is how a fix lands and nothing
  else does. **test / unit** is the behaviour half
  of validate: Go unit and
  contract tests and `tofu test` against the fixture corpus, beside **test /
  frontend**, the JavaScript/TypeScript tier, and **test / policy**, the
  repository's guards. Everything in them is hermetic, which is what lets
  a fork's pull request run it in full without reaching a credential. **scan /
  containers** (hadolint), **scan / workflows**
  (zizmor) and **lint / spelling** (codespell) are lanes that were one
  until #365: Super-Linter bundled them behind a single status, hung
  intermittently for its whole timeout, and blocked three pull requests in two
  days. Each tool is now pinned, owned by one lane, and names itself when it
  fails. zizmor runs twice (#1104): **scan / workflows (offline)** is the
  pull request's own, with no network, and **scan / workflows (online)** is
  main's, reading the pull request's workflows as data with a read-only
  token for the audits that ask GitHub, and held to agree with the offline
  lane when the change orders the zizmor `main`'s image holds. **scan / code**,
  **scan / vulnerabilities** and **scan / secrets** are the security lanes, and
  overlap with each other on purpose - none of them comes out.
- `codeql.yml` — CodeQL on `actions`, the only language here it supports.
  Workflows are the part of this repository that runs with a token, so that is
  where a finding matters. Moved off GitHub's default setup so it is pinned and
  reviewable; the two are mutually exclusive, so default setup must stay off.
- `scorecard.yml` — repository posture, weekly and on merges to `main`. It
  grades the repository rather than the diff, so a pull request cannot change
  its answer.
- **Egress is declared for every job, and on GitHub's runners nothing holds a
  job to it.** Every job starts with `$/.github/workflows/mobilize`, which
  checks out the repository from the one place its commit is written. It also
  ran step-security's `harden-runner` until 2026-11-12, when the operator cut
  the agent from every job: on GitHub's runners it failed to start on some jobs
  (#725, #791) and left others GitHub never heard finish, and on the estate's
  runners it never held anything (#411). The gap is accepted and recorded
  (#795) until epoch 16, decision 16 closes it, by running a pull request's
  code with no network at all. That has begun: a job the suppliers list
  declares `offline` fetches what its lockfiles name, then runs its check
  through `$/.github/workflows/offline`, in the checks
  image, with `docker run --network none`: the one `main` built for what the
  checkout orders, found by its fingerprint and named in no file (#1159). The
  ledger, the removal check, the shard count, policy, unit, vet, validate,
  shell, spelling, containers, vulnerabilities, workflows
  (offline), format, frontend and the plan run this way;
  `policy/conftest/rules/offline_jobs` refuses a step of such a job's own, which
  would run on the runner with a network. The gates, which read GitHub's API to
  decide what runs and what merges, run main's script and not the pull
  request's, through `$/.github/workflows/main-gate`, with a read-only token;
  `policy/conftest/rules/main_gate` refuses a gate run any other way.

  **Which job may reach what is declared once**, in
  `scripts/approved-suppliers.yml` under `egress:`: one entry per job, carrying
  its policy and, for a `block` job, the exact hosts, each an approved supplier.
  `security guard-egress` walks every job in every workflow and refuses one the
  list does not name, and an entry naming no job, so a new job starts by
  saying what it reaches. The jobs holding a site's keys run on the estate's
  runners, held by nothing yet (#411, epoch 15).

  The two image builds, `fabricator.yml` and `expedite.yml`, fetch from Valve,
  whose content servers are a set of hosts it changes, and TruffleHog verifies
  a leaked key by calling whichever vendor issued it. Those entries are `audit`,
  with the reason written beside them.

- `weakening.yml` — **scan / weakening**: a change that weakens the
  checks (a guard that goes, an excuse added, a supplier, host or
  suppression allowed, a coverage floor lowered) is refused unless that is
  all it does, or everything else it touches only loses lines: a guard
  retired with what it guarded (#1135). The guards guard the code; this
  guards the guards. Judged by main's `policy/conftest/rules/weakening`
  through main-gate, on git, Semgrep, OPA and Conftest, in the checks image
  with no network. A ruleset of its own requires it, and the operator alone
  may bypass that one (#1067). A bypass is meant to be rare, and one that
  keeps happening means the rule is wrong.
  The same job refuses an update to what a site runs until a check has run
  that kind over the version before
  (`policy/conftest/rules/site_updates_are_run`, #1409), and an update of a
  provider, an action or a tool that no check of a pull request uses (#1466).
  It refuses a major version that only a lock names, too
  (`policy/conftest/rules/majors_are_named`, #1439).
- `integration-tests.yml` — the test tiers that need a real estate, on the
  self-hosted runner: nightly, plus manual dispatch. Not reachable from a
  pull request, deliberately. The nightly run exists mostly for one
  assertion no pull request can make - a `tofu plan` against real state,
  which is the only thing here that can notice somebody changed a VM in the
  Proxmox web UI. The destructive e2e tier is absent from CI entirely and is
  run by hand; see `tests/README.md`.
- `deploy-infrastructure.yml` — converges the platform on a self-hosted
  runner. Its filters are
  `modules/infrastructure/**`, `management/**`, `config/management.tpl.json`,
  `clusters/**`, `infrastructure/**`, and the contractor it builds and runs
  with what that is built from (`scripts/contractor/**`, `scripts/details/**`).
  `TestEveryRunOnMainStartsOnWhatItIsBuiltFrom` holds every merge-triggered
  workflow to the programs it runs, so a change to one starts the run that
  uses it rather than waiting for the next unrelated merge.

  `clusters/**` and `infrastructure/**` are there for the record a converge
  ends with, more than for anything it applies. Flux deploys what is merged
  under them with no help from a converge, and nothing then took a record:
  the site's capacity, which a pull request's change is held against,
  stayed as it was before the merge. A change only under
  `management/estate/` starts nothing here; the estate is the lawyer's, and
  `converge-estate.yml` converges it.

  So a change under `management/` **does** trigger it, which is what
  `converge` is for. This entry used to say the opposite - that Ignition
  changes never trigger it, "intentionally" - which was true before converge
  existed and has been wrong since (#429). The CNI's manifest is in the
  cluster module (`modules/infrastructure/cluster/cni/`), under
  `modules/infrastructure/**`, and needs a converge for another reason:
  OpenTofu applies it rather than Flux, so a change to it is delivered by a
  converge and by nothing else.

- `converge-estate.yml` — applies the estate when what declares it is
  merged: `management/estate/**`, `config/estate.tpl.json`, the lawyer
  itself and `scripts/details/**`, which it is built from. After it applies,
  it plans again and fails if anything is left to change, and a job
  referencing every allowed action proves the allowed-actions setting; either
  failing offers the merge's revert. Every night, and when started by hand,
  it applies nothing: it asks whether the estate is as it is declared, fails
  when it is not, and keeps one issue open until it is. Its jobs are the only
  ones handed the estate's own credential, from the `estate` environment,
  which the estate holds to the default branch. The lawyer shows nothing tofu
  prints there, because the log is public: each thing by its address and what
  is done to it.

- `fabricator.yml` — builds every image the repository defines, and
  publishes the platform: the modules a site runs and the files they read, as
  one package under a calendar version (`v2026.10.1`), described by a GitHub
  Release. It runs on every merge and decides what to do by fingerprint, so
  a merge that changed nothing builds and publishes nothing. Publishing
  deploys nothing: a site runs the version its own config pins.

## Testing

Tests come before the code they test. `tests/README.md` is the map; the two
things worth knowing without reading it:

**Five tiers, one line that matters.** unit and contract are hermetic - no
1Password, no hypervisor, no credentials - so a pull request runs them in
full, including one from a fork. integration, api and e2e need a real estate
and never run on a pull request.

**The config contract is checked, not assumed.** `registry.tf` and
`scripts/contractor/config/config.go` implement the same invariants twice, so a
bad config is refused whether it arrives through the start button or a bare
`tofu plan`. `modules/infrastructure/cluster/tests/fixtures/manifest.json` is
the single corpus both sides are run against, and the contract tests fail if a
case exists on one side and not the other. Adding an invariant means adding it
in both places and adding a case to that manifest.

**A test finds what it reads by what it declares, never by where it is.** A
test that opens `management/<root>/talos.tf` or
`clusters/<somewhere>/thing.yaml` checks that path, and goes on checking it
after the thing it guards has moved to another root, a module or a site's own
directory. So a test asks for "the block that declares this" - the tree's
`Declaring` and `fluxObject` in `tests/go/repo`, `tofufiles.Declaring` in a
program's test - or reads every file (the tree's `OpenTofu`).
`TestNoTestNamesTheRootItReads` refuses a test that names a root's files or a
path into the Flux tree.

**A guard reads the repository through `tests/go/parsed`, and nothing else.**
Each kind of file has its parser there - OpenTofu as HCL blocks and
attributes, YAML, JSON, Go, shell, Markdown - and a guard asks the parser
rather than reading text. A guard whose subject is what every file says,
comments included, asks Semgrep (`scanText`). `TestNoGuardReadsAFileAsText`
refuses any other way in: a root found or built, a relative path, a program
started outside the tree's `Invoke`.

**A verb is tested whole.** `scripts/contractor/internal/phases/verbs_test.go`
runs a build, a converge and a teardown through the real phases with `tofu`,
`op`, `age` and `rclone` replaced on PATH by programs that log what they were
asked. It asserts what reaches tofu and in which root, not what a phase
prints. A phase added to a verb has to be run there or declared not to be.
`steps.PlanUnbuiltAt` plans both roots from nothing with the real providers
and a stand-in for every vault value; its test holds the plan to that, and
the configuration rules judge OpenTofu on the plan it makes.

Coverage is a ratchet, not a threshold: `tests/coverage-baseline.json` is a
floor a pull request may not drop below and is free to leave alone.

## Conventions

- **A recovery run by hand is a defect, and it is written down as it happens.**
  Forcing a stalled HelmRelease to reconcile, restarting a DaemonSet so it
  re-reads its config, cutting a tag so a merged manifest reaches production -
  each of those is the automation failing to deliver something, not the
  incident ending. The operator's bar: _"me asking and running a button is a
  piece of friction that is cheap to fix now and hard to fix at 2:00am."_ So
  every manual step taken during a repair becomes code or an issue before the
  session ends, and the question asked of it is what would have made it
  unnecessary, then what would have made it automatic. A runbook entry is the
  answer of last resort, because whoever reads it will be tired. This does not
  apply to the buttons that guard a dangerous act - an environment's reviewer,
  a teardown's confirmation - which are wanted.

- **Agree the design before building.** Work that adds a verb, a program, a file
  kind, a named role, or a new place something is declared starts as a proposal,
  not code. The proposal covers what is being built, the open decisions with two
  or three options each and their trade-offs, and a recommendation. Nothing is
  built until the operator agrees. A design question that turns up mid-build
  stops the build and becomes a question; it does not get answered in code.

  Before any tool is surveyed, the proposal answers three questions:

  1. **What exactly is the defect?** The smallest change that removes exactly
     what the issue names comes first, and anything larger has to say what it
     buys beyond that.
  2. **What does each option leave behind, and what is it for?** Everything
     still running, holding a privilege or kept in state after the work is
     done, each with its payoff. Something whose payoff is a rare event is
     done at that event, not kept running for it.
  3. **How does it play out in the hardest case?** Walk it end to end: a site
     built from nothing, and the change arriving on a site that is running.

  The questions are not optional, because skipping them has a record. #963's
  first design surveyed Flux's documented install routes before asking what
  the issue objected to, and recommended the Flux Operator. That would have
  added a privileged controller, running all the time, for upgrades this
  estate makes by pull request. It was agreed and withdrawn within the hour,
  once the second question was asked. The answer, for Flux to keep managing
  its own install and for the build to start it once, was already in the
  repository.

- **Name the standard part a job belongs to, before the tool.** A cluster,
  like any system, has parts every one of its kind is expected to have; a job
  usually belongs to one of them. A proposal says which part owns the job and
  whether the estate has it, before it asks which tool does the job. The cloud
  controller was missed from October 2026 this way: its jobs were done by hand
  one at a time - labels for the storage driver, three places deleting Nodes,
  an approver for kubelet certificates - and each was answered as its own
  problem (#1073). The parts and who fills each are in
  `docs/epochs/05-node-lifecycle.md`.

- **Check what is already built before building anything of our own.** A
  proposal for something this estate would write and own starts by naming
  the existing tools that already do it - including ones tried here and
  dropped - and saying why each does or does not fit. A past rejection is
  re-read against the present case before it is repeated: Longhorn was
  rejected for sitting under a database that already replicates itself,
  which says nothing about a workload that does not, and it was left off the
  table for a day on the strength of the word "rejected" alone.

- **One role, one program.** Two programs doing one role's job is the bloat
  this repository refuses everywhere else.

- **What gates a merge holds no key and calls no vendor.** A gate that can be
  blocked by a quota is not a gate.

  Two programs that read a pull request and could stop nothing are in the
  history. The clerk, an AI reviewer, was shelved on 2026-11-11: its findings
  had not earned the two keys it held. The inspector, whose `tally` listed
  what a change took away, was retired on 2026-12-22: nobody read it, and
  what it listed is refused by the checks (#1069).

- **Open every pull request as a draft, and let the operator elevate it.**
  Draft is the working state. Checks run on drafts exactly as they do on ready
  ones, so all the iterating happens there: a lane fails, it is fixed, it fails
  again. Marking it ready is a deliberate act by the person who decides.

  The reason it is not the agent's call is worth stating plainly, because the
  agent will not notice it about itself. **It is a poor judge of when it has
  finished, and it always believes it has.** Every pull request in this
  repository has been opened in the belief that it was complete, and a fair
  number have then been pushed to three or four more times. A signal that means
  "done fussing" cannot come from the party that is doing the fussing.

  So the sequence is: open a draft, iterate until every check but the human is
  green, the operator elevates, the operator approves, the operator merges.

- **Every piece branches from `main` and opens its pull request against
  `main`.** Epoch branches are retired: in September 2026 one had fallen nine
  pull requests behind `main` with nothing tracking it. An epoch is now a
  record in `docs/epochs/` and an issue label.

  - **Bugs become issues, and fixes batch.** Open an issue for a defect rather
    than only describing it in a pull request body. Fix issues on their own
    branches, then merge several together into one bug-fix pull request that
    closes them all — individually tracked, few landings. Reference the issue
    number so the link survives the branch.

- Close an epoch by filling in its record in `docs/epochs/` and flipping its
  status, here and in the record.
- **No `Co-Authored-By: Claude` trailer.** Claude commits here under its own
  git identity, so that trailer credits the same party twice and GitHub shows
  an author avatar beside a redundant co-author badge. It exists to credit a
  contributor who is not the author. This contradicts the Claude Code
  harness's default instruction, which assumes a human is committing the
  model's work — the reverse of the arrangement here — so `commitlint.config.js`
  enforces it rather than leaving it to be remembered. A trailer naming a
  human co-author is still correct and still passes.
- **Each check has exactly one owner.** Formatting belongs to `pre-commit`,
  pinned to exact versions; CI runs that same file rather than its own copy of
  the same tools. Analysis belongs to three pinned tools, one lane each -
  hadolint, zizmor and codespell - taken from their publishers,
  version-pinned in `scripts/versions.env` and hash-pinned in
  `scripts/deliveries.lock`. Nothing is configured in both
  places - two copies of prettier, on two versions, is what put formatting
  errors on a pull request that `pre-commit` had just passed. The aggregate
  that used to own this was the one exception to the rule above, and it cost
  more than the checks it ran were worth (#365).
- Standard verbs, fastest first: `task fix` formats (seconds, no Docker),
  `task lint` checks formatting, shell, Go vet and spelling,
  `task validate:infrastructure` proves the OpenTofu and manifests resolve,
  `task test` proves they behave, and `task scan` runs the analysis tools.
  `task check` runs every one of them, which is what a pull request runs: each
  CI job is one of these tasks, the same command a person types (epoch 16,
  decision 18). **Commit and push together stay under ten
  seconds:** the `pre-push` hook runs only what cannot be undone once
  published and the guards that answer in milliseconds
  (`go test -C tests/go -count=1 -short ./repo`). Every guard opens by saying
  how it runs: `light(t)` runs at push, beside the others; `heavy(t, why)`
  costs seconds and waits for the pull request; `serial(t, why)` changes the
  process and runs alone. Run `task check`, or the one task a lane runs, by
  hand when you want the whole answer before pushing.
  `validate` and `test` are separate on purpose - "does it resolve" and
  "does it do the right thing" are different questions, and one owner per
  check is the rule everywhere else here too.
- **A test states every input it depends on.** Anything read from the machine
  rather than set by the test — git config, environment variables, the working
  directory, the clock, the network — is a bug waiting for a different machine.
  This is not theoretical: two tests in `scripts/security` were written this
  way in consecutive changes. One built a deliberately _unsigned_ commit and
  inherited `commit.gpgsign` from the developer's global config, so on any
  machine following this repository's own setup the fixture was signed and the
  test failed while the code was correct. The other relied on the pre-push
  environment variables being _absent_, so it passed in a shell and failed
  inside the hook it exists to protect — on a workstation, mid-push.

  Both reported the machine rather than the code. Where a test shells out to a
  tool that reads user configuration, neutralise that configuration rather than
  hoping it is absent; for git that is `gitenv.Isolate()`
  (`homelab/details/gitenv`) from the package's `TestMain`, and `tests/go/repo`
  asserts any test package invoking git does so.

- **Prove a test fails for the reason it claims.** Breaking the code and
  watching something go red is not enough — check that _this_ assertion is what
  caught it. The second failure above passed for years' worth of runs through an
  unrelated error path, so deleting the behaviour it named would not have
  failed it. A test that passes by accident is worse than none: it reports
  coverage that does not exist, and it hides the moment the rule underneath it
  changed.

- **Tests are written before the code they test, in every language this
  project uses one for.** The same shift-left reasoning as formatting, one
  step further left: a defect caught while writing the test is cheaper than
  one caught by `task validate:infrastructure`, which is cheaper than one
  caught by CI, which is far cheaper than one only caught by running real
  infrastructure -
  the actual, repeated failure mode in this project's own history (the
  self-healing-import fix, the storage-sizing bug, the first full ignition run).
  Go logic in `scripts/contractor` is tested with the standard library's own
  `testing` package - no third-party assertion library, because that module
  has no third-party anything, and keeping it that way is what stops a test
  dependency ever reaching the program that can destroy infrastructure. The
  tiers that need a real estate live in their own module and do use
  Terratest; see `tests/README.md` for why that separation matters. OpenTofu
  logic (`locals`, `precondition`/`postcondition` blocks) is tested with
  OpenTofu's own native `tofu test` and `.tftest.hcl` files - not a custom
  harness, the same vendor-provided tool this project already runs. Both run
  in `task test`, so a broken test is caught in the same
  seconds-not-minutes place formatting already is.
- **Formatting is enforced locally first, shifted as far left as this repo
  can reach.** `./scripts/install-dependencies.sh` wires `pre-commit` into the
  `pre-commit` git hook, so a formatting mistake is caught on the machine
  that made it - in seconds, not minutes later in CI. (Not also `pre-push`:
  in this project's actual workflow a commit is pushed within seconds of
  being made, so a second hook there would just re-check the identical diff
  pre-commit had already checked moments earlier - no real coverage gained
  for the cost of running it twice.) Nothing client-side is ever truly
  unbypassable (`--no-verify` exists, and GitHub.com has no server-side
  pre-receive hook to close that gap), so Format's CI lane isn't redundant
  with the local hook - it is what actually
  catches a bypassed hook, a fresh clone that skipped setup, or a bot/outside
  PR that never runs a local hook at all. That lane runs in parallel with
  everything else, not gating it, so a formatting slip on someone else's PR
  never delays or blocks the lanes that check correctness and security.
