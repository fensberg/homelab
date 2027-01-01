# Epoch 04 — Observability

- **Tier / path:** `clusters/management/infrastructure/`
- **Branch:** `epoch/04-observability`
- **PR:** #
- **Status:** In progress

## Goal

Know what the estate is doing between runs. Today the only signals are the
Health phase, which is a point-in-time gate during a converge and then stops
existing, and CI failing. Nothing watches CPU, memory, disk pressure or pod
evictions in the hours and weeks in between. At the end of this epoch there is
a written answer to "is anything about to fall over" and to "when do we add a
node", and both are answerable without anyone logging in.

Its own epoch rather than a section of another one, because it is a platform
concern that outlives ignition and grows with every workload added after it.
Folding it into `management/` would make it a side effect of the epoch that
happens to have built the cluster it runs on.

## Scope

In scope:

- Metrics for the layer this estate actually owns: node CPU, memory, disk and
  pressure per control-plane node; etcd health and latency; pod restarts,
  evictions and OOM kills; PersistentVolume capacity.
- A small number of alerts that mean something, delivered somewhere a human
  reads.
- **Written scaling thresholds**, in this record, expressed against
  `control_plane_count` - the lever epoch 01 already built.
- Retention sized for a homelab: enough history to see a trend, not enough to
  need its own storage epoch.

Explicitly out of scope:

- Application-level and business metrics for workloads - epoch 03 owns what it
  deploys, and this epoch owns the platform underneath.
- Log aggregation. It is a different problem with a different cost profile and
  deserves its own decision rather than arriving as a free extra.
- Distributed tracing. There is nothing here yet that would benefit.

## Acceptance criteria

Agreed 2026-10-03. The epoch does not close until each is true and something
checks it. They replace "a written answer to when do we add a node" with the
thing that answer was for: a site that is run full on purpose, and knows it.

**The aim they serve.** The estate runs lean. A host's memory is handed out
in full and the work on it is packed past what would fit if everything peaked
at once - 110% - on the bet that it will not. Monitoring is what checks the
bet, and node lifecycle ([`05-node-lifecycle.md`](05-node-lifecycle.md)) is
what acts on the answer.

Capacity is read, never typed:

- **1. The host is measured.** Prometheus holds each hypervisor's memory,
  memory pressure, disk use and disk latency, and a test finds a healthy
  target for every one.
- **2. A site's capacity comes from its hardware.** What the host has is asked
  of the host. Taken off it, each also read and not assumed: the
  hypervisor's own share, its filesystem cache, anything on it that is not
  the site's, and a reserve of one control plane to roll with.
- **4. The as-built record carries the hardware's facts**, so a pull request's
  plan can use them with no credential.

The budget, and who refuses:

- **5. The hypervisor is strict.** The machines' memory never adds up to more
  than the host's capacity. A plan that would is refused.
- **6. Kubernetes is where the site is overfilled.** Everything that is not
  `batch` has a machine to run on with any one worker gone, by the word of
  the site's own scheduler. Work that can wait is
  not counted against capacity: it runs in whatever is free, the idle part
  of another's reservation included, and is stopped when that is wanted
  back, with a message that says so. Work of the cluster's own is then run
  again by Kubernetes. A CI job is not, yet: running it again is parked,
  not decided against, and when to build it is beside the alert that
  reopens it. There is no cap on the total. A pull request that leaves
  must-run work with nowhere to run is refused by its plan, which says
  what waits and why in the scheduler's words. Disk is held to a budget as
  memory is.
- **7. A pod with no reservation or no priority class is refused by the
  cluster**, whoever created it, in every namespace. No namespace has a
  quota: a site's limit is what its machines hold, and nothing is admitted
  that the scheduler cannot count.
- **8. etcd's disk latency has a written level** and an alert on it (#627),
  and either etcd has a disk of its own or that level gates what is added.
  The level is written and alerted on (2026-10-11): the slowest hundredth
  of etcd's log writes over 64 milliseconds for a quarter of an hour. Read
  on site0 first, as it had to be: 14 milliseconds in an ordinary hour, 40
  in an ordinary bad five minutes and 46 in the worst of three days, with
  no leader lost. etcd's own guidance of ten is not met by this disk at
  rest, so the level is what this disk does and some more, short of the
  hundred at which a heartbeat is missed. **Why it is fourteen and not
  one:** the usual write is accounted for at every layer, and the slow one
  at none. Read the same day, first by hand on the hypervisor and then off
  what the site already collected: the pool is a mirror of two consumer
  NVMe drives with no device set aside for its write log, and is not
  crowded. A drive makes a write safe in a millisecond and a half on
  average; a control plane's own disk sees under three, and a millisecond
  more for the write itself. So a usual write to etcd's log costs about
  four milliseconds, a little over one of them added by the layers that
  make a virtual disk. The fourteen is the slowest hundredth, and nothing
  on the site keeps how long each operation took at any layer below etcd,
  so where those are slow is not known. Two accounts written here before
  this one each named a cause on less than that. It is not the network:
  the figure is of a write to a member's own disk. **Not done:** etcd
  has no disk of its own, and nothing but the alert's own words holds an
  addition back while it fires.

Sizing needs nobody:

- **10. An application says what it expects to need before it has run**, with
  where the figure came from, and the plan counts that until a measurement
  replaces it. What it needs is its manifest's reservation, which is the
  declaration; where that came from is data beside it (`sized_from`), one
  of the publisher's figure, an estimate, or measured over a named window
  under a named load, and the core says the same of its own. Built; the
  plan does not count them yet (6).

What is measured is looked at:

- **19. Each question this epoch asks has a dashboard**, kept in git:
  capacity by scope (hypervisor, machine, workload), what is reserved
  against what is used, and whether the network is what limits the site -
  traffic against each interface's own speed, with its errors and drops.
  **A change is a mark on the timeline** (added 2026-10-11): every converge
  and everything Flux applies is recorded where a dashboard and an alert
  can show it, so that what went wrong is seen beside what changed just
  before. Connecting an application going down to the change that put it
  off its machine took a snapshot and arithmetic, five hours later.
  **Built 2026-10-11, four of them, each named for what it answers:** what
  the site holds and what is using it (the hypervisor, each machine, each
  namespace, reserved against used); where the time goes (a write at each
  layer, and what each machine's work waited for); whether the network is
  what limits the site; and whether the site is keeping itself (its
  alerts, its ring, its schedules, work with no machine). Every one marks
  on its timeline each workload whose declared form changed, which is what
  a converge or Flux applying something looks like from inside. None holds
  a variable: what Flux applies is substituted into, and a dashboard's own
  would arrive blank. **Not in them:** what the site draws (28), which
  wants its own reading first, and a mark for a change that alters no
  workload, such as a secret or a setting of the machines.

History outlives the site:

- **11. A site's history lives as long as the site.** It survives any one
  machine being replaced, on storage that outlives a machine, and it is not
  copied offsite. A teardown of the site takes it, knowingly. What must
  never be taken is the only good copy of something that should outlive
  what is being destroyed, and the safety officer refuses a teardown that
  would (`scripts/safety-officer`, built). The storage is the hypervisor's
  storage driver for Kubernetes: its token confined to the site's worker
  pool and a storage of its own, the driver installed, and a claim on its
  class attached to a worker and removed again by a nightly test (all
  proven on site0). Prometheus's volume asks for that class. A site whose
  Prometheus already had a claim keeps the old one until it is removed by
  hand, once, and the integration tier says which a site is on.

The site keeps itself, and proves it:

- **12. Every necessary function has a deadline and an alert on missing it**:
  the state backup, each database's backup, each workload's backup, the
  nightly checks, a converge, and every workflow that runs on a schedule
  (added 2026-10-11). A scheduled workflow that stops running says nothing:
  its last run stays the newest one. The deadline is measured and not read
  off the schedule, since GitHub runs a schedule when it has room. Built
  for the scheduled workflows; the rest are not.
- **13. A converge in flight is not evicted.**
- **15. Alerts on the bet read pressure**, not memory in use, and one says how
  long until a resource is full at the rate it is filling.
- **18. The site says what it is shortest of, and what more hardware would
  buy**: so many more weeks of history for this much disk, this much more
  work for this much memory, none of a capability it has no hardware for.

**Moved to [05](05-node-lifecycle.md) on 2026-10-08,** because each one
changes a machine that is running and this epoch only watches: no machine's
size or count is a literal (3), a reservation follows measured use (9), work
is spread again after a roll (14), and the bet has been tested by
overfilling on purpose (17). Their numbers are kept, there and here, so
that what refers to them still finds them. How a machine sheds load (16)
followed on 2026-10-15, for the same reason: declaring it changes every
running machine, and a plan showed it applied to all of them at once with
nothing ordering it (#767, parked).

What else a site should be able to say about itself (added 2026-10-08, the
operator: "Let's bring all the untouched into the epoch"):

- **20. The hardware says when it is failing.** Each disk's wear and
  errors, each pool's errors and the result of its last scrub, and the
  host's temperatures are held by Prometheus, and an alert says a disk or a
  pool is going before it has gone. One host and its disks are the whole
  site.
- **21. A backup has been restored, lately.** Not that one exists and is
  fresh, which the safety officer asks, but that one of each kind has been
  restored somewhere it can do no harm and what came back was checked, on
  a schedule, with a deadline and an alert like any other necessary
  function (12).
- **22. Nothing stops working on a date nobody was told.** Every
  certificate, key and token the estate holds that expires has its date
  read, and an alert long enough before it to act: the cluster's own
  certificates, the vendor tokens, the overlay's keys.
- **23. The site is looked at from outside.** Whatever a person outside is
  given - a game server to join - is tried the way they would try it, from
  somewhere that is not the site, and its failing is said.
- **24. What a vendor's free plan says was used is read**, beside what the
  estate declared it would use, for everything held to one: an alert when
  the two part, and before a limit and not at it.
- **25. Why a thing died can be read the next day.** Logs and the
  cluster's events outlive the pod and the hour they were written in, for
  as long as a site's history does and on the same storage. This reopens
  what the Scope above deferred, on the operator's word and not on the
  trigger written there.
- **26. Every alert says what to do.** Each one that reaches the channel
  names what it means and the first thing to try, and alerts a converge is
  known to cause are quieted for as long as it runs and no longer. The machine
  roll does this for itself (epoch 05, 2026-10-15): each machine's alerts are
  silenced while it is down and the silence lifted when it is back. A
  converge does not yet.
- **27. The machines agree what time it is**, and an alert says when one
  drifts: etcd does not survive a clock that wanders.
- **28. The site says what it draws** (added 2026-10-09). Electricity is a
  resource the site is given like any other, and the last one nothing
  reads. The site holds how much power it is drawing, kept as history with
  everything else it measures, with how that was measured and what the
  measure misses - a processor's own count of its energy is not what comes
  out of the wall, and is never shown as though it were. The criterion is
  the collecting. The operator: "My intent is to collect data and we can
  use that data for something later." **An idea for later, and not asked
  for here:** a cost for each workload and for a change before it merges
  ("this will cost $5 over the next month to implement"), from a declared
  price for a unit, keeping apart what a thing adds to the bill by running
  and its share of what the site costs to keep on at all.
- **29. A change is tried against the real site, every time the site is
  read** (added 2026-10-11, as were the four after it). Whenever a snapshot
  is taken it is loaded into the scheduler with no change asked of it. A
  snapshot that will not load, or a site that is not schedulable as it
  stands, is said to somebody then, and not found by the next pull request.
  Four faults in one day were invisible on made-up sites and plain on
  site0's own.
- **30. When work that cannot wait is put off its machine, the site says so
  at the time, and says what took its place.** An application was put off
  its machine for the network's agent. What said so was two stock alerts a
  quarter of an hour later, that a pod was not ready, and nothing said why.
  Half built: an alert says, as it happens, that the scheduler put work off
  its machine. It cannot say which pod or for what, which the scheduler
  names only in events the site does not keep yet (25).
- **31. Work that can run on only one machine is known, and that machine is
  watched for the room it needs.** A pod held to a machine by its volume is
  listed, and an alert says when it could not be placed again if it were
  made again today. One such pod has thirty mebibytes to spare on the only
  machine it can use, and nothing declares that or watches it.
- **32. The record a pull request is held to is never stale without that
  being said.** A converge run from a workstation mends the site and
  publishes no record, so a change goes on being tried against the site as
  it was. Either such a converge publishes, or how old the record is
  against the site's last change is watched.
- **33. What is down reaches the operator's phone.** Everything goes to one
  channel today, and an application was down for five hours between its
  first alert and anybody acting on it. The estate holds an address that
  turns a mail into a text on the operator's phone
  (`op://estate-shared/alerting/alert_email`). An alert that means a thing
  is down is sent there as well as to the channel; one that means a thing
  is drifting is not. **Not decided:** which alerts those are, and what
  sends the mail - a site runs no mail server, and one at the estate's edge
  was put off until a second site is real.
- **34. A delay can be placed, anywhere, without having been asked for**
  (added 2026-10-11). Everything a request passes through says how long it
  held it, kept as history, so that where the time went is read off and
  not found by experiment. The operator, on being handed a third command
  to run by hand to find out why etcd's writes are slow: "Why are we
  one-offing the logs when the logs should tell us explicitly where the
  bottleneck is. These are exactly the things we should have a log of and
  a monitor for because it keeps this lean machine running at high
  efficiency. The hotter it runs the less room for these unknown bumps it
  has." And: "this applied to everything, not just etcd. stack trace
  should be EVERYWHERE by default." So it is not a thing a workload is
  given when it has gone wrong. Whatever a site runs is traced from the
  moment it runs, by being on the site: its writes, its packets, its turn
  on a processor, and what it was doing when it was slow.
  **Held today, and unread until now:** how long each disk at each layer
  spends on a write and on making one safe, as averages, and how long each
  machine's work waits for a disk, for memory and for a processor. They
  are recorded as series as of this criterion. **Not held:** how long each
  operation took, which is what places a slow one; any of it for one pod
  and not a whole machine; anything of the network, whose own view of
  every flow is turned off; and what a program was doing, which is the
  stack trace itself. Each of those is something more running on every
  machine of a site that is run full, so each is sized and agreed before
  it is added.

### Where the criteria stand (audited 2026-10-15)

Read off the repository, criterion by criterion: what is built and what
says so. "Check" is a reading the operator can make with the site's own
credentials, which nothing here has.

| #   | Criterion                                        | Stands  | What says so, or what is missing                                                                                                                                                                                                                                                                                                                                       |
| --- | ------------------------------------------------ | ------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | The host is measured                             | Met     | `host-metrics.yaml`; the integration tier finds each target healthy. Read 2026-10-15: the hypervisor's target is up                                                                                                                                                                                                                                                    |
| 2   | Capacity comes from the hardware                 | Partly  | The host is surveyed and what is not the site's is read; the hypervisor's share (2 GiB) and the reserve (4 GiB) are constants, and the cache is the playbook's ceiling, not read                                                                                                                                                                                       |
| 4   | The record carries the hardware                  | Met     | The plan refused a change on the recorded hardware (#737)                                                                                                                                                                                                                                                                                                              |
| 5   | The hypervisor is strict                         | Met     | The plan's budget sum refuses (#737)                                                                                                                                                                                                                                                                                                                                   |
| 6   | Kubernetes is where the site is overfilled       | Partly  | The plan's scheduler trial refuses must-run work with nowhere to go (`scripts/engineer`); disk is not held to a budget                                                                                                                                                                                                                                                 |
| 7   | An uncounted pod is refused                      | Met     | `controllers/uncounted-pods.yaml`. Tried 2026-10-15: a pod with no memory request was refused by name                                                                                                                                                                                                                                                                  |
| 8   | etcd's disk has a level                          | Partly  | Level and alert written (`EtcdIsWaitingOnItsDisk`); no disk of its own, and nothing holds an addition back                                                                                                                                                                                                                                                             |
| 10  | An application says what it will need            | Partly  | `sized_from` built; the plan does not count it                                                                                                                                                                                                                                                                                                                         |
| 11  | History outlives a machine                       | Met     | The storage driver, proven on site0                                                                                                                                                                                                                                                                                                                                    |
| 12  | Every necessary function has a deadline          | Partly  | Scheduled workflows only (`ScheduledWorkflowHasNotRunWhenDue`); none for the backups or a converge                                                                                                                                                                                                                                                                     |
| 13  | A converge in flight is not evicted              | Mostly  | A drain waits for it (a disruption budget allows none of its runners to be taken); it takes room from batch work and from nothing else, and nothing below it but batch (`priority-classes.yaml`); held by `TestAConvergeInFlightIsNotEvicted`. Not yet: its reservation read from what a converge uses, so that under memory pressure it is never the pod over its own |
| 15  | Alerts read pressure, and time to full           | Partly  | Time to full for the host's pool (`HostPoolWillBeFullWithinAMonth`); no alert reads memory pressure                                                                                                                                                                                                                                                                    |
| 16  | How a machine sheds load is declared             | Moved   | To [05](05-node-lifecycle.md) on 2026-10-15; the measurement it is sized from is kept there                                                                                                                                                                                                                                                                            |
| 18  | What the site is shortest of                     | Not met | Nothing                                                                                                                                                                                                                                                                                                                                                                |
| 19  | A dashboard per question                         | Mostly  | Four built (2026-10-11); no power, and no mark for a change that alters no workload                                                                                                                                                                                                                                                                                    |
| 20  | The hardware says when it is failing             | Partly  | Pool health, memory errors and temperatures, with alerts; read 2026-10-15, the pool online and every sensor reporting. No disk wear or errors, and no scrub result                                                                                                                                                                                                     |
| 21  | A backup has been restored lately                | Not met | Nothing restores one on a schedule                                                                                                                                                                                                                                                                                                                                     |
| 22  | Nothing expires unannounced                      | Partly  | Certificates the site issues are alerted on; read 2026-10-15, the one it issues is read with its date. The cluster's own certificates, the vendor tokens and the overlay's keys are not                                                                                                                                                                                |
| 23  | Looked at from outside                           | Partly  | The watchman says whether the site is alive; nothing joins the game server the way a player does                                                                                                                                                                                                                                                                       |
| 24  | A vendor's free plan is read                     | Not met | What is declared is checked by the estate's tests; what the vendor says was used is not read                                                                                                                                                                                                                                                                           |
| 25  | Why a thing died can be read the next day        | Not met | No logs or events are kept past the pod                                                                                                                                                                                                                                                                                                                                |
| 26  | Every alert says what to do                      | Partly  | A guard holds every alert to a first step; nothing quiets the alerts a converge causes (`inhibit_rules` is empty)                                                                                                                                                                                                                                                      |
| 27  | The machines agree what time it is               | Partly  | Every machine's clock is read (2026-10-15: all eight in sync); the alert is on the host's alone                                                                                                                                                                                                                                                                        |
| 28  | The site says what it draws                      | Not met | Nothing                                                                                                                                                                                                                                                                                                                                                                |
| 29  | Tried against the real site each time it is read | Partly  | An alert compares must-run memory against the workers with one gone; the snapshot is not loaded into the scheduler when it is taken                                                                                                                                                                                                                                    |
| 30  | Work put off its machine is said at the time     | Half    | As stated above: the alert fires, and cannot name the pod until events are kept (25)                                                                                                                                                                                                                                                                                   |
| 31  | Work held to one machine is known and watched    | Not met | Nothing lists it or watches that machine's room                                                                                                                                                                                                                                                                                                                        |
| 32  | A stale record is said                           | Not met | A converge from the workstation publishes no record, and nothing compares the record's age with the site's last change                                                                                                                                                                                                                                                 |
| 33  | What is down reaches the phone                   | Not met | Nothing sends the mail, and which alerts go is not decided                                                                                                                                                                                                                                                                                                             |
| 34  | A delay can be placed anywhere                   | Partly  | As stated above: averages per layer and per machine; nothing per operation, per pod, of the network, or a stack                                                                                                                                                                                                                                                        |

Met: 5 of 29, and 13 and 19 mostly (3, 9, 14, 16 and 17 are epoch 05's).

### Before this epoch closes

Proofs that could not be had on the day the thing was built, each with what
runs it. None is a criterion; each is a claim made above that is not yet
shown.

- **The site rings the watchman and is heard.** _Shown on 2026-10-10:_ the
  test passed in the integration tier, after the site's address at the
  watchman was corrected. It had been granted one built from a name
  written with a dot in it, which the vendor has no certificate for; the
  estate now refuses such a name. What follows is how it was to be shown.
  `TestTheSiteRingsTheWatchmanAndIsHeard`, in the integration tier, asks
  Alertmanager how many rings it sent in the last half hour and how many
  were not taken. It could not pass until half an hour after the route
  merged (#675, 2026-10-08), and the operator was away. The nightly runs
  it; a failure is said in the channel as the nightly failing. By hand:

  ```sh
  task kubectl SITE=site0 -- go test -C tests/go -tags=integration -v -run TestTheSiteRingsTheWatchmanAndIsHeard ./integration/...
  ```

- **The watchman says when a site goes quiet.** Nothing makes a silence, so
  this is shown only by one: the first time the site's alerting is down for
  half an hour, by accident or on purpose, the channel should be told once,
  and once more when it returns. Until that has been seen the message is
  code that has passed its own tests and never spoken.

- **A schedule that fails is said, and one that recovers is cleared.** The
  first half was seen on 2026-10-08, for the patrol and the nightly. The
  clearing waits on a scheduled run succeeding, which a run started by hand
  is not.

## Known driver: nothing watches whether the estate is on its own network

The strongest argument for this epoch, and it arrived by costing a night rather
than by being reasoned about.

The site's hypervisor left the overlay network and stayed off it for hours.
Nothing noticed. The scope above lists CPU, memory, disk pressure, etcd latency
and pod evictions - every one of which would have been perfectly healthy
throughout, because the cluster was fine. What was broken was the network the
estate uses to reach itself, and there is no signal for it anywhere.

**What the existing signals could and could not see:**

- The **Health phase** is a converge-time gate. It had passed, and by the time
  this mattered it no longer existed.
- The **estate canary** watches whether GitHub Actions is running jobs. It
  correctly reported a failed converge and could say nothing about why.
- The **vendor's admin console** showed the host as online for the entire
  outage. It reports registration with the coordination server, not whether any
  traffic can pass.

That last one is the finding worth carrying into this epoch's design.
**Registration is not reachability**, and every cheap way to check a mesh -
querying the vendor's API, reading a device list, watching a daemon's own
`active (running)` status - reports the first while the question is always the
second. A monitor built on any of them would have been green throughout.

**What the shape of the fault implies for the check.** Every peer pair
involving the hypervisor failed and every pair not involving it succeeded. That
signature localises the fault immediately, and it is only visible **pairwise**:
a star check against one hub would have reported the mesh broken and pointed at
nothing. As sites and hypervisors are added the pairs grow quadratically, so
the set has to be derived from the site configuration rather than listed, and
each vantage point has to report its own row.

**Where it can run.** Only a member of the overlay can measure it, which means
the hypervisors rather than the workstation - the workstation is not a member.
But a monitor inside the estate cannot report that the estate is down, which is
precisely what the canary already exists to do from outside without holding any
credential that reaches in. So the division is: peers measure and report, and
the canary notices when reports stop arriving.

`scripts/contractor/internal/survey` is the first increment of this. It runs on
a peer, probes every peer it can see rather than trusting their status, and
reports one row of the matrix; run on each hypervisor, the rows assemble into
the whole. This epoch owns making it periodic, making its output land somewhere
durable, and deciding what a hole in the mesh should page for.

## Known driver: three placement questions that are alerts, not tests

Arrived from epoch 02, where the first placement audit of the live cluster
found them and the first instinct was to write them as integration tests. The
operator refused that framing, and the line they drew is the one to keep:
**"isn't the discovery of processes on which node the job of a monitor? Why
test for it?"**

The distinction generalises past these three. **A test compares reality against
something the repository declared** - when it fails, a file is wrong or was
silently not applied, and somebody fixes it in a commit. **A monitor watches
state that nothing declared** - a scheduler's runtime choice, an upstream
component changing - and when that moves there is nothing in the repository to
fix. The practical test is whether a red result sends someone to a file or to
the cluster. If it is the cluster, it is an alert.

Failing an acceptance run for the second kind is not merely untidy: it is a
guard broken toward noise, which is the direction that gets guards switched off.
A red integration run that means "the scheduler put two pods together" teaches
everybody to skim red integration runs.

What stayed in `tests/go/integration/placement_test.go` is the part that is a
declaration: the workloads this repository deploys, and whether the placement,
requests and priority class they declare actually arrived. Those are set
through Helm values, a value at a path the chart does not read is accepted in
silence, and the deployed pod then disagrees with the manifest. That is drift
between code and reality, the same question `TestDeployedEstateMatchesTheCode`
already asks of OpenTofu.

Three things came out of the suite and belong here instead.

**Replica spread within a Deployment.** Both CoreDNS replicas run on one node
(#274) and have since the cluster was built. Nothing in this repository asks
otherwise - Talos's rendered Deployment carries a `podAntiAffinity` at
`preferredDuringSchedulingIgnoredDuringExecution`, and `preferred` plus
`IgnoredDuringExecution` means the scheduler co-located them at bootstrap, when
one node was Ready, and has never revisited it. No commit fixes that, which is
exactly why it is not a test. The alert is "a Deployment with more than one
replica has them all on one node", and it generalises past CoreDNS to anything
this estate later runs in pairs.

**Anything in the namespace Talos owns going BestEffort or unclassified.** The
integration tier now skips `kube-system` entirely, and that exclusion was
argued against before it was made - it hides a regression in Talos's own
components as readily as it hides the known kube-proxy case. The objection is
right and the conclusion was wrong: such a regression is worth being told about
promptly, not worth failing an acceptance run over, and a Talos upgrade
changing a component's QoS class is precisely a thing the world did rather than
a thing this repository got wrong.

**Requested against actually used.** The audit could only report requests -
what the scheduler has promised. The two diverge in both directions: kube-proxy
requests zero and uses something, and the API server reserves 512 MiB whether
or not it wants it. Every sizing number in `02-abstraction.md` is a judgement
awaiting this measurement, and the operator's standing goal - near 100%
utilisation, never pegged - cannot be evaluated at all without it. This is the
single most load-bearing thing this epoch adds.

A fourth, noticed while answering a question about priority classes rather than
by the audit: **three pods on the workers carry a priority this estate did not
choose.** Flux's source, kustomize and helm controllers ship with
`system-cluster-critical` from upstream, which is 2,000,000,000 - two thousand
times the top of this estate's own scale, and above `critical`. It is probably
right that Flux outranks everything here, but it was upstream's decision rather
than one made in `priority-classes.yaml`, and the eviction order on a full
worker depends on it. Worth surfacing rather than deciding now.

## Decisions

_Recorded as they are made._

### Metrics without thresholds is a wall of graphs

**Chose:** every metric this epoch collects has to answer a question somebody
has actually asked, and the scaling thresholds get written down here rather
than left to judgement.
**Because:** the estate already has the actuator - change
`control_plane_count`, merge, converge - and no sensor. Adding the sensor
without deciding what reading means "act" produces dashboards nobody opens and
a decision still made at 2am by whoever is awake. A threshold in this file is
reviewable, arguable and testable in a way a feeling about a graph is not.
**Rejected:** dashboards first, alerts later. That ordering is how monitoring
becomes decoration.

### The deliverable is a panel schedule, not a dashboard

**Chose:** this epoch produces a written capacity budget in the shape an
electrician's panel schedule takes - total allocatable per node, what is
reserved, what may burst, and what the worst-case simultaneous draw is - and
the scaling thresholds hang off it.
**Because:** [`02-abstraction.md`](02-abstraction.md) adopts a domestic
electrical panel as the estate's model for capacity, and the model comes with
its own deliverable. The reason electrical code permits 60A of appliances on a
40A feed is the **demand factor**: a claim that they will not all peak together.
Requests set below limits is that same bet, and a bet has to be checked.

**So this epoch is the precondition on filling the box on purpose.** You cannot
safely overcommit what you cannot measure - the demand factor is unverified
until something has watched the peaks for long enough to say whether the claim
holds. That is a third independent argument arriving at this epoch, alongside
the overlay outage above and the node-pressure gotcha below.

Two things fall out of it that a graph does not give:

- **A trip is distinguishable from a busy estate.** The panel model says the
  fuse is memory alone - CPU degrades rather than fails - so an alert on CPU
  saturation is noise and an alert on memory headroom is the one that means
  act. Recording that here stops both being wired up as "resource usage".
- **The thresholds have a denominator.** "Add a node when X" is arguable in a
  way "the graph looks high" is not, and the schedule is what X is expressed
  against.

### What this epoch deploys, and where each answer goes (agreed 2026-09-17)

Four questions were settled with the operator before anything was built.

**The stack is kube-prometheus-stack, with Grafana.** Prometheus, Alertmanager,
node-exporter, kube-state-metrics and the operator, plus metrics-server beside
it so `kubectl top` answers at all.

The operator asked the right question about that chart source - why not take
Prometheus from the Prometheus project - and the answer is that **the project
publishes no chart**. It publishes the server, Alertmanager and node-exporter,
as images on quay.io. The charts live in `prometheus-community`, "Prometheus
Monitoring Community Projects", which is under the umbrella and explicitly not
the core team; the operator lives in `prometheus-operator`, whose own
description says it "is an independent project from the Prometheus project".
So there is no straight-to-source option for a Kubernetes deployment, only
three assemblies: this chart, the operator's own jsonnet (a toolchain this
repository does not have), or writing every manifest here and owning upstream's
RBAC and scrape configuration forever - which also drops the operator and makes
`podMonitorEnabled` meaningless. The chart is the same shape every other
component here already arrives in.

**metrics-server does not come from a chart.** kubernetes-sigs publishes a
single `components.yaml` release manifest beside it, and one Deployment plus an
APIService needs no Helm indirection. Taken that way, pinned by digest from
registry.k8s.io, which is already an approved registry - so this epoch adds one
chart source rather than two. The operator's CRDs are what
`cloudnative-pg.yaml`'s `podMonitorEnabled: false` has been waiting for.
Grafana was the arguable half - the decision above says the deliverable is a
panel schedule rather than a dashboard, and a dashboard tool invites the
opposite - and it is taken anyway because the load-bearing measurement of this
epoch, requested against actually used, is an exploration before it is a
threshold. The discipline stays where it was: the thresholds get written into
this record, and Grafana is where the question is asked rather than where the
answer lives.

**Prometheus gets a 20 GiB volume, and that is bounded by the disk that
exists.** Each worker carries a 32 GiB data disk at `/var/mnt/storage`, which
is the whole pool `openebs-hostpath` hands out of, already shared with the
state database. Fifteen days of a cluster this size is 2-5 GiB - roughly 15-20k
active series at a sample every 15 seconds, at about two bytes a sample - so
20 GiB is four to five times the estimate and still leaves the disk room. The
operator asked for 100 GiB on the "go big, then scale down" principle; it does
not fit without growing every worker's disk through a converge, and a hostpath
volume cannot be expanded in place anyway, so starting big costs the same
recreation later that starting modest does. `retentionSize` is set just under
the volume, so Prometheus evicts rather than filling a disk the database is
also writing to.

**Grafana comes from Docker Hub, because it comes from nowhere else.** Probed:
`docker.io/grafana/grafana` answers and the same path on ghcr.io and quay.io
does not. That needed a supplier decision rather than a shrug, because the
docker.io entry approved Docker Official Images for build bases and asserted
that nothing in the cluster pulls from there at runtime - which was already
untrue, since OpenEBS' provisioner does, and it is the component handing out
every volume. Grafana Labs is now its own entry beside the Official Images one,
so it can be removed on its own, and the false sentence is corrected rather
than left standing. Mirroring the image into this estate's registry was
considered and deferred: a new mechanism to re-run on every bump, which would
not change OpenEBS' dependency on the same registry anyway.

**Cost, stated before it is spent.** The control planes are 4 cores and 4 GiB;
the workers offer about 7.2 GiB allocatable each and run at 35-39% of it. The
stack is roughly 1.2 GiB with Grafana, on the workers. That is affordable and
it is also the first thing the new measurements will judge - if the panel
schedule says this is the wrong tenant for this estate, that is a finding
rather than an embarrassment.

**An alert becomes a GitHub issue.** A scheduled job on the self-hosted runner
asks Prometheus what is firing, opens one issue per alert, and closes it when
the alert clears - so notification is GitHub's job, which already reaches the
operator, and a firing alert cannot be scrolled past. No new vendor, no
credential the estate does not already hold, and no inbound path.

Google Chat was the operator's preference and is **not available**: incoming
webhooks require a Business or Enterprise Workspace account and an
administrator setting, which this estate does not have. Worth recording what
was learned in case that changes, because it shapes the adapter rather than
just the destination: the webhook URL carries `key` and `token` query
parameters and **is itself the whole credential**, there is no auth header, the
quota is one request per second per space shared by every webhook in it, a
message is capped at 32,000 bytes, and `threadKey` is what keeps every firing
of one alert in a single thread. The delivery step is therefore written as a
formatter and a destination rather than as "open an issue", so Chat, Discord or
email later is a URL and a shape, not a redesign.

**The mesh check is node-exporter's textfile collector.** A timer runs
`contractor survey` on each hypervisor and writes its row of the pairwise
matrix where node-exporter publishes it; Prometheus scrapes the hypervisors
over the overlay. One mechanism gives both the matrix this epoch's first driver
demands and host metrics for the hypervisors, which nothing watches today. A
Pushgateway was rejected: a stale push and a fresh one look identical unless
something checks a timestamp, and the fault being watched for is exactly the
one that stops pushes arriving.

**Superseded 2026-10-11, in what goes in front and not in the tunnel.**
The dashboards are reached the way the game server came to be: as an
address an enrolled device is routed to, with no public name and no
application of their own. Who may reach them is who may enroll a device,
which is the estate's member list and is set once. The operator, asked who
should be let in: "Shouldn't the access only be limited by cloudflare zero?
... I could see tagged by team but nothing more granular than that." So
there is no Access application for the dashboards and no list of people
for them. What of the core is reached from away is declared beside the
core (`clusters/core/routes.json`), as an application declares its own,
and the address plan is handed both. It lands in two steps, because the
address reaches a site only with a release: first the declaration, then,
once a site's line has moved, the Service that takes the address and the
rule that lets the tunnel's connector reach it. What follows is the
decision as it was first made.

**Grafana is reached through Cloudflare Tunnel, behind Cloudflare Access.**
The operator chose the tunnel over an overlay-only service. Two consequences,
recorded because they were accepted rather than discovered: it builds the
tunnel epoch 03 wants for the website, so part of that epoch lands inside this
one; and Access goes in front, because the alternative is Grafana's own login
page on the public internet. Cloudflare is already an approved supplier.

**The tunnel comes early, not late.** The operator asked for Cloudflare Tunnel
sooner rather than later, so it lands with the deployment rather than after the
thresholds - Grafana is reachable the day it exists, and epoch 03 inherits a
tunnel that has been carrying something real.

**The work lands in three pull requests**, in this order: the chart suppliers,
with the justification for each; the stack deployed with short retention and no
alerts, so it starts gathering the requested-against-used data; then the panel
schedule and the thresholds, with alerts wired to them once there is a week of
data to write them from. The middle step is deliberately a measurement rather
than a configuration: every threshold in this record is meant to have a
denominator taken from this estate rather than from an article about somebody
else's.

### Alerts go to Slack, and the acceptance test is the Watchdog (agreed 2026-09-17)

**Slack, through the receiver Alertmanager already ships.** No bespoke relay,
no GitHub identity inside the estate, nothing to write. The webhook URL is the
whole credential - an incoming webhook authenticates by being known - so it
arrives from the vault as `alerting.webhook_url`, lands in a Secret created by
`management/cluster/monitoring.tf`, and Alertmanager reads it from a file
rather than from its own configuration, which the operator renders into a
secret of its own.

`alerting` is fleet-level, like `workloads`, because one person reads the
alerts and a second site would report into the same place. It declares
`provider` so a reviewer sees the vendor in git, and carries no
`vault_provider` attestation: that check exists to stop one vendor's
credentials reaching another vendor's API, and the worst case here is messages
arriving in the wrong chat.

**What was designed and thrown away, because it is the useful part of this
record.** The operator asked for an issue to be opened when somebody logs into
the game server, as an acceptance test that alerting works end to end. That
produced a design with a log-reading exporter, a new program to turn alerts
into issues, a GitHub App credential inside the cluster and a container image
to publish - at which point the operator's objection landed: _"we aren't the
first people to ever setup a Prometheus / Grafana capabilities. What is
standard / enterprise?"_

The standard answers were already present and unused:

- **Alert delivery** is Alertmanager's own receivers - Slack, email, PagerDuty,
  Discord, Telegram and the rest are native. A GitHub issue is not a standard
  alert destination, which is why every version of that design required
  writing something.
- **Proving the path** is the `Watchdog` alert that kube-prometheus-stack
  already enables: it fires permanently, by design, so that its ABSENCE is the
  signal. The dead-man's-switch pattern, shipped in the chart this epoch
  already deployed.
- **Alerting on a log line** is Loki's ruler, not a bespoke exporter. Written
  up as #436 and deferred: the benefit is retrospective, the trigger it was
  deferred behind has not fired, and the reason it was asked for has
  evaporated now that Watchdog is doing the job.

So the acceptance criterion is not "an issue appears when a player joins". It
is **an alert reaches a person, proven by the Watchdog heartbeat arriving and
by a deliberate drill** - which is the property the player login was standing
in for.

**Watchdog is routed to Slack every twelve hours rather than to nowhere.**
Routing it nowhere would prove nothing; routing it at the normal interval
would be noise. Twice a day is a heartbeat whose absence a person can notice -
and _noticing an absence is a human job, which is this arrangement's weakness
rather than a claim about it._ The stronger answer is a dead-man's-snitch
service that reports when pings stop.

**Security patrol cannot be that snitch, and the reason is worth recording.**
It runs on a GitHub-hosted runner deliberately outside the estate, and it holds
no credential that reaches in - putting a tailnet key at GitHub is the trade it
explicitly refuses. So it can see that the estate's GitHub-visible liveness has
stopped, which is the failure it was built for, and it cannot see Alertmanager.
Making it the snitch would need the estate to write a heartbeat somewhere
patrol can read - an object in R2 - plus a read credential stored at GitHub.
That is a real option and it was declined for now, not overlooked.

**Grafana has no password and no basic auth.** The chart ships an admin secret
with a password everybody knows, and disabling the login form leaves the HTTP
API accepting it - a door with the sign taken down. Both are off, so there is
no account to guess at and reaching the service is the only gate. That gate is
`kubectl port-forward` today, and replacing it is the first duty of whatever
exposes Grafana.

### The tunnel's first consumer is the game server, reached through WARP (agreed 2026-09-18)

The tunnel was meant to arrive with Grafana. It arrived first for the game
server instead, because the operator could not play from off the LAN, and the
alternative on the table was a router port forward.

**Why not a port forward.** Remote joins fail on this server whenever it cannot
form a direct path to the player (#446). This is a known, unresolved defect in
Valheim's dedicated-server crossplay, reproduced in public reports line for
line, where the only known fix is crossplay off with UDP 2456-2457 forwarded.
Doing that on a shared worker would make the game server internet-inbound on
the same machines as the self-hosted runner, whose token reaches the whole
vault. The workload record judged that path "real but narrow" partly _because_
nothing on those workers was internet-inbound. So a forward means moving it
into a dedicated zone first.

**Why the tunnel instead.** `cloudflared` dials out, and the router gets no
open port. Only a device enrolled by somebody on the member list is given a
route, so the server's exposure stays low and it stays on the shared workers.
It is the model the operator stated when the tunnel was first chosen: "If
you're not on the list you ain't getting in." The laptop joins Cloudflare,
never the tailnet.

**The shape.**

- **Private routing only.** No public hostname. WARP runs in **include** mode,
  so an enrolled device sends exactly the declared routes through Cloudflare
  and nothing else. Include mode is also the only way the routes work at all:
  the default exclude list covers every private range.
- **Routes are fixed cluster addresses.** Each one is a Service with a hand-set
  `clusterIP` from the bottom of the service range, which Kubernetes reserves
  for addresses set by hand. `tests/go/repo/tunnel_routes_test.go` holds each
  route and its Service together.
- **The tunnel's API token is its own, not the bucket admin token,** and is
  held to the three-way vendor attestation. It edits who may enroll and what
  they reach.
- **The tunnel's password is generated** by the contractor into the vault. It
  is written to state, which by the rule in `phases/secrets.go` makes it ours.
- **The member list is personal data, so it lives in the vault.**

**The enrollment application is adopted, never created.** The first converge
stopped on `application_already_exists`: Cloudflare creates the `warp`-type
Access application along with every Zero Trust organisation and allows only
one. `tunnel.tf` now finds it by the name Cloudflare gives it and imports it
(#453). The pull request had named this as a risk. A risk named in a PR body
is still a risk: it should have been designed out before the first apply.

**The pod MTU had to be pinned before the tunnel could carry anything but
TCP.** Since v1.17 Cilium gives every pod the lowest link MTU on its node, and
these nodes carry `tailscale0` at 1280 - an interface pods never leave by,
since pod traffic goes out eth0 at 1450. Every pod was therefore running 170
bytes short, and cloudflared could not complete a QUIC handshake at all: 1280
minus the tunnel overhead is 1230, below quic-go's 1252-byte initial packet. It
fell back to HTTP/2, which carries no UDP, so the game server could never have
been reached through the tunnel however the rest was configured (#455,
cilium/cilium#37529, open upstream). `MTU: 1450` is pinned in the Cilium values
and the cost is stated there: pod traffic that really does route over the
tailnet may fragment, which nothing does inside one site.

**The lesson is about what "connected" proves.** Every surface said the tunnel
was healthy - pods Running, four connections registered, Cloudflare's dashboard
green - while the thing it was built to carry could not pass. The guard is in
the tier that can see it: `tests/go/integration` reads the connector's own QUIC
metrics and fails when they are zero, and a repo guard refuses an unpinned MTU.

**What is not known yet.** Whether crossplay holds a player who arrives through
the tunnel. The tunnel carries connections the player starts, and crossplay
insists on one the _server_ starts. The first test is crossplay on, joining with
WARP connected. If that still fails at +5 s, the second test is crossplay off,
joining by the game server's tunnel address on port 2456. That drops console
players, and puts the friend who plays today on the member list too.

### The control plane is scraped, and it took two tiers (done 2026-09-20)

The stack shipped watching every workload and nothing that runs them. Talos
binds the scheduler and the controller-manager to `127.0.0.1` and leaves
etcd's metrics listener off, so the three components that decide where work
goes and hold the cluster's state had no targets at all.

**It is two changes in two tiers, and each half alone is wrong.** The machine
configuration arrives through a converge; the chart values arrive through
Flux. Enabling the chart alone leaves three red targets, which is how a
cluster teaches everybody to ignore red targets. Converging alone opens three
ports nothing reads. `TestScrapingTheControlPlaneChangesBothHalvesTogether`
refuses either on its own, and the ledger proves it.

**etcd is the one that costs something.** The scheduler and the
controller-manager serve metrics over TLS and delegate authorization to the
API server, so exposing them changes who can _reach_ the endpoint and not who
can read it. etcd's metrics listener has no authentication by design - that is
why it is separate from the client port - so binding it hands cluster health
and sizes to anything that can reach 2381 on a control-plane node. It serves
`/metrics` and `/health` only, and the client port holding the estate's data
is untouched. Narrowing it needs Talos ingress firewall rules, which means
enumerating every port the estate depends on and locking everybody out if that
list is wrong, so it is filed (#468) rather than bundled.

**etcd's addresses are node addresses**, which this repository keeps out of
git. OpenTofu writes them into a secret and Flux substitutes them into the
HelmRelease, the same route the database's identifiers already take. JSON
rather than a comma-separated list, because the value lands in a YAML list
position and JSON's array syntax is a valid flow sequence.

**The scrape does not verify the scheduler's certificate** (#469). The
direction that matters still holds - those components refuse a scrape without
a token carrying `get` on `/metrics` - but Prometheus would hand that token to
an impostor on the node network. Recorded rather than left implicit.

**What was proved afterwards** is in `tests/go/integration`: a healthy target
for each of the three. The previous round shipped this stack and asserted
nothing about it, and it then failed to install for two days without anybody
noticing (#459).

### Full on purpose: the capacity design (agreed 2026-10-03)

Settled with the operator in one conversation, against the first numbers
this epoch's stack produced. Each is a decision; the criteria above are what
they come to.

**The first numbers.** site0, three control planes and three workers, memory
in GiB, over the 1.76 days of history Prometheus held:

| Machine         | Allocatable | Requested | Limits | Peak used |
| --------------- | ----------- | --------- | ------ | --------- |
| control plane 1 | 3.21        | 1.09      | 0.50   | 2.18      |
| control plane 2 | 3.21        | 0.84      | none   | 1.70      |
| control plane 3 | 3.21        | 0.98      | 0.33   | 1.85      |
| worker 1        | 9.22        | 8.78      | 10.25  | 3.36      |
| worker 2        | 9.22        | 1.28      | 1.75   | 1.83      |
| worker 3        | 9.22        | 0.47      | 1.50   | 1.94      |

The machines hold 42 GiB of the host and the work in them peaked at 13.
Control planes use about a gibibyte more than they reserve, so nothing about
them can be judged from requests. One worker is 95% reserved and two are
nearly empty (#628). etcd's WAL fsync, 99th percentile, is in the 32 to 64 ms
bucket on every member against a guidance of 10 (#627). And the history was
1.76 days old because the site had been rebuilt: Prometheus's disk goes with
its machine.

**Overfill in Kubernetes, never at the hypervisor.** Kubernetes knows
priorities and, short of memory, evicts the least important pod. The
hypervisor knows machines, and short of memory it swaps or kills one, which
may be a control plane. So the strict layer is below and the flexible one
above. CPU is the exception that needs no rule: it slows and does not fail.

**Machines are sized by the host; pods are sized by measurement.** With the
hypervisor strict, a machine's size is not a question about use. It is the
host's real memory, less what is taken off it, divided. It changes when the
hardware or the count does.

**The count is computed too.** Holding everything with one worker gone means
two workers are never more than half full, and each further worker raises the
share that can be used until its own overhead, about 0.8 GiB, costs more than
it frees. For some 30 GiB of worker memory that is five or six machines. An
earlier reading of these numbers, that three half-empty workers argue for two,
was wrong for this reason.
**Rejected for now:** adding machines under load (Cluster Autoscaler,
Karpenter). On one host a new machine is the same memory divided again. It
means something when there is a second host, which is
[`10-second-node.md`](10-second-node.md)'s. And scaling replicas with load:
almost nothing here has a second replica to add.

**Tight is not seized.** Two reserves keep the site able to change itself.
One worker's worth is kept inside Kubernetes by the rule above, so a worker
can be drained. One control plane's worth is kept unallocated on the host,
because a control plane is added before one is removed.

**Batch is necessary, and only its timing is not.** The runner is `batch`, so
a converge is, and the state backup, and the nightly checks. Priority orders
who is served and promises the last in line nothing, so at a standing 110%
batch could wait for ever and the site could not then be changed to fix it.
Hence the floor in criterion 6 and the deadlines in 12. The floor is not idle
memory: other pods may burst into it, and a pod over its reservation is
evicted before one within it.

**The computer sizes the computer.** The operator's words: "Computers dictate
how much a computer needs. That's a dumb decision that needs no human
intervention." What keeps it from a mistake is rules, not review.
**Rejected:** a pull request for each resize.

**The first measured baseline, read out before the history it came from was
dropped.** Moving Prometheus onto a volume that outlives a machine loses the
history on the old one, once. On 2026-10-07 it held 5.6 days, and this is
what it said, by namespace, over that whole window:

| Namespace     | Memory, peak | Memory, average | CPU, peak  | CPU, average |
| ------------- | ------------ | --------------- | ---------- | ------------ |
| `kube-system` | 3.98 GiB     | 3.64 GiB        | 0.30 cores | 0.21 cores   |
| `valheim`     | 2.00 GiB     | 1.82 GiB        | 0.23 cores | 0.08 cores   |
| `monitoring`  | 1.24 GiB     | 1.07 GiB        | 0.07 cores | 0.05 cores   |
| `database`    | 0.31 GiB     | 0.18 GiB        | 0.08 cores | 0.01 cores   |
| `arc-runners` | 0.30 GiB     | 0.19 GiB        | 2.00 cores | under 0.01   |
| `flux-system` | 0.29 GiB     | 0.18 GiB        | 0.02 cores | under 0.01   |

Everything else stayed under 0.1 GiB and 0.01 cores.

- **These are a site at rest, and nothing may be sized down from them.**
  Nobody logged in to the game server in those 5.6 days. Its 2 GiB and 0.23
  cores against the 8 GiB and 4 cores it reserves are what an empty server
  uses, and say nothing about one with players on it. The operator, on
  being shown the gap: "It needs to actually experience load to get a good
  measure and that's true for any machine - I don't want us to get into the
  habit of measuring once and then starving our machines when they need it
  the most." The publisher's figure stands, and criterion 9 now says why.
- **History grows at about 0.4 GiB a day:** 2.32 GiB for 5.6 days, so
  fifteen days is about 6 GiB. Above the 2-5 GiB the volume was sized from,
  and a third of the 18 GiB at which Prometheus starts dropping its oldest.
- **One container restarted once** in the window, the database operator.
- **Two alerts fired besides the one that always does:** the operator
  reporting a resource it rejected, for about a day, and the inhibitor for
  informational alerts, for about eleven hours.

Memory in use by machine over the same window, as each machine's own
exporter reports it:

| Machine         | Peak | Average |
| --------------- | ---- | ------- |
| the hypervisor  | 81%  | 80%     |
| control plane 0 | 59%  | 55%     |
| control plane 2 | 49%  | 46%     |
| control plane 1 | 45%  | 42%     |
| worker 0        | 35%  | 33%     |
| worker 2        | 21%  | 18%     |
| worker 1        | 20%  | 19%     |

- **The machines are a long way from full and the host under them is not.**
  No worker passed 35% and no control plane 60%, while the hypervisor sat at
  80% without moving. What the host holds is what the machines were given,
  not what they use - and, on this host, the filesystem's cache, which this
  reading counts as used though it is given back on demand (criterion 2
  takes it off separately for that reason). So the room this epoch is after
  is inside the machines: in what is reserved against what is used
  (criterion 6), and in sizes that are derived and not given (criterion 3).
  The hypervisor's figures are from one day; it was not measured before.
- **The resource the operator rejected was a scrape configuration,** and the
  estate declares one: the hypervisor's. It was rejected for about a day,
  which is the length of time between its manifest reaching the cluster
  from `main` and the site running the release that writes the Secret it
  reads (#618). Nothing is rejected now.

**The order of what is left, agreed 2026-10-07.** First what reads and
refuses and changes nothing that is running: the hardware's facts (2, 4;
the facts are read and carried by the record, and nothing uses them yet),
the budget and its refusal with sizes moved from the code to the config
(5), what each application expects to need (10), the capacity check on a
pull request (6), dashboards (19), and the alerts and deadlines (8, 12).
Then, with [05](05-node-lifecycle.md), what moves a running machine:
derived sizes and counts applied one machine at a time (3), reservations
following use (9), the descheduler and the overfill test (14).

**The facts come from the host, by way of the record.** A site's
hypervisors are asked what they have - memory, processors, display
devices, the size of each datastore, and every machine already on them -
by the contractor, over the API it already verifies, before any run in
the cluster root. The root outputs them unchanged so the state holds them
and the as-built record carries them, which is how a pull request's plan,
able to ask nothing, has them. **Rejected:** a data source in OpenTofu,
which a plan with no credential cannot read and which is read again on
every plan and kept nowhere. **Rejected for now:** Karpenter's provider for
this hypervisor, which sizes machines by best fit as this intends to - it
is alpha, joins machines by cloud-init, holds a token in the cluster that
creates and destroys machines, and makes them outside OpenTofu, where the
address plan, a pull request's plan and the safety officer do not see
them. **Not read from the host's API,** because it is not there: how fast
each network interface is, and the filesystem cache's own figures. Both
are reported by the host's exporter and belong to the dashboards.
**And not recorded,** though it is read: the size of each datastore. It was
in the record at first, and the record is something the estate is held to
matching. Read twice a minute apart on 2026-10-08, all four of the host's
datastores had moved, by one to ten megabytes, and nothing else had: the
figure is what the pool underneath has left to give. So every night's
record was refused for an estate that had not changed. The operator: "it
should be tracked via chart same as other measurements that move." A
tolerance was the other answer offered and is not taken: the figure only
falls, so any allowance is crossed in time, and deciding which differences
count would be the contractor's own judgement inside the one check meant to
have none. What is recorded is what is the same a minute later.

**110% was an attitude and not a rule.** The operator, when the capacity
check was proposed with it as a limit: "110% was a number I made up. It
shows you the approach I want to take in the estate - not an actual rule.
We are LEAN and we can FLEX into our capacity... If we can do work then
lets do work and we shouldn't be held back by batch or work that can be
deferred." So only work that cannot wait has to fit, nothing caps the
total, and what limits a site is what its machines can actually do, which
is watched. And when to lend is not a time on a clock: "4 am is also a
random number - patterns is a known number." Capacity is lent by what each
workload is seen not to use, whatever the workload is.

**Lent the way Kubernetes lends it, for now.** Work that can wait reserves
little, runs in what is free and is stopped when the memory is wanted
back; a stopped job says why and is retried, which the operator made a
condition. **Looked at and put off** (2026-10-08): Koordinator, which
accounts for what is safe to lend from recent use and from a longer
prediction, at the cost of several controllers and an agent on every
machine with the run of the host, untried on Talos; and Crane, built
around finding the cycles in a workload's use and unmaintained since 2024.
**Because** the site has almost no work that can wait, and a pattern is
only known once it has been watched. **What reopens it** is in code and
not here: an alert when such work is stopped more than occasionally
(`LendingIdleCapacityNeedsAccounting`), and a guard that fails on the
change that gives a site a second hypervisor. **Built:** each namespace's
reservation recorded beside its use, which is the pattern, and an alert
when must-run work would not fit with a worker gone. The runners are two
sets, split by the priority of their work: converges on one, which is
`interactive` and not to be stopped, and work that can wait on the other,
which is `batch`, reserves little and has a ceiling. A stopped batch pod
raises `WorkThatCanWaitWasStoppedForResources`, which says it was on
purpose and is being run again. **Not built:** a CI job run again when its
runner was stopped, which GitHub does not do unaided. The operator, on why
most of a retry is wrong: "If it failed the first time we shouldn't care
about running it a 2nd time." A job that ran and failed has given its
answer; only one that was stopped has not, and running that one again
needs a workflow started by another to hold write access to Actions, which
`TestAWorkflowStartedByAnotherTakesNothingFromItButItsOutcome` refuses.
The only CI work that can wait is a nightly, whose next run is the retry.
**Build it when** `LendingIdleCapacityNeedsAccounting` fires for CI work,
or the first CI job that can wait and is not on a schedule is declared -
and then only for a job that was stopped.

**Nobody watches for an absence.** The dead-man's switch was a heartbeat
posted to the channel twice a day, and the operator on it: "That heartbeat
is stupid. I don't want to watch for the absence of something." So each
site's always-firing alert goes to a party outside every site, the
watchman, which writes down when it last heard from each and says once
that a site has gone quiet and once that it is heard from again
(`management/estate/watchman`). It is a Worker at the object-storage
vendor, chosen by the operator over a hosted service built for this
(healthchecks.io, Dead Man's Snitch) because the vendor is already a
supplier and already holds the estate's recovery data, and only because it
is free: "If not free then no." The free plan refuses what goes over and
bills nothing, so the estate adds up what everything it runs there uses in
a day and refuses a plan that would go over (`free-plan.tf`); a site rings
every ten minutes, which is the operator's bound of 200 writes a day for a
site. **Honest limits:** if the watchman itself stops nothing says so; it
says that a site's alerting is not heard, not which part stopped; and a
silence is said 25 to 35 minutes after it began. **The site's half** is its
address and its secret, read from the vault into the Secret Alertmanager
already mounts. Not into one of their own: a pod told to mount a Secret
that does not exist yet does not start, and a site whose core had moved
ahead of its release would have had no alerting at all. And nothing here
ever rings with the site's own secret to test it, because a ring is the
site saying it is alive: the check from outside asks only what is refused.
**Not yet:** the alert routed to the watchman, which waits on a release of
the platform that carries the secret and the site's pin moved to it.

**A failing schedule is said where the operator looks.** A workflow kept
an issue open while a scheduled workflow was failing, and the nightly
failed for five nights with the issue open, because the operator did not
know the workflow existed or look where it wrote: "You built that workflow
without even really consulting me on the actor or the action." So the
cluster asks instead, and says it in the channel every alert reaches
(`scheduled-workflows.yaml`). The repository is public, so the Prometheus
community's JSON exporter reads each scheduled workflow's latest run with
no credential, every fifteen minutes, inside half of what GitHub allows a
caller with no token. **Rejected:** giving the workflow the channel's
webhook, a second copy of a credential that nothing in the estate writes
to GitHub; an exporter built for GitHub Actions, unmaintained and wanting a
token. The operator saw the first two messages arrive this way on
2026-10-08, for the patrol and the nightly, and the workflow that kept the
issues is retired with them: one party says a schedule is failing, in one
place. And the alert that
reopens lending is a warning now and not a note, because notes are
recorded and not sent, and a sign nobody is sent is not one.

> > > > > > > feat/the-cluster-says-when-a-schedule-fails

**The host is read for trouble, with what it already says** (2026-10-10).
The exporter's own names were listed from the running site before a rule
was written, and each rule is over a series on that list: a pool that will
be full within a month at the last week's rate (15), a pool that is not
whole and memory that is erring (20), a part at the temperature its maker
calls critical (20), and the host's clock (27, where the cluster's own
machines were already watched by the stack's stock rules). A test asks
that each alert has something to read, since an alert over nothing is
quiet in exactly the way a healthy host is. **Not there to be read,** and
so not built: how worn each disk is, and how large each pool is, which
"four fifths full" would need. Both want something added to the host.
**Every one says what to do** (26), which is the rule from here on and
not yet true of the alerts written before it.

**The engineer is built, a week after it was agreed, and the drafter with
it** (2026-10-10). The capacity sum was first written inside the
contractor, against this record, and ran into the reason the record gives
for keeping it out: the contractor takes no dependencies, so it cannot read
YAML, and a change's reservations are in YAML that kustomize assembles. The
operator, asked how the count should be made: "Can anyone currently read
YAML?" Nobody could but the tests, and six programs were reading it by
matching lines. So `scripts/engineer` is a program of its own that holds no
key, and its one verb stamps a change or refuses it: what a commit's tree
gives a site against what the change's tree gives it, held to the site's
capacity as last recorded (`capacity.json`, which the contractor writes
when it takes a record, since reading a live cluster takes a credential).
The sum itself is a standard detail, read by both.

It was built with a YAML library in it and lost it the same day. The
operator: "What actually is the purpose of parsing YAML and is that
'really' a job for an engineer? Or should there be some lower level clerk
that goes in, parses and feeds the parsed to the engineer like everyone
else?" Parsing is translation and has no judgement in it; saying what a
site can carry is nothing else. So `scripts/drafter` is the one program
that takes a library to read a format with, "the central translator for
everything": YAML, JSON, a file of names and values, and a directory
kustomize assembles, each redrawn as JSON, which every other program reads
with nothing added. It holds no key and decides nothing. **Chose** the
drafter handing everyone JSON, **over** a YAML library in each program,
which puts somebody else's code inside the ones that hold power, and over
a generated summary of reservations committed beside the manifests, which
is the figure written twice. **The six programs that matched lines moved
the same day,** on the operator's word: a site's applications, the
suppliers list (which two programs each had a copy of a reader for), the
egress guard, the key challenge, the superintendent's pins and its
judgement of a delivery, and the clerk's check for a key written twice.
The drafter is run with nothing of its caller's environment, since some of
what calls it holds a vault token. **Still matched as text, because it is
text:** a secret's name inside an expression, a pin's line in a file of
names and values, and the clerk's blanking of comments, which has to leave
every line where it was and so cannot go through anything that reads the
comments away.

**What the engineer cannot see** is a pod a chart makes that its settings
do not mention, which is why the site as it stands is read from the site
and only what a change adds is read from the change. **Still the
contractor's, against this record:** `plan-as-built` and `survey`, which
move when there is a reason to open them.

**The sum was the wrong thing to have built, and the scheduler replaced it
a day later** (2026-10-11). The engineer added up what a change reserved
and held the total to what the workers hold with the largest gone. Asked
whether a large workload could make that figure wrong, the answer was that
the figure was a budget and had been presented as a fit: it could not see
that room is spread over machines, a volume that keeps a pod on one of
them, which work may evict which, or anything but memory. The operator:
"provisioning seems like a solved problem. Do we really need to build this
custom logic? We are not kubernetes experts but someone is." Somebody is,
and their answer is a program: the scheduler. A pull request's plan holds
no credential and cannot ask the site's, which is how the sum came to be
written; the operator's way out was the one the plan itself already uses.
"We built an encrypted value plan that we check against that can tell us
what's changing without needing a credential. Can't we do something
similar with a scheduler?"

So a site's `capacity.json` is now a snapshot of what its scheduler sees,
taken by the contractor at the end of a record: the machines, the pods on
each, the volumes that hold a pod to a machine and the classes that rank
work. It is published, so it is made by keeping and not by scrubbing: only
the fields a scheduler reads are copied, and every name among them is
replaced, the same way wherever it appears. The engineer loads it into a
cluster of three programs - Kubernetes' store, API server and scheduler,
at the version a site runs - with each worker gone in turn, and refuses a
change that leaves waiting something that did not wait before it. Tried on
site0 before it was built: with its fullest worker gone everything was
placed again but one pod whose volume the trial had not carried over, and
the workers turned out to be reserved at 94%, 22% and 8% of what each
holds, which the sum had been reading as five gibibytes to spare.

**Chose** exact for an application and close for everything else. An
application's manifests are its pods, so a change to one is tried as the
pods it makes, in place of the ones the site runs. A chart's settings say
what is reserved and not which pod reserves it, so what a change raises
them by is tried as that much more, and the refusal says it is close and
not exact. **Rejected:** rendering every chart on the pull request, which
is exact and fetches every chart's source into a job that fetches almost
nothing; and the sum kept beside the scheduler as an early warning, which
is two answers to one question. **Rejected** the tool's own way of taking
a snapshot from a cluster, after the trial: it wrote times its own restore
could not read, stopped without a word at a kind it was not told of, and
left out everything an operator owns. Only its starting and stopping of a
cluster is used. **Each worker in turn, and not the largest:** site0's
three are the same size to a few kilobytes, and which was "largest" was
the emptiest. **No quota for a namespace** (7): a quota is a figure
somebody sets for each thing, which is the habit this estate is avoiding.
A wall between applications matters once a client chooses them from a
menu, and is epoch 11's to raise.

**Known and not closed.** Work that can wait is left out of a trial, since
it is stopped to give room back; `interactive` work may not stop it, so on
the site itself such a pod waits for a job to end. A pod made by an
operator - an instance of the state database, a runner's listener - is in
the snapshot and is placed again when its worker goes, but a change to how
many there are is seen only through what it reserves. And a claim the site
does not hold yet is taken as one its storage will provide wherever the
pod lands.

**Placing a delay, everywhere and without being asked** (criterion 34,
designed 2026-10-11, not built). The operator's rule is that a trace is not
a thing a workload is given once it has gone wrong: "stack trace should be
EVERYWHERE by default." So every part of this is collected for a machine and
everything on it, and none of it is switched on for one workload. A
workload is covered by being on the site, and nothing may leave a namespace
out, which a guard holds as it does for the refusal of uncounted pods.

Four things are asked of every layer, and they are four collectors because
no one of them answers the other three:

- **How long work waited, for each pod.** How long a machine's work waits
  for a processor, for memory and for a disk is held today for the machine
  as a whole. Kubernetes keeps the same for each pod, and whether the
  version a site runs hands it over has to be looked at first. If it does,
  this costs nothing: nothing more runs.
- **What the network did with every flow.** The network's own agent sees
  every packet and can say how long a connection took, what was dropped and
  why, and which name was asked for. It is turned off here, for the reason
  given where it was turned off: its relay wants certificates. Only its
  figures are wanted, which the agent serves itself with no relay and no
  certificates. No new supplier, and no new pod: the agent does more.
- **How long each operation took, at each layer.** What is held for a disk
  today is the time spent and how many operations, which gives the usual
  case and hides the slow one - and the slow one is the question. A
  collector in each machine's kernel keeps how long each write took, as a
  spread and not an average, and the same collector on the hypervisor keeps
  it for the drives and the volumes under the machines. One tool at both
  layers, so the two are read in the same terms. A new supplier, and one
  more pod on every machine.
- **What a program was doing.** The trace itself: a profiler that samples
  what every process on a machine is running, many times a second, from
  the kernel, with nothing changed in the programs. It answers what none
  of the others can - not that a thing was slow, or where it waited, but
  what it was doing instead. Kept on the site's own history, and read in
  the dashboards the site already has. A new supplier, a pod on every
  machine, and something to keep what they send.

**Chose** collectors that sit under the workloads, **over** asking each
workload to say what it is doing. The second is how a trace across several
services is usually had, and it is rejected for now and not for ever:
nothing a site runs today hands a request from one service to another, and
a rule that every workload must be changed before it is traced is the
opposite of by default. What reopens it is the first application that
does.

**What it costs is the design's hard part, and is not settled here.** Three
of the four are something more running on every machine, and a site is run
full: on 2026-10-11 one worker had thirty mebibytes to spare for the
application its volume holds there, and a reservation of 64 on every
machine had already cost that application its place once. So nothing here
is added on an estimate. Each is run on site0 first, measured doing its
work, given the reservation it was seen to need, and tried by the engineer
as what it is - a pod on every machine. **And the first of them cannot
land until that worker has room**, which is either that application's own
reservation measured under load, or a larger worker. That is not a
detail of this design; it is the order of the work.

**The order:** what waits for each pod, since it may be free; then the
network's figures, since the supplier is approved and the agent is already
there; then how long each operation took, which is what would have placed
etcd's slow writes; then the profiler, which is the largest. Each is its
own change with its own measurement. **An alert for two layers coming
apart** follows a week of each layer's readings and not before: a level
taken from one hour is the mistake this record already made three times in
one afternoon about one disk.

**Priority work waits, and only for moments.** Offered the choice of letting
work that cannot wait stop work that can, the operator chose otherwise:
"Interactive work should wait BUT we need to make it so that it ONLY needs
to wait for seconds. The batch work can have 4 different hour long jobs BUT
only the batch runner will tackle them - the batch jobs that last only
seconds are able to flex into the priority runner." So nothing is stopped
to make room on the runners, and the protection is in what is let in: a job
says which of three kinds it is - cannot wait, short, or can wait - and how
long it ordinarily takes. Long work that can wait may ask only for its own
runners. Short work may also fill the priority runners' idle room, and is
short by a time limit of two minutes or less that GitHub enforces. And a
declaration is checked against what happened: "a guard looks at the actual
against the declared and confirms that they align" - the middle of a job's
recent runs must be no longer than it says and no less than a third of it.
**Honest limits:** GitHub's smallest time limit is a minute and a runner
takes tens of seconds to start, so moments means a minute or two; jobs are
handed to a set in the order they arrive; and no short work that can wait
runs on these runners yet.

**Where a size came from is data, not a comment.** The operator, on the
proposal that a manifest's reservation is the declaration and only its
source needs adding: "comments are lost. If it's not in code then it is
next to worthless." So each application and the core say, container by
container, which of three each reservation is, and a measurement has to
name how long the thing was watched and what it was doing - an idle
reading cannot be entered as one. Nearly everything starts as an estimate,
the game server's memory as the publisher's figure, and nothing as
measured. **Rejected:** a second statement of the needs themselves in the
application's declaration, which would be the reservation written twice.

**The hypervisor's budget, and each thing taken off it.** Before any run
in the cluster root, what each hypervisor has is held against what the site
asks of it, and a site that asks more is refused with the whole sum
(`scripts/contractor/internal/budget`). From the host's memory come off:
two gibibytes the hypervisor keeps for itself; its filesystem's cache, at a
tenth of the host and never more than sixteen gibibytes, which is the
hypervisor's own default; whatever is given to machines on it that are not
the site's, templates aside; and one control plane's worth, so a machine
can be replaced by a new one before the old one is gone. Every figure is
printed with the answer, so a refusal can be argued with. **Not yet:** the
cache is not held to that figure on the host, so that deduction is a
default and not a fact until the playbook sets it; processors are not
budgeted; a pull request's plan does not refuse, because it has no
rendered config to count machines from, and takes this up with the
capacity check (6); and the sizes are still the cluster module's, with a
guard holding the budget's figures to them (#615).

**Tight does not mean seized.** A site is refused a hypervisor only when it
asks for more there than it already has and that does not fit. One that is
over and asking for what it has, or for less, is told so on every run and
not stopped: the machines are there either way, and the converge that
would shrink them is the one a flat refusal blocks. site0 fitted its first
budget with a tenth of a gibibyte to spare (62.3 on the host, 42.1 for the
site, 42.0 asked), so a host reporting a little less memory after an
upgrade would otherwise have stopped every converge. A machine the plan no
longer asks for is still the site's while it stands, by its id being in
the site's band.

**A host says what it has only when the site owns it.** Asked on rented
hardware the same reading says something else each time, and the operator
asked which: "would the data center say 'sure you can have 10,000,000
cores' or would it say 'your contract says 4 cores so here is 4 cores'?"
The second, and it is still not the whole answer:

- **A dedicated server** is read as the machine it is, like one at home.
- **A virtual server** is read as what the plan gives it, and those
  processors are shared. The count is right and the capacity behind it is
  not guaranteed; what the provider took back shows as steal time, which
  the host's exporter reports and the reading cannot. It belongs on the
  dashboard beside the count.
- **Capacity that is asked for on demand** has no host to read. What could
  be had is unbounded and every unit of it is billed, so a site of that
  kind takes its capacity from a ceiling written in its config - what was
  agreed to be paid for - and the budget refuses anything past it.

So a site's capacity has two sources, read from a host it owns or declared
as a ceiling it rents under, and the budget (5) is where they meet. Only
the first is built, and only site0 needs it.

**Worth keeping for as long as what it describes is alive.** The ruling that
replaced the one below, on 2026-10-06, when the first design for criterion 11
was costed against the storage vendor's free allowance. The operator's words:
rented storage "really should be there for CORE storage. It's what MUST be
offsite and used for node / site / estate recovery", and "an estate's metrics
is valuable as long as the estate is alive. A site's metrics is valuable as
long as the site is alive. A node's... a machine's". So every asset declares
the scope whose lifetime it has (machine, node, site, estate, or client for
what belongs to somebody else), the scope its working copy dies with, and
where another copy is kept and how old it may be
(`scripts/details/holds`). Each scope keeps its own detail and passes a
summary up; the estate's tier waits for a second site.

**A teardown stays total, and does not start when it would lose something.**
"I still stand by demolish is TNT but we should really never use it when
there is value." **Chose** a safety officer: a program of its own that is
asked before a site is destroyed, reads what the site holds, looks at each
copy itself with a key that can read a bucket and change nothing, and
refuses by name. **Chose** no way past it - no flag, no prompt: make the
copy, or stop the site holding the thing. **Rejected:** an override typed at
the terminal, which is one more thing typed from habit; and a line in the
config that gives an asset up, which is an order by another route.
**Because** the contractor holds the detonator, and the party that says the
explosion is safe cannot be a step of it. What enterprise calls deletion
protection and a recovery point objective are the same two ideas; the
declared age a copy may be is the second, and it is what makes the officer
measure a fact where it would otherwise read a claim.

**The game world stays in rented storage, as an exception.** It is a client's
data. It moves when the cluster is stable.

**A pull request's plan is our own, and the tools that usually do it were
looked at after the fact.** The plan a pull request gets
(`contractor plan-as-built`) was built without the comparison being written
down, which the operator asked about on 2026-10-06 when a change to a module
planned as "no changes" and its effect only showed on the later change that
moved the site's pin. The standard tools are Atlantis, a server that plans
and applies from pull request comments, and Digger (renamed OpenTaco in
November 2025), the same idea run inside the repository's own CI with a
small orchestrator beside it; Terraform Cloud, Spacelift and env0 are the
hosted form.

**Kept** our own, for what they all assume. They plan a pull request against
the real state with the real credentials, and post the plan as a comment.
This repository is public: the plan would publish hostnames and addresses
the config keeps in a vault, and the credentials would have to be within
reach of a pull request, where today a pull request's plan holds none and
runs against a recorded copy with stand-ins (#554). The state is also a
database inside the cluster, encrypted with a key from the vault, which a
hosted runner cannot reach and the estate's own runner refuses to serve a
pull request from. And each needs something that listens: Atlantis a server
GitHub can reach inside the estate, Digger its orchestrator, hosted by its
vendor or by us.

**What they have that this does not,** and where each is answered: applying
after a merge (the converge), noticing drift (the nightly plan against real
state), locks between concurrent pull requests (one operator), and policy
on a plan (the repository's guards). **What was missing** was a preview of
a module change against the sites that would take it, which every one of
them gives; it is now the second half of the plan comment. **Not verified:**
whether Digger can redact a plan or plan a fork's pull request without
credentials; nothing in its documentation says it can. **Would change
this:** the repository going private with its state somewhere a runner can
reach, at which point Digger is the first thing to try before maintaining
our own.

**Not built:** the officer is asked about a site's teardown only. A machine's
retirement ([05](05-node-lifecycle.md)) is where a site's history and its
state are endangered, and it is asked there when that work resumes. The
estate's own teardown is not asked.

**History is production data.** Superseded by the two above. The operator's
ruling when the 1.76 days was found. **Chose** a snapshot to the bucket and a
restore on start, the way a workload's data already goes (#588). **Rejected:**
Thanos, the standard store for Prometheus on object storage and the first
choice made, given up for three or four more programs running on a site being
packed tight; and a fifth bucket, when the production bucket is already the
one a teardown keeps.

**An application's needs are declared before they are known.** Nothing can
be measured before it runs, and the plan has to count it before it is merged.
So an application states what it expects, from its publisher's own figures
where there are any, and says that is where the number came from. It runs in
staging, the measurement replaces the estimate, and the autoscaler keeps it
true after that.

**Left out, knowingly.** Replicas as protection against losing hardware:
every machine shares the one host, so a replica protects against a roll and
nothing else, and what protects the estate is the backup and the rebuild. A
restore drill on a schedule is the habit worth taking from that. Service
level objectives and error budgets, which the deadlines stand in for.

### Two more roles: the surveyor and the engineer (agreed 2026-10-03)

The contractor is some 11,000 lines against the clerk's 2,200 and the
lawyer's 700, and the question was whether that is one role. Size is not the
test this repository uses; what a program holds and can break is. By that
test building, converging, demolishing, restoring and retiring are one role:
each holds the site's token, its state and its machines' admin, and two
programs with the same power would isolate nothing. Generating the site's
own secrets, the exporter's certificates among them, uses that token and
stays.

**The seam is the work that holds no credential.** `plan-as-built` needs no
vault and no state, and `survey` only probes; both ship in the binary that
can demolish a site. This epoch adds a body of work of the same kind - the
hardware's facts, the capacity check, what the site is shortest of - and it
is built outside the contractor from the start.

**Chose:** two roles, neither holding a key.

- **The surveyor measures.** What the host has, what answers on the
  network, what is used and at what rate. It reports and decides nothing.
  `survey` moves to it, and #239 and #154 are its.
- **The engineer says what the site can carry.** It takes the surveyor's
  facts and the ratings written in this record, and stamps or refuses a
  change before it is built: the capacity check, and `plan-as-built`, which
  moves to it. The ratings are the operator's. The engineer applies them and
  has no authority to set one.

**Not a role:** whatever generates a certificate. It is one more secret a
site owns. The case for a signing role is
[`10-second-node.md`](10-second-node.md)'s, where a key is kept and two
signatures have to stay apart.

### The host is measured, and it took three tiers (built 2026-10-03)

Criterion 1. The estate saw its machines and not the host under them, so the
one number a site's capacity comes from was nobody's to read.

**The exporter is Debian's package of the Prometheus project's node
exporter**, installed by the hypervisor playbook without its recommended
extras, which are scheduled collectors run as root that nothing here reads.

**It answers on the host's own address**, the one the cluster already reaches
the Proxmox API at. The first design bound it to the site's gateway, to keep
it off the network the hypervisor sits on, and that could never have worked:
a zone is a VRF, a routing domain of its own, and the gateway's address is
inside it. A program in the host's ordinary domain can neither answer on
that address nor reach it. The playbook's own check waited on a connection
that never opened, and it took three runs on the estate to find out why,
because the check reported only that it had failed. It now reads what the
host says about the exporter and reports that. On the host's own address the
exporter is reachable from that network, and what protects it is the
certificate it asks for.

**It serves TLS and asks its caller for a certificate.** The first version
served plain HTTP and excused the policy scan's objection to it, on the
ground that the request never leaves the host. The operator turned that down:
"We spent a LONG TIME building out the capability so we need to actually use
it instead of building around it." The capability is the contractor
generating what the estate owns end to end and keeping it in the vault. So
the contractor generates an authority, a certificate for the exporter and one
for its scraper, and drops the authority's key when it has signed them; they
are one item in the site's vault, all or nothing, and replacing them is
deleting the item. The playbook installs the exporter's half and the platform
gives Prometheus the scraper's. That also closes what plain HTTP left open:
any pod in the cluster could have read the host.
**Rejected:** the exception. And a password in place of the scraper's
certificate, which needs bcrypt and the contractor takes nothing from outside
the standard library.

**Three halves in three tiers.** The playbook installs the exporter. OpenTofu
writes a Service with no selector and the hypervisors' addresses behind it,
and the Secret the scraper reads, because Flux can make neither: one is an
address this repository keeps out of git and the other a credential. The
Flux tree holds a `ScrapeConfig` that names the Service and the Secret and
nothing else.
`TestMeasuringTheHostChangesAllThreeHalvesTogether` refuses any one alone,
`TestTheHostsExporterHasOneName` holds the four places its name is spelt to
one, and the integration tier asks Prometheus for the host's total memory by
name, because a target that is up proves a scrape and not a measurement.

**Two of the three do not arrive with a merge.** The playbook is run by the
hypervisor phase, which a converge leaves out, and the Service and the Secret
are written by a module the site runs at its pinned release (#618). The
scrape is written so that this is quiet: it carries no substituted value, and
the operator leaves out a scrape whose Secret it cannot read. An earlier
draft substituted the address into the chart's values, which until the pin
moved would have been a value that was not there.

**They are kept base64-encoded on one line, and the first version did not.**
It stored PEM blocks. The config is a JSON template and a vault's value is
substituted into it as it is, so the line breaks in a PEM block made the
rendered config unparsable: the converge for the merge failed at Render,
and so did every other verb that renders, for as long as it stood. The
runner's key had been kept base64-encoded for exactly this reason since
epoch 01 and the precedent was not followed. A test now substitutes each
generated value into JSON the way the render does, and a set stored as PEM
blocks is refused by name before the render can meet it.

**The certificates last ten years and nothing renews them.** The scrape
failing is what will say so.

**Each hypervisor is measured at its own address**, so a site with two is
measured as two. Bound to the gateway, which every host of a site shares,
it would have been one at a time.

### What a device reaches is served by name, over HTTPS, and each layer has one owner (agreed 2026-10-12)

It began with the dashboards about to be served in the clear, went by way
of a licence that is now epoch 11's
([11](11-black-box-white-glove.md)), and came back to this: a tool for
each job, and no job done twice.

**Each layer a request passes, and the one thing that owns it.**

| Layer                 | The job                                            | Owner             |
| --------------------- | -------------------------------------------------- | ----------------- |
| Who may come in       | Enrol a device, know whose it is                   | the vendor's edge |
| Getting in            | Carry an enrolled device to a private address      | the tunnel        |
| Private names         | A name that means something to an enrolled device  | the vendor's edge |
| The cluster's network | Connect pods, and say which may speak to which     | Cilium            |
| Web routing           | Take a hostname to the application, and hold HTTPS | Traefik           |
| Certificates          | Get one for each name, and renew it                | cert-manager      |

That is the way in for a person's device, and it is one of two ways into
an estate. The other carries no person and no application: the overlay
(Tailscale), by which the machines themselves are reached - a converge
reaching the hypervisor, Prometheus reading the host. The operator's rule
for it: "Nothing touches it besides actual workers doing work." A device
is never on it and an application is never served over it, so it is in no
row above and no row above is its job. Whether the vendor of the first
way could also carry site to site, and the overlay go, is weighed in
[09](09-access.md).

Three of these can do a neighbour's job, and none is let to. **Chose** a
guard for each, with a refusal underneath it where there is one: Cilium's
own routing of web traffic stays switched off; Traefik is told no way of
getting a certificate and given no credential that gets one; and the
tunnel has no public name, so the vendor's edge ends no HTTPS of this
estate's. The operator: "I don't want us to accidentally
break our convention."

**What is not held yet, found while building it.** Traefik was also to
have no path to anything that issues a certificate, and it has one. It
reads its routes from the Kubernetes API, which is on the machines
themselves, and a standard policy that names addresses does not reach a
machine on this network: listing what Traefik may speak to would cut it
off from the API with no rule able to let it back. The network's own kind
of policy can say it, and this repository has none of that kind. Two more
things of the same sort: the chart gives Traefik a read of every Secret
in the cluster, which is wider than the certificates it serves; and
cert-manager is under no policy at all. Each is a refusal that would sit
under a guard, and none is what the guard rests on.

**The front door reads two namespaces' Secrets (#1519, 2026-12-31, the
operator).** It read every one, and among them is the key that registers a runner,
which leads to the vault. It is what the outside speaks to, so what it can read
is what is lost when it is broken into.

- **Its rights are written here and not by its chart,** which has nothing
  narrower for a Gateway. They travel in the release, and a test holds them to
  the chart's own, so one a new version needs is seen before it is merged.
- **It still reads monitoring's.** It reads the Secrets of every namespace it
  looks in, and Grafana's route is there. Without them it serves nothing: tried.
- **Tried** with the version the site runs against a real API server, as its own
  account: it served a name over HTTPS, and was refused the runners' Secrets.

**Traefik, over Cilium's own gateway.** Cilium can route web traffic and
is already on every machine, and it was the first proposal. Checked
against its documentation, it wanted the agent restarted on every machine,
a band of load-balancer addresses, and policy written a second way, since
what passes its gateway carries an identity the six policies here cannot
name. Traefik is a pod at an address the tunnel already knows how to
route to. This does not touch why Cilium is here, which is that a policy
is enforced ([03](03-workload.md)).

**cert-manager, over Traefik's own certificates.** Traefik keeps them in a
file on one disk, so in one pod on one machine. And an application that
is not a web application wants one too.

**A certificate for each name, as short-lived as the issuer gives.** The
operator's terms, not a choice of coverage: "free, automatic, and supports
least-privilege. Default fail closed with anything leaked being default
worthless." So a key is good for one name, for days; and Traefik listens
for HTTPS and for nothing else, so an application with no certificate is
not reached and is not served in the clear. **Its limit, said with it:**
the vendor scopes a credential for a domain's records to the whole domain
and no narrower, so what cert-manager holds could repoint any name under
the estate's domain. It is each site's own and the estate can withdraw
it.

**Names are the things themselves.** "URLs should be specifics. We
abstracted the function for vault values so they could be swapped out
easily." So it is `grafana.<domain>`, by the scheme epoch 09 already
chose: `<name>.<site>.<domain>`, and the short one where the config
declares the alias. A name resolves for an enrolled device and has no
public record ([09](09-access.md)).

**And a name is answered by a rule, not carried by a route.** Epoch 09
chose a route by name through the tunnel, and it was built first. The
route existed, every requirement on the vendor's page for one was met,
and an enrolled device was still given no address; a morning of reading
the account found no cause (#708). **Chose**, with the operator, a rule at
the vendor that answers an enrolled device with the name's own private
address, which the tunnel already carries a device to. It keeps both
things epoch 09 asked of a name. What it gives up is telling apart, by
name, two things that are not the web and share an address, and nothing
here does that: what is the web shares one address and is told apart by
the proxy, and what is not has an address of its own. Going back is a
change to the estate and to nothing a site runs.

**And a site's one address for all of it is called for the site.** Asked
what to call the address everything over the web is reached at, the
operator: "Who cares about traefik?" It is to carry the site's name and
the words "private access", with "public access" to come beside it down
the line. So it is
`private-access` in git, where a site's name is not written, and the
vendor's list shows each route under the site's own name, which the
estate holds.

**The Gateway API, now.** It is how an application says which hostname is
its own and how the platform says who may attach to the front door, and
neither Traefik nor anything else is named in an application for it.
**Its cost, accepted by the operator as temporary:** until Traefik
releases support for a listener an application declares for itself
(merged upstream 2026-09-28 and in no release when this was written; 3.7
does not have it), each application's listener and certificate are
written on the platform's Gateway and not in the application's own
directory. Each such line says so, and is moved the day a release has it.

**Its definitions come from its own project since 2026-12-27.** They came
through Traefik's second chart, so that the proxy and what it reads would
move together. They did not: the chart stayed at 1.5.1 while Traefik went on
to need 1.7.0. Epoch 18 has the reasons and what holds the two together now.

**Reached, 2026-10-12.** Grafana loads at its name over HTTPS from the
operator's enrolled device, with a certificate of about six days that the
site got for itself, and does not exist for a device that is not
enrolled. Four things were found only on the running site on the way,
each fixed where it was found: a variable named in a layer Flux does not
give it to, which stopped the whole layer and is now refused before a
merge; the Gateway API's definitions too large to install as a release,
and so committed as rendered (#716 has their replacement); a setting of
the vendor's that has to be declared whole; and a route by name that the
vendor would not answer for (#708). The game server's route through the
tunnel, which nobody used, went the same day, and with it the tunnel's
way into any application: the connector reaches the front door and
nothing else.

**What should be running is seen to be (2026-10-12).** Getting there took
asking the cluster by hand five times in a day for what a site should
show of itself. The operator: "shouldn't we be able to check the current
status of the pods on the cluster in grafana?" So there is a dashboard
for it - each layer Flux applies and the commit it is at, each release,
every pod and container that is not well and why, and the days each
certificate has left - and alerts on the same: a layer not applied in ten
minutes, a release not installed, a certificate within a day of running
out, which is criterion 22's first real case, and one that cannot be
issued. Flux's verdict on its own objects was collected by nothing until
now, which is why a refused layer was found by a converge that happened
to be waiting.

**Every alert says what to try first (2026-10-12), which is the first half
of criterion 26.** Each alert the estate declares carries what it is, what
it means and the first thing to try, the last in an annotation of its own
so that the channel shows it on a line by itself and a guard can see it
left out. Most already said what to do, somewhere in a paragraph; four
said only that something was wrong. Whether a step is a good one is not
something a guard can hold. The second half, quieting the alerts a
converge is known to cause for as long as it runs, is not built.

**And what the failed converge taught.** The converge that followed gave
up waiting for Flux and applied nothing, and the job that tidies up after
one opened a revert that could not have helped and told the operator to
merge it. "This is not a good scenario for 2 am - I would have merged 712
right away." A converge now says by its own status that it was the
cluster that stopped it; the job answers that with an issue naming what
to look at and no revert, reverts only what a site's converge applies,
and leads any revert with the converge's own account of what failed
(#713).

**An alert's links lead somewhere (agreed 2026-12-03, #470).** Every
Slack alert linked to Alertmanager's own address inside the cluster, which
nothing a person holds can open: Alertmanager writes its links from its
external address, and none was set. The `title_link` left empty to hide
it did not, because Alertmanager reads an empty setting as an unset one
and puts its default back. So Alertmanager and Prometheus are served by
name the way Grafana is, each tool's address is written into the
monitoring layer's own secret by the same expression, and each tool is
told its address. Neither asks for a login, and anyone who reaches
Alertmanager can silence an alert. The operator: "it's only me in the
estate and if that changes we'll fix it. Putting access management in is
a separate effort." It goes in two steps, because Flux applies main the
day it merges and a site only writes a new name once it runs a release
that declares it: the names first, and the listeners, routes and
addresses once every site's pinned release writes them.

**Not yet answered: what is reached by the public.** Nothing is. A
website can be given a public name on the same tunnel, handed to the same
front door, and the third guard is then changed on purpose to allow that
name and nothing private. Mail and anything else that is not the web
cannot come through the tunnel at all.

### Open: the account holds two user API tokens and the tunnel uses one of them

Parked deliberately on 2026-09-21 rather than resolved. The operator's position
is that the user-scoped Cloudflare API tokens are not to be touched while the
tunnel work is in flight; this is the note so the question comes back with it
rather than being rediscovered.

**What was found.** The Cloudflare account carries two user API tokens that
could plausibly be `tunnel.api_token`, and nothing in the repository says which:

| Token                         | Permissions                                                    | Resources         |
| ----------------------------- | -------------------------------------------------------------- | ----------------- |
| "Cloudflare Tunnel API Token" | Cloudflare One Networks, Cloudflare One Connector: cloudflared | 1 account, 1 zone |
| "Homelab"                     | Cloudflare Tunnel, Zero Trust                                  | all accounts      |

**Two things are established and worth not re-deriving.**

Nothing in this repository uses a **zone**. Every Cloudflare resource in
`management/cluster/` is scoped by `account_id`, and there is no `zone_id`,
`cloudflare_zone` or DNS resource anywhere in the tree. So a token carrying a
zone grant is carrying something no code asks for.

The six resources on `provider = cloudflare.tunnel` need, between them: Account
· Cloudflare Tunnel, Account · Cloudflare One Networks, Account · Zero Trust
(for `cloudflare_zero_trust_split_tunnel`, which is a device setting), and
Account · Access: Apps and Policies (for the enrollment application and its
policy). The first token in the table does not cover the last two, which
suggests it predates the enrollment app and was superseded rather than
replaced - but that is inference from permissions, not evidence.

**How to settle it without matching dashboard rows**, which is where this
stalled: do not identify the live token, replace it. Create one token with
exactly the four permissions above and no zone, put it in the vault, converge,
confirm a device still enrolls and reaches the game server, and only then
delete both of the old ones. Whichever was live goes with the one that was not,
and nobody has to prove which was which. Deleting before the converge would
remove the working credential, so the order matters.

**Why it is worth coming back to.** An account-wide token with Zero Trust edit
can change who may enroll a device and which private routes an enrolled device
is given. That is the reach the tunnel design is built on being narrow, so a
second one nobody can account for is a gap in exactly the control this epoch's
tunnel decision rests on.

### Rented storage is for recovery, and whatever can bill has a limit (2026-10-06)

Written down 2026-11-30. The operator: object storage "really should be there
for CORE storage. It's what MUST be offsite and used for node / site / estate
recovery." A game's world and the logs do not warrant it. The metrics history
already moved to the site's own storage (criterion 11). The world's backups
have not moved: they still go to the bucket the teardown keeps
([`03-workload.md`](03-workload.md)), and where they go instead is not decided.

And anything that uses a credit card sits behind a strict limit. A design that
stores, sends or calls on a billable account states its worst case against the
free plan, and the bound is enforced by what writes, not by an alert.

### Alertmanager keeps its silences (2026-12-30, #1523)

It was given no volume while it delivered nothing, to be given one once it
did. It delivers to Slack now, and the volume was forgotten. The roll to
Talos v1.14.9 drained the machine it ran on, which lost the silence the roll
had just made there. The roll then could not lift it, and stopped, on a
machine that was healthy and had passed the integration tests. It is on the
class that outlives a machine now, as Prometheus is.

### Agreed on 2026-10-08 and not built: a pool that is nearly full

`HostPoolWillBeFullWithinAMonth` is the half that was built. Not built: a
warning at 80% full, and what is promised of a pool held against what it really
has, in the check a pull request is refused by.

## Deferred

- **Log aggregation**, per Scope above. Trigger: the first incident where
  metrics said something was wrong and nothing said what.
- **Alerting beyond email.** GitHub already emails on a failed workflow, which
  is the alerting the backup story leans on; anything richer is worth having
  only once there is more than one person to route to.

## Gotchas

- **Headroom here is genuinely tight, and this epoch is what will show it.**
  Five control-plane nodes at 4 cores and 4GiB each already run etcd, the API
  server, three CloudNativePG instances, Flux, OpenEBS and now ARC runner pods
  - and epoch 01's record anticipates moving eight CI lanes onto the same
    nodes. The first symptom of over-subscription there is not a dashboard, it
    is etcd getting slow and the control plane becoming intermittently unwell,
    which is miserable to diagnose without exactly the metrics this epoch adds.
    Monitoring is a prerequisite for that CI migration, not a follow-up to it.
- **`cloudnative-pg.yaml` already has `podMonitorEnabled: false`**, with a
  comment saying to turn it on once Prometheus exists. That flag is the first
  thing this epoch flips, and a good check that the stack really is scraping.
