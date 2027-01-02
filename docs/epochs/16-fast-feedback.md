# Epoch 16 — Fast Feedback (working title)

- **Tier / path:** `.github/workflows/`, `tests/`, `clusters/core/`
- **Branch:** one per piece, from `main`
- **PR:** #
- **Status:** Proposed. Before [15](15-expiring-keys.md), which lands through it.
  The order against the other epochs is in
  [the log](README.md#where-we-are-headed). Epochs 06 and 08 are on hold, and
  what these two needed from them has moved here.
- **Closed:**

## Goal

Merged work reaches a site quickly, and we know how quickly. Lead time, from
merge to running on a site, is the headline number. Under it, a pull request
gets its answer in ten minutes, on the shape the industry already uses, and
something owns both numbers. What the pipeline does is split by the question it
answers, instead of every question being asked on every push.

A workflow is thin: a job calls one command, and that command is what a person
runs. That rule is what lets everything else here, and in
[15](15-expiring-keys.md), move without being rewritten.

## Why

On 2026-10-31 a run on #772 took 42.5 minutes: 141 minutes of job time and 92
minutes of queueing. The same day #767 was killed in the merge queue with no
test having failed. Nothing owned the pipeline: lanes were added, limits were
raised when they were reached, and three speed-ups already agreed (10-16 and
10-25) were never built.

This is a solved problem. The answer is the deployment pipeline from
_Continuous Delivery_, and this repository had drifted from it.

## Names

Agreed 2026-10-31. A check reads `kind / subject`, says what runs, and leaves the
tool to the logs. They land in the second pull request, because a required check
cannot be renamed in one step: the one doing it would be held to a name it no
longer reports. So the first adds one gate, `tests passed`, and moves the ruleset
to it. The tiers keep their names: unit, contract, integration, api, e2e.

| Today                        | Becomes                          |
| ---------------------------- | -------------------------------- |
| Format (pre-commit)          | lint / format                    |
| Shell Lint (ShellCheck)      | lint / shell                     |
| Spelling (codespell)         | lint / spelling                  |
| Vet (every tier)             | lint / go vet                    |
| Validate (tofu, kustomize…)  | validate / infrastructure        |
| Test (Go modules, OpenTofu)  | test / unit                      |
| Test (vitest)                | test / frontend                  |
| Repository invariants        | test / repo policy               |
| Application removal          | test / app removal               |
| Meta-tests, part 0           | test / mutation (1 of 4)         |
| Pool Proof (builds)          | test / runner isolation (builds) |
| Egress Proof (the two)       | test / egress allowed or blocked |
| Secrets Scan (TruffleHog)    | scan / secrets                   |
| Logic Scan (Semgrep)         | scan / code                      |
| IaC Scan (Trivy)             | scan / infrastructure            |
| Dockerfile Scan (hadolint)   | scan / containers                |
| Workflow Scan (zizmor)       | scan / workflows                 |
| Policy Scan (Checkov)        | scan / policy                    |
| Already tested (merge queue) | skip if already tested           |

**Moved on 2026-11-01 out of the first two pull requests:** hook timing and
delivery metrics. They were to go with the bake and went in a pull request of
their own, because neither depends on it.

## How others do it

Read from their repositories on 2026-10-31. The default run on a pull request
is small everywhere, and heavy work is requested, scheduled or follows the
change.

| Project    | On a pull request                                 | Heavy work                                 | Runs on                      |
| ---------- | ------------------------------------------------- | ------------------------------------------ | ---------------------------- |
| Talos      | 11 of 64 jobs, including lint, unit and short e2e | The other 53 by label, or by trigger       | Self-hosted, public repo     |
| Ansible    | `ansible-test --changed`                          | `ci_complete` in a commit message; nightly | Azure Pipelines, one Summary |
| OpenTofu   | A `fileschanged` job decides the lanes            | Nightly                                    | GitHub's runners             |
| Flux       | `make test`                                       | Separate end-to-end workflows              | GitHub's runners             |
| Cilium     | Smoke                                             | A `/test` comment                          | Comment-triggered            |
| Kubernetes | Presubmits                                        | Postsubmit, periodic; Tide batches merges  | Its own cluster              |

Shared: CI calls the command a developer runs. Talos generates its workflow
rather than keeping it by hand. None of the workflows read uses
`harden-runner` (Talos, Flux, OpenTofu, 60 of Cilium's 98). Ansible wrote its
own change detection, so a custom one is not a failure, though path filters come
first.

## Who owns what

So that nothing has two owners and nothing has none.

| Work                                             | Owner                                                                                 |
| ------------------------------------------------ | ------------------------------------------------------------------------------------- |
| The checks and the pipeline's shape              | 16                                                                                    |
| Thin workflows: the logic leaves the YAML        | 16. The language it lands in does not matter here; retiring shell stays 06's, on hold |
| Site promotion (Renovate) and signing releases   | 16, moved from 08                                                                     |
| Removing `harden-runner`, job by job             | 16, as each job's list is replaced                                                    |
| The 12 credentialed jobs on GitHub's runners     | 16, each with its own answer                                                          |
| The jobs that hold a site's keys, and their list | 15                                                                                    |
| Sealed lanes                                     | 16                                                                                    |
| OpenBao                                          | 15                                                                                    |
| Whether a site pulls a signed snapshot           | 15, at its close                                                                      |
| Roll back of the machines                        | 05's plan; 16 measures time to restore                                                |
| Which check holds each guarantee, and recovery   | [17](17-assurance.md)                                                                 |

## What each word means here

**Commit and push do not change.** The hook stays under ten seconds; that rule
stands, and nothing here moves work into it. "Commit stage" is the book's name
for the first checks **CI** runs after a push, while the author does something
else. The ten minutes is that wait, down from 42 minutes.

## The stopgap: piece 0, before anything else

**The problem.** Repository invariants sits on Go's 30-minute limit. The job
was 16 to 24 minutes until #772, then 32.3, 32.1 and 32.3: passed, passed,
killed. Whether a pull request's run finishes is now luck, and it applies to
every pull request.

**The cause.** #772's roll tests added 427 s to the lane. The removal guard runs
the whole suite twice, so they run twice more inside it, taking it from 872 s to
1,353 s. #772 passed at 1,772 s, 28 s under the limit, and its queue entry
reran nothing. #767 was then the first full run at that size, and it took
longer. A failed queue entry for #840 on 10-29 took 31.4 minutes and has not
been examined; it may be the same limit.

**The change.** The removal guard gets a job of its own, named once in
`REMOVAL_TESTS`, which the invariants lane skips. The `Test` gate waits on it,
so no required check changes. It takes the primary pool, which goes to the
longest job, and invariants moves to the builds pool. Its copies inherit the
lane's `-skip`, so the new job passes the same one, or they would run the
coverage guard. It is a workflow change, so it is handed over as a patch.

**Expected, not measured:** invariants at about 9 to 10 minutes, and the removal
guard at about 23 in its own job. The whole run gets little shorter, because
there is one more job for the same runners. This stops the timeouts and no more.

**Rejected:**

- **Skipping the roll tests inside the removal guard.** It was recommended and
  was wrong: `management/roll/roll.yml` reads every application's
  `application.json`, so the dependency is real and the guard must see it.
- **Raising the limit.** That is how the lane reached 32 minutes.
- **Requeuing and hoping.** It may pass, and the next pull request has the
  same odds.

## The target

| Stage        | What runs                                            | Target                                      |
| ------------ | ---------------------------------------------------- | ------------------------------------------- |
| Local hooks  | Format, fast guards                                  | Under ten seconds, as now                   |
| Commit stage | Compile, unit tests, static analysis, changed proofs | Ten minutes                                 |
| Merge queue  | The whole commit stage against the latest `main`     | The same, or nothing if the tree was tested |
| The bake     | Removal, sweeps on each commit to `main`             | About half an hour                          |
| Promotion    | The pin moves when the bake passes                   | Unattended                                  |
| Nightly      | Every mutant (Decision 20), what needs a schedule    | One issue kept open                         |
| Monitoring   | Runner health, drift, live state                     | Continuous, not CI                          |

Three questions, three schedules. _Is this change right?_ runs on every push.
_Can our checks be trusted?_ runs on `main` after a merge. _Is the running
estate healthy?_ is a monitor. A pull request cannot change the third,
and the second is checks on checks.

## Where we differ from standard

| Ours                                       | Standard                                   | Piece |
| ------------------------------------------ | ------------------------------------------ | ----- |
| No delivery numbers                        | DORA's four keys                           | 1     |
| Logic in 7,170 lines of workflow           | A job calls one command                    | 3     |
| One package of 265 guards                  | Small packages split by past timings       | 4     |
| Mutation shards dealt round robin by count | Split by past timings                      | 4     |
| Every lane runs for every change           | Path filters                               | 5     |
| Nothing requested, nothing skippable       | Labels or comments                         | 5     |
| Whole ledger on every push                 | Changed code on the PR, the full set after | 6     |
| Removal guard reruns the suite twice       | Declared dependencies checked statically   | 7     |
| Self-hosted runners on a public repository | GitHub: "almost never". Talos does it      | 8     |
| Pool proofs in the pull request            | Monitoring                                 | 9     |
| `harden-runner` on keyless jobs            | Nothing to steal                           | 10    |

## Pieces

0. **The removal lane.** Above.
1. **See it and own it.** Lead time, deployment frequency, change failure rate
   and time to restore, with definitions written first. GitHub's Actions
   Performance Metrics for jobs and queues, `gotestsum tool slowest` for tests,
   and a small scheduled check that keeps one issue open while a budget is
   exceeded. Time is state, so this reports and does not gate. The hooks are
   included: nothing measures the ten seconds today, it is a rule in a comment.
   CI times the same hooks. Every lane's limit is one declared budget, and a
   guard refuses a job with none or a limit above it.
2. **Noise and small fixes, each cheap and independent.**
   - Test fixtures write into the real job summary: `parsed.Invoke` hands a
     child the whole environment, and `retry_test.go` copies it. That is where
     the "failed attempts" come from, and the repeats.
   - Pin `ubuntu-24.04`. `ubuntu-latest` moves to Ubuntu 26, and the lock's
     Python and glibc assume 24.04.
   - One coverage line unless something changed. Raise `go/tests-helpers` from
     51.8 to 55.7, after measuring why it rose.
   - Raise the tier floors to the real counts, which had drifted to about double.
     The floors stay: the operator asked for those numbers, because the hard
     tiers are the ones that get forgotten.
   - Name the proof's steps for what they check, and agree the names first.
   - The pool proof's API step passes when `KUBERNETES_SERVICE_HOST` is empty.
   - The flake policy, Decision 5.
3. **Thin workflows.** Each job is mobilize, then one `task` command, and that
   command is what a person runs. The logic moves out of the YAML as it is, into
   a script or a verb, whichever is nearest. This epoch does not rewrite any of
   it and does not depend on retiring shell. Piece 0 follows it from the start.
4. **Split the guards** into packages by domain, then split by past timings.
5. **Asking for less and more.** Path filters, and a label to run a named lane.
   Nothing needs a label to merge. The operator, 2026-10-31: build the system we
   want, flexible enough for work to come, not what numbers happen to call for.
6. **The ledger:** changed guards and targets on the pull request, everything
   after the merge. See Decision 2.
7. **The removal check becomes static.** The whole run moves after the merge. As
   built, its cost is the suite times the applications, which does not survive
   an application menu.
8. **Compute.** Trial the heavy lanes on GitHub's runners. See Decision 1.
9. **Monitors.** Pool proofs and the Egress Proofs move out of the pull request
   until the pools retire, and every failure after a merge has a route to a
   person that cannot be missed.
10. **Every job in a catalogue:** its class (keyless, credentialed, holds a
    site's keys), its list, its schedule, its budget, its owner. The suppliers
    list already holds part of this: `egress:` for the list, and `work:` for a
    kind and how long a job takes, which `tests/go/api` compares with real runs.
    `harden-runner` leaves a job only when that job's list is replaced. The pool
    jobs can go first, because it does nothing there. Close the two wildcards on
    the builds pool, and put workflow execution protections on the list of who
    may start a workflow, if the plan allows them.
11. **A branch runner for the agent.** See Decision 6.
12. **The drill and the unattended policy.** Decision 15.
13. **Signed releases.** Moved from 08. Flux and the contractor verify before
    using one. Until then nothing proves that the digest on a site's line was
    built by the fabricator from `main`, or that the version beside it is the
    one the registry holds under that digest. Signing is a job of its own that
    sees only a digest, because the signer becomes the thing to protect. A new
    supplier (cosign), so its own pull request.
    Brought forward on 2026-12-24 (operator), because Renovate may change a
    workflow only once this holds: a workflow on any branch can write to the
    registry, and `main`'s build takes up what it finds there under the right
    tag (#286). In order: cosign approved; what signs, with its tests; the
    jobs that sign, one for what the fabricator publishes and one for the
    as-built record (#1237); then what refuses an unsigned one - the reuse,
    the delivery, the standing order, a pull request that moves a pin of
    ours, and the converge - with Renovate's permission last. The cluster
    does not check yet.
    Refused since then (2026-12-24): a platform release or an application's
    that is unsigned, or is signed under another version, is not brought to
    the gate; an application's is asked about again before the unattended
    merge, since a commit can be added to a delivery's branch; a pull request
    is not planned against such a release or as-built record; and a converge
    stops before it touches a site's keys. The converge no longer holds the
    right to write packages. Sigstore's list of authorities is kept in the
    repository, so none of this waits for Sigstore, and Renovate moves it. An
    older as-built record under its tag still passes: nothing says which is
    the newest.
14. **A site's pin moves itself.** Moved from 08. Self-hosted Renovate opens the
    one-line change in `management/versions.json`; it replaces the fabricator's
    delivery job and procurement's `deliver`, and the 4am standing order points
    at what Renovate opens. See Decision 7. Waits on piece 13 and on the roll
    being proved. It is the same Renovate that [18](18-renovate.md) sets up for
    dependency bumps, so it is set up once.
    Talos, Kubernetes and the cluster root's providers are proposed by
    Renovate since 2026-12-24, and the plan refuses one that alters a machine
    ahead of its release ([18](18-renovate.md)). One of them bumped on its own
    is how #1101 happened.

15. **The bake.** Decisions 9, 10 and 11: the post-merge stage, the required
    check, and Flux following the release.

16. **The test site.** Decision 17: a core upgrade is tried on a
    smallest-shape site, built and demolished for each move of the pin. It
    waits on pieces 14 and 15 and on 06's move to standard tools.

**Order:** 0, then 2, 1 and 3, because those stop the bleeding and make the rest
measurable. Then 4 to 7, which take the most time off, and 8 and 9. 13 and 14
own the headline number, and can run beside any of these once the roll is
proved.

Each piece names what it takes off the critical path, measured before and
after. One that takes nothing off says it is a cleanup.

## Decisions

### 1. Where keyless work runs

**Chose A,** agreed 2026-10-31, subject to the trial on invariants.

**A. Every keyless job on GitHub's runners, sealed.** Free, unlimited, 4 vCPU
and 16 GB, no queue. One reading on 2026-10-23 had invariants at 525 s there
against 1,248 s on the pools. Tools delivered by hash, then the check runs with
no network, which is an allow list of nothing. Pull-request code leaves the
estate's hardware. The pools, the untrusted worker, the sweeper's wipe and the
pool proofs can go, and 14 GiB comes back. Setup stays open, where the pools
hold a whole job to a list, and it runs only pinned actions and hash-checked
downloads.

**B. Light lanes on the pools, heavy on GitHub.** Keeps a list over setup. Two
worlds to run, and the pools stay.

**C. Everything on the pools, on a bigger machine.** About 28 GiB and 25-plus
cores against 14 GiB and 8 today, on an 18-thread host. It does not fit.

Some lanes need the network mid-run, such as Trivy for its database, so each
says what it fetches before the seal. Before retiring the untrusted worker, note
the roll uses it as a canary (05).

**First move, 2026-11-10:** the ledger's four parts and the removal check, which
together starved the untrusted worker. Read on 2026-11-04 from 02:15 to 03:10
UTC: it waited for a processor 50 to 85% of the time for 25 minutes, stalled
for memory, and a builds runner used 5.6 GiB against its 2 GiB request, so
the run on `main` failed on timeouts with nothing wrong (#855). Not sealed
yet: both keep their allow lists under `harden-runner`, which on GitHub's
runners does hold them, where on the pools only the cluster's policy did.
That agent failed to start on 2 of 136 jobs on GitHub's runners from
10-27 to 11-10 (#791), so the seal comes next, and takes it off these jobs. The
primary builds pool held only the removal check and goes with it.

### 2. The full ledger does not hold a merge

**Chose:** after the merge, with changed proofs on the pull request. The queue
runs the whole commit stage with no path filters. Agreed 2026-10-31.
**Because:** standard and fastest. A bad guard can reach `main`, and is found in
about half an hour, and the gate in Decision 10 then closes.

**Amended 2026-12-11 by Decision 20:** every mutant runs at night, not after
each merge, and the queue runs the pull request's selection.

### 3. Whether results are reused (open)

Go's cache is standard and is off: it gave a false pass, so `-count=1` stays
until the cause is known. Path filters come first; Bazel only if they fall
short, because it is the heaviest migration on the list. Recording what each
guard reads through `tests/parsed`, the design of 10-25, is ours to own, so it
is the last resort rather than the first.

### 4. Thin by hand, or generated (open)

Talos generates its workflow from config with `kres`, its own tool, and nobody
edits the result.

**A. Thin and hand-kept.** Once a job is one command, little repeats.

**B. Generated from the catalogue in piece 10.** One declaration, and egress and
workflows cannot drift. Another thing we own, and the output is still reviewed.

**Recommend A,** and look again if the catalogue and the workflows keep
drifting.

### 5. What happens to a test that fails by chance (open)

The estate's rule is no retries, and `/retest` and Ansible's `unstable` exist
because flakes are real. Neither is a policy on its own.

**A. Rerun the lane by hand.** Standard and easy, and it hides flakes.

**B. A flake is a defect.** It gets an issue, and the test moves to nightly
until it is fixed. A runner that died is a different thing, and rerunning that
is fine.

**Recommend B.** It keeps the estate's rule and stops one test holding a merge.

### 6. How the agent gets a test run (open)

The main author's box has 3 GB of memory, so it cannot run the heavy suite and
uses CI as its test runner. Every push costs a full run. Nobody else's pipeline
has this problem, and it may cut more load than any lane split.

**A. A label or commit keyword** that narrows a push to named lanes.

**B. A dispatched run of one command on a branch.** Clean, and needs a
permission the App does not hold.

**C. A bigger box.** The simplest, and the heavy suite then runs off CI.

**Recommend A,** which piece 5 already builds.

### 7. Who moves a site's pin

Two records disagree, and this decides the headline number.

**A. It moves itself.** The ruling of 2026-10-06: the bump auto-merges as long
as there is an auto-revert, and once one fires it switches to manual until
resolved. Merging stays the operator's only input.

**B. A person ticks a dashboard.** The design carried in 08: the promotion pull
request is opened on request, and nothing is opened after a merge. Safer to
read, and every release waits for a person.

**Chose A,** with a per-site hold. The roll is what makes this safe, so a bump
is not stopped for changing machine versions. What stops it is the one
unattended policy in Decision 15.

### 8. What reverts by itself

**Chose:** a converge that provably touched nothing reverts by itself, which is
the exit-code path that already exists. A release that converged and then
alerted rolls back under the unattended policy in Decision 15. A converge that
failed partway opens an issue and never a revert, because nothing is known about
what it wrote.

### 9. Nothing is run twice for the same tree

**Chose:** no merge of `main` into a branch. A `pull_request` run already checks
out `refs/pull/N/merge`, so it tests the branch merged with `main` as it stood.
`already-tested` compares the queue's tree with the branch's own tree, which is
why it rarely hits. The fix: each run records the tree it tested, and the queue
compares against that. The queue reruns only if `main` moved after that run,
which is the one case worth rerunning, and it costs no push and no approval.

### 10. `main` bakes, and a failure closes it

The operator, 2026-10-31: code sits in `main` while checks run against it,
nothing is elevated until they finish, and a failure is a failing check in
GitHub that stops merges.

**After a merge, not nightly.** The ledger, the removal check and the sweeps run
on each commit to `main`, as Kubernetes' postsubmits do, so the answer comes in
about half an hour and not a day. Nightly keeps what truly needs a schedule.

**Promotion waits for that answer.** Renovate holds the pin until the commit's
checks pass. `minimumReleaseAge` is its built-in form, reported as
`renovate/stability-days`, but it counts time and not results.

**The gate is the one required check, `tests passed`,** so no second check was
added. `Should this continue?` reads main's newest finished run, and a lane
failing there is owed by every pull request and the queue. Not being able to read
it fails the gate.

**The trap is a deadlock:** the fix has to merge too. So the lane runs on the
pull request's own tree. One that clears it passes; any other fails. Nothing has
to be told a pull request is a fix.

**As built, 2026-11-01:** `pr-validation.yml` also runs on a push to `main`,
with only the removal check and the whole ledger. A pull request runs the proofs
its change could alter: the file a proof breaks, the proof, its guard or its
rule. They run in the ledger's same four jobs, because a change to the ledger
itself reaches all of it, and one job does not fit that in its limit (#854). A
change to a helper a guard calls is not seen, and is answered on main.
`already-tested` does not skip while main is failing, or the queue could land
past it. There were no sweeps to move: nothing in the pull request's lanes is
one. The route to a person is piece 9; until then a failure is a red check on
the commit.

**Amended 2026-12-11 by Decision 20:** the mutation tests left `main`'s run and
the four parts. A pull request and the queue kill what the change touched and a
sample of the rest in one job; the night kills every mutant and keeps one issue
open while one survives, holding no merge. `main` still runs the removal check
after a merge.

**A failing monitor cannot be cleared by a tree.** **Chose:** it holds the pin
and alerts, and merges go on. Agreed 2026-10-31: an unrelated pull request must
be able to land, and so must a fix.

**This needs manifests to ride the release.** See Decision 11.

### 11. Flux follows the release, not `main`

**Chose A,** agreed 2026-10-31.

Today Flux applies `clusters/**` within about a minute of a merge, so `main` is
not staging for anything in that path: it is live before anything bakes.

**A. Flux reads the signed release a site pins.** `main` then really is staging.
One pin moves everything, so a revert undoes manifests too, the trap of a
manifest arriving before its release is gone, and the gap in signing closes.
Sites already read applications this way. Costs: a manifest change waits for the
bake, and a hotfix needs a fast path, which is a pin moved forward early.

**B. Leave it.** Baking covers modules only.

### 12. Machines roll at any hour

**Agreed 2026-10-31,** once the two things below are answered.

No reason for the 02:00 to 06:00 window is recorded, and the operator asks why
it exists, since cordon and drain keep the site at capacity. Drain does not save
a single-replica workload: a game server drained at 2pm drops its players. So a
workload declares that, and the roll waits for it to be free rather than for an
hour. And a roll holds the converge's lock for up to 180 minutes, and GitHub
keeps one waiting run, so a daytime roll can cancel a waiting converge. 05
records that queue as not built. It has to be.

The queue was built on 2027-01-02 (05, "The switch"). A workload that says when
it is free was not: the operator chose no window on 2026-12-30.

### 13. A hotfix

Measured on 2026-10-31: the fabricator takes 1.5 minutes at the median and 4.9
at worst, a converge 4.1 and 13.4, and a pin's pull request 40 to 54 today.

**Back first.** When the last release is the problem, moving the pin back to the
previous digest needs no code: it is signed and has already baked. Fix forward
afterwards.

**Forward.** The required checks are not shortened, because a hurried fix is
when they matter most. Three things change:

- A pin's pull request runs only what a pin can change: the plan. The code in it
  passed in `main`. This is the one place a path decides lanes, and it is safe
  because nothing but a line in `management/versions.json` differs.
- There is no hotfix mark. A label is something the agent's App could set, and
  it would skip the bake on a change the operator believes is ordinary. The
  machine decides instead: while a site alert is open, a commit merged after the
  alert fired may pin without waiting for the bake. The bake still runs behind
  it. A bad actor would need a real alert, the operator's approval and every
  required check, and the pin must clear the alert or it is rolled back.
- A held pin must still let this through. A failing monitor holds ordinary
  promotion only; otherwise the hold would stop the fix reaching the site.
- Renovate is asked at once rather than on its next run.

**Expected, not measured:** about 13 minutes from push to `main` when `main` has
not moved, and about 25 to running on a site.

**A broken check cannot trap a fix.** A pull request runs its own workflow, so a
fix to a check is judged by the fixed check. Workflow changes are still applied
by the operator. If GitHub is down, a converge runs from the workstation, as it
can today.

### 14. What the operator does (punted 2026-10-31)

Neither recommendation below is agreed. Both wait.

The aim, the operator, 2026-10-31: the agent opens a pull request, the operator
approves it and sets it to merge, and everything else is a machine. Today there
are two more acts: elevating out of draft, and resolving the sensitive-path and
key conversations.

**Elevating.** Draft exists because the agent cannot be trusted to say it is
done. A machine can say so instead: every required check green marks the pull
request ready. **Recommend this.**

**The sensitive-path conversation** was built for two people, and there is one.
It opens on most pull requests, so it is a click nobody reads. The list can go
in the approval page and the required check can pass by itself. **Recommend
this.**

**The key conversation** stays. It opens only when a job is handed something it
did not hold, which is rare and is the thing to look at.

### 15. Time to restore is a number in code

The operator, 2026-10-31: a set time, kept to in code, for a roll-back and a
roll-forward.

**The clock** starts when the alert fires and stops when it clears.

**The number is declared once,** with a budget for each stage. The stage budgets
must add up to it, each job's `timeout-minutes` is its stage's budget, and a
guard refuses any that disagree. That is the declaration.

**The number is 10 minutes,** agreed 2026-10-31 as the target for a
change-caused incident. From measured parts a roll-back takes about 9 at the
median and 18 at worst, so the budget is: decide 0.5, pin 2, queue 1, Flux 1,
converge 5, with 0.5 spare. Three things have to be true first:

- A pin that goes back needs its checks in 2 minutes, and all required checks
  must still report. Only the plan does real work.
- Flux following the release, so manifests go back in about a minute.
- A converge inside 5 minutes. It is 4.1 at the median and 13.4 at worst, and
  why the slow ones are slow has not been looked at. Until that is fixed, the
  drill will breach the budget, and that is what it is for.

**A person cannot be budgeted, so the roll-back is automatic.** An alert within
a set time after a pin moves the pin back to the previous baked release, with
nobody involved. One automatic roll-back latches: nothing rolls back or forward
by itself again until a person clears it. That is what makes the number true:
the site is restored inside it, and the fix forward then has no clock on it.

**The target is bounded.** Only the previous baked release, so a roll-back
cannot be pointed at an old release with a known flaw.

**A roll-forward's bound is the pipeline's:** about 35 minutes from push to site
at worst, 25 at the median. Writing the fix cannot be budgeted. It applies alone
when going back is impossible.

**One rule decides anything unattended: is a person needed?** A roll-back goes
ahead unless it could be dangerous without one. The same rule covers a pin's
auto-merge (Decision 7) and a revert (Decision 8), so there is one policy,
judged by Conftest on OpenTofu's plan.

It starts from nothing: the plan's actions must all be on a declared list of
changes safe to make alone, and anything else stops for a person, including what
nobody thought of. Agreed in principle 2026-10-31; the list is to be written.
Off the list from the start:

- destroying or replacing a machine, or a volume, or anything holding data;
- the cluster's secrets, or its certificate authorities;
- etcd's membership;
- a database's major version, or a change it cannot undo;
- crossing a Talos minor version;
- a site already unhealthy in a way the change depends on: etcd not voting, or
  the database short of instances.

A latch set by an earlier automatic action also stops it.

**What it cannot cover:**

- Causes that are not a change: hardware, a vendor. Rolling back does nothing.
- Machine versions. A roll can run 180 minutes, and Talos goes back within a
  patch only. They need a number of their own.
- Data changes, which do not go back.

**Proved, not assumed: the drill.** On a schedule, weekly to start. The
fabricator publishes a test release: signed, and carrying nothing but a marker.
It is pinned, a test alert fires, the machinery rolls it back, and the clock is
read. Over budget is a failure. It uses site0, because there is no staging site,
and it moves a real pin twice. It stands aside if a real pin, an open alert or a
roll is under way, and it is left out of the delivery numbers. Every real
incident is timed too, and a breach opens an issue.

### 16. Pull-request code never has a network (agreed 2026-11-11)

**The goal this serves.** The operator opens nothing and runs nothing: approve,
merge, done. Security posture only improves. `harden-runner` leaves, as
criterion 11 asks, and nothing loses its protection to get there. The pools and
the untrusted worker retire (Decision 1).

**The rule.** Code from a pull request never runs with a network. Only `main`'s
reviewed code does, and it holds nothing that outlives the job. A guard holds
it: a job that can reach the network runs nothing from the pull request.

**Interim, 2026-11-12: the agent is cut from every job, and the gap is
accepted.** The operator cut `harden-runner` from all 56 jobs at once rather
than job by job. On GitHub's runners it failed to start on about 1.5% of jobs
(#791), and left some runs that GitHub never heard finish, which could be
neither cancelled nor rerun. On the estate's runners it had never held
anything (#411). Until the pieces below land, nothing on GitHub's runners holds
a job to the hosts its entry declares, and a job keeps root. The entries,
`security guard-egress` and the egress rule stay, so each job still declares
what it reaches. Each piece below closes part of the gap (#795).

**What `harden-runner` did, and what does it instead.**

| It did                        | Instead                                                                                                                 |
| ----------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| Held a job to a list of hosts | A check has no network: `docker run --network none`, held by the kernel. What comes in is the lockfiles, hash for hash. |
| Removed sudo and Docker       | The check runs in a container as a user with no privileges                                                              |
| Recorded each connection      | A check makes none. A trusted job is held by what its token may do, not by where it may go                              |

**The shape of a check.** Two steps, on GitHub's runner:

1. **Fetch.** The tools take what the pull request's lockfiles name, checked
   against their hashes, and run none of its code: `go mod download`,
   `tofu providers mirror`, `pnpm install --ignore-scripts`, Trivy's
   `--download-db-only`. It holds no secret, and the only data in reach is the
   pull request, which is public.
2. **Run** the check in `homelab-checks` with no network. The fetched files are
   mounted in; nothing else is.

The image carries every tool a check uses, in one Dockerfile, from
`scripts/deliveries.lock` by hash (#867). The fabricator builds it on `main`;
a pull request that changes it builds its own, with `main`'s as the cache. What
the image carries is fetched once, at build, and not by every run.

**Which image, 2026-12-25 (#1159, #884, #877).** Found, and named nowhere. A
line in a file named it by digest until now, and nothing moved that line: it
fell 23 tools behind, and each job downloaded those again. The operator: _"A 2nd
PR every time is a non starter."_ So a job works out the fingerprint of its own
checkout, as the fabricator does when it builds, and asks the registry for the
image under it, as `main` signed it for those inputs
(`scripts/tasks/gate/checks-image.sh`). Until `main` has built one, which is so
for the pull request that moves a tool and for the minutes after it merges, the
checks run in the newest image `main` signed, with the tools that moved
installed over it. So a pull request does not build its own, and one that moves
a tool is one pull request.

- **`main`'s scripts find it, not the pull request's,** in the checks and in
  the gates alike. A pull request says what its image is made from, never which
  one it is.
- **`latest` is given by the job that signs,** once the signature is checked.
  Given at the push, it named an unsigned image until the run's last build
  ended, and every check would have stopped for that long.
- **Not being able to tell is a failure.** The registry down is no image.
- **The sharded lanes are handed the image** by the job that counts their
  shards. Checking a signature takes a program of 150 MB, and those lanes are
  most of a run's jobs.
- **The online scan compares zizmor with zizmor.** It took one image for one
  zizmor, which stopped being so when a check began to install the tools its
  change moves.

**The shape of a trusted job.** It runs only `main`'s code, holds the smallest
permission that does its job, and holds it only for the job:

- **It writes to GitHub.** The check that makes a comment, a plan or a scan
  result writes it as a file, with no token. A job defined on `main` reads the
  file as data and posts it (`workflow_run`). The plan's comment and the
  sensitive-paths comment split this way.
- **It decides what runs.** The gates that read GitHub's API run `main`'s
  script, not the pull request's, with a read-only token.
- **It holds a key.** Procurement's deliveries and the key patrol trade the
  job's GitHub identity for a token that lasts an hour, through Octo STS and a
  trust policy in the repository. No App key is stored (epoch 15).

A host list adds little here: GitHub's API is both where these jobs must go
and the way a compromised step would leak a token. What holds them is commits
pinned by hash, the least permission, and tokens that die with the job.

**Every job, by what it holds** (57 in 16 workflows, 2026-11-11):

| Jobs | What they hold                                              | Where they go                                                                                         |
| ---- | ----------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| 21   | Nothing: the checks, the plan, the tally, the patrol        | Checks: fetch, then no network                                                                        |
| 9    | A read token: the gates                                     | Trusted: `main`'s script                                                                              |
| 7    | A write token: comments, code scanning, packages, the sweep | Ours split into a check and a poster. GitHub's own (CodeQL, Scorecard) stay as GitHub ships them      |
| 1    | Nothing, in GitHub's action: dependency review              | As GitHub ships it                                                                                    |
| 7    | A stored App key: procurement's deliveries, the key patrol  | Keep `harden-runner` until Octo STS replaces the key, then trusted                                    |
| 1    | The clerk's App key and a model's key                       | Shelved 2026-11-11: its findings did not earn their keys                                              |
| 5    | Nothing: the proofs of the pools and of `harden-runner`     | Retire with what they prove. One proof replaces them: a check that reaches for the network is refused |
| 6    | A site's keys: converges, the roll, integration             | The estate's runners, which `harden-runner` never held (#411). Epoch 15                               |

**Secrets found in a change** are GitHub's to verify. Its secret scanning and
push protection are on, in code. Push protection refuses a key before it reaches
the repository, which a scan afterwards cannot. TruffleHog stays as a second
layer, unverified and with no network.

**Posture, part by part.**

| Part                     | Before                                                                | After                                            |
| ------------------------ | --------------------------------------------------------------------- | ------------------------------------------------ |
| A pull request's code    | On the estate's hardware, with a list of hosts                        | On GitHub's, with no network and nothing to hold |
| What a check can run     | Whatever the runner image has                                         | One Dockerfile of ours, by hash                  |
| What comes in            | Whatever an allowed host served                                       | What the lockfiles name, hash for hash           |
| A key                    | Stored, held by an agent that failed to start on 2 in 136 jobs (#791) | Not stored: an hour's token, by trust policy     |
| A leaked key in a change | Found after it landed                                                 | Refused at the push                              |
| The untrusted worker     | 8 GiB of the site, and the sweeper's wipe that keeps it clean         | Gone                                             |

**Rejected.**

- **`unshare --net` on the runner** (2026-11-11): root for one command, a sudo
  rule, three new names, and the check still ran on GitHub's image.
- **An allow-listing proxy** (Smokescreen, 2026-11-11, #868 closed): once
  pull-request code has no network, it guards a fetch that holds nothing and
  trusted jobs whose only exit is the host they must reach.
- **The pools on a bigger machine.** Decision 1, C: it does not fit the host.

**Pieces, in order.**

1. The mechanism, on the ledger and the removal check: fetch, then
   `homelab-checks` with no network. The guard on the rule, and the proof that
   a check reaching for the network is refused.
2. Every other check moves. The comment jobs split; the gates run `main`'s
   script.
3. The pools, the untrusted worker, the sweeper's wipe and the pool proofs
   retire. The roll's canary on the worker (05) is answered first.

   **Amended 2026-12-12: retired only when everything is sealed, and their
   code is kept.** The pools held each pull-request job to a list of hosts
   (epoch 08). An offline check is held to none, which is stricter, but
   three things would run with an open network on GitHub's runners if they
   moved as they are: lint / format's fetch, where pre-commit installs the
   hooks a pull request's `.pre-commit-config.yaml` names and installing a
   hook runs its code; the gates, which run the pull request's own
   `task gate:*`; and tally and the tripwire, until each is shown to run
   no pull-request code. So a job moves only once its seal is real, the
   rest stay on the pools, and the worker is turned off last, after every
   job has moved. Turned off, not deleted: the pools, their policies and
   the zone stay as code a site can turn on again. This piece closes no
   key: no pull-request job holds one, on the pools or on GitHub's
   runners. The stored App keys are piece 5 and the estate's runners
   #411. Measured for it: over 33 runs to 2026-12-12 a pool's job ran for
   a median of 9 to 34 s and waited 24 to 145 s for a runner.

   **Amended 2026-12-22 (operator, #1104): the pools are deleted, and the
   zone is kept empty.** Every job has moved, and the pools run only their
   own proofs. They are in the core every site runs, with no switch per
   site, so turning them off and keeping them meant building one, for code
   nobody runs; git keeps it either way. The sweeper's wipe and the clean
   snapshot exist only for the pools, and go with them. The zone, its
   network and its machine's definition stay as code, for an untrusted
   workload that wants one (03). In order:

   1. The machine roll takes the first worker as its canary, and no longer
      needs the untrusted one (05).
   2. The checks image's version, read until now from the builds pool's
      file, gets a small file of its own beside the offline action
      (`.github/workflows/offline/image.yml`). Since 2026-12-25 it is found
      by its fingerprint, and no file names it (#1159).
   3. The pools, their proofs and the sweeper's wipe go. In two pull
      requests, because a change that takes checks away may add nothing
      beside them (the weakening rule, #1067): the first writes what has to
      be written and takes no check away, the second only deletes.
   4. site0's line moves to the release without them and its zone goes, in
      one pull request, since a machine that stands is changed only with its
      release (#1103). Before it, the rule that judges a zone's machine
      (`plan_zone_dedication`) is given a site with a zone to judge: it
      refuses a plan holding none, as one that was not read. With no site
      declaring one, the checks plan the first site a second time with an
      example zone added, and judge that plan too. The contractor's own
      plan from nothing (`steps.PlanUnbuiltAt`) is given one the same way.
   5. What Ansible made on the hypervisor is cleared by hand (03).

   _The wipe is not kept for a later untrusted worker (operator,
   2026-12-22)._ It cleans a machine between throwaway jobs. A zone's
   workload is a service that runs all the time, so the machine is never
   idle to be wiped, and a wipe would take its data; that machine is
   rebuilt by the converge instead. The wipe also had a fault of its own:
   the sweeper and the converge both change the machine and share no lock,
   and on 2026-12-22 a converge met a wipe and stopped half applied
   (#1192). If throwaway jobs ever run on the estate's hardware again, each
   gets a new machine, or one program owns the machine and is the only one
   to change it.

   **Vet and validate move, 2026-12-13.** Both run offline on GitHub's
   runners, and the builds pool no longer reaches
   `raw.githubusercontent.com`, which only validate's schema lookups used.

   - _Vet_ needed nothing new: the fetch takes every module's dependencies,
     as each `go.sum` names them, rather than the test module's alone.
   - _Validate checks each kind against a schema it was given, and refuses
     a kind with none._ It read schemas from the network as it went and
     passed any kind it found none for (`-ignore-missing-schemas`). A
     Kubernetes kind now has the schema published for the Kubernetes a
     site runs, ordered by hash in `scripts/deliveries.lock` (a `schema:`
     delivery) and fetched by the offline action when a check takes
     kubeconform. A custom resource has the schema of the definition the
     estate installs, at the version it installs it: `task render-crds`
     renders each HelmRelease's chart at its pinned version with its
     values, takes the definitions this repository applies itself as they
     are, and Cilium's from its publisher at `CILIUM_VERSION`, keeps those
     of the kinds a manifest uses, and commits their schemas. The catalog
     read before was a third party's collection, kept to no version the
     estate runs, and is dropped.
   - _Committed, not baked into the image or fetched by the check._ A check
     runs in main's image (#877), so anything a pull request changes cannot
     come from it, and rendering a chart needs helm and its values. The
     estate already renders charts on the workstation and commits the
     result (`render-cni`); the definitions take that
     path, and a chart bump's diff shows how the definitions it uses moved.
     Each schema names its source, and
     `TestEveryCustomResourceSchemaIsOfTheDefinitionTheEstateInstalls`
     refuses one whose chart, file or pin has moved since.
   - _A schema holds what kubeconform reads, and nothing else._ The first
     render committed each definition's prose, and the repository's own
     scans judged it as ours: codespell flagged a selector operator, and
     the reference guard took a Flux field's doc for a test name.
     `render-crds` drops the prose (2.4 MB to 1.1 MB). What is left is names
     spelt as their publishers spell them, so codespell skips the folder,
     and `TestAnExcludedPathHoldsNothingTheToolWasMeantToRead` excuses a
     file there only when it carries the source stamp. The schemas are
     marked `linguist-generated`, so a pull request folds them away; the
     vendored manifests and the lock stay unfolded, because their diff is
     what a reviewer reads.
   - _One way to render a chart._ The three render tasks share
     `scripts/tasks/render/chart.sh`, and helm is a locked delivery: it was
     installed apart from the lock, and a machine that had any helm kept
     it. Validate and `render-crds` share `scripts/tasks/validate/manifests.sh`
     for what Flux applies, so the two cannot disagree about it.
   - _The pull request's plan stays on the builds pool, as recorded debt
     (#1055)._ It runs `plan-as-built`, which lives in the contractor and
     fetches the release and credentials as it plans. It moves when
     `plan-as-built` is a task script on standard tools, out of the
     contractor; criterion 19.

     _How it seals, 2026-12-22 (operator): it fetches nothing, and stays
     in the contractor._ The offline action's fetch half does three things
     before the seal, with none of the change's code run and no token:
     - merges the change onto its base with git;
     - pulls the release with `oras pull`, by the digest the merged
       `management/versions.json` names;
     - pulls the site's newest record the same way.

     `plan-as-built` then reads the pulled release tree, writes no
     registry credential, and plans with the offline provider mirror.

     _The record is a public package, 2026-12-22 (operator)._ Main's
     converge publishes it as `<repository>-as-built`, tagged by the
     site's key (`scripts/tasks/record/publish.sh`, a step of
     `task converge`), beside the platform's releases.
     - Why a package: an Actions artifact cannot be downloaded without a
       token, and the fetch half holds none. An offline job runs no
       step of its own (`policy/conftest/rules/offline_jobs`), so every
       fetch is the offline action's.
     - What a token in the fetch would have done: let the fetch half get
       around that rule rather than meet it. It reaches only public
       things, named by a pin or main's newest, as Trivy's database is.
     - What enforces "only main's record": it moved from a jq filter over
       artifacts to permissions. Only main's jobs hold `packages: write`,
       and `pull_request_keys` refuses one to any job a pull request runs.
     - Where it is pushed from: inside `task converge`, in the converge's
       job, which moves from `packages: read` to `packages: write`. That
       adds nothing to a job already holding the site's vault, and a
       release is pinned by digest, so a tag pushed over one moves no site.
       A job of its own would hold less, and its new hosts would be a
       weakening beside the script it runs. A converge run from a
       workstation publishes nothing.
     - Not from the nightly, though it takes a record too. A workflow that
       takes inputs may not write packages, since whoever dispatches it
       would choose what is published (`dispatch_inputs`). Only a converge
       or a build changes the state, so the nightly's record is the last
       converge's. A site built from a workstation has no record until its
       first converge, and its plan says so.
     - Whether it can be read with no token was checked before the plan
       relied on it. A new package was expected to start private and to be
       made public once, by hand; this one was public seconds after the
       first converge pushed it, 2026-12-22. A second estate checks its own.
     - It lands first. The plan reads the package only after a converge
       has published one, so a pull request's plan never looks for a
       record that is not there.
     - The contractor's half lands second, on its own: `plan-as-built`
       takes `-release`, and `task plan:as-built` pulls that release with
       oras and no token, still on the builds pool. It changes the
       contractor, so its merge starts the converge that publishes the
       first record; the publishing's own merge touched nothing a converge
       starts on. The move offline lands third.

     **The plan is sealed, 2026-12-22.** The offline action takes `onto`,
     `record` and `release`: it brings the change onto its base, then pulls
     the site's record and the release its line names, and hands the check
     both as directories. The plan job holds `contents: read` and nothing
     else, runs on GitHub's runner, and `task plan:as-built` fetches only
     when a person runs it.
     - The merge comes before the image is found and the locks are read, so
       both are the merged tree's. It always makes a merge commit. A change
       that already held main used to merge by moving main's pointer, and
       the engineer, which reads the commit before as main, then judged the
       change's last commit alone.
     - The two uploads of the record as an Actions artifact are gone, since
       nothing else read them. The nightly still takes a record, to prove
       one can be taken, and saves nothing.
     - The builds pool keeps only its own proof, and seven hosts left its
       list. Tally is declared there and runs on the packages pool (#1051),
       so the list still holds tally's hosts. The pools stay until tally
       moves (#1069).
     - Rehearsed with the action's own steps and no network, against the
       published record: a change adding two control-plane nodes and editing
       the CNI's manifest planned the same as main's job plans it, in 28 s
       after 30 s of fetching.

     We changed course several times on the way, and why is the lesson:
     - _2026-12-13:_ no change to the contractor. The plan was to leave it
       for a task script on standard tools, so changing it first was
       wasted work. Criterion 19 was written to match.
     - _2026-12-21, proposed:_ a `-release` flag on `plan-as-built`,
       about twenty lines, against that decision.
     - _2026-12-22, decided then withdrawn:_ the 12-13 direction worked
       out in full. A script would run tofu itself, and the custom parts
       would move to `scripts/details`, guarded by a test that held the
       script's steps to the converge's. Taken because less custom code
       is the aim.
     - _2026-12-22, decided:_ back to the flag. Epoch 06 already holds
       this work. Its criterion 8 replaces the steps list and per-step
       plans with Terragrunt, criterion 13 the hardware budget with an
       OpenTofu precondition, and criterion 15 names planning against the
       record as a piece of the contractor that stays. So the script
       would have rebuilt in shell what 06 deletes, and criterion 19 had
       contradicted 06 since it was written. The seal takes the smallest
       change that seals, and `plan-as-built` shrinks as 06 lands.

     - _2026-12-22, the fetch:_ F1, inline steps in the plan job, was
       agreed and then could not be built: `offline_jobs` refuses any step
       of an offline job's own. Putting the fetch in the offline action
       would have handed it a token for the record. That would have kept
       the rule's wording and broken its reason, so the record moved
       instead (above).

     The proposals were written without reading 06, and a past decision
     there is read before a design, not after it. Criterion 19 is reworded
     to agree with 06.

   **Unit moves, 2026-12-13.** test / unit runs offline on GitHub's
   runners, in main's image, which already held every program it runs:
   tofu for the contractor's address plan and the roots' own tests, and
   kwokctl, etcd, kube-apiserver, kube-scheduler and kubectl for the
   engineer's real scheduler. `ENGINEER_NEEDS_SCHEDULER` and `SHARD` are
   handed in by name. The builds pool keeps the plan alone, and unit's
   shards are no longer held to that pool's one runner; they now share
   GitHub's twenty jobs at once with the mutation lane, which #1061 is to
   answer, measured on the first run after this.

   **Shell, spelling and containers move, 2026-12-13.** lint / shell, lint /
   spelling and scan / containers run offline on GitHub's runners. ShellCheck,
   codespell and hadolint read the checkout and nothing else, and main's
   image holds each at the version the lock orders. In #1062's run they
   waited 5, 177 and 20 s for a pool runner and ran 8 to 11 s; offline they
   pay the image pull and the module fetch (45 to 80 s in #1062), wait for
   nothing, and are on no critical path. The fetch of every module, which
   none of them reads, is accepted rather than the action changed.

   - _scan / workflows stays on the packages pool._ zizmor is handed a token
     and runs its online audits: whether a pinned commit is the action's
     own, whether the action is known vulnerable, and whether a ref is
     ambiguous or stale. With no network they stop, which lowers posture.
     It moves when its online audits have a home of their own: main's
     zizmor reading the pull request's workflows as data, with a read
     token, is the candidate.
   - _What holds "offline" is the rule, not a run (#1064)._
     `offline_jobs` holds an offline job to the action and to no step of
     its own, with proofs. Nothing holds the action's own `--network none`
     but review behind the workflows permission, no run shows a reach
     refused (piece 1's proof was never built), and an offline job's hosts
     are a declaration nothing measures.
   - _#1062, 2026-12-13: 821 s_ (run 49131812225), with unit in two
     offline shards: 206 and 157 s, done at 5.3 minutes, where on the
     builds pool its one shard ended at 6.3. The engineer's tests are 92 s
     of the first shard, as modules are dealt by count. The path was the
     mutation lane, 539 s, then 154 s of the gate waiting for a source
     runner, 19% of the run.

   **Misconfiguration moves, 2026-12-13.** scan / misconfiguration runs
   Checkov offline on GitHub's runners, the same shape as the three above:
   its task already passes `--skip-download`, so it reads the checkout and
   nothing else, and main's image holds it at the version the lock orders.

   **Vulnerabilities moves, 2026-12-13.** scan / vulnerabilities runs Trivy
   offline. The fetch takes its vulnerability database and its checks
   bundle, the newest published, as the online scan read them, and logs
   the database's date; nothing pins them by hash (agreed: newest,
   recorded). Without the bundle a scan with no network falls back to the
   checks built into the binary, older than an online scan reads, so the
   fetch takes it too, by scanning an empty directory. The terraform
   modules Trivy fails to load fail online as well (404). The packages pool
   no longer reaches `ghcr.io`, `mirror.gcr.io` or
   `pkg-containers.githubusercontent.com`. Its first run failed: the image
   the pools pinned was built on 2026-12-09, before Trivy and task were in
   its Dockerfile, and on the pool Trivy had arrived through mobilize. The
   pin moves to the image `main` built at 06723964, which carries both.
   Nothing holds the pin to the image the tree builds (#884), and the
   rehearsal ran Trivy from the workstation, not from the image.

   **The gates move, 2026-12-13.** The three gates of `pr-validation.yml`
   (what main is failing, whether the queue is asked again, whether every
   lane passed) run on GitHub's runners, each through
   `$/.github/workflows/main-gate`: it fetches main and runs main's
   taskfile and gate scripts over the pull request's checkout, with the
   job's read-only token. HEAD, and the trees the gates compare, stay the
   pull request's. Two layers hold them. Main checks the pull request, with
   privilege: main-gate. The pull request checks itself, with none: its
   offline tests of the gate scripts, and `policy/conftest/rules/main_gate`,
   which refuses a gate run any other way, main-gate handed anything but
   one gate, and a step of a gate job's own beside it. A pull request that
   breaks a gate fails its own checks and is never judged by the gate it
   breaks. The queue's test now tells the queue's tree from the pull
   request's, and two mutants hold it to an expired artifact and to the
   wrong tree. Names: main-gate is the layer where main checks;
   `offline` stays the layer where the pull request checks itself. The
   first run of it went red on one TLS handshake to the Go proxy that timed
   out in test / shards' fetch, so each download of the fetch now goes
   through `scripts/retry.sh`, three attempts, and what it takes is still
   held to the lockfiles' hashes. Its first form was a loop of its own, and
   then an exemption from the guard that allows one retry helper; both
   were wrong, and the helper's list of fetches gained the two it lacked.
   Trivy's checks bundle comes only by a scan, a verdict, so it is not
   retried.

   **Next: each job left on the pools, one at a time, each its own design.**
   What stays is lint / format (pre-commit installs the hooks a pull
   request names, and installing one runs its code), test / frontend,
   scan / workflows (above), tally and the tripwire, and the plan
   (#1055, criterion 19). The tripwire is a gate as well as a poster: its
   attestation reads who acknowledged the sensitive part of the diff. It
   fired on 22 of the last 40 merges and is ignored, so it moves only once
   it is remade (#1067, agreed 2026-12-13): it stops a merge only when a
   sensitive path loses something, with no lesser notice, and its list is
   audited for drift first. The pools are turned off only once all of them
   have moved.

   **Deferred, 2026-12-13.** The tail is set aside, and the work goes back
   to the order in `README.md`, which put 16's remaining pieces fifth. What
   each move left buys is a small step in posture, and each costs the
   operator a patch; the pools' memory comes back only once all of them
   have moved, and three wait on #877 or #1055. Eleven lanes are sealed.
   Left on the pools: lint / format and test / frontend (#877), scan /
   workflows, tally (#1069: its comment may not be worth a privileged
   poster, and decision 19 may be its better home), the tripwire (#1067)
   and the plan (#1055).

   **Undeferred for the required checks, 2026-12-18 (#1104).** Every check
   a merge is held to waited on a job on the pools, so a merge waited on the
   DMZ machine: a converge that broke it (#1101) and every rebuild held the
   repository, the fix for whatever broke it included. So each job a
   required check waits on moves, cheapest first: the tripwire (#1067),
   scan / workflows, lint / format and test / frontend (#877), then the
   plan (#1055). Tally (#1069) follows them, and the worker is turned off
   last. Moving pull-request code to GitHub's runners as it is (a fall in
   posture, refused above) and falling back to them while a pool is down
   (a healthy pool idles at no runners, so the two cannot be told apart)
   were both refused. The plan moved 2026-12-22, and three small
   jobs of its workflow are what is left: `sites` and `changes`, which say
   whether there is anything to plan, and `held`, which is the required
   check. All three are on the source pool, so a merge still waits on the
   DMZ machine until they move too (#1104).

   **Tally is retired, 2026-12-22 (operator, #1069).** The operator does
   not read it, and what it reports is refused elsewhere: a check that goes
   by the weakening rule, a proof without its reason by the ledger, a
   supplier or host by `security`. Of its last 40 successful runs, 36 said
   "Nothing", two named the same deleted script, one blamed a pull request
   for a test it had not touched (#1015), and one found assertions gone that
   the weakening check had reported too. Moving it was the other option, and
   would have kept 860 lines and a lane for that.

   One thing only it said: a change that makes the contractor run a program
   its image lacks. That becomes a refusal first, in a pull request of its
   own. `TestRunnerImageCarriesEveryBinaryTheContractorInvokes` read a list
   kept by hand, which had drifted once; it now reads the programs from the
   contractor's code, following each name to its constant as
   `TestEveryProgramRunIsNamedByAConstantOrIsTheOperators` already did, and
   holds them to the check that ends the image's build. The first reading
   found eight programs the list had never named. None is missing from a
   converge, and each is declared with its reason (#1178). The workflow, its
   program, its model's pin and the model's host then went in one change that
   only removes, and `storage.googleapis.com` left the builds pool with them.
   No job is left on the pools but their own three proofs.

   **The plan's three small jobs, 2026-12-22 (operator).** `sites`,
   `changes` and `held` stayed on the source pool when the plan was sealed
   (#1055), and `held` is the required check, so a merge still waited on the
   DMZ machine: 55 to 82 s for a runner, for 6 to 10 s of work.
   - `sites` and `changes` decide what is planned, and ran the change's own
     scripts to do it, so a change could say it needed no plan and pass
     (#1171). They become one gate, `task gate:sites-to-plan`, run as main
     has it through main-gate. `[]` is nothing to plan.
   - Refused: the offline action, which leaves the decision with the
     change, and a new `runs-on` alone, which would run the change's code on
     GitHub's runner with a network.
   - `held` changes its runner and nothing else. It is a few lines of the
     workflow, checks nothing out and holds no token.
   - Two pull requests, because main-gate runs main's scripts: the gate
     first, then the workflow that asks it, which also drops `task changes`.
     Until then `task changes` asks the gate, so the places a site is built
     from are listed once. Every later pull request is one, as now. Both
     landed 2026-12-22, and with them no check a merge is held to waits on
     the DMZ machine (#1104). Tally and the pools' own proofs are what is
     left on it.
   - Moving them showed that `pull_request_runners` read "not a push" as
     "not a pull request", so it looked at almost none of the lanes a pull
     request runs. Its proof had passed on these jobs, which name no event.
     `pull_request_keys` asked the same question and read it right, so both
     now ask one reading in the rules' library (`lib.kept_from`). No lane
     was found on a runner it should not be on.
   - The gate asks git by path. The script before it read the names git
     prints, and a file moved out of `clusters/` is printed only by its new
     name, so removing something from a site that way was not planned.

   **The tripwire is remade as `weakening`, 2026-12-18 (#1067).** The
   guards guard the code; nothing guarded the guards, because a weakened
   guard passes by construction. The tripwire asked a person to look
   whenever a sensitive path was touched, which was half of all merges, and
   it was ignored. Decided, in place of the conversation agreed on
   2026-12-13:

   - _Rarer, not louder._ A change that weakens the checks is refused
     unless that is all it does, so approving it is approving the
     weakening, and nothing asks for a second click. A weakening is a guard
     that goes (a Go test or a rule's test, fewer in its package, a deny
     rule, a tofu test's run block, a precondition, postcondition or
     validation, a mutation proof, a line of the list), an excuse added or
     its ceiling raised, or a supplier, host or suppression allowed.
     Suppliers and suppressions always come alone.
   - _An edit is not a removal._ A guard that stays and has fewer
     assertions is said, not refused: its mutation proof, where it has one,
     is what holds the edit.
   - _A revert is read against main before the merge it reverts_, so
     returning to what was approved weakens nothing. Measured against the
     revert that repaired #1101, which it lets through.
   - _The operator may pass it by_, for a refactor that retires many guards
     at once, with GitHub's own bypass of a ruleset that requires this check
     and no other. It is the one check anybody may pass by.
   - _On standard tools, judged by main._ `task gate:weakening` reads each
     file the change touches before and after with git, Semgrep, OPA's and
     Conftest's own parsers, and `policy/conftest/rules/weakening` judges
     it. It runs through main-gate, so a change cannot loosen the judge that
     reads it, and judges in the checks image with no network. The
     inspector and tally may be replaced in the sweep to standard tools, so
     nothing new was built on them.
   - _Measured over the 60 merges before it, by the rule as built._ 48
     weaken nothing and pass; one weakens and nothing else and passes (a
     supplier, #1091). Eleven are refused. Eight for a supplier, host or
     suppression added beside other work, four of them the moves to offline
     lanes, each of which gave a job the registry it pulls the checks image
     from: under this rule the host comes first, alone. Three for a guard
     that went: a tofu test's run block (#1026), and the two refactors that
     are the bypass's case (#1028, #1039). The revert that repaired #1101
     passes. The prototype had read a test renamed as one removed, which
     would have refused #1099; a test is counted by its package, so a name
     reworded has not gone.

   The old tripwire, its list, its conversation and the sensor script go
   in a pull request of their own, after this one: a removal, alone.

   _Retired, 2026-12-18._ The list, its sensor, the guards that read them
   and their proofs went in one pull request. The job named Sensitive Paths
   stays, because main requires it by name and it still does two other
   things: it judges a procurement change against its standing order, and
   it opens the keys conversation. It leaves the pool with #1104's other
   moves. Two things the tripwire held were kept and moved, not lost:
   - the `Removes-proof` trailer, which `weakening` already requires;
   - a branch main has moved past is judged by its own changes. This is
     now a case of `TestAWeakeningComesAlone`, with a proof of its own.

   The retirement could not come alone. The list is data for the sensor,
   and the gate's own script ran the sensor. So removing the guards
   without the code would leave that script calling a file that is gone,
   and removing the code first would leave guards testing a sensor that
   no longer runs. It is the refactor case, so the operator passes it with
   the bypass.

   _A retirement comes alone, 2026-12-19 (#1135)._ #1131, which retired
   Sensitive Paths, and #1134, which retired the plan's comment, each
   needed the bypass for the same reason: a guard whose only subject goes
   can go neither first nor after. The operator: "Those cannot keep
   happening and if they do then the rule is wrong." Decided:

   - _A change whose every other file only loses lines, or goes, is alone._
     Then the whole diff is still the removal, and approving it is
     approving that. `judge.sh` hands the rule the lines git counts each
     file gaining, with renames split, so a file moved gains its whole
     self. One line gained outside the checks and prose, and the weakening
     is beside other work again. The cost, accepted: a change that only
     deletes, a check inside a program with its test included, passes on
     approval without the bypass.
   - _A coverage floor lowered or taken away is a weakening_, and
     `tests/coverage-baseline.json` is a file that checks, so it comes with
     one. This is half of #1132; the other half, a required check removed,
     stays open there.
   - _Hosts are still counted by job._ A split job's new entry reads as
     hosts added, as `test_a_host_already_held_by_another_job_is_still_one_added`
     says on purpose: a host can move into a job that holds keys the old one
     did not. Counting by workflow was proposed and then found to undo
     that, so it went back to the operator rather than being built.

   _A job moved offline takes on the fetch's hosts, 2026-12-20 (#1152)._
   An offline entry's hosts are what the runner's fetch half reaches: the
   checks image and what the lockfiles name. A job moved from `block` to
   `offline` gains those its block entry lacked, and the rule counted each
   as a host allowed, so #877's second step, the first move to offline
   since the rule, could land only by the bypass, and every move after it
   the same. Decided by the operator: a host added to a job the same
   change moves offline is not a weakening when an entry that was offline
   before the change already names it. A host no offline entry named, and
   a host added to a job that stays blocked or audited, still is; so is a
   host a job already offline gains, which widens the fetch.
   - _#1134 passes with the bypass_, as the last one. The operator chose
     that over rebuilding it.

   _A replacement is not a weakening, 2026-12-30._ Three more bypasses in
   five days (#1312, #1474, #1541). The operator: "Bypasses should not be a
   standard thing to deploy. They should be rare." Decided:

   - _A proof replaced has not gone._ Proofs are counted by what they prove:
     the guard, with the rule the proof names or else the file it changes.
     Fewer is still a weakening, and each removal still says why. The cost,
     accepted: a strong proof can give way to a weak one of the same thing,
     as a test already can.
   - _Another definition from a folder already approved is the same
     approval._ A definition is what a validator reads and nothing runs, and
     the lock holds its bytes. A new folder, a new source, or anything that
     runs is still more allowed.
   - _A new action still needs the bypass_, as #1312 did: it allows
     something new, and `supplier_actions` refuses an approval nothing uses,
     so it cannot come first.

   Read again by the new rule, #1474 and #1541 pass and #1312 is refused.

   **scan / workflows runs twice, 2026-12-18 (#1104).** Decided:

   - _`scan / workflows (offline)`_ is the change's own zizmor, in the image
     its tree pins, with no network, through `offline`. It says what it
     found as zizmor's JSON.
   - _`scan / workflows (online)`_ is main's zizmor, in main's checks image,
     through `main-gate` (`task gate:workflows`). It reads the change's
     workflows as data, with the job's read-only token, for the audits that
     ask GitHub about the world: an impostor commit, a known-vulnerable
     action. Keeping zizmor current and landing its upgrades alone does not
     answer those, so the online lane stays on every pull request. A lane
     run only when `.github/` changes was declined: its condition could
     miss a case.
   - _The red flag._ Main's zizmor also runs offline, and its findings are
     held to what the offline lane said. When the change orders the zizmor
     main's image holds, it is one binary reading the same files, so any
     difference fails: the offline lane did not say what its zizmor found. When
     the change moves zizmor, the difference is what the new zizmor finds; it is
     shown, and passes.
   - _`.github/zizmor.yml` is a suppression_ for `weakening`. Its exemptions
     are a map by audit, so the rule reads every value under each. A
     finding ignored by a comment inline in a workflow is not counted yet
     (#1124).

   It lands in two pull requests, main's half first. `main-gate` runs
   main's taskfile and gate scripts, so the online lane can only name
   `gate:workflows` once main has it, and the check is required through
   `tests passed`.

   _A job's hosts come with its workflow (operator, 2026-12-18)._ Moving a
   job adds hosts to its egress entry, and a new job's entry is all new
   hosts. `weakening` refused each beside the workflow that uses them, and
   the entry cannot land first: `guard-egress` refuses an entry naming no
   job. So the rule's existing allowance, that a weakening comes with the
   file it is in, also covers this case: a host added for a job may come
   with that job's workflow file. The warning still names the host. A job
   held less, a supplier or a suppression brings nothing with it. The
   operator's condition: the rule is there only to strengthen the
   position, so this is the last allowance. A later move that needs
   another one is put to the operator as a question, not added.

   The workflow half moves both lanes to GitHub's runners, so scan /
   workflows leaves the packages pool. Its entry there goes, with the PyPI
   hosts the lane's own install used, and the pool keeps PyPI for the jobs
   that still need it.

   **Keys are a rule, not a conversation, 2026-12-19 (#1104).** The
   Sensitive Paths job did two things once the tripwire had gone: it showed
   the procurement standing order's verdict, which `expedite.yml` already
   judges where it binds, and it ran `security challenge-keys`, which posted
   a review conversation for every key handed to a job or step that did not
   hold it. The conversation asked; it never refused. Its one reader was the
   operator, who approves every pull request anyway. Its purpose was to say
   which line of a diff is a key. It was written (#613) after a job running
   a pull request's own code came to hold the job's token.

   A first design made a new key a weakening, judged by main's
   `challenge-keys`. It fell when building began: `challenge-keys` reads
   YAML through the drafter, which `go run`s from the repository it is in.
   In the judge, that is the change's own checkout, and the drafter's
   module cannot be fetched with no network. Asked what the check is for,
   the operator chose the shape over the question. Decided:

   - _A rule:_ a job a pull request or the merge queue runs holds read
     access and nothing else - no write permission, no secret, no
     environment, no `secrets: inherit`. That is the case #613 was written
     after, now refused instead of asked about.
   - _Results go to the run's own summary._ The rule refused tally (which
     ran the change's own code holding `pull-requests: write`, #1069), the
     plan's comment and CodeQL's upload. Each writes its job summary and
     annotations instead, which need no token, and CodeQL's pull-request run
     fails on a finding itself. GitHub's documented split, a
     `workflow_run` workflow that posts, was set aside: zizmor's
     `dangerous-triggers` refuses that trigger, and the suppression would
     be permanent. A result that turns out to be needed as a comment gets a
     process of its own, designed then.
   - _Keys on jobs that run from main_ are left to review and to zizmor.
     Its stricter levels are deferred, and tracked in #1130.
   - _Sensitive Paths, `challenge-keys` and `scripts/attestation` retire,_
     first and alone, by the operator's bypass, as removals that cannot
     come one at a time. The rule follows, and passes with no exception
     because the job it would have refused has gone.

   _The retirement landed 2026-12-19 (#1131)._ The rule followed in a
   pull request of its own (`pull_request_keys`), with what it would have
   refused moved:

   - _Which jobs it reads._ Every job of a workflow a pull request or the
     merge queue triggers, unless its condition names another event, or it
     waits on a job that does and does not ask to run whatever its needs
     did. A condition with `||` is read as reaching every event. So the
     revert jobs, which hold the procurement key and wait on a job pinned
     to a push, pass without being named.
   - _Tally_ holds `contents: read` and writes its summary; the code that
     commented went with its tests. Whether tally still earns its place is
     #1069.
   - _The plan_ is its run's summary. The `report` job, its two scripts,
     `plan_writer` (whose half that mattered, that nothing running the
     change writes, the new rule holds for every job) and the test that
     every comment replaced its last went with it. A plan that was never
     made is said by `Plan`, which fails and is required.
   - _CodeQL_ is two jobs: the pull request's reads, uploads nothing and
     fails on any finding through `task scan:codeql`; main's and the
     schedule's upload. `one_task_per_job` reads GitHub's analysis actions
     as setup when a task follows, so the pull request's job is held to its
     one task.

   **lint / format and test / frontend leave the pools, 2026-12-20
   (#877).** Decided: every pre-commit hook becomes a system hook over a
   tool delivered by hash, so pre-commit clones nothing; pnpm comes into
   the checks image by hash, and the frontend's packages through the
   offline lane's fetch. The move is one patch, after its suppliers.

   _A tool is approved before it is ordered (operator, 2026-12-20)._ A new
   `tools:` entry could not come alone: the delivery guard refused an
   entry whose version `scripts/versions.env` did not set, so approval,
   version and lock had to land together, and the weakening rule refuses a
   supplier that comes with anything. The rule was right and the guard was
   not: approval and order are two steps. An entry with no version is now
   approved and not ordered. `task order-deliveries` leaves it out of the
   lock and says so, and `security guard-deliveries` says it is waiting
   and refuses a lock section for it. Nothing can install it meanwhile:
   `take-delivery.sh` refuses a name the lock lacks, and Semgrep refuses
   an install that goes around it. A version set to nothing is still
   refused.

   _The same holds for a tool that was pinned first (operator, 2026-12-26,
   #1321)._ talosctl and rclone had a version in `scripts/versions.env` long
   before their approval, so theirs was refused for having no hashes, and
   with the hashes beside it the weakening rule refused it. An entry the
   lock has no section for is now said to wait, whatever its version. The
   cost: a section lost from the lock is said too, not refused, and it is
   `take-delivery.sh` that stops whatever wanted the tool. A section that
   disagrees with its declaration or its pin is refused as before.

   _The move lands in two steps, 2026-12-20._ The tools have to be in an
   image `main` built before a job can run them with no network, and the
   image may carry only what its jobs take
   (`TestThePullRequestRunnerCarriesExactlyWhatItsJobsTake`). So the first
   step delivers them on the pools: the four are ordered, the image
   carries them, lint / format runs actionlint, shfmt and gitleaks as
   system hooks over the delivered binaries, and test / frontend takes
   pnpm by hash. `pnpm/action-setup` and the three hook repositories
   retire with it. The second moves both jobs offline, onto that image.

   _pnpm is kept whole, and runs on the pinned Node._ Its binary loads
   the `dist/` its archive carries and fails without it, and it bundles
   a Node of its own that needs `libatomic.so.1`, which the pull-request
   pools' image does not hold: the first run of test / frontend failed
   on it. So `take-delivery.sh` keeps that archive whole and installs a
   `pnpm` that runs `node dist/pnpm.mjs`, as pnpm's npm package does, a
   named case beside OpenTofu's installer. One Node runs everything.

   _pnpm has one pin (operator, 2026-12-20)._ `package.json`'s
   `packageManager` was pnpm's pin for `pnpm/action-setup` and corepack,
   both now gone. Left in place it was a second pin with a worse reader:
   pnpm downloads the version it names, with no hash, and runs it instead
   of the one delivered (tried: 11.24.0 delivered, 11.23.0 named, 11.23.0
   ran). It goes; `scripts/versions.env` is pnpm's one pin, and
   `pmOnFail: error` in `pnpm-workspace.yaml` makes pnpm refuse a version
   named later rather than fetch it.

   _The second step, 2026-12-20 (operator)._ lint / format and test /
   frontend run offline, in the image `main` built from #1149, which the
   three pools now pin. The Node packages are not baked into the image:
   the offline action runs `pnpm fetch` on the runner, which fills a store
   from `pnpm-lock.yaml` and its integrity hashes alone, in a copy of the
   three files it reads, and the check's `pnpm install --frozen-lockfile`
   links them from that store with no network. Since 2026-12-27 that
   install trusts the lockfile (#1333): a pnpm the change orders cannot
   read what the image's kept of its check, and asked the registry until
   the job timed out. The fetch, with `main`'s pnpm, is where the lockfile
   is held to our release age and trust settings. prettier,
   markdownlint-cli2 and commitlint are `package.json` devDependencies,
   run as system hooks through `pnpm exec`, so the last three hook
   repositories retire and pre-commit clones nothing; Dependabot keeps
   them with the rest. A workstation needs `pnpm install` before its
   first commit, which `install-dependencies.sh` runs. `actions/setup-node`
   retires with test / frontend's step, and `hooks:` stays, empty, so a
   hook repository added later is refused until it is approved. The rules
   that read an empty set as "stopped matching" (`supplier_hooks`,
   `version_pins`, and `security guard-deliveries`) now refuse the shape
   gone instead; `format_lane_go` reads an offline lane's Go as the
   image's. The move needed #1152 first: the weakening rule counted the
   offline fetch's hosts as hosts allowed.

4. Push protection and secret scanning on, in code. TruffleHog without a
   network.
5. GitHub's own sign-in for Apps replaces the stored App keys, in place of
   Octo STS (decided 2026-12-22, epoch 09).
6. What is left on `harden-runner` is GitHub's own actions, each named.

### 17. A core upgrade is tried on a smallest-shape site first (agreed 2026-12-08)

**The gap.** Decision 15 restores a site by moving its pin back, and with
Decision 11 Flux carries the manifests back. Both need Flux running and the
pod network up. A release that breaks Flux or Cilium cuts off its own revert:
the fix cannot travel along the road the release broke. Today Flux follows
`main`, so such a release reaches every site at the moment it merges. With
clients (11), that means every client at once, on hardware the operator
cannot easily reach.

**Chose:** before any site's pin moves to a release that changes the core,
the release is tried on a test site built for that move and then
demolished:

1. Build the test site from nothing at the release site0 pins today. This
   also proves a rebuild.
2. Move its pin to the new release. Flux upgrades itself and Cilium rolls
   out.
3. Check the road. Flux is Ready on the new revision, and every
   Kustomization is Ready. Then Flux fetches a later commit, which proves
   the network and Flux both survived the upgrade.
4. If the check passes, the real sites' pins move as in Decision 7. If it
   fails, nothing moves, and the pin latches for a person as Decision 15
   does.
5. Demolish the test site.

**Its shape is a site's, at the smallest size:** one control plane and one
worker. One machine is not enough, because Flux's controllers are kept off
control planes, so on a one-machine site Flux never starts. Dropping that
rule for the test site would mean testing a different file. The size scales
down; the shape does not.

**Built for each move of the pin, not kept running.** Nothing runs all the
time for a rare payoff, and each move exercises both roads: the build from
nothing and the upgrade.

**It is one layer, not the whole defence.** It checks the core only: apps,
stateful data and behaviour under load are other tests' work, at other
times.

**Before it is built:** Flux follows the release (Decision 11), the pin moves
itself with a revert and a latch (Decision 7, piece 14), and it is built on
the standard tool the contractor gives way to (06, Cluster API), not on new
contractor code. Flux's own guidance on staged clusters, and promotion tools
such as Kargo, are read before anything is designed, so a standard tool is
not rebuilt. It reuses #963's per-site `flux-system/`. It comes before any
client's estate (11).

### 18. Thin workflows: a job is one task (agreed 2026-12-10)

Piece 3, brought forward. Every job's body is one `task` command, the same
one a person runs (criterion 10); the job's setup is mobilize, the versions
and setup actions, and nothing that does work.

- **Standard verbs, not the construction theme.** A task is named for what it
  does (`lint`, `test`, `scan`, `build`, `update`, `promote`, `plan`), and a
  suite runs with one command (`task check`, `task test`), so nobody types
  `test:x`, `test:y`, `test:z` line by line. `repo-policy` is `policy`: there
  is no other.
- **A job that mints a token only on a condition is two jobs**, one that
  decides and one that acts, so the token exists only when it is used.
- **Task reaches every runner through mobilize**, by hash from the lock, with
  any tool a job names in `deliveries`.
- **Trivy is its binary** (#1036). GitHub's own CodeQL, Scorecard and
  dependency review stay as GitHub ships them, exempt by class.
- **Our composite actions that hold work move into tasks**: offer-revert,
  withdraw-revert, pool-proof and github-script. The setup actions and the
  command wrappers (masked, offline) stay.
- **A pull request's plan is `task plan:as-built`.** `task plan` stays the
  workstation's plan against the estate's real state. Whether a change
  touches what a site is built from is its own job, `task changes`, the name
  deploy's path filters will share.
- **Three kinds of job are exempt, by kind** (`one_task_per_job`): GitHub's
  own analysis, the allowed-actions probe, and a job that checks nothing out.
  The last are the plan's report, which holds the only token that writes on
  the pull request, and `held`, the check a merge is held to. A task there
  would be the change's own taskfile: the change would hold the token, or
  grade itself. Nobody runs either by hand, so the exemption costs the
  criterion nothing. The `plan:check` once proposed for `held` is dropped.
- **A job's body moved into a script is tested as a script (agreed
  2026-12-11).** Inline, a step was a unit nothing counted; as
  `scripts/tasks/<ns>/<name>.sh` it is one `TestEveryUnitIsExecutedByATestOrIsADeclaredDebt`
  counts. Each is run as shipped with stand-ins on PATH, in the piece that
  moved it, and the blocklist's ceiling is not raised for any of them.
- **Rules whose subject moved into a script follow it.** Where a rule read a
  workflow step that is now a task's script, its question is asked where the
  script is: a behaviour test of the script (`fabricator_describing`), a
  guard that follows the step through its task (`bypass_merge`,
  `expedite_duty`, `contractor_token`), or a Semgrep text rule over every
  file (`workflow_tmpdir`). The format lane's rules read its task in the
  taskfile. A rule whose subject is gone goes with it: `coverage_shim` tied
  the bare `go` floor to the step that asked for it, both are gone, and
  `TestEveryCoverageFloorIsOneALaneMeasures` refuses either coming back.
- **The dormant workload apply is deleted (agreed 2026-12-10).** It applied
  `environments/<env>/infrastructure/`, which has never existed, so it had
  never run. A task nobody can run is not kept for a workload that may come;
  #561 brings it back as a task when one does. Its path filter went with it.
- **What a job runs is a sensitive path.** With the work in `taskfile.yml`
  and `scripts/tasks/`, a change there changes what runs under a job's token
  as surely as a change to the workflow did, so both are in
  `.github/sensitive-paths` beside `.github/workflows/`.
- **GitHub's own analysis is exempt only alone.** A job is exempt as GitHub's
  analysis when every step is its setup or GitHub's own action; one step of
  work beside them holds the job like any other. The allowed-actions probe
  references `dependency-review-action` and was exempt by that alone, which
  left its own exemption deciding nothing.
- **A revert is GitHub's, not ours (agreed 2026-12-11, #1041).** Followed
  into its tasks, the estate converge's revert offer built signedpush, which
  its filter did not name. Neither naming the push tool in the filter nor
  exempting jobs that run only on failure was taken. #891 wrote its own
  revert because every branch here must hold signed commits and an App
  cannot sign, so it published through signedpush; GitHub's own revert
  (`revertPullRequest`) answers that, since GitHub signs the commit it makes.
  #891 names no standard tool it weighed. Both offers now ask GitHub,
  with no checkout of history and no build. GitHub names the branch, so an
  offer is found by its title, which names what failed and the commit, and
  a commit no pull request merged is refused, having nothing to revert.
  signedpush's mode for a job went with it (2026-12-12, #1042): a token
  handed in, and `-open-pr` with its title, description and draft. The
  offer was its only user, nobody opens a pull request with it by hand, and
  it was code nothing ran in the one program that reads the App's key. Its
  tests went with it, and the token exchange, the reading and deleting of
  refs, and the reading of the key gained tests of their own, so the
  program's coverage rose from 51.2% to 58.9% rather than falling.

### 19. Nothing a change takes away goes unaccounted (agreed 2026-12-11)

The second pass over piece 3 found four things the move had lost: a ShellCheck
lane left red, a rule's "found nothing" refusal, the link between the
Sensitive Paths check and the review it runs, and a step's "no site" error.
Each was found by comparing main with the branch whole, which nothing did
while the work was built.

- **Every refusal is tested by a mutant.** A refusal no mutant names can be
  dropped with no `Removes-mutant` trailer to account for it, which is how
  bypass_merge's went. A policy test refuses one, with no debt list: about
  294 refusals get their mutants now.
- **ShellCheck runs at push** (`task lint:shell`, about a second), so a moved
  script cannot first meet it in CI.
- **A push runs the checks pull requests fail on most, in about thirty seconds
  (agreed 2026-12-26).** The limit was ten, for a commit and a push together.
  Over the month before, 123 of our commits failed a check: 39 only by the
  network or a cancelled run, and 84 for a reason of their own. What ran at push
  would have told of 4 of the 84, and now it is 47.
  - Added: untested functions in the Go modules a push changes, the
    configuration rules, the guards on the owner's name, on references to guards
    that are gone, on retries and on policy no test runs, Checkov, codespell,
    and ShellCheck, which was agreed above and never wired.
  - Whether a change weakens a check is a warning, because one may be meant.
  - Left to CI: the machine roll's tests, the mutation tests and the engineer's
    module, which take minutes. hadolint and zizmor failed none of our commits.
- **A commit brings the machine's tools to their pins (the operator,
  2026-12-26).** A check run by an old tool passes what CI refuses, and a
  workstation was fourteen tools behind: the installer skipped kubectl, flux,
  Go and Node when any version was there, and nothing ran it again.
  - `githooks/pre-commit` runs `install-dependencies.sh --tools`, after the
    supplier guard and before pre-commit. It takes a third of a second when
    nothing has moved.
  - It updates, and never reports something to do. Where it cannot fetch, it
    says so and the commit goes on with the tools that are here; CI checks with
    the pinned ones regardless.
  - talosctl and rclone joined once `scripts/deliveries.lock` held their
    hashes (#1321). Left out: op and gh, which come from apt.
- **A patch is checked by the whole pre-push stage** on a copy with it
  applied, before it is handed over, not only by `-short`.
- **A piece that moves code compares old with new whole** before it opens its
  pull request: every job's settings and step conditions, every command, and
  every refusal of every rule it retires.

### 20. Mutation tests run in full nightly (agreed 2026-12-11)

Amends decisions 2 and 10. They were made without a compute constraint;
there is one now, and the full set grows by about 294 mutants with
decision 19.

- **A pull request runs the mutants its change could alter**, as before: it is
  the one moment the change that blinded a policy test is plain.
- **The full set runs nightly**, not after every merge. The policy tests
  themselves still run on every pull request and every merge; only the test
  of them waits.
- **A pull request kills every mutant its change touches or reaches, in
  shards sized to fit ten minutes (agreed 2026-12-12).** This replaces the
  one job with a budget of sixty, its seeded sample of what a change
  reaches, and its canary, agreed the day before. The budget was why a
  sample was drawn at all; with shards sized to the selection, it is not
  needed, and a mutant the change cannot reach never runs on it, since it
  could only fail for a reason that is not the change's: the night has it.
  #1039 found the gap, a change touching 401 mutants with no bound on
  touched ones, and a lane that fit about 260 in its thirty minutes.
  - **Why the shards went, and why they come back.** `META_PART`'s four
    fixed parts existed so the whole set fit ten minutes after every merge
    (#783), and went when the night took the whole set: one job at night
    costs the same compute, and they were hand-built, always four however
    little a change reached. Shards sized by what the change selects are a
    different thing, and cheap: a count, and each mutant dealt round robin.
  - **How.** A first job, `test / mutation shards`, works out the selection
    and the number of shards, under a minute: the selection itself costs
    nothing, the job is start-up and a compile. Each shard is told which it
    is by `MUTANTS_SHARD=i/N`, takes every Nth mutant from the ith, works
    the count out again and fails if it differs, and is named
    `test / mutation (i of N)`. A value it cannot read fails the run.
  - **The count leaves its job through the offline action (agreed
    2026-12-12).** The counting job runs the pull request's own code, so it
    is offline, and an offline job has no step of its own to say anything
    with. It runs `task test:mutation-shards`, the ledger with
    `MUTANTS_SHARD=count`, which kills nothing and writes the shards to
    `$GITHUB_OUTPUT` as one entry each; the offline action hands that file
    in, as it does the step summary, and says it as its `shards` output. A
    count the pull request forges is no way past: each shard counts again.
    Considered and not taken: an artifact read by a job of its own, which
    is a third job and another runner's start; and a test of its own for
    the count, which is another name and another list of tests to skip.
  - **A job that counts is not a job that kills (2026-12-12, #1047).** The
    guards that find the job running the ledger read a job by what it runs,
    and the counting job runs the ledger's test: with the shards gone, it
    would have been found, and the ledger run nowhere with every check
    green. A job given `MUTANTS_SHARD=count` anywhere - the workflow's
    variables, the job's, a step's, a command's or its task's - is not one,
    and at least one that is not must remain.
  - **No shard when nothing is reached.** A docs change runs none. The
    canary guarded against a selection silently returning nothing, which
    `TestAChangeReachesTheProofsItCouldAlter` and
    `TestAPullRequestKillsEveryMutantItReaches` already hold on
    every pull request. GitHub refuses an empty matrix, so the shards are
    skipped then, and `tests passed` takes a skipped shard job as passed
    only when the counting job succeeded and said none.
  - **No cap on the number of shards** beyond GitHub's 256 jobs a matrix.
    More than the plan's concurrent jobs wait in GitHub's queue. A change to
    the ledger's own job selects every mutant, about 700, which is the one
    case that fills the pool.
  - **A shard's size is computed, not written.** From the commit stage's
    ten minutes (the target above), less the counting job and a shard's
    setup, over a mutant's time on a slow runner. Measured on #1039's run
    of 2026-12-12 that killed all 711 mutants in 21 shards: the counting
    job 132 s, most of it the runner image pulled; a shard's setup a mean
    of 109 s (81 s to 132 s); a mutant 5.77 s of the ledger's wall time,
    four at once, the test binary's compile included; a slow runner 1.8
    times a typical one (main's runs of 2026-12-10). So 34 a shard, and
    the shards ran 3.5 to 7.1 minutes. The first numbers, 120 s of setup,
    60 s of counting and 6.85 s a mutant, came from a run cut off at
    mutant 262 in name order and slowed by the cache fault below; they gave
    34 too, by luck. The numbers are written once, beside the computation,
    and piece 1's declared budget takes over the ten minutes.
  - **Round robin, not by tool (considered 2026-12-12, corrected the same
    day).** Dealing mutants by the tools their policy test needs saves
    nothing: no tool is fetched. The runner image holds every one, and the
    offline action's `tools` input only says which a check needs. What a
    shard fetches is Go modules, OpenTofu providers and the pinned actions'
    metadata, the same for every shard. This was first recorded as "tools
    are at most 33 s of the 120", which was wrong. The groups would also be
    uneven: the configuration rules held 260 of #1039's 401, the cluster
    tests one or two, and a shard of two still pays the whole setup.
  - **Setup is two fifths of the lane (measured 2026-12-12).** On the run
    that killed all 711, the shards spent 4,099 s killing mutants and
    2,478 s on everything else: the runner image pulled (mean 51 s), modules,
    providers and pinned actions fetched (31 s), the test package compiled
    before the ledger starts (21 s), checkout and teardown (16 s). The
    counting job took 125 s and spent none of it counting: 63 s pulling
    the image, 35 s fetching providers and actions it never uses, 21 s
    compiling. It runs before any shard starts, so it is a fixed two
    minutes of every pull request's wait. Setup was known to be about a
    third of a shard when the shards were designed (120 s against 34
    mutants at 6.85 s); its cost was filed (#1043 to #1045) rather than
    built, and the counting job's own setup was not weighed at all.
  - **What the image pull is (measured 2026-12-12).** The image is 1.39 GB
    in 18 gzip layers and 4.0 GB unpacked: 733 MB of it every tool the
    estate delivers, 306 MB the Actions runner the pools run, 105 MB Docker
    and buildx, which no offline check uses. Fetched on the devbox, the
    layers took 34 s and gzip took 19.6 s on one thread to unpack them, the
    733 MB layer alone 10.3 s. zstd at its default level unpacks the same
    layer in 1.9 s at 686 MB, and at level 19 in 1.9 s at 564 MB. A shard
    pulls in 27 s to 68 s; how much of that is download and how much
    unpacking was not measured on GitHub's runner. A cache or an artifact
    of the image restores the same bytes and unpacks the same 4 GB, so
    neither was taken. Layers in zstd need a builder that writes them: the
    fabricator builds with Docker's own, which pushes gzip only, so it
    would take BuildKit in a container of its own, a tool that compresses
    again after the push, or the containerd image store on the runner.
  - **The count runs in the image like any offline check (considered
    2026-12-12).** Counting outside it, on the runner under a network
    namespace (`unshare --net`) with Go from setup-go, would save the pull
    and most of the fetch, and a wrong count would still fail, since every
    shard counts again in the image. It was not taken, because the
    container is more than the missing network: run as the runner's own
    user, the pull request's code could write `$GITHUB_ENV` or
    `$GITHUB_PATH`, which later steps read with the network, and read the
    runner's own processes. The container is what hides those, whatever
    image it runs. The count's `$GITHUB_OUTPUT`, which the offline action
    hands in, lets the pull request choose its matrix, up to 256 jobs; that
    is no more than editing its own workflow already allows, and every
    shard counts again.
  - **The image is pushed in zstd (built 2026-12-12).** The fabricator
    builds through BuildKit in a container of its own, pinned by digest
    from Moby's image, whose image output writes zstd; Docker's own builder
    could not. It reads what it pushed from what BuildKit says, since the
    image never lands in the runner's store. BuildKit was already an
    approved supplier, for the builds the fabricator is to move into the
    estate; this uses it on GitHub's runner first. What the pull gains is
    measured on the first build after the merge, not before: the unpacking
    on the devbox says a fifth of gzip's time for the largest layer.
  - **The count fetches the modules and nothing else (built 2026-12-12).**
    Keeping the image, the counting job still fetched every provider every
    lock names and built the pinned actions' reader, for a check that runs
    neither. The offline action now fetches by the tools a job names:
    providers for opentofu, what the pinned actions run for conftest, the
    Go modules always. No new input: `tools` already says what a check
    runs. A check is handed no setting for what was not fetched, so a job
    that runs tofu without naming opentofu fails with no provider to
    find, rather than passing on a mirror it never asked for.
  - **A tool the change moves is fetched for it (built 2026-12-23, #1159).**
    The image holds the tools main ordered when it was built, so a change to
    a locked tool's version found its checks offline without it: the format
    lane asked PyPI and failed, and the others passed on the old version and
    said nothing. #1197, Renovate's first, met it. The offline action's
    fetch now downloads each tool whose lines in the lock are not the ones
    the image recorded, and the check installs it with no network, by the
    same script and the same hashes, before its command. The half with a
    network gains no code of the change's to run: a file is set down by its
    hash and not unpacked, and Python packages come as wheels alone. It is
    held to more than before in one way: which publishers the lock may name,
    for tools and for the schemas already fetched so, is said in the action.
    Building the image in the pull request was set aside: the change would
    then make the environment it is judged in. Go and Node are the image's
    own and not in the lock, so a change to those still waits for a new
    image. A change that moves no tool fetches nothing more.
  - **Round robin, not by time (measured 2026-12-12).** The shards ran
    3.5 to 7.1 minutes. About a third of that spread is setup (81 s to
    132 s), and two thirds the mix of mutants: most take seconds, the roll
    tests 100 s to 208 s, and one, `TestEveryUncoveredFunctionIsDeclared`,
    320 s. Dealing the same 711 by their measured times, longest first onto
    the least-loaded shard, gives 178 s to 320 s of ledger a shard against
    round robin's 117 s to 329 s: the slowest shard, which is the lane's
    time, is nine seconds shorter, because the longest mutant alone sets
    it. It would also need each mutant's time kept between runs. What
    shortens the lane is the longest mutants themselves.
    Corrected by the next run: that weighed each mutant's time alone, and
    four run at once. The shard holding the longest mutant ran its ledger
    for 491 s against that mutant's 389 s, and the configuration-rule
    mutants beside it took a median of 44 s, against 11 s in the shard
    that finished first. A mutant that long slows the ones sharing its
    processors.
  - **The whole run, end to end (measured 2026-12-12, run 49013809189).**
    Fourteen minutes 43 s from the push to the gate's answer, and every
    second of it on one chain of jobs:
    - 64 s waiting for an estate pull-request runner to start, then 10 s
      for the job that checks what main is failing, which every lane waits
      for;
    - 3 s queued, then 112 s for the count: 6 s of setup, 56 s pulling
      the image, 8 s fetching (35 s before it fetched by its tools), 38 s
      compiling the test, under a second counting;
    - 2 s queued, then 622 s for the slowest shard: 5 s of setup, 55 s
      pulling, 28 s fetching, 26 s compiling, 491 s of ledger and 16 s
      ending;
    - 60 s waiting for an estate runner again, then 10 s for the gate.

    Of the 883 s, 129 s is waiting for a runner, 211 s is pulling, fetching
    and compiling twice over, and 491 s is the ledger, 389 s of that one
    mutant of `TestEveryUncoveredFunctionIsDeclared`. Off that chain, two
    shards waited about four minutes for a slot, because GitHub runs twenty
    of a repository's jobs at once and this run asked for 27. The estate's
    three pull-request pools start from nothing and run one, one and two
    jobs at a time, so their 17 jobs queue for up to 249 s each; test /
    unit waited 169 s and finished two minutes short of the gate.

  - **What the end-to-end run decided (agreed 2026-12-12).**
    - _A guard whose mutant takes past two minutes opens with
      `extraHeavy(t, why)`_, beside `light`, `heavy` and `serial`: said on
      the guard, not in a list beside the ledger. The mutation lane deals
      their mutants first, one to a shard, and a shard starts its mutants
      in the order dealt, so each starts first in a shard of its own. Five
      guards took past two minutes: the coverage guard and four roll
      tests. The night fails when a mutant of a guard not so opened takes
      past three minutes, or the longest of one so opened under one, a
      band so one slow night moves nothing.
    - _The coverage guard is long because of one module._ Handed no
      profiles, it runs every module's tests itself, and the engineer's
      were 298 s of them, one test at a time. The four that start a real
      scheduler now run side by side, each with a cluster of its own and
      only their starts taking turns: the package took 95 s on the devbox.
    - _One variable shards every lane: `SHARD=i/N`_, the form Jest,
      Playwright and Vitest take as `--shard=i/N`. "Lane" stays this
      repository's word for one check with one owner; a lane is dealt to
      shards.
    - _test / policy and test / unit are sharded now, sized as the mutation
      lane is_, so each grows shards as it grows tests. Policy is dealt by
      guard, round robin by name, by each guard's own opening: with `SHARD`
      set, a guard dealt to another shard skips itself, so the command the
      lane runs stays the whole run `TestHeavyGuardsRunOnEveryPullRequest`
      reads. A guard a lane of its own selects is never dealt, so the
      ledger and the coverage guard keep their lanes. Unit is dealt by
      whole Go module, so each module's coverage is judged on all its own
      tests, and the coverage guard judges the shard's own modules. Unit
      never takes more shards than its pool has runners: past them a shard
      waits for another and pays its start twice. Measured, policy's 317
      guards take two shards and unit's 15 modules would take two and are
      held to the builds pool's one. Since unit moved to GitHub's runners
      (2026-12-13) it takes the shards it counts, two.
    - _The count runs beside the gate, not after it_, and says all three
      lanes' shards. It still runs the pull request's code in the image:
      counting from main's code, reading the pull request's tree as data,
      runs no pull-request code at all and needs no image, but main does
      not hold that code until this merges. So it is the next pull request,
      with the caches main writes for it and for the shards' fetch and
      compile, and the count no longer hands a pull request's code
      `$GITHUB_OUTPUT`. _Set aside, 2026-12-13._ Designed, it grew
      past its worth: Mobilize checks out only the run's own commit
      (#409), so main's code would have to run from actions, behind the
      workflows permission; a cache of test results could pass a shard
      that never ran, and an artifact's provenance needed the same checks
      the plan's lookup of the as-built record makes; and it saves about
      85 s of a run whose shards then wait on GitHub's twenty jobs at once
      for most of it.
    - _The pull-request pools grow as a piece of their own._ The untrusted
      worker they share is sized in the cluster module, so more runners
      is a module change, a release and a converge, sized from the load.
    - _Its first run started no shard_ (run 49029575286). The count ran
      beside the gate in 105 s, 60 s of it pulling the image, but still
      wrote `shards=`, where every matrix reads `mutation`, `policy` and
      `unit`, so no lane had a shard to start and the gate failed closed.
      `TestEveryLaneCountedReachesItsMatrixByOneName` now holds the names
      the count says to the ones the job hands on and the matrices read.
    - _The pools' wait is starting, not working._ Over 33 pull-request
      runs to 2026-12-12, a pool's job ran for a median of 9 s (source),
      22 s (packages) and 34 s (builds), and waited a median of 24, 145
      and 78 s for a runner, 71, 246 and 528 s at the ninetieth
      percentile; a job on GitHub's runners waited 3 s. In run
      49029575286 the first three pool jobs each waited 202 s.
    - _Run 49030806974, with every lane dealt: 761 s, from 883 s._ The
      count took 114 s beside the gate. Policy's two shards ran 272 and
      323 s, against 76 s of start and 417 s of tests in one before; unit,
      engineer's tests side by side, ran 212 s after waiting 129 s for the
      builds pool. The mutation lane's 21 shards, with policy's two and the
      count, passed GitHub's twenty jobs at once: shards 19 to 21 waited
      221 to 253 s and ended last, at 687 s, where the others were done by
      534 s. The gate then waited 66 s for a source runner. Both failures
      were one comment naming two guards that do not exist, found by
      `TestNoReferenceNamesAGuardThatIsGone`.
    - _#1054, a one-line pin bump, 2026-12-12: the gate at 514 s, the
      plan's report last at 608 s._ The builds pool's one runner ran vet
      (101 to 273 s), unit (281 to 497 s, after waiting 159 s) and the plan
      (503 to 595 s, after waiting 429 s) one after another. Policy's two
      shards ran 354 and 355 s each: about 105 s to start (the image 44 to
      64 s, the fetch 29 to 31 s) and 250 s of tests, the longest the roll's
      kwok tests at 134, 97 and 83 s (#1050). Mutation took one shard, 168
      s; the count 119 s beside the gate. Pool jobs waited 40 to 272 s to
      run for 6 to 33 s. A one-line pin change still runs all of policy and
      unit (#1052).
    - _#1056, 2026-12-13: 891 s_ (run 49119598303), 720 mutants in 22
      shards of at most 33, policy in two, unit in one. The count ended
      at 3.1 minutes; mutation shards 5, 12, 16 and 21 then waited 232 to
      246 s for one of GitHub's twenty slots, and shard 5 ended last, at
      13.5 minutes; the gate waited 68 s for a source runner and ended at
      14.8. Summed over the 26 offline jobs, pulling the image took
      1,285 s, the fetch 722 s and the checks 5,477 s. Dealing is by count,
      not time: mutation shard 6 checked for 436 s against a median near
      210 s. Vet's check took 116 s and its job three minutes (#1058).
      Pool jobs waited up to 197 s, none of them on the path but the gate.
    - _#1056 in the queue: 222 s._ The tree matched the pull request's, so
      every lane skipped, and the count ran 100 s for an answer the skip
      threw away. The plan is last in every queue run measured, 35 to 51 s
      after the gate (#1039, #1054, #1056): its pool jobs waited 71 to
      137 s for a cold runner, and the plan itself takes 60 s (#1059,
      #1060).

  - **The night stays one job** of every mutant, with its two hours.
  - **What cuts a shard's cost further is filed**, not built here: the image
    pulled for every shard (#1043), four mutants at once only because the
    runner has four processors (#1044), and each shard running every
    policy test it holds once unmutated (#1045). Lending the lane the
    estate's pull-request pools is a capacity question (#1046): they still
    run 24 pull-request jobs, and the lane left them for want of a
    processor (#855).
- **The ledger keeps no copy's parses (2026-12-12).** The lane was killed
  part-way through on every push of #1039, by the runner, with no word of
  why. Each mutant now logs memory free, the ledger's heap and the largest
  policy test's process, and they showed the heap growing by about 150 MB a
  mutant to 17 GB: `tests/go/parsed` kept every scratch copy's policy, Flux
  and Conftest parses by the copy's root. A scratch tree's parses are not
  kept now, as OpenTofu's already were not.
  - **The copy a guard is judged against keeps its parses (2026-12-12).**
    The first sharded run timed four shards out at Go's thirty minutes,
    and passed four more within five minutes of it. A guard the policy lane
    ran in two seconds ran for twenty-four minutes in the ledger: the copy
    a guard reads in a process of its own (`HOMELAB_REPO_ROOT`) is a
    scratch tree too, so the fix above had it parse again at every
    question, and OpenTofu's rule had always done the same there. Nothing
    in that process changes it, so it keeps its parses now, by the one
    rule every kept parse follows, and refuses to be changed. The 6.85 s a
    mutant the shards are sized by was measured under that slowdown, on a
    run cut off at mutant 262 in name order; the shards' logs after this
    fix measure it again.
  - **A proof whose premise moved (2026-12-12).** The same run's one
    failing proof planted `SKIP` in `versions.env` as a key a workflow
    declares itself; piece 3 moved the format lane's `SKIP` into its task,
    so no workflow declared it, and the proof was red for another rule's
    reason. It plants `TIMEOUT`, which the night's job declares.
- **The night's job has two hours (agreed 2026-12-11).** One job killing
  every mutant takes about 45 minutes, and about 75 once decision 19's are
  written; it cannot run at all inside the pull request's 35. Piece 1's
  budget takes this number over too.
- **The merge queue runs the pull request's selection (agreed 2026-12-11)**,
  compared with the queue's base, not every mutant: in one job that is over
  an hour in the queue. Amends decision 2's "the whole commit stage" for this
  lane only; every mutant runs at night.
- **A surviving mutant at night holds nothing; it keeps one issue open
  (amended 2026-12-11).** The nightly opens the issue on its first red night,
  comments each further red night with the merges since the last green one,
  and the next green night closes it; nobody closes it by hand. The patrol
  watches that the nightly still succeeds, as it watches the integration
  tier, so a night that stops running is not a quiet way to forget. A pull
  request whose change selects the surviving mutant still fails, so the fix
  falls to whoever next works there and nobody else waits. `main-failing`
  reads only `main`'s own lanes. The operator: the intent is that a failing
  mutation test is not forgotten, not a roadblock that irritates later.
- **A red nightly integration run holds promotion**, which decision 10 chose
  for a failing monitor and nothing built: no release reaches a site while
  the newest one failed, and merges go on.

### 21. Tests are named by their type (agreed 2026-12-11)

The operator is a quality engineer, and the words here were the
repository's own.

- **Policy test**, not guard: a test in `tests/go/repo` that reads the
  repository and fails when a rule is broken. Conftest and Semgrep keep their
  tools' word, **rule**.
- **Mutant**, not proof: one deliberate break of the repository, in
  `tests/mutations/`. Together they are the **mutation tests**, not the
  ledger.
- **A mutant is killed** when its policy test catches the break, for the
  reason the mutant states, and **survives** when the policy test misses
  it. A surviving mutant fails the mutation test. These are the words
  PIT, Stryker and the mutation-testing literature use; the operator
  weighed pass and fail and chose the standard, because a reviewer who
  knows mutation testing reads it without a glossary.
- **`Removes-mutant:`** is the trailer for taking one away (#814).
- **The hand-written mutants of the programs' decisions take the same words**
  (`tests/logic-mutations.yml`), until a Go mutation tool retires them (#948).
  The `security guard-*` commands and the `guard-secrets` hook keep their
  names: they are commands, not tests.
- **Folded into the same work (agreed 2026-12-11):** a mutant may not anchor
  on a pin or a value a routine change moves (#951); a policy test no mutant
  can break says so in its own body, `byTable(t)`, and the shared
  `unprovable:` list goes (#822); the sensitive-path gate watches `policy/`
  (#838); and [17](17-assurance.md)'s piece 10 for Conftest.
- **What the selector policy test checked moves, and none of it is lost
  (agreed 2026-12-11).** `TestEverySelectorARuleReadsThroughIsProved`
  checked five things, and a "read nothing" refusal replaces one of them, so
  each moves to the home that already does its kind of check, and the test
  and its parser go:
  - no rule hands a selector a path worked out as it runs: a custom Regal
    rule, because how a rule is written is the linter's question;
  - every rule reads through a selector: a second custom Regal rule;
  - every place a rule reads is proved: a "read nothing" refusal for each
    place, where a rule has none, and decision 19's mutant of it;
  - a rule reads a file that is not there today: a behaviour test of the
    Conftest harness, which plants one in a fixture;
  - every exclusion in `lib` exempts something: each is a silencing, and
    names the mutant that takes it out and is refused, in
    `tests/silencers.yml`'s scheme.

  Built 2026-12-11. The Regal rules are under `.regal/rules`, in Regal's
  own layout, and read every policy file together as aggregate rules:
  `computed-selector-path`, `reads-no-selector`, `refuses-reading-nothing`
  and `exclusion-names-its-mutant`, the last refusing an exclusion in a
  selector that carries no `exempts: proved by <mutant>` on its line.
  `TestRegalsCustomRulesPassTheirTests` runs their tests; Regal's own lint
  is not asked of them, since a custom rule names the library Regal hands
  it only when it runs it. A refusal of reading nothing is a deny that does
  not iterate and asks `count(...)` of a place, or that something is `not`
  there: 33 places in 30 rules had none, and each now has one, its test and
  its mutant, the mutant either breaking the selector in `lib` or
  misspelling the rule's path, now written once as a constant.
  `TestTheRulesReadAFileNobodyHasWrittenYet` plants a workflow in a copy of
  the repository and has Conftest judge it. A silencing's `proved by` may
  name a mutant, as `<guard>.<name>`, which must be in `tests/mutations`.

## Depends on

- **#772's follow-ups:** the roll proved on site0, for piece 14, which depends
  on machines being rolled safely once a pin moves.
- **Alerts on a failed roll and a failed converge,** which auto-revert reads.
  Epoch 04 built them; piece 14 confirms they cover this.

## Acceptance criteria

1. Lead time from merge to running on a site is measured and has a target.
2. Deployment frequency, change failure rate and time to restore are measured.
3. A pull request's required checks finish within ten minutes of a push, with
   no queue wait, on a typical change.
4. Each budget is measured and an alert fires when it is exceeded.
5. No lane sits within a fifth of its limit.
6. Commit and push stay under ten seconds.
7. The job summary carries nothing a fixture wrote and no repeated section.
8. Every job has one class, one list, one schedule, one budget and one owner.
9. A check that moved off the pull request still runs, and its failure reaches
   a person. Checks moved are not checks lost.
10. A job's body is one command, and a person can run that command.
11. `harden-runner` is gone, and no job lost its list to get there.
12. A release is signed, and Flux and the contractor refuse one that is not.
13. A merged platform change reaches a site with no hand on the pin, and a
    failure rolls it back and latches to manual until resolved.
14. A failure after a merge fails a required check, and a pull request that
    clears it can still land.
15. A change-caused incident is restored within the declared ten minutes, proved
    by a drill on a schedule.
16. Nothing unattended happens unless its plan is wholly on the declared list.
17. Security posture has not gone backwards at any piece, stated in each.
18. A release that changes the core reaches no site until it has been taken,
    as an upgrade, by a smallest-shape site built from nothing (Decision 17).
19. The pull request's plan runs with no network, like every other check:
    `plan-as-built` fetches nothing, every fetch is a standard tool before
    the seal, and the plan job has left the builds pool. Done 2026-12-22
    (#1055). Where `plan-as-built` lives is epoch 06's question,
    not this one's (its criterion 15).

## What stays ours

The guards, the Conftest and Semgrep rules, the mutation tests and their
runner (no standard mutation tool targets policy rules), the contractor and
`plan-as-built`, whose reasons are in epoch 04.

## Deferred

- Bazel, unless path filters and packages fall short.
- The pull-request pools' last jobs (decision 16, deferred 2026-12-13).

## Gotchas

- A guard that reads the whole repository depends on everything, so path
  filters must not narrow those; they need their own trigger list or nightly.
- A required check that is skipped must still report, or the queue waits on it.
- Workflow changes are the operator's to apply, as patches, and a change to a
  pool's policy cannot pass its own check.
- A label must never be required. Merging stays the operator's only input, so a
  pull request with no label gets the safe default.
- Whatever chooses the lanes is a command too. Change detection written into
  workflow YAML is the pattern this epoch is removing.
- A path filter can under-select by mistake. So the queue ignores them, if we
  have any. A pull request changing its own checks is not the concern: that is
  settled by code-owner review (#827).
- Where the latch is stored, what clears it, and that Renovate reads it, need
  building.
- A pin reverts what the release carries. Until Decision 11 lands that excludes
  manifests, and a manifest can arrive before what it needs. Machines go back
  within a patch and not across a minor, and data changes do not go back at all.
- Lead time has two clocks, modules at the converge and machine versions at the
  roll, and now a bake in front of both. Define them in piece 1.
- The patrol reads a converge whose run succeeded as a converge that worked. A
  run that skipped its converge job can succeed too (`lastConvergeDidNotFail` in
  `scripts/security/patrol.go`). Seen 2026-10-02; a fix was offered and not
  decided. It bears on criterion 9.
- A converge builds the contractor from `main` while the roots use the release's
  modules. They can differ for as long as a pin lags.
