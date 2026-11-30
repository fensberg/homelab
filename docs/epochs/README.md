# Epoch log

The durable record of this project across sessions. Chat sessions are
ephemeral; this directory is not. Each epoch is a bounded phase with its own
branch, PR, and record of _why_ things are the way they are.

**Read this file first.** Then read the record for the current epoch, and any
earlier epoch whose decisions you are about to touch.

## State of the world

- **Next:** see [Where we are headed](#where-we-are-headed).
- **Open epochs:** 03 — Workload, 04 — Observability and 05 — Node Lifecycle,
  all in progress at once. Epoch 03 was brought forward because the game
  server named as its success criterion needed enforced NetworkPolicy before
  it could run at all; epoch 04 built the monitoring stack (#435). Epoch 01
  signed off 2026-09-03. Epoch 02 closed 2026-10-02: it carried the
  estate/site split, the as-built record and the release a site pins. Epoch
  05 is built before any site has a second node.
- **Built:** the site lifecycle program (`scripts/contractor`) and the
  estate's (`scripts/lawyer`), each holding only its own scope's credentials;
  an idempotent Proxmox playbook, Talos + Flux provisioning, codified
  overlay-network route auto-approval, and a two-layer state backup story.
  Pull requests are planned against the as-built record on GitHub's runner and
  hold no credential, so no environment has a reviewer and the pull request's
  approval is the only gate (#554, #558).
- **Database:** CloudNativePG, reconciled by Flux, streaming backups to object
  storage. Declared in `clusters/core/`.
- **No longer disposable, but recoverable:** the cluster holds a Valheim world
  that players brought with them. It is backed up hourly to the site's
  production bucket and restored before the server starts, which is how it
  came back after the estate/site rebuild of 2026-09-25. A rebuild is still
  not free - it costs up to an hour of the world - so re-cost anything that
  reaches for one.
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

Proposed 2026-11-30, not agreed:

1. **[17](17-assurance.md), pieces 1 to 4:** recovery, the teardown gate, the
   owed proofs, and CI refusing what hooks refuse. About three days.
2. **What was set aside on 2026-10-31 (#873):** the machine roll proved, then
   03 and 04.
3. **17, pieces 5 to 11,** beside [16](16-fast-feedback.md)'s remaining pieces,
   then [15](15-expiring-keys.md).
4. **06 and 08** stay on hold.

A second site moves 16's signed releases, and Flux following them, ahead of 2.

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
