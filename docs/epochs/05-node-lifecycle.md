# Epoch 05 — Node Lifecycle

- **Tier / path:** `management/`, `clusters/management/`
- **Branch:** `epoch/05-node-lifecycle`
- **PR:** #
- **Status:** In progress - Tuppr upgrades the machines, 2027-01-02

## Goal

Replace a control-plane node without rebuilding the cluster, using the
mechanisms that already exist for it. At the end, changing a node - its image,
its size, the hypervisor it sits on, or the fact that it died - is an ordinary
operation, one machine at a time, with quorum intact throughout.

Its own epoch because it is a core function rather than a feature. A control
plane whose nodes cannot be replaced individually can only be rebuilt, and
rebuilding is not a maintenance procedure - it is an outage with a plan
attached.

## Acceptance test: change 5 to 3 and watch it land

Hard criterion. This epoch does not close without it:

> Change `control_plane_count` from `5` to `3` in the config. **Merge it.**
> Two machines are cordoned, drained, removed from etcd and destroyed - with
> nobody having run anything, and the cluster healthy throughout.

It sits here rather than in epoch 01 because removing a node is a different
problem from adding one, and only the removal needs the machinery this epoch
builds:

- A **cordon and drain** that honours PodDisruptionBudgets, so work moves
  before its machine goes.
- An **etcd member removal**, because destroying the VM leaves the member
  registered and etcd retrying against a machine that no longer exists.
- A guarantee that **the machine being destroyed is not running the thing
  destroying it**. The self-hosted runner lives on these nodes; a converge that
  deletes its own node terminates mid-apply, holding a state lock, with the
  estate half-changed.

Adding a node needs none of the three, which is why epoch 01 can prove the
merge-driven path in the up direction now and this epoch owns the down
direction.

Note this is ordinary practice rather than novel work - Cluster API with the
Proxmox provider does all three, which is why the decision below is to adopt it
rather than write a driver.

## Acceptance criteria moved here from epoch 04

Moved on 2026-10-08 from [04](04-observability.md), which agreed them on
2026-10-03 as part of running a site full on purpose. Each one changes a
machine or a workload that is running, which is this epoch's to do; that
one only measures and refuses. They keep the numbers they had there, so
that what refers to them by number still finds them. Where one says "the
capacity above" or names another criterion, it means epoch 04's.

- **3. No machine's size or count is a literal** (#615, #566). Both are derived
  from the capacity above, the overhead each machine carries, and the
  largest single thing that must fit on one - and then rounded down to a
  step on a short ladder of standard sizes, whole processors and round
  amounts of memory, so a machine is "6 and 12" and never a fraction. The
  count of workers is derived once applications say what they need (10).
- **9. A workload's reservation follows its measured use**, applied by the
  autoscaler with no pull request, inside a floor and a ceiling per
  container, in place where the cluster can, and never past a disruption
  budget. Use means use under load: a size is taken from what a thing
  needed while it was doing its work, over a long window, grows quickly
  and shrinks slowly, and is never taken from one reading or from a thing
  that sat idle. Until load has been seen, what was declared stands. The
  hypervisor's own filesystem cache is sized by the same rule, from a
  default. etcd, the API server and the databases are sized by declaration
  until there is a reason to trust a guess about them.
- **14. Work is spread again after a roll** (#628), by the descheduler.
- **16. How a machine sheds load is declared**, not left at the kubelet's
  defaults. Moved here on 2026-10-15: declaring it changes every running
  machine, and the plan for it applied the change to all of them at once,
  in no order (#767, parked until this epoch can roll it). What it was
  sized from is kept so it is not measured twice. On site0, the week to
  2026-10-15, each machine's memory in use outside pods at its 99th
  percentile: control planes 957-1048 MiB, workers 934-1049 MiB, the
  untrusted worker 885 MiB. The kubelet's defaults hold back 512 MiB on a
  control plane and 384 MiB on any other, so pods are promised memory the
  machines already use. #767 holds back 1088 MiB, 1088 MiB and 896 MiB,
  with work put off gently below 256 MiB free and at once below 100 MiB.
  It takes about 700 MiB from what each worker can offer pods. The game
  server's 4 GiB fits beside that; the 6 GiB #767 first set for it does not,
  on the 8 GiB workers #794 left, so raising it is a decision about the
  workers' size first.
- **17. The bet has been tested.** Staging is overfilled on purpose and the
  right things are shed in the right order.

## Acceptance criteria this epoch owes for what it lends

- **The reserve to replace a control plane with is held again** before a
  control plane is replaced one at a time. Workers rotate without it, the old
  one down before its replacement is built, and the site holds the loss of one
  worker inside the cluster instead: changed from "before anything replaces a
  machine" by the operator on 2026-12-02 (see "Worker pools" below). One
  control plane's worth was kept back
  on the hypervisor for that (`Held` in
  `scripts/contractor/internal/budget`), and on 2026-10-22 it was lent to the
  untrusted worker, where a pull request's jobs run, while no roll used it.
  Holding it again takes it back from that machine, or from the workers'
  share, by the operator's call at the time.

## Decided 2026-10-15: rolled by Ansible, shaped like the standard

**Chose:** machines are changed one at a time by an Ansible play run with
`op run -- ansible-playbook`, one host at a time (`serial: 1`), each step a
standard tool: `kubectl drain`, which honours disruption budgets and
waits on one that says not now (Ansible's `k8s_drain` stopped at the first,
2026-12-03, #973); `talosctl upgrade` or `talosctl reset --graceful`; a health wait
before the next. A machine that will not come back is replaced, not
repaired. OpenTofu declares what the machines should be and never orders
them; Flux keeps what runs on them safe to move.
**Because:** the operator: "I like standard. It's a transferable skill."
The ordering is what Ansible's rolling plays are for, and building it into
the contractor would have been one more piece of the contractor re-doing a
standard tool's job (epoch 06 now replaces those, one criterion each).
**Rejected:** #626's `retire` phase in the contractor, closed; its design is
the play's - the order of operations, and the refusals before anything is
touched: etcd not voting, a database of one instance, a volume nothing will
move, the runner's own machine. Cluster API and Omni, for now: the Talos
Cluster API providers are in community hands with Sidero's development
ended, and Omni holds every machine's admin credential for good, owns the
Talos configuration, sits above every site, and needs a commercial licence
for anything a business depends on. Omni can import an existing Talos
cluster, so neither is closed off.
**The credential:** the play's Talos and cluster credentials come from the
vault through `op run` and live as long as the run, as the converge's do.

### Built 2026-10-15: the machine roll

_Since 2027-01-02 it replaces and retires workers and moves no version: see
"The switch" below. What follows is as it was built._

`management/roll/roll.yml`, run by the deploy workflow's `roll` job
after every converge, under its lock. Until 2026-12-30 a timer started it
every hour and it rolled only at night: see "A merged version is rolled at
once" below.

- **What it rolls to.** `modules/infrastructure/machine-image` is the one
  place a site's Talos and Kubernetes versions and schematics are declared;
  the cluster root builds machines from it, and the platform root writes it
  into `kube-system/machine-image`, which the play reads. A node whose
  `osImage` differs is behind.
- **Its access.** The converge keeps the Talos client configuration in the
  site's vault (`op://<site>/talos/talosconfig`, written when it changes);
  the job hands it to the play through `op run`, and the play has Talos issue
  a cluster credential for the run. Both live in a directory the job removes.
- **What it refuses, touching nothing:** a node not
  Ready; an etcd member not voting or missing; a database under two
  instances or not all ready; a version Talos does not move between (a minor
  skipped, crossed without `talos_upgrades_from` saying so, or moved
  backwards). A workload whose backup cannot be
  taken stops it as well.
- **The canary** is the first worker: once it has its work back, the
  integration tier is run against the site and must pass, and the site's
  health is asked again, before the next machine. A tier that fails stops
  the roll with that worker cordoned.

  _Amended 2026-12-22 (operator, #1104)._ There were two canaries. The first
  was the untrusted worker, rebuilt at merge, which had to be Ready with no
  alert and a pull-request job passed on it since. That machine is being
  turned off, and keeping 8 GiB for it alone was refused. The cost, accepted:
  a bad version first shows on one of the site's workers, drained and one at
  a time. The first trusted worker was the second, and soaked for fifteen
  minutes. The operator asked whether that was needed, and it was not: each
  round asked the same health the roll had just asked, read no alert, and
  found nothing the integration tier does not. The tier takes about five
  minutes, and is now what the roll waits for.

- **Each machine:** an event; its alerts silenced by name and address for 45
  minutes at most; drained through the eviction API; `talosctl upgrade` to the
  installer image; back Ready on the new version; the site's health (Talos,
  etcd, every Flux layer, every database instance, every DaemonSet, no pod
  restarting that was not moved, nothing put off its machine for room);
  uncordoned; etcd defragmented after a control plane; the silence lifted;
  an event. Workers first, then control planes.
- **Its own machine** last: cordoned, and a second job, placed elsewhere,
  finishes it.
- **A failure** stops it with the machine left cordoned, unless the failure
  was its drain being refused: then nothing on the machine changed, and it is
  given its work back first. A cordon left behind means the machine is
  broken; one left on a healthy machine failed every converge after it (#980,
  wk-201 on 2026-12-03, agreed with the operator 2026-12-04). A volume that
  will not detach after the drain is the machine's own, and keeps the cordon.
  The aftermath opens
  one issue (a refusal that repeats is a comment on it) and, when
  the bump was a patch release and a machine was touched, a draft revert of
  the module; merged, the roll after its converge takes the moved machines back.
  Across a minor there is no revert.
- **After every machine,** the integration tier again, whose plan of the site
  must find nothing to change.

Tested whole in `tests/go/repo/machine_roll_test.go`: the real play against
Kubernetes' own store and API server, with `talosctl`, the clock and the
outside world stood in for, each refusal tripped and nothing touched.

**Owed on site0 before it is trusted**, with a patch release (v1.13.9 to
v1.13.11), the record's own three proofs: a marker on a database-style volume
survives its machine's upgrade; the image's extensions are still there
afterwards; the bump's plan replaces no machine and none of the cluster's
secrets, and the plan after the roll finds nothing to change.

## Not built, from the discussion of 2026-10-15

Agreed or raised while the roll was designed, and left for later initiatives.
Each is a piece of its own, not a debt of this one.

- **The Kubernetes stage** is Tuppr's since 2027-01-02. What is left of it:
  every manifest Flux applies and every object in the cluster checked for APIs
  a new version removes, with Pluto, a new supplier.
- **Rolling machine configuration** (the second play). OpenTofu writes each
  machine's configuration and the play applies it one machine at a time with
  health between, instead of OpenTofu applying it to all at once. It unparks
  criterion 16 (#767), and changes who applies configuration, which ties into
  epoch 06's Terragrunt work.
- **Retiring machines** (the third), which is this epoch's acceptance test:
  `talosctl reset --graceful` in the same play family, etcd membership
  removed, 5 control planes to 3 by a merge.
- **The dead host.** A machine that will not come back is replaced rather
  than repaired; the replacement path itself is not built.
- **A compliance check after the roll.** `kube-bench`, the CIS benchmark of
  the running site, a new supplier.
- **The game server joined from outside** (epoch 04, criterion 23). When it
  exists it belongs on the canary: it is the one check a player would notice.
- **A "go" before a roll.** Decided against for now: the merge is the go, and
  the roll runs with nobody involved, to be revisited if rolls fail too often.
- **A queue that never drops a converge.** Built 2027-01-02, with GitHub's
  `queue: max`. The timer's run converges nothing, so it did not hold what the
  converge it threw out would have done.
- **Cluster API**, adopted when the conditions in "Cluster API evaluated,
  and not adopted yet" below hold. The roll is a stand-in until then, and
  frozen at what it does (same decision).
- **Cross-host placement**, with a second hypervisor (epoch 10).
- **Runners.** A hot tool - a runner already waiting with everything in it -
  and a waiting runner for every job of a push (the swarm); the lifeline's
  router, generic to any estate, sending only jobs that hold nothing to
  GitHub's runners when the pools fall behind; the heavy lanes moving to the
  pools for good; a third pool runner and the runners' sizes; the converge
  runner's memory, sized from measured use.
- **The game server's own machine**, rather than three workers each sized to
  hold it (three options, not decided), and its volume onto the storage
  driver (epoch 04, criterion 31, not decided).
- **The record keeps refusable fields for more kinds** (#771), and **one
  refused object stops a whole layer** (#769).
- **The roll's tools in the converge runner image.** Today the roll's job
  takes delivery of ansible-core, Ansible's collections and the Kubernetes
  client at the start of every run, about 50 MB from PyPI, hourly. Taken in
  the image instead, as the pool image takes its tools, a run starts at once,
  needs no package index while it holds the vault token, and the image is
  what the scale set says it is: a container that installs nothing. The job
  would still take delivery, and find everything already there as the lock
  orders it. The cost is a larger image, and a version move that needs the
  image rebuilt and its pin moved (#751).
- **A warm Python for Ansible**, for further research. Each of the roll's
  tasks starts a Python of its own and imports the Kubernetes client again,
  about half a second each, which is most of a roll's time in its tests and
  much of it on a site. Mitogen is the standard answer: one interpreter per
  host, imported once, and it supports Ansible 14. It plugs in as a strategy
  plugin, which Ansible deprecated for third parties in Ansible 12, so a
  later ansible-core may refuse it; and it is a new supplier.
- **The workstation's build half** is not run by its test, which stops
  before the cloud image is fetched.
- **Dashboards and alerts** for the roll, deliberately: the events and the
  silences are collection, not a view.
- **The contractor's other pieces** go to standard tools in epoch 06,
  criteria 6-15.

## Scope

**This epoch adopts and integrates. It does not build a node controller.**

That is worth stating first because the first draft of this record got it
wrong: it scoped a bespoke driver to create a node, wait, cordon, drain, reset,
remove the etcd member and repeat. Every one of those steps already exists,
several of them in tools this repository already runs, and one of them -
Cluster API with the Proxmox infrastructure provider - is named as "the genuine
answer" in [`02-abstraction.md`](02-abstraction.md).

In scope:

- **Evaluate Cluster API** with the Proxmox infrastructure provider and the
  Talos bootstrap and control-plane providers. `TalosControlPlane` performs
  rolling control-plane replacement, including etcd membership, and
  `MachineHealthCheck` remediates a node that has failed. This is the piece
  that would actually replace hand-written OpenTofu.
- **Adopt `talosctl upgrade`** for Talos version and schematic changes, which
  are in-place and node-by-node and need no VM replacement at all.
  `talosctl upgrade-k8s` covers the Kubernetes components.
- **PodDisruptionBudgets** on anything that matters, so that `drain` is a
  correctness boundary rather than a hope. The state database is the first
  candidate: CloudNativePG ships one.
- Whatever remains that nothing else covers, once the above is real. That list
  is expected to be short, and writing it is part of the epoch.

Explicitly out of scope:

- **Autoscaling** - `control_plane_count` is a provisioning input and etcd
  quorum is fixed at creation. Unchanged by any of this.
- **A worker pool**, which `02-abstraction.md` already owns and which is the
  prerequisite for most of the interesting cases.

## Decisions

### Adopt, do not build

**Chose:** evaluate and integrate existing mechanisms.
**Because:** node replacement is one of the most thoroughly solved problems in
this ecosystem. Cordon and drain, honouring PodDisruptionBudgets, is how work
is moved off a machine; Talos manages etcd membership and upgrades itself in
place; Cluster API turns "replace this machine" into a declarative object with
surge, health checks and remediation. Reimplementing that in Go would produce a
worse version of a thing that already exists, and would then need maintaining.
**Rejected:** a bespoke roll driver, which is what the first draft of this
record proposed.

### Rejected 2026-10-03: Tuppr

[Tuppr](https://github.com/home-operations/tuppr), from
[ionfury/homelab](https://github.com/ionfury/homelab), is a small controller:
a `TalosUpgrade` and a `KubernetesUpgrade` resource each name a version, a
maintenance window and health checks written as CEL, and it rolls the nodes
one at a time. It was this record's undecided candidate for upgrades in place.

**Rejected** because it holds the Talos admin credential in the cluster for
good, which is the objection upheld against Cluster API's providers. The roll
takes what it had - a window, health between machines, one at a time - and
holds the credential only for the length of a run. The proofs it listed are
the roll's: the data partition survives (a sentinel on a volume), the
schematic is kept (the installer image carries it), and OpenTofu reads the
same version (#339; one module declares it for both).

### Chosen after all 2026-12-30: Tuppr, fenced

**Chose (the operator):** Tuppr takes over upgrading Talos and Kubernetes, and
the roll stays frozen until it does. The design and its conditions are #1520.
**Because:** it is what most who run Talos this way use, and what the rejection
above rested on was half right. The access is there for good. Each key lives
six hours, and Talos replaces it. That is not enough by itself, since an admin
key can have a longer one made, and no lesser role may upgrade. So what is
limited is where the key works and who may use it, and each limit fails closed.
**Rejected:** TOPF, a command run from outside the cluster, which holds the key
only for a run. It is mostly one developer's.
**First:** the programs that read every Secret stop doing so (#1261), the
others that still can are looked at (#1519), and what they could read is
rotated (#1521).

**The nightly tests keep the admin credential until then (2026-12-31, the
operator).** They were to be split first, so that no computer but Flux and the
converge held everything. Only `main` can start them, as with the converge, so
Tuppr does not wait for it. The split is #1548.

**Its namespace is closed before Tuppr is there (2026-12-31).** The API server
lets in what `main` declares and what follows from it, and refuses everybody
else whatever rights they hold
(`infrastructure/controllers/closed-tuppr.yaml`).

- **Each link has its own list.** A pod is made by Kubernetes for a ReplicaSet,
  and that for a Deployment. A list of who may make a pod alone would let in
  anybody's Deployment.
- **Nobody opens a shell there, the operator included.** Whoever has to takes
  the rule away first.
- **An order may not bring programs of its own,** and the three notes on a
  machine by which Tuppr would give it something else are refused.
- **Tuppr's command is named by its hash in each order.** It names one by its
  tag when the order says nothing, and that pod is refused.
- **Tuppr may change an order, and makes none.** It was held to leaving one as it
  is, and the trial showed that it first writes back what the order leaves out,
  so no upgrade began. A Tuppr that was taken over has the key to every machine,
  so holding it to an order's words protected nothing.
- **Tried** against a real API server, not on a cluster with Tuppr in it.

**Nobody becomes Flux, or one of Kubernetes' own controllers (2026-12-31, the
operator).** Found while the namespace above was closed: whoever may make a pod
in any namespace can make one that runs as Flux, which may do everything. Three
programs may, and the two cloud controllers may ask for the token of any
account. One of them taken over could have taken every rule away
(`infrastructure/controllers/closed-system.yaml`).

- **`flux-system` and `kube-system` are closed the same way,** by who makes what.
  The operator, Talos and OpenTofu are of `system:masters` and are never
  refused, so a rule that is wrong can be taken away.
- **A cloud controller still gets the token of its own worker account,** which
  it needs, and not that of Flux or of a controller that makes pods.
- **Flux does nothing for a stranger with its own rights.** Its install lets
  whoever runs a namespace write a release there, and a release that names no
  account is installed as Flux. Such a one is refused.
- **What it leaves:** Flux itself, as agreed. It does what `main` says.
- **Their settings are closed too.** Flux fills in what it applies from the
  Secrets and ConfigMaps beside it, and Cilium reads from one whether it holds
  anybody to a network rule. Four programs may write those in any namespace.

**Nobody starts anything beside a converge (2026-12-31, the operator).** A
converge runs inside the cluster, in a runner's pod, with the vault's token and
the cluster's admin credential, which every rule above lets through. The rules
had said no program inside the cluster held it, and that was wrong: a pod or a
shell beside a converge was the way round all of them
(`infrastructure/controllers/closed-runners.yaml`).

- **Only the runners' controller makes a runner's pod,** and only Flux and
  Kubernetes make the controller.
- **An order for a runner is judged in every namespace,** because each has a pod
  started beside the controller.
- **What is still open** was listed by reading what every program here may do:
  who may read the key that registers a runner (#1519), who may change a webhook,
  a definition or a volume, and what is root on a machine (#1520).

**What holds Tuppr's key runs on a control plane (2026-12-31).** Beside Traefik
or a runner, the key would be there for whoever broke out of a container, and a
control plane holds every key already. The namespace tells every pod, because
Tuppr builds an upgrade's pods with no setting for where they go
(`infrastructure/controllers/tuppr-placement.yaml`).

- **It does not cancel why control planes are kept clear** (epoch 02): Tuppr
  runs there only while an upgrade is due, and with a ceiling on its memory.
- **Flux stays on the workers for now.** Moved alone it would close one way of
  several, since a converge brings the admin key to a worker (#1552).

**Tuppr is installed switched off, and switched on for the length of an
upgrade (2027-01-01, the operator).** The job that runs after a converge will
start it, wait for the machines and stop it again. No pod of it runs until then
and it has no key (`infrastructure/controllers/tuppr.yaml`).

- **Rejected:** Tuppr always on, as most have it. Its key would be usable all
  day for an upgrade that is there a few times a month.
- **Kubernetes asks Tuppr of every order, and as its chart has it refuses one
  that Tuppr does not answer for.** Switched off, `main` could then order
  nothing. So an order is let through while it is off, and Tuppr still judges it
  while it runs. The chart's setting to leave this out was no way: without it
  Tuppr 0.5.18 stops as it starts.
- **What Tuppr would have said of an order** is asked before it is given. Renovate
  offers one minor version at a time, and a Kubernetes our Talos does not run is
  refused on the pull request. A jump made by hand is not seen there: the job
  that switches Tuppr on has to ask it.

**The orders are Flux's, one step at a time (2027-01-01).** The first worker, then
our tests, then the other machines, then Kubernetes
(`clusters/<site>/upgrades.yaml`). Flux applies a step when the one before it is
done, so a later order keeps its old version until then. They take their versions
from the release the site runs. They are held until something switches Tuppr on.

- **Rejected:** all of them at once. An order that waits for our tests counts as
  under way in Tuppr, and would hold up the one the tests are for.
- **Rejected:** the job giving them. An order is then gone when the job's own
  worker restarts, and a second program could order an upgrade.
- **Nothing waits for a step.** One is unfinished while an upgrade is due, and
  what ends it comes after the converge. The converge, the integration tests, the
  roll and the alert on a layer leave them out by their label, and one unfinished
  for two hours has an alert of its own.
- **Each step holds its versions itself.** Flux takes a step for done while its
  definition is unchanged, and does not see that a secret it reads has changed.
  In the trial that passed first, Kubernetes moved before the machines, and only
  the times in the log showed it. A step now goes when the one before it is done
  with the same versions.
- **No two orders pick the same machine.** Tuppr takes a machine to the version
  its order names, up or down, and looks again each time it starts. The order for
  the others would have taken the first one back while it was being tested.

**The machines let Tuppr in, and name their own installer (2027-01-01).**
Talos gives a key in Tuppr's namespace now, and Tuppr's pods reach the machines'
API. Neither gives anybody a key: that is made for the length of an upgrade, by
the job that switches Tuppr on, and no program of the cluster's may ask for it.

- **Each machine's configuration names the installer of its own image.** Left
  to Talos's generator it was the one for bare metal without our extensions,
  which is what cost a worker in #1508.
- **None of it restarts a machine.** Talos v1.14 applies every configuration to
  a machine as it runs.

**One thing upgrades a machine (2027-01-01).** The operator, when it was found
that a converge could do it too: "Two methods to do the same thing is not a good
system. We really should consolidate to one function per action." So Renovate
proposes a version, a merge approves it, and Tuppr carries it out.

- **What was found.** OpenTofu writes the Kubernetes version into each machine's
  configuration, and Talos moves the machine when that line changes. A new
  version would have reached every machine in one converge, with no order, no
  tests in between and Tuppr switched off. It was read in Talos's source and has
  not happened: the version had not moved since the site was built.
- **A converge builds and configures, on what the site runs.** It reads what each
  machine runs and writes that back. A new machine starts there too, and a site
  that runs nothing yet starts at its release.
- **It stops when it cannot tell.** A machine that stands and does not answer
  stops a converge before anything is changed, and so does a configuration that
  names another version than its machine runs. A machine that is gone is built
  again at what the others run.
- **Only a converge asks.** A plan, a record and the nightly check are handed
  what the last converge recorded. Asked afresh, an upgrade since would read as
  a change nobody made.
- **No new Kubernetes merged until the switch.** A pull request that changed it
  for a site that stands was refused, as it had been since Renovate began to
  offer one. That rule went with the switch, when Tuppr could carry one out.
- **Rejected:** keeping the version out of the configuration. Left out, Talos
  takes its own default, which moves the machine as well.
- **What goes:** the roll's own Talos upgrade and the revert that puts a version
  back, with the switch.
- **What it costs:** no upgrade happens while Tuppr is broken, a security fix
  included. The operator's own access is the way out, and no second machine path.

**The switch: a job turns Tuppr on, and off again (2027-01-02).** The deploy
workflow's `upgrade` job (`management/roll/upgrade.yml`, `task upgrade`), after
each converge and on the hourly timer, under the converge's lock. With nothing
due it ends at once.

1. It asks what the roll asks before a machine goes down, and takes the backups.
2. It switches Tuppr on, held, proves that Kubernetes asks it, and asks it about
   the versions. Then it lets go.
3. One worker moves. Our integration tests run against the site.
4. The other machines move, then Kubernetes. The site's health is asked again.
5. Tuppr is switched off and its key is gone, also when something failed.

- **It cannot empty the machine it runs on.** So it ends when that one is next,
  with Tuppr still on, and a second job goes on from another machine. That can
  happen once for each worker, and there are three turns for it. Cut off in any
  other way, the timer's next run goes on. GitHub starts that timer a few times
  a day and not each hour (#940).
- **What failed is not tried again by itself.** The result of our tests is kept
  for each version, in a ConfigMap beside Tuppr. The run says what to delete to
  have a version tried again.
- **What the roll still does** is replace a worker behind its pool and retire
  one (`management/roll/roll.yml`, `task roll`). It refuses to replace one while
  an upgrade is unfinished: the new worker would be at the release's version,
  and Tuppr takes a machine to the version its order names, down as well as up.
- **What went:** the roll's Talos upgrade, its revert, `talos_upgrades_from` and
  the rule that refused a new Kubernetes.
- **Every run waits its turn for the lock** (`queue: max`). GitHub keeps one
  waiting run otherwise, and the timer's would have thrown out the converge of a
  merge made during an upgrade. Epoch 16's decision 12 asked for this before
  machines move at any hour.
- **Rejected:** Tuppr's own silencing of alerts. It would need a way through the
  network from the pod that holds the key to Alertmanager. The job silences
  them, as the roll does.

### A failed converge does not get to pull this epoch forward

A converge that fails partway through applying leaves machines the config no
longer describes, and the obvious recovery - revert the change and converge
onto the revert - is a **scale-down**. So the rollback path is a second customer
for this epoch, and the question was asked directly: build cordon, drain,
PodDisruptionBudgets and etcd member removal now, so a failure can recover
itself?

**Chose:** no. A failed converge destroys only the machines it created that
never joined the cluster, and anything that did join is refused with a pointer
to this epoch.
**Rejected:** building the removal machinery inside epoch 01 to serve the
rollback case.
**Because:** three reasons, in increasing order of how much they matter.

The pieces named in the question are not the work. `kubectl cordon`, a drain
that respects PodDisruptionBudgets, and `talosctl etcd remove-member` are all
one-liners over tools already here. The work is making a config change _mean_
that sequence, in order, before OpenTofu destroys the VM - which is what a
machine controller is, and why the decision above is to adopt one rather than
write it.

An unattended rollback is the worst possible debut for a destructive
capability. It would first execute during a failure, on an estate already in a
state nobody has looked at, with no human watching. The first exercise of node
removal should be the deliberate, watched `5 -> 3` that is this epoch's
acceptance criterion.

And the rollback is the _lesser_ customer. #97 - a Talos image or schematic
change cannot reach a running estate - needs the same machinery, is a permanent
functional gap rather than a rare recovery, and is what should shape the
design. Building lifecycle to serve the rollback case would shape it around the
rarer requirement and then need reshaping for the real one.

**The tie is fail-closed rather than documentary.** The narrow destroy refuses
any machine that joined the cluster, and the refusal names this epoch. A note
saying "revisit in epoch 05" can be forgotten; a refusal announces itself the
first time somebody needs more than the narrow version does.

**What is and is not tech debt here**, stated honestly rather than
generously. Destroying a machine that never joined is permanently correct -
Cluster API would do the same, and adopting it does not make that wrong. The
debt is the hand-rolled answer to "did this machine join", which a machine
controller owns as a first-class fact rather than something inferred by asking
etcd.

### Several operations turn out not to need replacement at all

Written down because the first draft listed them as rebuilds and they are not.
A Talos version or schematic change is an in-place `talosctl upgrade`, node by
node. A Kubernetes version change is `talosctl upgrade-k8s`. Those are the two
most frequent node-level changes an estate actually makes, and neither is a
lifecycle problem. What genuinely needs replacement is narrower: hardware that
has gone, a move between hypervisors, and a resize the hypervisor cannot do
live.

### Add before removing, and never sit even for long

> **For control planes only, since 2026-12-02.** Workers are taken down before
> their replacement is built, `maxSurge: 0` in Cluster API's terms: a spare
> worker's memory held idle on a host run lean is the reserve this estate
> does not keep. See "Worker pools" below.

**Chose:** grow to N+1, wait for health, then shrink to N - which is what
Cluster API's surge behaviour does by default.
**Because:** removing first takes a five-member cluster to four, where quorum
is still three and the tolerance for a second failure is gone precisely while
one node is deliberately being disturbed.

### Identity is the machine, already

`for_each` keyed by host octet landed in epoch 01, so a single-node change is
expressible rather than being a renumbering of everything after it. That
remains the precondition for any of this, whichever mechanism drives it.

### Rejected for now: workers that scale to zero

**Chose:** a permanent worker floor, with elasticity deferred until something
would actually receive the capacity it frees.
**Rejected:** Cluster Autoscaler scaling a worker `MachineDeployment` from zero,
so that no workers exist until a job is queued.
**Because:** the mechanism is real - CA supports scale-from-zero and CAPI with
the Proxmox provider would create the machine - but on this estate nobody
receives what it releases.

In a cloud, scale-to-zero is a billing mechanism: the machine stops being
rented. Here there is no bill. The hypervisor is single-tenant, its memory is
paid for whether or not a VM holds it, and the power difference between an idle
VM and no VM is inside the noise. [`02-abstraction.md`](02-abstraction.md)
already makes half this point - "what autoscaling buys on bare metal is better
packing and faster response to load, not elasticity" - and with one tenant even
the packing argument is empty.

**What it would cost is measured rather than assumed.** Epoch 01's merge-driven
scale-up put two new nodes at nineteen minutes old and Ready. CAPI-driven
creation would be considerably faster than a full converge, but it is still a
Proxmox clone, a Talos boot, a config apply, a cluster join and then a cold
containerd cache pulling the runner image with no layers on disk. Minutes, not
seconds - paid by every lane in a cold burst, including the 40-second ones. CA's
default scale-down delay is ten minutes, so a push arriving shortly after the
previous one catches the pool mid-teardown and pays it again.

**The layer that should scale to zero already does.** The runner scale set sets
`minRunners: 0`: the listener watches the queue and creates ephemeral runner
pods per job. "Spins up when work arrives" is already true where it costs
seconds. The question was only whether the machine underneath also disappears,
and that is the layer where it costs minutes and buys nothing.

**Two honest qualifications**, so this is not read as the capability being hard.

Worker removal is genuinely smaller than this epoch's acceptance test. Two of
the three hard requirements above - etcd member removal, and not destroying the
machine running the destroyer - are control-plane problems. **Workers are not
etcd members.** Removing one is a cordon, a drain honouring
PodDisruptionBudgets, and a destroy. Unbuilt rather than difficult.

And the sequencing objection is this record's own: an unattended rollback was
rejected as the worst possible debut for a destructive capability. Scale-to-zero
makes node destruction the routine hot path, firing on CI's schedule dozens of
times a day, before it has been performed once deliberately with somebody
watching. Same objection, different trigger.

**The trigger that would revisit this:** a second tenant genuinely competing for
the hypervisor's memory - the epoch 03 workloads, or a second site sharing
hardware - so that capacity released by a departing worker goes somewhere rather
than back into an idle pool. Until then the worker floor stays warm, and the
first worker holds the container and tool caches that make CI fast.

### Adding a node needs no manual step after the vault entry

Moved to [`10-second-node.md`](10-second-node.md), which owns it. It was cleaved
from this epoch on 2026-10-03, because none of it can be exercised until a
second server exists.

### A plan restarts one machine at a time, and Conftest says so (2026-12-02)

> **Changed 2026-12-03:** the count went. The rule now refuses any machine
> taken down undrained and allows any number of workers deleted for the roll
> to retire; room is the engineer's trial. See decision 5 under "Replacing a
> worker that is behind its pool".

**Chose:** a configuration rule,
`policy/conftest/rules/plan_restarts_one_machine_at_a_time` (renamed
`plan_takes_no_machine_down_undrained` on 2026-12-03, when it stopped counting),
over the plan a
pull request makes against the as-built record. It refuses a plan that
restarts more than one machine, by address (#799). Every change to a running
machine counts as a restart unless each attribute it changes is one the rule
names as applied in place, and a replacement counts too. Both of a pull
request's plans are judged, each on its own: what merging does now, and what
the site does once it runs the change's modules.
**Because:** a release that resized the workers stopped all three at once on
2026-10-22, and the converge's runner with them. One machine down at a time
is how a cluster is changed anywhere, so the rule says that and nothing about
where the runner sits (the operator, 2026-12-02).
**Where it runs:** on the pull request only. That plan holds keyed
fingerprints and no real value, so the repository can stay public. A
converge's own plan holds real values, and judging it would write another
file of them; every change reaches a site through a pull request.
**What it costs:** a worker's size is one value all three share (#615), so a
resize of the workers is refused until the roll applies machine changes one
at a time (the second play, under "Not built" above).
**Rejected:** a refusal written into the contractor, which epoch 06 is
shrinking to what has no standard tool.

### Worker pools, and a new size reaching a worker only when it is replaced (2026-12-02)

**Chose:** a site's workers are pools (`worker_pools` in its config), each
with a `count`, a size (`num_cores`, `memory_mib`), the `hypervisor` it runs on,
and where its addresses start (`first`). It is the standard shape: a cloud's
node pools and node groups, and Cluster API's `MachineDeployment`, each a
named pool with a count, a size and a placement. The name is only a key. The
fields are spelt as Cluster API's Proxmox provider spells them, so a pool
becomes a `MachineDeployment` when Cluster API is adopted. `first` is the one
field of our own, there because a machine's address is its identity here,
and it goes with IPAM (below).
**A new size reaches a worker only when the worker is replaced**
(`ignore_changes` on its size), as a launch template and Cluster API's
machine templates work. `workers_behind_their_pool` names each worker still
at its old size. Agreed by the operator after its pros and cons: no config
edit restarts anything; the declaration and the running machines differ until
the roll catches up, and a rebuild costs minutes a restart would not.
**Workers rotate without a host reserve.** The old worker goes down before its
replacement is built. The buffer is the site surviving the loss of one worker,
held in the cluster by priority classes and measured by epoch 04's alert on
must-run memory with one worker gone. Agreed by the operator on 2026-12-02
for a host run lean: a spare worker's memory held idle is what lean rules out.
The cost is one worker short while a worker is replaced, and the site staying
one short if a replacement will not come up. **Owed by the replace path:** it
refuses to start while must-run work would not fit on the workers left.
**Because:** a site on a second hypervisor wants workers of another size there,
and the round-robin placement moved existing workers whenever a hypervisor was
added. A pool's placement is declared, so adding a hypervisor moves none.
**Migrated in two steps, because a site runs its pinned release's modules
with `main`'s config.** Changing site0's config straight to pools would have
had its release, which reads only `worker_count`, plan to delete all three
workers. So the modules and the contractor read both, `worker_count` as one
pool dealt round the hypervisors at the size workers were, and refuse a site
that says both. When every site's pinned release reads pools, the config
moves to `worker_pools` and `worker_count` goes. Done on 2026-12-03 (#924),
once site0 ran v2026.12.1: its plan changed no machine, and the cluster root
passes `workers_behind_their_pool` up for the replace path (#926).
**Found on the way, and closed:** the rule that a plan takes one machine down
at a time (#799) counted restarts and replacements but not deletions, so a
plan deleting every worker at once passed it. A deletion counts now.

### Replacing a worker that is behind its pool (agreed 2026-12-02)

Tracked as #926. Blocked until the cluster root reads
`workers_behind_their_pool`, which it does since #928.

**The standard it copies:** one step of a Cluster API `MachineDeployment`
rollout with `maxSurge: 0`, which is also a cloud node pool's surge-free
upgrade.

| Cluster API's step                                  | Here                                                                                                                |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| The next outdated machine                           | `workers_behind_their_pool`, lowest address first                                                                   |
| Check before touching anything                      | The roll's refusals, and refuse while `MustRunWorkDoesNotFitWithAWorkerGone` fires                                  |
| Cordon and drain inside disruption budgets          | The roll's `k8s_drain`                                                                                              |
| Wait for volumes to detach                          | No `VolumeAttachment` names the node, or refuse: a Proxmox VM destroyed with a disk attached takes the disk with it |
| Delete the machine, build one from the new template | OpenTofu's `-replace` of that worker's VM, and of its Talos configuration, both named by the contractor             |
| Ready and healthy before the next                   | The roll's wait and health checks                                                                                   |

**Decided by the operator:**

1. **The roll drains; OpenTofu's `-replace` rebuilds.** For now the roll runs
   `contractor converge-site -replace <worker>`, one flag passed straight to
   OpenTofu, as a **bridge**. When epoch 06's criterion 8 lands, the roll calls
   `op run -- terragrunt apply -replace=…` and the flag is deleted.
2. **It runs right after the converge of the merge that changed a size,** and
   only if that converge succeeded, so a failed converge's revert comes first
   and no machine is touched. A failed replacement offers a revert of the
   merge, as a failed Talos bump does. Merging it puts the workers behind the
   old size, and the same path replaces them back. When epoch 16's piece 14
   makes the revert automatic, nothing here changes.
3. **One roll:** a machine is behind on its Talos version or its size, and gets
   `talosctl upgrade` or a replacement, under one set of refusals, silences,
   events and health checks.
4. **Workers only.** Control planes are replaced by surge (below).
5. **Lowering a pool's `count` goes through the same path,** drained before the
   converge deletes the machine. Today it deletes one without draining.

**Corrected 2026-12-03, as built (#932):** the configuration is not rebuilt by
`replace_triggered_by`, as the table first said. The converge applies its
steps one at a time, so the step that sends a worker its configuration does
not see the machine being built again, and the trigger never fires. The
contractor names both addresses to `-replace`, as it already did for an
untrusted worker. No module changed, so no release was needed first.

**Decision 5, agreed 2026-12-03: held to capacity, not to a count.** The
operator asked why "one at a time" was a number and not a real guard. It
stood for two properties, and each now has its own mechanism:

1. **Nothing goes down undrained.** #799's rule refuses a plan that restarts a
   running machine where it stands (even one), rebuilds one, or deletes one,
   except a worker deleted, which the roll retires first: before the
   converge, each worker the config no longer has is drained, its volumes
   detached, shut down (`talosctl shutdown`, so nothing registers its node
   again) and its node removed, one at a time. The converge then deletes
   machines already empty, and refuses to delete one the cluster still runs.
   An untrusted zone's machine is rebuilt with nothing to drain. A control
   plane waits for the surge path.

   _As built:_ the first design had the converge hold the deletion back with
   OpenTofu's `-exclude` and delete it later with a `-retire` flag. OpenTofu
   refuses `-exclude` beside `-target`, which every step of a converge uses,
   so the roll retires before the converge instead: Cluster API's own order,
   drain then delete, with no flag added to the contractor.

2. **What cannot wait still fits on what the change leaves.** The engineer's
   trial, run on every pull request, is given the workers the change leaves:
   those its pools take away are gone, those it resizes are at their new
   size, and each one left is taken away in turn, as the roll does. It is
   Cluster Autoscaler's question before it removes a node, asked before the
   change merges.

So a pool lowered from five to three is one pull request: the trial passes it
if what must run fits on three with one of them down, and the roll retires
two, one at a time.

**Proof:** the roll's test harness, with `kubectl` and `talosctl` faked on
PATH and a fake `contractor`. It shows the drain comes before the replace, and
that the replace is refused while a volume is attached, while the must-run
alert fires, and for a second machine before the first is Ready. On the site,
the first worker resized from 8 to 6 GiB shows it.

### Control planes are replaced by surge, behind a shared address (agreed 2026-12-02)

**Surge withdrawn 2026-12-03; the shared address stays.** The roll is a
stand-in for Cluster API and gains nothing new (see "Cluster API evaluated,
and not adopted yet"), so a control plane is replaced by Cluster API when it
is adopted, and until then only upgraded in place. #316, the shared address,
is still built: Cluster API needs a control-plane endpoint that is not one
machine's. What follows is kept as the reasoning for both.

**A Talos or Kubernetes version change is not a replacement:** both are in
place, one machine at a time, and need no spare room. Replacement is for a
size change, a move between hypervisors, or a dead host, and for those the
standard is surge (`maxSurge: 1`, Cluster API's control-plane default). A new
control plane joins etcd and must vote before the old one leaves, so quorum
never falls to two of three. The host reserve kept for control planes is that
one spare.

**First comes #316: Talos's shared virtual IP carries the cluster endpoint.**
A surged replacement cannot take over from `cp-100` while every kubeconfig and
machine configuration names it. KubePrism (port 7445) already gives every
node's pods a local endpoint to every control plane; this is the half outside
it. When it is built:

1. **The address must be in the control planes' own subnet**
   (`10.<octet>.10.0/24`), because the address is announced at layer 2. The
   pool reserved in `10.<octet>.20.0/24` is another subnet and cannot carry it.
2. **Changing `cluster_endpoint` changes every node's machine configuration,**
   so the roll applies it one node at a time (rolling machine configuration,
   under "Not built" above), never in one apply to every node.
3. **The site's machines are on a Proxmox SDN zone,** so the address moving
   between machines is shown on the site by one failover before anything
   relies on it.

The talosconfig keeps listing every control plane's own address: Talos's
documentation says not to use the shared address for its API, since it is
held only while etcd is healthy. Then control planes become members listed
like pools, so a surged replacement has a free address, and the reserve is
taken back from the untrusted worker first.

### site0's workers at 6 GiB (2026-12-03)

**Chose:** site0's worker pool from 8192 to 6144 MiB, the first size change
the replace path carries.
**Because:** the game server, which the workers were sized to hold (4 GiB on
any one of them), left the estate (#921). It frees 6 GiB of the host's memory,
which the devbox is to take (declared 16 GiB, given 4; it goes to 10).
**What it rests on, and what it does not:** the engineer's trial with the
site's own scheduler, against the record of 2026-12-03: with every worker at
6 GiB and each in turn gone, what cannot wait still fits. Refused while the
game server's 4 GiB was still counted, stamped once it was not. That is what
is requested, not what was used under load: the record's requests were 0.9,
2.4 and 2.0 GiB a worker without the game server. If use under load proves
larger, the size goes back up the same way.

### A merged version is rolled at once (2026-12-30)

**The trouble.** v1.14.9 was merged on 2026-12-28, and its converge put it on
the site that evening. The roll that followed the converge found its window
shut and ended, as did every timer's run until one fell in the window a day
and a half later. To the operator, an upgrade nobody expected began on a
worker at an hour nobody chose.

**Chose** no window and no timer (the operator: "We do not create a
maintenance window. We push updates and the cluster adopts those updates
automatically and safely"). The roll follows each converge, in the same run,
and goes on until every machine is on the version. What keeps it safe is
what it asks before and between machines, and not the hour. Machines may
restart in the daytime.

- **It is not skipped in silence.** A site that is not fit to be rolled fails
  the run, and an issue says why. The next converge asks again, or
  re-running the failed jobs of the run does.
- **What it costs:** a roll holds the converge's lock, so a merge made while
  one is under way waits for it.
- **This replaces** the decision below, and the roll needs no alarm of the
  site's own any more. The expediter's release still has an hour.

### The roll's window waits for the site to run its own work (2026-12-07)

_Replaced on 2026-12-30, above._

**The trouble (#940).** The roll acts only between 02:00 and 05:00 on the
site's clock. GitHub's scheduler is what wakes it, and GitHub does not wake
it then. Measured from 2026-11-20 to 2026-12-07:

- The hourly `deploy-infrastructure` schedule ran 1 to 4 times a day, at
  hours of GitHub's choosing.
- Even the daily `0 4 * * *` integration run, which GitHub starts every
  day, started 8 to 10 hours late on most days, between 12:00 and 15:00
  UTC.

So asking at fewer, fixed hours does not help either. Upgrades have mostly
not happened, and expedite's 4am release has the same trouble.

**What was settled first.** The site does not need a clock of its own:
Talos keeps every machine on standard time by NTP. What it lacks is an
alarm, something running that starts the work at an hour. The standard
alarm is a Kubernetes CronJob, whose `timeZone` names where the site is.
A homelab running self-hosted applications needs one: machine upgrades,
applications moving to their supplier's builds, and nightly passes all
want an hour when nobody is using them. So the question was when, not
whether.

**Expedite stays.** Dropping its schedule was offered, since no
application declares an `upstream` since #921. The operator kept it: it
is the general way a third party's application is kept on its supplier's
build with nobody involved, and the site's alarm is for it as much as for
the roll.

**Weighed:**

- _Drop the window_, rolling on whichever of GitHub's runs comes first.
  Rejected as arguing about details of a stopgap.
- _A bridge_: CronJobs on the site that ask GitHub to start the workflow
  (`workflow_dispatch`), with a GitHub App holding only _Actions: write_ on
  the site. Small, and removable. Rejected because it is a half measure
  that the end state makes obsolete.
- _The end state_: the site runs the roll and expedite itself, as Jobs on
  its own CronJobs. That needs the keys the work uses (Talos's, the
  vault's, GitHub's for expedite) on the site. Today that would be the
  standing admin key Tuppr was rejected for.
  [Epoch 15](15-expiring-keys.md) is where the site comes to hold keys that
  expire.

**Chose** to wait for the end state (the operator: "Why build a half
measure when we know what we need as an end goal and that makes the bridge
obsolete"). The alarm is in epoch 15. Until then the roll acts only when
one of GitHub's runs happens to fall in the window. #940 stays open
against it.

### Reservations follow measured use, by VPA (agreed 2026-12-13)

Criterion 9.

**Chose:** Kubernetes' Vertical Pod Autoscaler, from its upstream chart.
The other free tools (Goldilocks, KRR) recommend sizes and apply none.

- **The floor is measured, and VPA measures it.** A request follows VPA's
  recommendation, on VPA's own settings: the operator, "It's VPA and
  whatever VPA says." It moves a request only when the request is outside
  its confidence band, which is wide while history is short, so what was
  declared stands until load has been seen. Each container also has an
  absolute minimum, the publisher's where there is one.
- **No workload is sized to a quiet stretch.** A load rarer than VPA's
  window would shrink in it. The operator: "Ideally we don't have a
  workload that fits that description." None is given a fixed floor. One
  that turns up is a question then, not a mechanism now.
- **No measurement lives in code.** A manifest declares a first guess,
  a minimum and a ceiling. What a workload uses is read from the logs, by
  VPA at runtime and by the engineer from the as-built record. The
  operator: "I would love to remove any measurement out of code so it's
  all just reviewed by cached logs."
- **The engineer stays, and holds each ceiling** to the site's room with
  each worker gone in turn. Catching an over-full change at its pull
  request is where a program of ours makes sense (06, "Custom programs give
  way to standard tools"). A smaller floor therefore lets no merge through
  that would not fit at its ceiling. What it frees is room at runtime, for
  work that can wait.
- **A memory limit is the container's ceiling**, declared as what one
  container may take and held by the engineer. VPA sets requests only:
  moving the limit with the request would carry the batch runner's eight
  to one far past any worker, and no limit at all lets a runaway take its
  neighbours' room before anything stops it. So #958's limit is what a
  worker can give one pod, not a peak plus a margin.

**What it needs first, found while building (2026-12-14).** VPA reads
each pod's use from the cluster's metrics API, and nothing on the site
serves it. Epoch 04 chose metrics-server for that on 2026-09-17 and never
installed it: it waits on each kubelet's serving certificate being signed
by the cluster, a change to every machine (#435, #471). That was 04's
unfinished work underneath 05's, and it was found by building and not by
reading. The operator: "Ideally we would have known that was a pre-req
already or we finished 4 prior to moving on." Before a piece of this
epoch starts, what it stands on in 04 is read for whether it is done.

The order this forces. metrics-server needs cert-manager's kinds, so it
sits in `infra-configs`, the layer that holds the state database, and that
layer waits for everything in it to be ready. metrics-server is not ready
until the kubelets serve the new certificates, which they do only once the
site runs the release with the setting, and a converge waits for the
database's layer. Merged first, it would leave the converge that fixes it
waiting on it. So:

1. Every kubelet asks the cluster for its serving certificate
   (`serverTLSBootstrap`), and an approver of those requests runs. Which
   approver turned into a larger question (below).
2. The site moves to the release with the setting; its converge applies it.
3. metrics-server, its certificate issued by cert-manager, so the API
   server checks it and does not skip the check as upstream's manifest
   does.
4. VPA, the batch runner's ceiling, and the engineer counting ceilings.

**Who approves a kubelet's certificate is who holds the truth about the
machines (2026-12-14).** Kubernetes approves a kubelet's client certificate
itself and never its serving certificate: the kubelet writes its own
addresses into the request, and only the infrastructure knows which machine
has which address. On a cloud the provider's cloud controller manager holds
that truth. The estate runs none, so it does that controller's work by hand,
and every approver on offer was a stand-in for the missing seat. The
operator asked what adopting one would take out of the estate, custom code
or a supplier. The design is #1073, and step 1 waits on it.

**Rejected:** the floor fixed at today's declared size. It guards against
sizing down from an idle reading, which VPA's confidence band and the
window already do. Must-run quotas scoped by priority class were
also rejected: they catch an over-full change only once it is deployed,
and they would be a second owner of the engineer's check.

### The parts of a standard cluster, and who fills each (audited 2026-12-14)

Two parts every Kubernetes cluster is expected to have were found empty by
accident, each while building something else: the metrics API, for
criterion 9, and a cloud controller manager (#1073). Their jobs had been
done by hand, one at a time, as each need came up. So the estate was read against
the parts a cluster ordinarily has, on purpose. The rebuild of site0
(#1073, agreed) is the one moment a part that belongs at build time costs
nothing, so the column that matters is the last.

| Part                         | Filled by                                      | State                                                                                     | Best added at build?                                                                 |
| ---------------------------- | ---------------------------------------------- | ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Control plane                | Talos                                          | Filled                                                                                    | -                                                                                    |
| Cloud controller             | None                                           | **Built 2026-12-17:** Proxmox's and Talos's (#1073)                                       | **Yes:** every kubelet waits for it from its first start                             |
| Kubelet serving certificates | Self-signed                                    | **Built 2026-12-17:** signed, and checked (#1073)                                         | Yes, with the cloud controller                                                       |
| Shared control-plane address | None; the endpoint names one machine           | **Agreed, unbuilt:** Talos's shared virtual IP (#316)                                     | **Yes:** the endpoint is in every certificate and kubeconfig                         |
| Network                      | Cilium, replacing kube-proxy                   | Filled                                                                                    | -                                                                                    |
| Storage                      | The Proxmox storage driver; OpenEBS hostpath   | Filled                                                                                    | -                                                                                    |
| DNS                          | CoreDNS, from Talos                            | Filled. Its replicas share a machine (#274)                                               | No                                                                                   |
| Metrics API                  | None                                           | **Empty.** metrics-server, chosen in 04, never installed                                  | No: Flux, after the rebuild                                                          |
| Pod autoscaling              | None                                           | VPA agreed (criterion 9); the horizontal autoscaler is built in and needs the metrics API | No                                                                                   |
| Machine autoscaling          | None                                           | Rejected for now (decision above); Cluster API first (#974)                               | No                                                                                   |
| Descheduler                  | None                                           | Criterion 14                                                                              | No                                                                                   |
| Monitoring and alerting      | kube-prometheus-stack                          | Filled                                                                                    | -                                                                                    |
| Logs                         | None                                           | Deferred in 04, with its trigger                                                          | No                                                                                   |
| Certificates                 | cert-manager                                   | Filled                                                                                    | -                                                                                    |
| Gateway                      | Traefik, Gateway API                           | Filled. Who owns routing is #1072                                                         | No                                                                                   |
| Admission policy             | ValidatingAdmissionPolicy, Pod Security labels | Filled                                                                                    | -                                                                                    |
| Secrets in the cluster       | Made by OpenTofu from the vault                | OpenBao is 15's                                                                           | No                                                                                   |
| Backup of volumes            | Each workload's own; CloudNativePG's           | Velero deferred to the second stateful workload (03)                                      | No                                                                                   |
| GitOps                       | Flux                                           | Filled                                                                                    | -                                                                                    |
| Node problem detection       | None                                           | **Not decided** (#1074). Nothing reports a machine's kernel or disk faults to Kubernetes  | No                                                                                   |
| Image cache                  | None                                           | **Not decided** (#1075). Every machine pulls from the registries itself                   | Talos's registry mirrors are machine configuration, but change on a running site too |

**What goes into the rebuild:** the cloud controllers with signed kubelet
certificates (#1073) and the shared control-plane address (#316). Every
other empty part can arrive through Flux on the rebuilt site. Node problem
detection and an image cache are filed to decide, not decided here.

**Built 2026-12-17: the cloud controllers and signed kubelet
certificates.** Both controllers are rendered from their charts at the
versions `scripts/versions.env` pins, and the cluster root applies them the
way it applies the CNI: by `kubectl` after Cilium, with the token in a
Secret it makes from the vault and never puts in state. Proxmox's runs only
`cloud-node` and `cloud-node-lifecycle`; Talos's runs only the approval of
kubelet certificates, reading the machine through Talos's API with
`os:reader`. Every machine starts with `--cloud-provider=external` and asks
for a serving certificate. The topology labels the config used to set by
hand are gone, because the controller sets them. The API server checks a
kubelet against the cluster's authority, and so does Prometheus, which
skipped the check before. The health gate now waits on the controllers,
because CoreDNS does not run on a Node that no controller has initialised.

**Both controllers run on the control planes (agreed 2026-12-17).** It is
the standard place for a cloud controller and each chart's default, and
the approver has no choice: the Talos API it reads is served only there.
They name Kubernetes' own `system-cluster-critical`, because the estate's
priority classes arrive with Flux, after the cluster root applies them.
The guard that keeps workloads off the control planes declares both, as
it declares the CNI. Checkov is told not to read their renders, also as the
CNI's: what it still finds is what a controller is (an API token, no
traffic to be ready for, approving certificate requests). Trivy reads them
and holds them to a read-only root, which their values set.

**What merging them did to the running site (#1096, accepted 2026-12-17).**
Flux applies `main` at once, and the Prometheus half arrived with it,
checking kubelet certificates that the running site's kubelets still sign
themselves: kubelet scrapes fail on an unknown authority until the rebuild.
The module half reaches a site only with its release, and that release is
the rebuild's: merging its versions pull request as a converge would move
running kubelets to an external cloud provider in place. Nothing marks such
a release yet; #1096 is filed for both.

### site0 is rebuilt, with everything a rebuild alone can change (agreed 2026-12-14)

**Chose:** demolish site0 and build it again. It runs no application, so
this is the cheapest moment there will be. The operator: "Ideally we can
stuff as many things that require a rebuild in while we can." It carries:

- **The cloud controllers** (#1073): Proxmox's for the machines, Talos's
  for approving kubelet serving certificates. The kubelets' certificates
  are signed, and the API server and Prometheus check them. The Proxmox
  controller's read-only token is made by the hypervisor play like the
  storage driver's, and its Secret is applied with the controllers in the
  cluster root, the CNI's way, so it never enters OpenTofu's state and is
  there before any node needs initialising (agreed 2026-12-14; the other
  way was the platform module, in state and after the cluster's health
  gate).

  **Built 2026-12-17: the token reads the site's machines and nothing
  else.** Read in the controller's source (v0.16.1), it asks the hypervisor
  three things: its version, the machines it may see, and a machine's
  configuration. So its role is `VM.Audit` alone, on the site's three pools
  of machines (control planes, workers, untrusted), and the play refuses a
  grant anywhere else. Its documentation grants `VM.Audit`,
  `VM.GuestAgent.Audit` and `Sys.Audit` at `/`, which would read every
  machine on the host, another site's too; the other two serve features
  left off (addresses from the guest agent, HA groups). It finds a
  machine's VM by the SMBIOS UUID the kubelet reports, and requires the
  VM's name to start with the Node's.

  It arrives in two pull requests, because the template is rendered from
  the vault before the play runs. The play's comes first, and the operator
  runs `task configure-hypervisor` once so the vault holds the token; then
  the controllers, which read it.

- **The shared control-plane address** (#316), as designed on 2026-12-02.
- **Talos 1.14:** built at v1.14.7, then rolled to v1.14.8 as this epoch's
  first real roll, with the three proofs above. The untrusted zone's taint
  moves to the setting 1.14 brings for it.

  **Built 2026-12-17 (#1099), reverted the same evening (#1102), and the
  taint did not move.** Talos v1.14 keeps each concern in a document of its
  own, and its generator writes them: the kubelet's settings in
  `KubeletConfig`, a node's labels and taints in `KubeNodeConfig`, the
  network, kube-proxy, Flannel, KubePrism, the API server, the scheduler and
  the controller-manager each in theirs. A v1alpha1 field beside the
  document that replaced it is refused when the machine validates its
  configuration (`talosctl validate`, v1.14.7: "kubelet config is already
  set in v1alpha1 config (.machine.kubelet)"), and the provider passes it
  without a word. So every patch moved, not only the kubelet's, and the
  configurations generated with provider v0.12.0 for each kind of machine
  were validated with talosctl v1.14.7. `etcd` and `externalCloudProvider`
  stay in the v1alpha1 document. The zone's taint stays a kubelet argument:
  `KubeNodeConfig`'s own documentation says a worker may not modify its
  taints under NodeRestriction. A new 1.14 cluster's defaults are taken as
  they come: the container plane isolated from the operating system's own
  processes (`SecurityProfileConfig`), a weekly trim of the filesystems, and
  the ephemeral volume mounted with `secure`.

  Its merge broke the running site (below, #1101), so it lands again in
  three steps (agreed 2026-12-17):

  1. The modules say the Talos version the machines run (`talos_version` on
     every machine's configuration), which is what provider v0.11 already
     generated for. Its plan (#1105): no change at the merge, and the
     release half line for line the cloud controllers' (#1094), so it adds
     nothing a release would do.
  2. The v1.14 documents, Kubernetes 1.37.1, `talos_upgrades_from` v1.14
     and the cluster root's provider v0.12.0, together (#1108). They cannot
     be apart: provider v0.11 does not know the documents ("KubeletConfig
     v1alpha1: not registered"), so a build with them needs v0.12.0. A pull
     request's plan does not show it - it reads the machines' configurations
     only at apply - which is why the step can look separable when it is
     not. And they cannot meet the
     running site: every release since #1094 carries the cloud controllers
     (#1096), so the pin cannot move before the rebuild, and the provider
     against the old modules is #1101 again.
  3. So the operator pauses the converge by hand across the change: the
     deploy workflow is disabled, #1108 merges and is published, the pin to
     that release merges, site0 is demolished, the workflow is enabled again
     and the site is built from `main`. Everything merges while the site is
     up, because the merge queue needs the zone's machine (#1104); and `main`
     never asks a running site to apply this release. `build-site` builds
     only from a published release, which is why the merge comes first. A
     planned hand step, recorded here as one: what would have made it
     unnecessary is #1103.

- **Each machine's system disk encrypted.** The key sits with the
  hypervisor, so this makes a copied VM disk, a backup of one, worthless,
  and does nothing against a compromised hypervisor.
- **#584:** the database operator waits for the monitoring definitions.

- **Post-quantum, where it matters now** (the operator: "wrap all of them
  together in the larger change"). The break-glass key becomes a
  post-quantum one (age's hybrid ML-KEM recipients, age pinned by the
  delivery lock and no longer Debian's), generated once by the operator, so
  the rebuilt site's first state dump is post-quantum from its first day;
  the old key is kept only to read older backups. The contractor refuses a
  recipient that is not post-quantum, and a Semgrep rule refuses Go that
  narrows TLS curve preferences, which would switch the hybrid key exchange
  off. Traffic between machines is encrypted by Cilium (WireGuard), which
  it was not at all. Whether Tailscale agrees keys post-quantum was
  checked: it does from v1.106, and only between two peers both on it,
  which the hypervisors are not held to (below). The estate's cryptographic
  inventory is kept in this record, the first step CISA, NSA and NIST
  prescribe.

  _Missed on one pool, found 2026-12-20 (#1139)._ The image with age 1.4.0
  went to the estate's main runner scale set alone (#1082). The batch scale
  set kept the image with Debian's age, which reads an `age1pq1` recipient
  as a plugin it does not have, so the nightly integration tier, which runs
  there, halted at its backup every night from 2026-12-17. The converges run
  on the main set, so their state dumps were made. The image is one fact
  written in two manifests, with nothing holding them to each other.

**Left as they are:** the control planes' sizes (the operator: "We don't
need to do anything with C"). **Could not go in:** Cluster API (#974),
blocked by ionos-cloud/cluster-api-provider-proxmox#972.

### A converge replaced the zone's machine and left it unconfigured (#1101, 2026-12-17)

**What happened.** #1099 moved the cluster root's provider to v0.12.0. A
root is read from `main` at the merge; the modules come from the release a
site's line names, and that was still the old one. Those modules named no
Talos version, so the new provider generated for its own, v1.14. The zone's
machine is rebuilt whenever its configuration changes, so the converge
destroyed it and built another; then all three control planes refused the
configuration, and the converge stopped before the new machine was given
one. Prometheus reported a node gone.

**The plan said so.** #1099's plan listed, under "merging this does only
the above", the zone's machine replaced and every control plane's
configuration changed, and ended "THIS PLAN DESTROYS OR REPLACES RESOURCES.
Read every line above before merging." The pull request was described as
reaching a site only by the rebuild, without that comment being read. A
warning that ends in somebody reading it is the gap.

**The repair could not pass its own checks.** The pull-request lanes run on
the zone's machine, so #1102's lanes queued with nowhere to run. The
operator converged #1102's branch by hand from the workstation, whose
converge is not held to `main`, and the estate matched its configuration
again. That is a recovery run by hand, so it is a defect: #1104.

**Why the roll did not help.** The zone's machine is outside #799's rule by
design (decision 5: "rebuilt with nothing to drain"), so it is replaced
destroy-first; and its eight gibibytes are a hard allocation the host has
no room to double, under the lean decision of 2026-12-02. The exemption
assumed losing it costs only the jobs on it; it is also where the fix's own
checks run (#1104).

**A machine built again is sent its configuration by OpenTofu
(2026-12-23).** The converge builds the zone's machine in one apply and
configures it in a later one, which sees no change to a machine that already
stands, so it planned the configuration as already sent. The contractor's
clean-snapshot step made up for that by forcing the resend, and that step
goes with the sweeper's wipe ([16](16-fast-feedback.md), decision 16). The
module now keeps the machine's network address, which each new machine is
given afresh, and sends the configuration again when it changes. Checked
on a stand-in of the same shape, built in one apply and configured in the
next: the old form planned nothing and this one planned the resend. Not yet
seen on a real machine, and no test holds it: OpenTofu's mocked providers
rewrite a resource's values on an apply that changes nothing, so a test
passed against the old form too. No site has a zone now, so this is seen to
work before one is declared again.

**A converge that deletes a machine records the hypervisor without it
(2026-12-23, #1224).** The cluster root stores what each hypervisor holds,
for the as-built record. #1000 had it read again once machines are built,
but a machine is deleted later, by the apply that finishes the root, so
removing the untrusted worker left a record that still held it. The
hypervisors are read once more after that apply, and it is made again when
they differ, which changes that one output.

**Designed and parked (#1103).** Only a release changes a machine, with no
bypass: the config validated offline on the pull request, the dry run of
every machine's new configuration before any is touched, a converge that
holds machine changes until a release, and the root's provider lock and the
config template carried by the release. `tofu-controller` was re-evaluated
as the converge's eventual form, once epoch 15's OpenBao removes the
credentials it would otherwise keep in the cluster. Nothing of it is
scheduled; the issue holds the design, its costs and four open decisions.
Dependabot's own switch to its `opentofu` ecosystem is parked with it
(#1098): it would open standalone bumps of the cluster root's provider,
which is this path again.

### A machine that stands is changed with its release (decided 2026-12-22)

This replaces the design parked in #1103. **Chose** one configuration rule,
`plan_machines_change_with_the_release`: a pull request whose plan alters a
machine that stands moves the site's line in `management/versions.json` in
the same pull request, or it is refused. **Over** the parked design: a
converge that held machine changes back until a release, a dry run of every
machine, and the provider lock and the template carried by the release. The
operator asked how other organisations do it. They pin everything an
environment runs to one version, and nothing established holds changes
back. A held change would also have failed the nightly drift check, which
fails on any difference.

- **What it stops, tried on 2026-12-22:** the root's Talos provider moved to
  0.13.0-beta.1 with nothing else. The plan rebuilt the zone's machine and
  sent all seven machines another configuration, though the modules name the
  Talos version now. That is #1101 again, and it is refused.
- **What passes without a release:** a machine made, and a worker taken away,
  which the roll drains.
- **What it does not hold:** a value changed in the vault, which the next
  converge applies. No pull request's plan can see one.
- **What it costs:** a change to a standing machine that is only in the
  config template needs a newer release to move to. With none, it waits for
  one.

The whole root pinned with its modules is Terragrunt's, when it orders the
roots ([06](06-consolidation.md), criterion 8). Then nothing of a root is
read from `main`, and this rule has less to catch.

### A converge that would replace a template is refused before it writes (2026-12-28)

The release that carried Talos 1.14.9 was merged, and its converge failed
part-way (#1407): the old template was deleted, and the new one could not be
built, because that needs SSH to the hypervisor and a converge started by a
merge has none. No running machine was changed.

A check for exactly this stood (#741) and let it through. It asked whether
the state held a template, and it did: the one about to be replaced. The
pull request's plan had promised that the converge would stop "having
changed nothing", which was not true of a replacement.

**Chose** to plan the templates in a copy of the state, before anything is
written, in every converge a workflow runs, and to refuse when one would be
made or replaced. **Over** a whole plan at that point: it reads
the cluster's health, so it would stop the converge that repairs an unhealthy
cluster.

- **What it costs:** a converge started by a merge makes one more targeted
  plan. One from the workstation makes none.
- **Its first version refused nothing** (#1408), and neither had the check
  before it. Both asked whether the hypervisor's SSH port answers from where
  the converge runs. In the first converge with it, the port did answer from
  inside the cluster, at the address the config gives; the provider connects to
  another address of the hypervisor, which refuses it. Seen because the
  converge was green and its log did not hold the line the check prints. It
  asks now whether it runs in a workflow, and a test fails if it asks a port.
- **The pull request is refused as well.** Its plan said "NEEDS THE
  WORKSTATION" and passed. It fails now, since no merge can deliver it
  ([18](18-renovate.md)).
- **What it leaves:** a new Talos version cannot be merged until #741.
- **It is temporary.** It is right for as long as a template is built over
  SSH, and guards nothing after. #741 builds the template through the
  hypervisor's API, and is not resolved until everything there only for the
  SSH is gone: this refusal, the plan's, and the hypervisor's service
  account whose key every converge is handed. The list is on the issue.
- **What outlasts it:** a converge finds out whether it can finish before it
  writes anything.

### A template for each Talos version, built through the API (agreed 2026-12-28)

**Asked:** the operator, to work backwards from the end state: "Does the
design get us there?" The end state is Cluster API (#974), whose Proxmox
provider makes a machine only by cloning a template. The design on #741 at the
time had no templates, so it led away from that.

**Chose** a template for each Talos version, built through the hypervisor's
API, the new one before the old one goes. A machine that stands ignores which
one it came from, and one that is made or replaced takes the current one.
**Over** no template at all, which Cluster API could not use. **Over** waiting
for Cluster API: two of the three conditions for adopting it are not met.

**Reviewed for security before anything was built.** It is worth doing for
what it removes, the SSH key that is as good as root on the hypervisor. So
that goes in the same pull request as the change, and the image is held to a
hash of our own, because Talos sells its checksums. The API token still
reaches the whole host afterwards, so narrowing it (#923) comes right after,
with the rights a trial on the real hypervisor shows it needs.

**First step:** the hypervisor playbook lets the image storage hold images to
import. It changes nothing a converge does.

**Tried on the real hypervisor (2026-12-28).** A token limited to a pool of its
own downloaded the image, made a template, and cloned a machine that started.
It saw no other machine. It was refused one thing: deleting the image. The
rights are on #923. Joining the cluster was not tried.

**An image storage of the site's own (agreed 2026-12-28).** Proxmox lets a
token delete an image only with the right to delete, and to read, everything
in that storage. **Chose** a storage that holds the site's images and nothing
else, made by the hypervisor playbook beneath the host's own. **Over** the
right on the host's own storage, which opens the backups and other sites'
images. **Over** never deleting an image, which leaves a broken one for
somebody to remove by hand. It replaces the first step above.

**Built in two pull requests.** The first builds templates the new way and
takes the SSH away: the provider's block, the key every converge read, the
account on the hypervisor and its fields in the vault. The second only removes
what is then dead: the converge's refusal, its exit status, the templates'
fixed numbers and our own clean-up of a leftover image, which the provider
does. They are apart because a guard may only be retired by a change that adds
nothing (#1135).

**A rule passed what it could not see.** The one that holds every machine to a
pool looked its number up among those placed. A template has no number until
it is made, and the look-up then gave no answer, which was read as nothing
wrong.

### The converge's token reaches what the site owns (agreed 2026-12-28)

**Before:** the token was granted at the root of the hypervisor, so a converge
could change or delete every machine on it, the devbox among them (#923).

**Chose** grants on the site's pools, its two storages, its network zone and
the node, and two rights to read beside them. **A machine is made inside its
pool**, because a token limited to the pools can make one nowhere else. The
hypervisor playbook takes away every other grant the token holds, whoever gave
it, and refuses a host where one is left.

**What it may still read outside the site**, asked of the operator and agreed:

- **Every machine on the host.** Proxmox leaves out of its list a machine the
  asker may not see. The memory budget would have counted what others were
  given as free, and passed when it should not.
- **The host's own settings.** Proxmox tells which display devices a host has
  only to somebody who may read those.

**Over** neither, with both facts written down when the playbook runs: tighter,
and wrong without saying so from the day another machine is resized.

**The temporary fourth worker was dropped.** It would have proven a machine
made by the converge with these rights. The operator asked whether it was
needed, and it is not: the rights come from the trial on the real hypervisor
and from Proxmox's own rules for each call. What stays unproven until the next
machine is made is the whole path. A missing right is a refusal that names it.

**The order matters on a site that stands.** First the release whose modules
make machines inside their pools, then the playbook. The other way round, a
converge that has a machine to make is refused.

**Deleting a pool deletes its grants.** A site that was taken down is built
again by `build-site`, which runs the playbook before it makes a machine.

### The estate's cryptography, by what it protects (inventoried 2026-12-14)

What an attacker recording traffic or copying files today could read once a
quantum computer can, which is the risk that is real now; signatures only
matter once one exists, and none of ours outlives a rotation.

| What                                    | Protected by                                     | Post-quantum                                                         |
| --------------------------------------- | ------------------------------------------------ | -------------------------------------------------------------------- |
| State backups (kept for years)          | age, to the break-glass recipient                | Yes, from the rebuild: hybrid ML-KEM, refused otherwise              |
| State at rest, volumes                  | AES (OpenTofu state encryption, disk encryption) | Yes: a symmetric key of 256 bits is not broken by Grover in practice |
| Our Go programs' TLS                    | Go's default key exchange                        | Yes: X25519MLKEM768, and a code rule refuses narrowing it            |
| Our SSH                                 | OpenSSH 10's default key exchange                | Yes: mlkem768x25519                                                  |
| Pod traffic between machines            | Cilium, WireGuard (from the rebuild)             | No: a classical handshake, against today's reader only               |
| The overlay network                     | Tailscale, WireGuard                             | From v1.106, between two peers both on it                            |
| Proxmox API, object storage, the tunnel | the vendor's TLS                                 | Theirs to offer; Cloudflare's is hybrid                              |
| Certificates, signatures                | Ed25519, ECDSA, RSA                              | No, and nothing to adopt yet: none is standard in our tools          |

**Tailscale is post-quantum only where both ends are new enough.** It
added an ML-KEM-768 handshake in v1.106 (2026-12), between v1.106 peers
only, and `tailscale status --json` reports the protocol a peer last used.
The hypervisors install Tailscale with `state: present`, which never
upgrades, so a hypervisor prepared before v1.106 stays classical however
long it runs. So Tailscale is pinned like any other tool, by
`TAILSCALE_VERSION` in `scripts/versions.env`, and the hypervisor play
installs that version (agreed 2026-12-14; the other way was `state: latest`
on every run, unpinned).

### Cluster API evaluated, and not adopted yet (2026-12-02)

**Asked:** the operator, for a resize of the workers: "This shouldn't be a
novel idea. What is the enterprise solution?" Then: "Do the evaluation."
**The standard:** a node is not resized; it is replaced. A size change is a
new machine template, and a controller replaces machines one at a time,
drained, inside a disruption budget. On a hypervisor of one's own that is
Cluster API, and this record named it the genuine answer from the start.
**What fits:** `maxSurge: 0` is allowed for control planes and workers, so
it needs no spare room on a host that has none. The Proxmox provider
refuses memory the host does not have, as `budget` does. Fixed addresses
come from the in-cluster address pools, which match the address plan. The
Talos providers support Talos up to 1.14.
**Why not now, as found on 2026-12-02:**

- **Nobody owns the Talos control-plane provider.** Sidero ended its
  development in August 2026 and keeps it in maintenance mode. The move to
  `kubernetes-sigs` was declined, and its tracking issue was closed "not
  planned" on 2026-09-16 (siderolabs/cluster-api-bootstrap-provider-talos
  #262). A community fork (`sidero-community`, v0.11.1 on 2026-11-09) is
  active, but its v0.11.0 could not build a control plane of more than one
  machine.
- **No stable pairing.** The Proxmox provider's current line (v0.9.2,
  2026-11-03) speaks only Cluster API's `v1beta2` contract. The Talos
  providers' stable releases (control plane v0.5.14, bootstrap v0.6.13)
  speak only `v1beta1`, and their `v1beta2` releases are alphas.
- **Upstream upgrades Talos by replacing machines, not in place.** Every
  Talos version bump would rebuild every machine, and each control-plane swap
  would run at two of three etcd members. Only the fork adds in-place
  updates.
- **A standing hypervisor credential in the cluster.** The Proxmox provider
  keeps a token in a Kubernetes Secret, with VM admin rights on its pool and
  storage rights for the boot ISOs, for good. Today the converge's token
  lives as long as its run.
- **Gaps the projects do not document:** Talos on the Proxmox provider, Proxmox
  VE 9, and attaching to an SDN VNet. Settling them needs a trial, and the
  host has no room for one.
- **A rewrite** of most of the cluster module, with its controllers inside
  the cluster they manage.
  **The roll is a stand-in, not the answer (the operator, 2026-12-03):** "It
  was not my intent to green light a custom solution. My intent was only to
  approve a work-around while we wait for specific criteria to be met before
  adopting the proper tool." So the roll is frozen at what it does on
  2026-12-03: upgrading Talos and Kubernetes in place, replacing a worker
  behind its pool, and retiring a worker. A change to it fixes one of those
  or swaps a step for the standard client that does it (`kubectl drain`,
  `amtool`, `talosctl`); it gains no new capability. What it cannot do waits
  for Cluster API. Agreed on 2026-12-02 and then read as building the
  pattern ourselves: Each machine is built at the class its site chooses
  ([#566](https://github.com/fensberg/homelab/issues/566),
  [#615](https://github.com/fensberg/homelab/issues/615)), and a size change
  reaches a machine when it is replaced, one at a time, the old one taken
  down before its replacement is built, as `maxSurge: 0` does. The retire play
  is the replacement's first half and this epoch's acceptance test.
  **Adopted, not revisited, when all of these hold:**

1. A Talos control-plane provider has a stable release on the `v1beta2`
   contract.
2. That provider has clear ownership: a foundation's home, or the fork with
   three months of releases and no broken one.
3. The Proxmox provider states support for the Proxmox VE major version the
   hypervisor runs. Found open on 2026-12-03: deleting a machine hangs on
   Proxmox VE 9.2.31 and later
   ([ionos-cloud/cluster-api-provider-proxmox#972](https://github.com/ionos-cloud/cluster-api-provider-proxmox/issues/972)),
   and deleting machines is the core of replacing them.
   [#974](https://github.com/fensberg/homelab/issues/974) tracks the
   adoption and is marked blocked by it; the first two conditions are looked
   at again once it is unblocked (the operator, 2026-12-03).
   Then the credential is epoch 15's question: the Proxmox provider holds a lease,
   not a standing token.
   **Addresses move to IPAM with it, not before (the operator, 2026-12-02).** A
   machine's address, VM id and name are all worked out from its address octet
   (`modules/infrastructure/address-plan`), and a worker pool says where its
   addresses start (`first`) only because of that. Cluster API hands addresses
   out from its in-cluster IPAM provider, and a machine's identity is not its
   address. Moving off the octets alone would mean writing an allocator of our
   own, so it waits for Cluster API, and when Cluster API is adopted the octets
   go with it: `first` leaves the pools and each pool becomes a
   `MachineDeployment` with its own address pool.

## Deferred

- **Placement is still a re-deal.** `vm_placement` recomputes
  `i % length(hypervisors)`, so adding a hypervisor reassigns existing nodes -
  the hazard in `02-abstraction.md`. Adopting Cluster API would retire the
  expression entirely, which is one more argument for evaluating it before
  patching it. Trigger: a second hypervisor, or this epoch.

## Ideas

- **The primary pool follows the longest lane (2026-10-23).** A pool has a
  primary pool beside it for the job every pull request waits on longest, so
  that job never waits for a runner. Which job that is was read by hand, once.
  Two pieces would keep it true:
  1. **A job that measures the lanes and opens a pull request.** On a
     schedule, it reads what each lane on the pools took over its recent
     successful runs - the reading `TestAJobOnTheEstatesRunnersTakesAsLongAsItSays`
     in `tests/go/api` already makes - and opens a pull request moving each
     `takes:` in `scripts/approved-suppliers.yml` to what was measured, rather
     than failing. Open: which runner reads the run history, given it holds a
     token that can open a pull request; how many runs make a reading; and
     whether it merges itself, as the site pin does (epoch 08), or waits for
     the operator.
  2. **A guard that the primary is the longest.** Of the jobs a merge waits
     on, the one with the longest `takes:` is the one in a primary pool, and
     no other job is. A lane that grows past it fails until its `runs-on` and
     its `pool:` move, and the pull request in 1 is where that first shows.

  The guard makes `takes:` decide where work runs, which is why the
  measuring job comes with it: a duration written by hand and never read
  again would be deciding it.

## Gotchas

### An image change cannot be delivered by a converge

`proxmox_download_file` is identified by its datastore path, which carries the
Talos version but not the schematic id. Re-minting a schematic therefore
produces no plan diff, the new image is never fetched, and the nodes never
rebuild - confirmed by a real plan against a live estate that showed only a
tailnet key being replaced.

This means no Talos version bump and no extension change can reach a running
estate today; the only way to deliver one is to tear the estate down and ignite
it again. That is the same shape as nothing removing an etcd member: an
operation everybody assumes is supported, which is silently not.

Whatever this epoch adopts has to own image rollout as well as node count, and
Cluster API's machine templates are exactly that mechanism - replacing a
machine when its template changes is the thing it does.

Since 2026-10-15 a running machine is moved by the roll instead, in place,
from the version and schematic `modules/infrastructure/machine-image`
declares. A new machine is still built from its template.

- **Cluster API needs a management cluster, and here it would manage its own.**
  The controllers have to run somewhere, and the only cluster is the one being
  managed. `clusterctl move` and a self-hosted pivot are the established
  answers, and the circularity is the same one epoch 01 is built around: the
  thing that creates the cluster cannot depend on the cluster. Expect this to
  be the hardest part of the evaluation, not the provider.
- **The Proxmox infrastructure provider is young.** Worth weighing honestly
  against hand-written OpenTofu that works today, and worth a real look at what
  breaks when it lags a Proxmox release.
- **Adopting CAPI is a rewrite, not an addition.** It would replace most of
  `compute.tf` and `talos.tf`. That is a legitimate reason to phase it, and not
  a reason to build something bespoke instead.
- **Observability first.** "Wait until healthy" is only as good as what can be
  measured, and epoch 04 is what makes node pressure, etcd latency and eviction
  visible. Rolling blind is how a roll that is technically succeeding takes a
  cluster down slowly.
