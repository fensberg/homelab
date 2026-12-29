# Epoch log

The durable record of this project across sessions. Chat sessions are
ephemeral; this directory is not. Each epoch is a bounded phase with its own
branch, PR, and record of _why_ things are the way they are.

**Read this file first.** Then read the record for the current epoch, and any
earlier epoch whose decisions you are about to touch.

## State of the world

- **Next:** see [Where we are headed](#where-we-are-headed).
- **Open epochs:** 03 — Workload, 04 — Observability, 05 — Node Lifecycle and
  18 — Renovate, all in progress at once. 18 is the one being worked on, and
  its [roadmap](18-renovate.md#roadmap) says what is next. Epoch 03 was brought
  forward because the game server named as its success criterion needed
  enforced NetworkPolicy before it could run at all; epoch 04 built the
  monitoring stack (#435). Epoch 01 signed off 2026-09-03. Epoch 02 closed
  2026-10-02: it carried the estate/site split, the as-built record and the
  release a site pins. Epoch 05 is built before any site has a second node.
- **Built:** the site lifecycle program (`scripts/contractor`) and the
  estate's (`scripts/lawyer`), each holding only its own scope's credentials;
  an idempotent Proxmox playbook, Talos + Flux provisioning, codified
  overlay-network route auto-approval, and a two-layer state backup story.
  Pull requests are planned against the as-built record on GitHub's runner and
  hold no credential, so no environment has a reviewer and the pull request's
  approval is the only gate (#554, #558).
- **Database:** CloudNativePG, reconciled by Flux, streaming backups to object
  storage. Declared in `clusters/core/`.
- **Disposable again, as far as workloads go:** the site runs no application.
  The Valheim server, the only one, was taken off on 2026-12-02 because nobody
  plays it any more. Its world's backups stay in the site's production bucket,
  untouched. A rebuild costs no player data; it still costs the estate's own
  state, which the state dump and the database backups hold.
- **Measured, partly:** kube-prometheus-stack runs in the cluster and routes
  alerts to the estate's alerting webhook (#435). What it answers, and what it
  does not yet, is in [04-observability.md](04-observability.md).
- **Partitioned by affinity, not by taint:** `Taints: <none>` on every node
  still, but CI and all three operators now carry a **required**
  anti-control-plane node affinity and a priority class, so nothing this
  repository deploys lands on the machines holding etcd quorum. That is the part
  that needed no storage answer. The taint itself moved to epoch 03 with the
  state database it is blocked on — see
  [03-workload.md](03-workload.md#storage-which-is-the-quieter-problem). Before
  this, CI ran on the control planes and it cost one killed job (#236). The
  measurements and the model are in
  [02-abstraction.md](02-abstraction.md#known-driver-the-estate-runs-at-a-few-percent-and-the-fuse-is-memory).
- **Not replaceable:** a control-plane node cannot be replaced on its own yet.
  Identity is keyed correctly as of epoch 01, so a single-node change is now
  expressible; nothing drives it in order. Epoch 05 adopts Cluster API and
  `talosctl upgrade` for that rather than building a driver.
- **Who can do what:** Claude runs unprivileged, with no vault access, and
  publishes as a GitHub App that can push signed commits and open pull
  requests but cannot approve one or change `.github/workflows/` - it
  proposes, a human approves and merges, and workflow changes arrive as
  patches the human applies. Enforced by the OS, the absent 1Password account
  and the App's permissions, not by instructions. See
  [the boundary decision](01-ignition.md#the-agents-boundary-is-enforced-not-agreed),
  which carries the commands to re-verify it rather than trust the write-up.

## Where we are headed

The one place the order across epochs is written. An epoch's record says what
its work is and when it is done; it does not say what comes first.

Agreed 2026-12-03. The operator left the order to the agent ("I just want
progress"); 05 still comes before the rest of 06, except where 06 below
holds up everything else:

1. **The site takes changes again** (#956), then **[06](06-consolidation.md)'s
   criteria 16 and 17**: every site keeps a permanent entry in the Flux
   tree (#961), and the converge waits for its state database and not for
   Flux (#964). Criterion 18, a merge waiting for the site, was withdrawn
   on 2026-12-07: the existing alert says when a site is behind (#965).
   Then the rest of Flux's layout (#962, #963), and a converge that stands
   down only for a converge that is coming (#957).
2. **[05](05-node-lifecycle.md):** the reservations follow measured use, by
   the autoscaler (criterion 9, with #946 and #958), because every capacity
   decision after it is judged against those numbers. Then the roll proved
   in the wild: the first real roll, v1.13.9 to v1.13.11, and a revert that
   rolls the machines back. No dry run first (the operator, 2026-12-02).
   The roll's window is still left to GitHub's schedule, which mostly
   misses it (#940). The site's own alarm comes with the site running its
   own work, in [15](15-expiring-keys.md), and not as a bridge before it
   (2026-12-07). Then the shared address for the control planes (#316) and
   replacing a control plane by surge, then the rest of 05: retiring
   machines and the acceptance test, the Kubernetes stage, the descheduler.
3. **The rest of [06](06-consolidation.md), custom programs giving way to
   standard tools** (criteria 6 to 15), starting with 10 and 12.
4. **[04](04-observability.md),** from a fresh audit of its criteria.
   [17](17-assurance.md)'s pieces 2 and 3, `restore` under test and the
   estate's teardown gate, go wherever there is room.
5. **The rest of 17, then [16](16-fast-feedback.md)'s remaining pieces, then
   [15](15-expiring-keys.md).** 08 stays on hold.

On 2026-12-13, 16's offline moves had run ahead of this order. Their tail is
deferred (decision 16), and the work returned to 05's criterion 9.

Since 2026-12-22 the work in hand is [18](18-renovate.md), Renovate, with the
estate's runners and the checks' downloads since 2026-12-26. Its record has the
roadmap.

[19](19-least-privilege.md), Least Privilege, comes next, when 18 closes (the
operator, 2026-12-29).

A second site moves 16's signed releases, and Flux following them, ahead of 06.

16's test site (Decision 17, agreed 2026-12-08) follows Flux following the
release, and comes before any client's estate (11).

## Epochs

| #   | Name                   | Tier / path                                            | Status      | Record                                                     |
| --- | ---------------------- | ------------------------------------------------------ | ----------- | ---------------------------------------------------------- |
| 01  | Ignition               | `management/`                                          | Complete    | [01-ignition.md](01-ignition.md)                           |
| 02  | Abstraction            | `modules/`                                             | Complete    | [02-abstraction.md](02-abstraction.md)                     |
| 03  | Workload               | `environments/`                                        | In progress | [03-workload.md](03-workload.md)                           |
| 04  | Observability          | `clusters/core/infrastructure/`                        | In progress | [04-observability.md](04-observability.md)                 |
| 05  | Node Lifecycle         | `management/`, `scripts/contractor/`                   | In progress | [05-node-lifecycle.md](05-node-lifecycle.md)               |
| 06  | Consolidation          | repository-wide                                        | On hold     | [06-consolidation.md](06-consolidation.md)                 |
| 07  | Metered Egress         | `clusters/core/`, `scripts/`                           | Not started | [07-metered-egress.md](07-metered-egress.md)               |
| 08  | Agent Roles            | `.github/`, `scripts/`                                 | On hold     | [08-agent-roles.md](08-agent-roles.md)                     |
| 09  | Access                 | `management/estate/`                                   | Not started | [09-access.md](09-access.md)                               |
| 10  | Second Node            | `management/`, `scripts/contractor/`                   | Not started | [10-second-node.md](10-second-node.md)                     |
| 11  | Black Box, White Glove | an estate for each client                              | Not started | [11-black-box-white-glove.md](11-black-box-white-glove.md) |
| 12  | Vendor Account         | `management/estate/`                                   | Not started | [12-vendor-account.md](12-vendor-account.md)               |
| 13  | Game Streaming         | `management/hypervisor/`, `modules/applications/`      | Not started | [13-game-streaming.md](13-game-streaming.md)               |
| 14  | Second Site            | `config/`, `management/`, `clusters/`                  | Not started | [14-second-site.md](14-second-site.md)                     |
| 15  | Expiring Keys          | `management/`, `clusters/core/`, `scripts/contractor/` | Proposed    | [15-expiring-keys.md](15-expiring-keys.md)                 |
| 16  | Fast Feedback          | `.github/workflows/`, `tests/`                         | Proposed    | [16-fast-feedback.md](16-fast-feedback.md)                 |
| 17  | Assurance              | `tests/`, `policy/`, `scripts/`, `.github/workflows/`  | Proposed    | [17-assurance.md](17-assurance.md)                         |
| 18  | Renovate               | `.github/`, `scripts/`, `infrastructure/`              | In progress | [18-renovate.md](18-renovate.md)                           |
| 19  | Least Privilege        | `infrastructure/`, `modules/`, `policy/`               | Not started | [19-least-privilege.md](19-least-privilege.md)             |
| 20  | Site Network           | each site's own scope                                  | Proposed    | [20-site-network.md](20-site-network.md)                   |

## Working an epoch

1. Branch each piece of work off `main`, and open its pull request against
   `main`. Epoch branches are retired; an epoch is now a record and an issue
   label, not a branch.
2. Do the work. Append decisions to the epoch record _as you make them_ —
   reconstructing a rationale three months later is the expensive part.
3. When an epoch closes: fill in Outcome, Deferred, and Gotchas; flip the
   status here and in the record's own header.
4. Production workloads move by a pull request changing
   `clusters/management/releases.yaml`, not by a tag (#510).

Start a fresh session per epoch rather than one long chat. `CLAUDE.md` plus
this log is enough to bring a cold session fully up to speed.

New epochs: copy [`00-template.md`](00-template.md).
