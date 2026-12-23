# Epoch 08 — Agent Roles

- **Tier / path:** `.github/`, `scripts/`
- **Branch:** `epoch/08-agent-roles`
- **PR:** #
- **Status:** On hold from 2026-10-31, for [15](15-expiring-keys.md) and
  [16](16-fast-feedback.md) — started 2026-09-04

## Goal

Give the second model a job it is actually better at than the first, and write
down why that division holds. At the end there are two automated roles with
different information, different outputs and different owners, and a record
that says what each is for — including what was tried and cut.

This was parked on two conditions, and both have now fired: epoch 01 signed
off on 2026-09-03, and acceptance test 2 — a merge-driven converge with nobody
at a terminal — passed on 2026-09-02 from the self-hosted runner. Started
2026-09-04 on that basis rather than by overriding the deferral.

## The division that makes it worth doing

One model holds the context; the other deliberately does not. That is the whole
design, and it decides what each may be asked.

**Context compounds** for the agent that works in this repository. Finding why
the overlay was dead took five hypotheses eliminated by measurement, and each
elimination depended on knowing what had already been ruled out and why. No
amount of fresh perspective substitutes for that.

**Context disqualifies** for a handful of tasks where knowing the intent is the
thing that stops you seeing the artefact. Those are rarer than they sound, and
naming them precisely is most of the work of this epoch.

## Scope

In scope, in the order they earn their place:

- **The planner — a sweep over deferred triggers.** Every Deferred entry in
  these records carries an explicit trigger, and nothing checks whether any
  have fired. At least two had before anybody noticed: self-hosted Renovate
  ("once the cluster is up") and a persistent runner tool-cache ("once
  self-hosted runners exist"). This reads English, needs no code context, and
  produces issues somebody triages. It is the cheapest useful thing here.
- **The clerk of works — an independent reader with no stake in the build.**
  A clerk of works inspects on the client's behalf, separately from the
  contractor; the name is a real role rather than a label. Two jobs where
  having no context is a genuine advantage:
  - **A handover audit.** The repository is meant to be clonable by a
    stranger who points it at their own vault. `tests/go/repo/forkable_test.go`
    enforces that by pattern and catches literal names; it cannot catch a step
    that assumes an account already exists, a runbook missing a prerequisite,
    or a config key with no instruction for what to put in it. Reading as a
    stranger _is_ the task, so context disqualifies.
  - **Claims versus diff.** Does every assertion in a pull request body have
    evidence in the change? This needs the body and the diff and nothing else,
    and it catches a description that oversells or describes an earlier
    version. Pull request bodies in this repository are long and confident,
    which makes the failure mode plausible rather than theoretical.
- **The inspector — a conversation per file, not a summary of what tripped.**
  The sensitive-path gate opens a review conversation anchored to a file in the
  diff, and today it posts one comment listing which rules fired and which
  files matched. That listing exists because the comment is anchored to one
  file and has to account for the others: it is a workaround for having only
  one place to speak.

  A conversation on each affected file removes the need for it. Anchored to the
  file, "what triggered this" is self-evident from where the comment is, and
  the space that the rule listing occupies becomes available for something
  worth reading.

  That is what makes this epoch's work rather than epoch 01's. The gate can
  already open a conversation; what it cannot do is say anything a reviewer
  did not already know. An agent with the diff can say **what changed in this
  file, why it appears to have changed, and how it could go wrong** - which is
  the whole purpose of the pause, and is currently supplied by a static
  sentence written months earlier in `.github/sensitive-paths`.

  Constraints inherited from the mechanism, all of them already established
  and none of them up for renegotiation here:

  - **A machine may not resolve the conversation.** `scripts/attestation`
    refuses a resolution by a bot or by the pull request's author, and an
    agent explaining a change is emphatically not the party who signs it off.
    The inspector writes; a human resolves.
  - **The conversation is keyed to a digest of the sensitive part of the
    diff**, so an acknowledgement cannot outlive what it acknowledged. Per-file
    conversations mean per-file digests, so changing one file must not
    invalidate the acknowledgement given for another.
  - **No trigger fires on a conversation being resolved.**
    `pull_request_review_thread` is a webhook event that was never ported to
    workflow triggers, so nothing re-runs a check when somebody resolves a
    thread. Anything built here must never block on a state only a human
    action can clear.
  - **The output is structure, never a value.** A pull request comment on a
    public repository is world-readable, and the estate keeps hostnames,
    addresses and credentials out of git deliberately.

  Raised while looking at a real comment on #163: the rule listing is doing the
  work an anchor should be doing, and the reason it cannot be dropped yet is
  that nothing else would be there.

- **The record itself**, naming the division and what was rejected.

Explicitly out of scope:

- **A persona matrix reviewing every pull request.** Rejected, with reasons
  below.
- Anything that opens a pull request rather than an issue. An issue is cheap to
  ignore; an unmerged pull request is a standing request for review time and
  becomes noise on a board that is deliberately kept short.

## Decisions

### A pull request's jobs run on the estate's own runners (decided 2026-10-13, #559)

Not this epoch's subject, and written here because the issue it answers is
filed under it and nothing else owns the workflows.

**What happened.** A pull request's jobs ran on GitHub's machines, held
there by an agent a third party installs: it blocks what a job reaches and
takes sudo away so a later step cannot undo that. On 2026-10-12 the agent
failed to start on about one machine in eight. Read from a job stopped for
it, the cause was GitHub's own: its image had begun to start a resolver for
an egress proxy of GitHub's (`egress-dns-resolver.service`) on the address
the agent listens on. A job on such a machine ran with nothing held and
nothing saying so, and had for as long as that had been true (#725).

**Chose** to stop depending on a machine somebody else images. The
operator: "Sounds like we should move this to a self-hosted runner and not
rely on GitHub's." And of a step that stood GitHub's resolver down and
started the agent again: "we're not putting in a 'try again' protocol.
We're immutable. If it failed then it will fail again."

**What holds a pull request's job there.** Not an agent in the runner. The
cluster's network, which a job cannot reach to switch off, and a runner
made new for each job. So the agent has nothing to do on these runners and
is not what is relied on; the repository's own tests already say it does
nothing there.

**How it is walled off, since the repository is public** and a pull
request's job runs what the pull request wrote:

- a namespace of its own, apart from the runners that converge the estate
  and hold a vault token while they do;
- no token of the cluster's mounted in a runner, and no Secret;
- a policy that begins from nothing: a runner reaches no address at all,
  and then exactly the hosts its own job is declared to need in
  `scripts/approved-suppliers.yml`, by name, and the cluster's resolver to
  find them. Not a machine, not the Kubernetes API, not another pod, not
  the hypervisor, not the house, and not the rest of the internet.

**Nothing is given that is not asked for.** The first draft of this let a
runner reach every public address and refused only the private ones, on
the ground that a pull request's job holds nothing worth sending away. The
operator: "Your judgement is incorrect. We're least privilege and we give
NOTHING. If it can go wrong it will go wrong. We start from a 100% locked
down position and work backwards, not from 0% and lock up." So a job on
the estate's runners is held to the same list it was held to on GitHub's,
and to no more. A job that held nothing yesterday is one change away from
holding something, and a rule written for what is true today is the rule
that is still there when it is not.

**That takes the network's own kind of policy**, since the standard kind
names addresses and not hosts, and it is adopted here for that. The same
kind is what can say what the front door and cert-manager may speak to,
which was left unsaid for want of it ([04](04-observability.md)).

**And a pool for each list.** A policy holds pods, and a runner is told
apart from another only by the pool it is of. The sixteen jobs of a pull
request's validation that block today have ten different lists between
them, of twenty-one hosts in all. Ten pools hold each job to its own
list. One pool with all twenty-one would hold every job to more than it
was given, which is the thing refused above. The operator, of what that
costs: "We can always host more runners."

**What a pool costs.** A run starts about seventeen jobs at once. They are
work that can wait, in the class that gives way first, and whether a pool
of a given size fits is the capacity check's to say and not a guess.

**Its order, which is forced.** A converge waits for Flux to have applied
the commit before it writes anything, so nothing Flux applies may need
what only that converge writes:

1. the namespace, and the pool's registration in it, from the site's
   build; then a release, and the site moved to it;
2. the pool and its policy, and only then the pool named as one a pull
   request may use;
3. the workflows moved onto it, which is a patch the operator applies.

**To settle with the operator:** that a pull request from somebody outside
the organisation waits for a person to let it run, which is a setting of
the repository's and not something in it.

**Amended the same day: three pools, on a machine of their own.** _Retired
since: a pull request's checks run on GitHub's runners with no network, and
the pools, their proofs, the sweeper's wipe and the clean snapshot are
deleted ([16](16-fast-feedback.md), decision 16). What follows, down to the
swarm, is why they were built and what they taught._

- **Three pools and not ten.** The lists overlap. Sorted by what a job
  needs beyond the source control itself, there are three kinds: nothing;
  the downloads a build wants; and the package registries. The operator:
  "10 listeners is stupid and we can do better." A job in a pool is held
  to that pool's list, which is a little more than its own. That is the
  price of three, and it was taken knowingly.
- **A pool is not a wall against the pull request itself.** A pull
  request runs its own copy of the workflow, so it says which pool its
  job asks for. A pool holds a tool that has gone wrong inside a job; it
  does not hold a pull request that means harm, which can reach whatever
  the three lists hold between them. A design that labelled each runner
  by its job's name was dropped for the same reason: the name is the
  pull request's to write.
- **So the runners get a machine of their own**, in an untrusted zone,
  as [03](03-workload.md) built them: its own subnet, closed to the rest
  of the estate at the hypervisor, an image without the overlay, and a
  taint. A pull request's code shares a kernel with other pull requests'
  jobs and with nothing of the estate's. It is a fourth machine, 8 GiB;
  the three trusted workers are left as they are, because the third is
  the spare the site's capacity rule requires and not surplus.
- **A zone's machine is not a worker to the capacity rule.** Its room is
  not room the site's own work can use, so it is left out of what the
  workers hold.
- **A job names its pool and the estate names the site.** A job on the
  estate's runners says which site it runs for, and a pull request's job
  has none: it is the repository's work. So the estate sets a variable on
  the repository saying which site hosts the pools, and a job asks for
  `pr-<pool>-` and that. Moving the pools to another site is that value.
  Work that is a site's own - a converge, a test against it - still names
  its site and can run nowhere else.
- **No overflow between sites, and how there could be.** A job asks for one
  named set, and each site registers its own, so one site's pull-request
  work cannot spill into another's spare room. A job can ask for a group
  of runners and not a set, and both sites' pools could join one; how the
  platform spreads work across sets in a group has not been looked at, and
  the guard on pull-request jobs refuses a group today because a group
  cannot be identified as a pool can. The route for a second site, not
  built toward now.
- **The pools' group takes any workflow**, because a pull request runs
  its own copy of a workflow from its own ref and no list of workflows at
  a branch can admit it. It is held to the estate's repository, and
  allowed only while nothing but the pools joins it.
- **A proof of each pool goes first, and nothing waits on it.** One small
  job in each pool, made for this, that tries the pool from inside: that
  it takes work, reaches a host declared for it, and is refused a host
  nobody declared, the cluster's own API and any token of the cluster's.
  No job that existed is moved yet. The first choice of three existing
  jobs was wrong: one of them feeds a check a merge is held to, so a pool
  that did not work would have held every merge, with nobody able to pass
  the checks by. The rest follow once the proofs have been seen to run and
  what a runner uses has been read off the machine.
- **Four jobs stay on GitHub's runners.** Three reach anything by design,
  each with its reason written down, and could run under no list. The
  fourth is the clerk's reading, the one pull-request job that holds a
  secret worth taking.

**What the isolation is and is not (looked at 2026-10-13, with the pools
built and no job yet moved).** The zone's machine is closed to the estate
at the hypervisor, and it is still a member of the cluster: to join, it
speaks to the API server and carries the pod network. So the walls hold a
job inside its container. A job that got out of its container would hold
that machine's credential in the cluster and sit on the pod network for as
long as it ran, and the machine outlives the job. Enough for who can run a
pull request's code today - the operator, the estate's Apps, and a fork the
operator lets - and not for code nobody has vouched for. Not verified here:
whether a machine that has been taken can pass for another pod to the
network's policy.

**The target: a hot tool, used once and thrown away (concept, 2026-10-13,
not built).** The operator's, in three parts that fit together:

- **Everything a job needs is already in the runner.** Most of a pull
  request's jobs begin by fetching their tools, which is the only reason
  two of the three pools reach a package registry at all. Built into the
  runner's image, a job starts at once and needs the source control and
  little else: the lists shrink, and the pools with them.
- **A runner is waiting before the job arrives**, not started when it does.
- **The machine is thrown away after every run**, not only the runner. A
  runner is already made new for each job; the machine under it is not.
  The operating system here is read-only, so everything a job could leave
  is on one partition, and wiping that and starting again gives the machine
  back as it was built. That closes a job lying in wait for the next one.
  It does not close what a job that got out can do while it is still
  running.

**Decided 2026-10-13:** a job that gets out of its container is a threat
to be covered before a pull request's own jobs move, so this is built
first. Every job gets a clean machine: the wipe is after every run. The
tools are built into the runner's image. And the throwing away is the
sweeper's. The estate already has a role that collects what is finished
with; the operator: "we have the garbage / refuse collector / sweeper. we
don't need a new role."

To work out before building: a wiped machine has lost its copy of the
runner's image and would fetch it again before the next runner is hot. The
operating system can carry images in its own boot image, where a wipe does
not reach; whether that suits this version and how the zone's template is
built has not been looked at.

**The light checks moved onto the pools (2026-10-15).** The scans, the lint,
the spelling and the plan run in the estate's pools, on the untrusted worker
that is put back after use. What holds them is the pool's network, so the
agent that fails to start on one of GitHub's runners in eight (#725) no
longer decides whether they are held. The heavy lanes - the Go and OpenTofu
tests, the ledger, the invariants, validation, vetting, the JavaScript tests,
code scanning and the dependency review - stay on GitHub's runners, by the
operator's decision: the untrusted worker fits two runners at once, and
those lanes would queue behind each other for longer than they run. So the
runner check stays loosened for them, and #725 stays open for them.

**A lifeline to GitHub's runners when the site is full (concept,
2026-10-15, not built).** The operator: "If we're at 110% and batch has NO
pressure relief then things start failing. What if then, and only then we
start routing traffic to GitHub compute to get these super stale jobs off the
books? That said they have to be securely run." Securely run is the rule
that a job may go to GitHub's runners only if it would be safe there anyway,
with nothing to steal and nothing it writes trusted by anything after it. So
work that holds a credential of the estate's - a converge, the integration
runs - never goes; it waits, and says so. The first work that can go is a
pull request's checks. A job's runner is chosen when it is queued and the
pools do not spill over by themselves, so what routes is a small job in front
that reads how far behind the pools are and hands the jobs after it their
runner, in one more form the guards would learn beside the nightly one. The
threshold decides it, and wants the queue's history that the nightly runs
begin to keep. Not built because nothing can use it yet: today the only work
that waits under pressure is work that may not leave.

**The hot tool is not built.** The operator's meaning, said again
2026-10-14 because the record had begun to blur it: "a pod READY to go with
everything installed and which can INSTANTLY take work." A runner that has
its tools and is made when the job arrives is not one. Measured after a
machine was put back: the pools' proofs waited about seventy seconds to be
picked up, with their tools already in the image. What has to be true, and
is not yet:

- **A runner is waiting before the job arrives.** Every pool makes its
  runners on demand today. A waiting runner reserves its memory while idle,
  and the zone's machine holds about three at what a runner asks for now, so
  this is sized from what the jobs are measured to use under load.
- **There is a waiting runner for every job of a push**, or the ones past
  the first few wait as they do now. That is the swarm, below.
- **The image is on the machine before anything asks for it**, which once
  machines are put back means it is in the snapshot they are put back to.
- **A machine that was just put back has its runners waiting again before
  work is sent to it.** Starting cold and registering takes time, and a job
  that arrives in it waits.
- **Everything a job fetches is in the image.** Still fetched: the Go
  modules the tests compile against, the hooks `pre-commit` installs for
  itself, and `pnpm` with what it installs.
- **It is measured.** The time from a job being queued to its first step
  running, per pool, where the operator can see it. Until that is on a
  dashboard, "instantly" is a claim.

**The tools are in the runner (built 2026-10-13); this is one part of the
above and not the whole.** The pools run an image
of their own, `.github/pull-request-runner-image`, and not the converge's.
It holds Go and Node where the setup actions look before they download, and
every locked tool a pull request's job takes, installed by
`scripts/take-delivery.sh` from the lock like anywhere else. It holds none
of what reaches the estate. No job changed to use it: the steps that
install stay where they are, and `take-delivery.sh` now records what it
delivered and does not fetch it twice, so on this image they find their
tools and on any other runner they install them as before. A build may
read files from outside its own directory when its work order names them
(`reads`), which is how the installer and its lock reach this one without
being copied into a layer.

Not in it yet, and still fetched by the jobs that use them: the Go modules
the tests compile against, the hooks `pre-commit` installs for itself, and
`pnpm` with what it installs. Each needs a file of the repository in the
build, which `reads` now allows. Not done either: taking the package
registries off the pools' lists, which waits on those three.

**A swarm for a moment (concept, 2026-10-13, not built).** The operator:
"you open the draft PR within 2 minutes of an expected draft elevation.
elevation happens and BAM 20 jobs are picked up ASAP and finish in 30
seconds. Then the extra capacity can go right back to Valheim or whatever."
So: something says a pull request's checks are about to be wanted; enough
runners for all of them are made ready, on capacity borrowed from work that
can spare it; the checks run at once and together; the capacity goes back.

What stands in the way, to be designed and not assumed away:

- **The memory has to come from somewhere real.** The hypervisor has none
  unspoken for, a machine's memory is fixed while it runs, and the kubelet
  counts what it has once, at boot. Lending is therefore a machine stopped
  or made smaller so that others can be made, and given back the same way:
  minutes, not seconds, which is what the two minutes of warning are for.
- **A pull request's code cannot borrow a machine the estate trusts.** The
  borrowed capacity has to become zone machines, not room on a worker.
- **Machines made for the swarm and unmade after it are the thrown-away
  machine above**, made from the template and never used twice. The two
  ideas are one design: this is where they meet.
- **What says "soon".** Today a pull request's checks run on every push,
  draft or not, so there is no moment of elevation they wait for. Either
  the warning is its own signal, or the checks move to elevation.
- **What makes and unmakes machines.** Epoch 05 adopts a tool that does
  exactly this for the cluster's machines; a pool that grows from nothing
  when work is waiting and shrinks to nothing after is its ordinary use.
  That, before anything written here.

### Rejected: three zero-context personas on every pull request

**Chose:** two narrow jobs where the absence of context is an advantage.
**Rejected:** parallel security, quality and architecture reviewers on each
pull request.
**Because:** correctness in this repository is substantially contextual, so a
reviewer without the records is confidently wrong about things that were
decided deliberately. Three examples, all current:

- IPv6 disabled at the stack reads as weakening a host. It is the fix for a
  total overlay outage.
- `insecure = true` on the hypervisor provider reads as a glaring hole. It is a
  recorded deferral whose trigger is a trusted certificate.
- A routing rule at priority 5200 reads as arbitrary. Its priority is the
  entire fix.

Two of those three are wrong findings, and wrong findings are expensive here
specifically: the operator relies on the checks because they are not in a
position to adjudicate a code claim from the diff. A reviewer that is
confidently wrong a third of the time inverts what makes the lanes valuable.

Two further objections come from rules this repository already has. **Each
check has exactly one owner**, and three personas overlap Semgrep, Trivy,
CodeQL, Checkov, TruffleHog, Zizmor and Super-Linter without owning anything.
And a deterministic scanner that is wrong is wrong the same way every time, so
it can be tuned or exempted; a model is wrong differently on each run, so no
suppression list is possible and a change in its output cannot be
distinguished from a change in the code.

### The inspector owns attestation, and `scripts/attestation` is deprecated

_Neither program is left. The sensitive-path gate retired on 2026-12-19 and
the inspector, whose one verb was `tally`, on 2026-12-22: nobody read it, and
the checks refuse what it listed (#1069; epoch 16, decision 16). Both are in
the history, and an inspector that explains a change starts from this section._

**Chose:** the sensitive-path gate moves into `scripts/inspector` as a verb.
`scripts/attestation` is deprecated and removed once it has.
**Because:** they are one role in two programs, which is the bloat this estate
refuses everywhere else. The decision below kept the gate "a role rather than
an identity" and named the trigger that would change that: a second job. That
job exists - `tally` reads a change and reports what it takes away, and has been
running on every pull request since it landed. The trigger fired.

The operator's framing settled it: "We're de-bloating and that includes
redundant roles." Two zero-dependency Go programs, both acting on a pull
request, both the internal party that inspects before work may be covered up,
is eleven subprocess helpers wearing a different hat.

**The constraint that makes this safe, and it is not incidental.** The
attestation half must keep working when the vendor does not. So the inspector
has verbs that need no model and no key at all - `tally` today, `attest` when it
moves - and only `explain` reaches a vendor. Merging the gate into the inspector
must not make the gate depend on anything metered, or a merge would wait on a
quota. This is the same rule as "the vendor must never become a merge
dependency", one layer down: it now constrains the program's shape rather than
just the workflow's.

**What does not change.** No machine may resolve a conversation, including this
one - the inspector writes, a human resolves. The conversation stays keyed to a
digest of the sensitive part of the diff. Nothing blocks on a state only a human
action can clear. Those are the same four constraints the section below lists,
and moving the code does not touch any of them.

**The identity question follows the code, not the other way round.** Once the
inspector owns the gate and `explain` gives it something to say that a reviewer
did not already know, it wants its own App - scoped to `pull-requests: write`
and nothing else - so its actions are attributable and its permissions are its
own. Until then it posts as `github-actions[bot]`, which is what it does today.

### The inspector is a role before it is an identity

The sensitive-path gate has been called the inspector since the naming was
settled - the party who signs off before work may be covered up. Today it is a
step inside a workflow, posting as `github-actions[bot]`, and the question
raised was whether it should become an agent of its own whose only job is to
seek out sensitive changes and flag them.

> **Superseded.** The trigger this decision names has since fired, and the
> decision above replaces it. Kept because the reasoning is still the reason,
> and because a decision that was reversed is worth as much as one that held.

**Chose:** keep it a role for now, and record the trigger that would make it an
identity.
**Because:** the separation that matters already exists. The party that writes
the code is `fensberg-claude[bot]`; the party that flags it is
`github-actions[bot]`; and the party that acknowledges it must be a human,
which `scripts/attestation` refuses to let any machine do. Three distinct
parties, enforced rather than agreed. A dedicated App would make that legible
and let its permissions be scoped to `pull-requests: write` and nothing else -
which is worth having, and is not worth a second private key and a second
credential to rotate while the gate has one job and does it.

**The trigger is a second job.** An inspector that only opens attestation
conversations is a workflow step with a nice name. An inspector that also
answers "what changed in this diff that a human would want to know about" -
reading the change rather than matching a path - is a different thing, needs a
model, needs spend bounded like every other metered vendor, and should carry
its own identity so its actions are attributable and its permissions are its
own.

That second job is what this epoch is for. Until it exists, giving the current
gate an identity is ceremony: it would change who the comment appears to come
from and nothing else.

**One thing to carry across when it does happen.** The rule the attestation
enforces is that no machine may close a conversation. An inspector agent must
be held to it too - the agent that raises a concern must never be able to
resolve it, or the whole gate becomes one party talking to itself. That is the
same reasoning that stops Claude approving its own pull requests, applied one
layer down.

### The reviewer is reserved for epoch pull requests

**Chose:** run the clerk on `epoch/**` → `main` only.
**Because:** the cost is per-run and metered, and a small pull request does not
need an independent reader. The epoch pull request is where a lot of work
lands at once and where a second reader is worth paying for.

### Issues, never a branch

**Chose:** the planner opens issues; neither role commits.
**Because:** an agent that writes code here without reading the records
produces work that fails the gates and, worse, work whose reasoning is never
written down. That was demonstrated rather than assumed: a first attempt at
this integration arrived as a pull request that failed six lanes including
three security scanners, because it did not know that new logic goes in Go,
that workflows are a protected path, or that the estate pins what it runs.

### Spend is bounded like every other metered vendor

**Chose:** `timeout-minutes`, a `concurrency` group, bounded retries, and a
schedule no more frequent than the question needs.
**Because:** this is a metered API reached from a scheduled job, which is the
shape the building code already governs. The endpoint also has to be declared
in `scripts/approved-suppliers.yml`, because egress is deny-by-default and one
file answers what this repository may call out to.

### Two programs, split where the lever is

**Chose:** `scripts/clerk` and `scripts/inspector`, as separate modules.
**Rejected:** one program with four verbs.
**Because:** the two halves differ in the only way that matters here — whether
they can stop anything. The inspector sits in the merge path and its output is
attached to a gate. The clerk is an outside party with no lever at all. The
operator's own framing settled it: an external reviewer "has no business
stopping anything", and its value is "yeah I looked at it, these are some
things I would do different, k bye".

The first draft bundled them on the `gatehouse` precedent, which combines three
responsibilities into one program. That precedent does not apply: gatehouse's
three share a _subject_ — the perimeter of the estate — while these four share
only a _technique_, which is how a utility library ends up wearing a role's
name. And this repository already argues against it structurally, with no root
module and one module per program, so that one program's dependency is not
every program's. A defect in the clerk's issue-filing has no business shipping
inside the binary standing in front of a merge gate.

### A second opinion, not an audit

**Chose:** the clerk reads the code and writes **its own account** of what it
does, without ever seeing our prose.
**Rejected:** giving it the claim and the code and asking where they disagree.
**Because:** a contradiction-hunter is an accusation engine, and every
accusation engine has false positives that cost real time to dismiss. This
record already rejected persona reviewers for exactly that reason — wrong
findings are expensive here specifically, because the operator relies on the
lanes rather than adjudicating a code claim from a diff.

Inverting it removes the failure mode structurally rather than filtering it. A
stranger's description of what the code does cannot be "wrong" in the corrosive
way a contradiction claim can, because it is not asserting that anything is
broken. Where it misreads the code, the misreading _is_ the finding — a
no-context reader getting it wrong is a signal about the code or its naming,
which is most of what the handover audit exists for anyway.

It also collapses two roles into one operation. The inspector's per-file
explanation already is this, pointed at a diff; the drift account is the same
thing pointed at a directory. One engine, two callers.

Anchoring is why the ordering matters. Hand a model the claim and the code
together and it will find agreement, because the claim primes it to look for
agreement. The clerk never sees the claim.

### Handover, not forkability, and not export

**Chose:** the clerk's verb is `handover`.
**Because:** `tests/go/repo/forkable_test.go` checks a _property_ by pattern —
no real names in the tree — and names it accurately. The clerk's job is the
_reading_: can the next party run this without us. The construction word for
that is a handover, the pack of drawings, manuals and as-builts given to
whoever was not there. "Export" was considered and reads like a data-export
feature. The building code's test keeps its name; renaming an established
component is its own piece of work.

### The clerk posts a COMMENT review, and permission cannot express why

**Chose:** the review event is hardcoded to `COMMENT`, with a building-code
test that fails if `APPROVE` or `REQUEST_CHANGES` appears in the clerk's review
path.
**Because:** the obvious instinct — a defanged approval — is a trap. **An
approval from a properly configured GitHub App counts toward branch
protection.** It is the standard trick for auto-approving Dependabot. Only
`github-actions[bot]` approvals are ignored, and building on "GitHub happens to
ignore this identity" is exactly the kind of load-bearing implicit behaviour
this estate has been burned by. `REQUEST_CHANGES` is worse: it blocks the merge
until a human dismisses it, handing the outside party both a lever and a
deadlock in one call.

The second instinct was also wrong, and is worth recording because it looks
right. A pull request is an issue, so `issues: write` ought to permit a comment
on one while making approval impossible. **It does not.** GitHub does not split
them: commenting on a pull request and reviewing one both sit under the Pull
requests permission. There is no grant that says "may comment, may not
approve", so the guarantee has to be code plus a test plus a repository rule,
not a permission wall.

The repository rule is the backstop and is now on: **Require review from Code
Owners**. With `CODEOWNERS` naming one human, no App approval can satisfy
`main` regardless of what any program does.

### The vendor must never become a merge dependency

**Chose:** when the model is unreachable, rate-limited or unkeyed, the
attestation conversation still opens, carrying today's static reason from
`.github/sensitive-paths`.
**Because:** the inspector improves a gate that blocks merging. A metered
third party sitting between the operator and a merge is precisely the deadlock
`sensitive-paths.yml` already warns about in its own header, and it would be a
self-inflicted one. The explanation is an enhancement to the gate, never a
precondition of it.

This is also what makes a free-tier rate limit a non-event: a 429 is
indistinguishable from unreachable, and both degrade the same way.

### Per-file conversations, and the defect they repair

**Chose:** one attestation conversation per sensitive file, each carrying a
plain-language explanation of what that file's change does, on pull requests
targeting `main`.
**Because:** this was asked for as readability and turns out to fix a real
defect. Today `sensitive-paths.yml` takes **one** digest across every sensitive
file and anchors it to `paths[0]`, so touching any one sensitive file
invalidates the acknowledgement already given for all the others. Per-file
digests make each acknowledgement stand or fall on its own file.

The rule listing then disappears on its own. It exists only because one comment
had to account for files it was not attached to — which this record already
identified as an anchor's job being done by prose.

Measured before scoping it: over the last twenty merge commits on `main`, nine
of ten touched at least one sensitive path, between one and six files each. So
this is a handful of conversations per pull request, not a wall. The digest
doubles as the cache key, so a push that changes nothing sensitive regenerates
nothing.

Scoping to `main`-targeting pull requests carries a security argument as well
as a cost one: a `pull_request` run from a fork receives no secrets, so a key
in this workflow would either leak into fork-triggered runs or make the gate
fail on them. In-repo branches only sidesteps that. It is narrower than it
sounds in the other direction — most pull requests currently target `main`.

### The free tier, and the rule that makes it free of cost as well as price

**Chose:** two Google accounts, two projects, neither with a billing account
attached; two keys at `op://homelab/source-control/{clerk,inspector}-bot/llm_key`.
**Because:** the operator's constraint was "either free or it isn't happening",
and free here is the better design rather than a concession. With no billing
account the estate's rule about bounding metered spend becomes structurally
true instead of enforced by `timeout-minutes` and a concurrency group — the
worst case is a 429, not an invoice, which matters when a vendor elsewhere
already holds the card.

Rate limits are **per project**, not per key, so two keys in one project would
let a clerk sweep silently eat the inspector's day on exactly the pull requests
where the blurb was wanted. Separate projects mean the roles cannot starve each
other; budgets are further per-model within a project, so the clerk's sweep
cannot eat its own review budget either.

The price of free is that content is used to improve Google's products, where
a paid tier's is not. Here that costs nothing **because everything sent is
already world-readable** — this is a public repository, and the estate keeps
secrets out of git by construction with a test enforcing it. Same shape as the
state-encryption argument: the material is worthless to whoever obtains it.

**That holds only while the input is restricted to what is already public**, so
it is building code rather than a caution. Both programs read from git and
nothing else. The moment either reads a rendered config, a run log, `talosctl`
output or anything off the Sterilize path, the data term becomes real. A test
enforces it, because the whole "free costs us nothing" argument rests on it.

### Under consideration: code scanning as the output surface

Not decided. SARIF uploaded to code scanning renders findings inline with a
dismiss control and three structured reasons, and dismissing resolves the
conversation. Three things recommend it for the clerk: dismissal reasons turn
this record's acceptance test from a judgement call into a count, because
_false positive_ versus _won't fix_ is exactly the split between "the clerk was
wrong" and "the clerk was right and we chose not to act"; alerts close
themselves when a finding stops appearing and reopen by fingerprint if it
returns, where an issue must be closed by hand; and the upload uses the
workflow's own token with `security-events: write`, attributed to the tool name
in the SARIF, so the clerk App keeps its narrow grant.

Two costs. It puts prose-drift findings in the security tab beside CodeQL,
Semgrep and Trivy — distinguishable by tool name and severity, but it dilutes a
surface that currently means "security". And code scanning results must stay
**out** of `main`'s required checks, or the outside party quietly acquires the
lever this whole design removes. They are not in there today.

Not for the inspector: its conversation is digest-keyed and deliberately
refuses machine resolution, which dismissal semantics would collide with.

### Evidence on whether the clerk earns its place

This record's acceptance tests decide whether either role stays, and the
evidence has so far been recorded only when it went badly - #233 is a whole
issue about the clerk's first real finding being wrong. Kept one-sided, that
judgement would be made on a biased file. So both outcomes go here.

**A hit, on #245.** The clerk read a comment on the runner scale set that said
"CPU is a request only" and reported that the account described requests and no
limits without singling CPU out. The statement was true and the finding was
still right: nothing in that spec carries a limit, so naming CPU read as a
contrast and implied memory did. A reader with the context skims that; a reader
without it cannot, which is the whole argument for the role. Accepted and
rewritten to say neither carries a limit and why the two reasons differ.

That is the design working exactly as the "second opinion, not an audit"
decision above describes: the clerk was not asserting a defect, it was
describing what the code says, and the gap between that description and the
prose was the finding.

**Three misses in one run, on #275, and one of them was the harness lying to
the model.** The worst run so far: three findings, none of them right.

The first was a plain misreading. `if role != "control-plane" || isDatabase()
{ continue }` was reported as skipping non-database pods on control planes,
which is the one case it collects - both clauses are false there, so the
disjunction is false and the loop does not continue. A boolean read backwards.

The other two share a cause worth writing down, because it was not the model's
fault. `handoverPrompt` opened with "You have just cloned this repository",
while the workflow hands the clerk **only the files one change touched** - and
says so in its own comment two steps earlier: "The clerk reads the change, not
the repository". So the model was told it held a repository and given a diff,
and then reported that a helper was undefined (it is in the next file of the
same package) and that a file did not exist (it does; it landed in #271).

**A prompt that misdescribes the input produces findings about the input.**
Both of those are the model reasoning correctly from a false premise it was
handed. The earlier rule about claims the account cannot see was already in
the comparison prompt and did not help, because handover is a different prompt
and its premise was the thing at fault.

What changed: handover now states what it is actually looking at and names
three things that are never findings - that something does not exist, that
something is undefined because its definition was not shown, and that a
cross-reference is wrong. The blind prompt gained a requirement that a
control-flow claim be traced on one concrete input first, naming boolean
conditions as where this goes wrong.

Scored honestly, that is one hit and four misses across the runs recorded here.
Not yet a verdict - the fixes for three of the four are prompt changes whose
effect can only be seen by running the model again - but the trend is the thing
this section exists to measure, and it is not currently good.

### A finding nobody can see, which the silence rule turned into no signal at all

Found on #277, which produced two findings and gave the reader nothing: no
comment, and no report visible anywhere on the pull request. Four theories were
wrong before the right one, and the wrong ones are worth listing because each
was plausible.

Not the clerk failing to run - it ran, both passes, both SARIF uploads
succeeded. Not the patch file being read as source, which was the first guess
and was wrong because the operator had already applied the patch, so
`clerk.yml` was genuinely in the diff. Not a fingerprint problem: `fingerprint`
already excludes the line number so an alert survives moving, and the two
alerts differed because they named different steps. Not `keep` letting through
a path that was not read, which it already refuses.

**The cause is that GitHub renders a code scanning alert on a pull request only
when it falls inside the diff.** The clerk is handed the files a change touched
and reads them WHOLE, so it regularly finds things on lines the change never
went near - here, an upload step 200 lines below the permissions block that was
actually edited. The alert was created, is open, and appears nowhere a reviewer
looks.

That was survivable while the clerk still posted a count, because the count
said "go and look". **Removing the count removed the only signal those findings
had**, which makes it a regression introduced by the change one section below
rather than a pre-existing gap.

The fix is a qualification rather than a reversal. The clerk now asks GitHub
which lines the pull request displays (`/pulls/N/files`, hunk ranges rather
than added lines only, since context lines render too) and comments **only**
about findings that fall outside them. Findings on changed lines stay silent,
because those are inline on the diff and repeating them is the redundancy the
rule exists to remove. If the diff cannot be read at all, every finding is
treated as unseen and said so - a comment too many costs a line, and being
wrong the other way costs a finding nobody ever reads.

Worth stating as a general shape: **a rule about not repeating yourself is only
safe while the other copy is actually visible.** Nothing checked that, and the
first version of the rule assumed it.

**And the finding itself was false**, which makes five misses. It reported that
`ref` and `sha` in the SARIF upload steps are "duplicate parameters directly
underneath the `with` block, which will be ignored". They are inside `with`, at
the same indentation as `sarif_file` and `category`, and both are documented
inputs of `github/codeql-action/upload-sarif`. The model appears to have seen
the same two keys in two sibling steps and read repetition across steps as
duplication within one. Its dismissed twin, alert 29, is the same claim about
the other step.

Scored honestly: **one hit, five misses.** The prompt fixes for four of them
have not been through a run yet.

### The clerk is silent when it has findings, and this took two goes

The operator's rule, stated plainly the first time: **zero findings gets a
comment, more than zero gets silence.** The alerts are the report; a comment
beside them is a second count to reconcile against the first.

The first implementation kept a comment for N > 0 and merely stopped it listing
the findings, then wrote a paragraph into the source justifying the receipt that
survived. That is substituting a design argument for a decision somebody had
already made, and it was noticed the next time the clerk ran: a comment reading
"1 snag(s)" beside three alerts, which also reads as a disagreement it is not -
snag found one, handover found two, and handover has always run without `-pr`.

Zero findings still speaks, and must: a clerk that read the change and found it
sound has to be distinguishable from one that was skipped. The only thing that
survives into the N > 0 case is a caveat, alone and with no count, because a
partial reading is a fact about the clerk that no alert carries.

`TestTheCommentIsSilentWhenThereAreFindings` and
`TestTheCommentCarriesNoCountWhenItSpeaksAtAll` hold it. Both were checked by
reverting the behaviour and watching them fail, since the mutation ledger
cannot reach Go source.

**A miss, on #254**, and a mechanical one rather than a judgement error. It
flagged `tests/mutations.yml:148`, a line reading `# context that does not
exist either`, as commentary unsupported by the account. That line is _data_ -
one context line of a deliberately unappliable diff, carried inside a YAML
block scalar as the payload of a `create:` entry.

The cause is in `strip.go` and the file predicts it in its own words. YAML goes
through `blankLines(body, "#")`, a line-prefix stripper, while `splitGo` exists
because "a regular expression over `//` finds the comment and also finds the
one inside a string literal and the one inside a URL. The parser cannot make
that mistake." Every non-Go language took the weaker separation knowingly, and
this is that trade arriving. Filed rather than dismissed, because a false
positive in a role whose value rests on being trusted is the expensive kind.

**A second hit, on #265**, and the most useful one yet, because it caught a
defect introduced by a change that was itself a fix.

That pull request replaced a `filepath.Walk` with a loop over git's tracked
set. The walk propagated read errors; the replacement wrote
`if err != nil { continue }` with a comment explaining the one benign case - a
tracked file not on disk, which is a deleted-but-staged state. The comment was
true of that case and of no other, so a permission problem or an I/O error
became a file quietly not searched, in a guard whose entire job is searching
files.

The clerk's wording was "ignores any read errors silently, hiding potential
access issues". It had not been told the walk propagated them and did not need
to be; reading the code as written was enough. That is the "no context is an
advantage" argument working literally - the context here was _the intent of the
fix_, and holding it is what made the weaker error handling invisible to the
person writing it.

**A third miss, on #267, and the most instructive of the three** because its
stated reason was wrong and it was pointing at something real anyway.

It flagged a comment narrating what an earlier version of a loop had done,
because "the account does not describe this". That is rule 1's silence case
wearing rule 3's clothes - an account of the current code cannot confirm a
claim about a previous version, and neither could contradict it.

But the comment deserved deleting. It cited "the first version of this loop"
and "the filepath.Walk this replaced", both of which are intermediate commits
on a branch that squash-merges into one - so it pointed at evidence no future
reader can ever look at. The house style narrates history constantly and
correctly, and the difference is that it cites things that survive: a real
teardown, a real apply, a pull request number. This cited an autobiography.

So the finding was rejected on its reasoning and acted on anyway. That is
exactly the design's own claim arriving literally - "where it misreads the
code, the misreading is the finding" - and it is worth a column of its own,
because scoring it as either a hit or a miss loses what happened.

**The running count matters more than either.** Two accepted, two rejected, and
one rejected-but-useful is not yet an answer to "is this decorative", and the
honest way to reach one is to keep scoring every column rather than only the one
that confirms a prior.

The shape is a better signal than the ratio. **Every hit was prose or error
handling that a reader holding the intent skims past** - a comment claiming CPU
was a request only, a swallowed error class. **Every miss was the same
mechanical shape**: something the account could not see, reported as though it
had been contradicted. Three of those now, in three different disguises, which
is why the fix moved from forbidding a phrasing to requiring the finding to
quote both halves of the contradiction it claims.

The rule that fell out of it, and it generalises past this role: **hardening a
prohibition can move a failure rather than remove it.** Rule 1 stopped the model
saying "the account is silent" and the same finding came back as a manufactured
contradiction. Forbidding the wording renamed the failure; requiring evidence
attacks it.

### A false positive is prompt feedback before it is a bug report

**Chose:** every wrong finding gets read for what it says about the prompt, and
the prompt is refined in the same change that records the miss.
**Rejected:** filing a code fix and waiting.
**Because:** the operator's instruction, and it is the better lever. The first
response to #255 was an issue proposing that `strip.go` parse YAML properly.
That is correct and it is slow, narrow, and leaves the model making the same
class of mistake in shell heredocs and sample payloads meanwhile.

Reading the finding instead showed something more useful: the prompt **already
forbade** what the model did. "If the account is silent on something the
commentary claims, that is not a disagreement" was the last sentence of a
paragraph, and the finding it produced was "the commentary mentions X, but the
account does not mention any such context" - the silence case restated as a
report. A rule at the end of a paragraph is a rule a model skips.

So the rule became numbered, capitalised, and given the exact sentence to
delete; "does not support" became "CONTRADICTS", because the weaker verb
invites the very finding the rule forbids; and a second rule was added for the
thing the prompt had never mentioned at all - that what arrives labelled
"commentary" was separated mechanically, so fixture data, sample diffs and
quoted output arrive looking like prose. The model was asked to judge data as a
claim and did so reasonably.

**What this cannot be tested for, said plainly.** A prompt's effect is only
observable by running the model, and this repository's tests are hermetic, so
there is no unit test that proves this refinement works. The evidence is the
next run over the same file, and it belongs in this section rather than in a
green check. A test asserting the prompt contains the word "CONTRADICTS" would
be a change detector wearing a guard's clothes.

The parser fix in #255 stays open. Prompt and stripper are different layers and
the durable answer is both - but the prompt is the one that generalises to
every language the stripper handles badly, and it costs a paragraph.

**Two more misses, on #555**, one shape. Both quoted a claim and a statement
that agree: a comment summarising what `refreshMachinesArgs` does beside the
account's description of the flags that do it, and a comment naming
`-refresh=false` as the flag that matters beside an account saying the
function returns it. The both-halves requirement was met and did not help,
because both halves existed; what was missing was any conflict between them.
Answered with a requirement rather than a rule, as this section's own history
recommends: a finding must now say why both cannot be true at once. Both were
on lines the pull request did not change, which is also why they surfaced as
alerts with nowhere to appear on the diff.

### The clerk ran the code it was asked to read (#409)

On `issue_comment`, `clerk.yml` runs from the default branch with repository
secrets, whoever wrote the pull request being discussed. It checked the pull
request's head out as the workspace, ran `./.github/actions/versions` and
`go build -C scripts/clerk` from that checkout, and gave the binary the clerk
App's private key. Its `if:` requires the **commenter** to be a collaborator,
which is a statement about who asked, not about who wrote the code - and the
clerk exists to read other people's work. An owner typing `@clerk snag` on a
stranger's fork ran the stranger's code holding a credential that mints tokens
for this repository. Egress was blocked, but `api.github.com` was allowed, and a
comment is enough to publish a key.

CodeQL said nothing while that checkout sat in the workflow. It raised
`untrusted-checkout` only once checkout moved into a shared composite action
taking a `ref` input, where it could no longer see any caller's condition. The
finding was right about the class and wrong about where the danger was, and it
was worth reading rather than dismissing.

**The fix separates what runs from what is read.** The workspace is the commit
the workflow runs from, so the versions action and the clerk binary come from
reviewed code. The pull request is fetched into its own worktree and passed to
the clerk with `-root`; its head is checked against what the run resolved, so a
push in between is refused rather than read. The shared `checkout` and
`mobilize` actions lost their `ref` input, so no caller can point a checkout at
other code again.

Two guards hold it. `TestNoCheckoutCanBePointedAtOtherCode` allows a checkout to
be told only how much history to fetch - an allow list, so the hole cannot
return as `repository` or whatever input checkout grows next.
`TestNoPrivilegedRunPutsAPullRequestInTheWorkspace` requires a pull request
fetched in a privileged run to go into its own worktree and refuses the git
commands that replace the workspace. The second reads `run:` text and says so:
a way of moving code into the workspace it does not name passes it. The first is
the structural half.

What neither addresses: the clerk still sends the pull request's contents to a
model, so a pull request can try to steer what it reports. That is a question
about findings, which can block nothing here, rather than about credentials.

### Procurement, and a bypass that belongs to a duty (#416)

The expediter became `scripts/procurement` when writing the delivery lock
needed a home. It could not live in `security`: guards and patrols check and
never decide, and a guard that wrote the file it judged would be judging its
own work. Choosing and recording what the estate takes delivery of is
procurement's job on a real site, and the expediter was already one duty of
that role under a narrower name.

The distinction that shaped the rename came from the operator: procurement
does not hold the bypass; procurement _expediting_ does. So the duty carries
the name everywhere the permission lives - `expedite.yml`, the
`EXPEDITE_BOT_*` secrets and variable, and the `expedite-check` and
`expedite-release-due` verbs - and `order` carries none of it.
`superintendent enforce-standing-order` takes `-holder` rather than
`-expediter`, because it holds whoever the order was given to.

`TestOnlyTheExpediteDutyRunsUnderItsCredential` makes that structural. It finds
every workflow reading an `EXPEDITE_BOT_` secret rather than naming one, and
refuses any of them running a procurement verb outside `expedite-*`; it refuses
`procurement order` in any workflow at all, because ordering is run by a person
and committed through review.

The App was later named for the role - Fensberg Procurement - because it is
procurement doing the expediting, and the secrets and variable became
`PROCUREMENT_BOT_*`. The bound did not move: only `expedite-*` verbs run under
the credential, and the guard now finds workflows by `PROCUREMENT_BOT_`. Since
2026-12-22 there is no key: the workflows sign in to the App as themselves
(epoch 09), and the guard finds them by that.

The first delivery to reach the release job (#444) found three defects at once.
`gh pr merge` refuses a blocked pull request on its own side unless given
`--admin`, so the bypass was never even asked for. The release job chose pull
requests by branch name alone, and the standing-order check it relied on had
run with a holder login one letter off the App's real slug - so it judged
nothing and passed "as usual". And the "protected branches" ruleset holds the
review rule and the required checks together, so a bypass actor skips both:
the design's premise that the checks bound the bypass was false. The release
job now takes only pull requests the holder opened, runs
`enforce-standing-order` itself against the head it merges, and merges with
`--match-head-commit`; `TestEveryBypassMergeIsJudgedWhereItMerges` holds any
`--admin` merge to that. The operator then merged #444 by hand, and nothing
tagged it - the tag step only tagged what it had just merged - so the server
stayed on the old build. A delivery landing on `main` now triggers the release
at once, and the tag step releases the newest merged delivery no tag contains,
whoever merged it.

Delivery branches moved from `expediter/valheim-steam-*` to
`expedite/valheim-steam-*`. A delivery pull request open at the moment the
patch lands would be missed by the release job; there was none.

This build also produced the design rule now in `CLAUDE.md`: the lock was
designed three times while being built, and each pivot threw away working code.
Work that adds a verb, program, file kind, named role or place of declaration
starts as a proposal, and a design question found mid-build stops the build.
The rule held within the same session - two questions surfaced while the
binaries were being scoped, and both went to the operator before any code.

### The release design's last two stages are carried here

**Moved to [16](16-fast-feedback.md) on 2026-10-31,** which now owns both. What
follows is the record of what was carried, and 16 settles the question it leaves
open about who moves a pin.

From epoch 02, at its close on 2026-10-02. Production follows a pinned
version: a merge publishes a release of the platform, and a site runs the
one its line in `management/versions.json` names. The first two stages are
built. The two left are about who moves a line and how its contents are
vouched for, which is this epoch's subject - they replace the fabricator's
delivery job and procurement's `deliver`.

- **Renovate, self-hosted, with its dashboard.** The promotion pull request
  is opened on request: the dashboard lists what each site could move to,
  and ticking one opens the one-line change. Nothing is opened after a
  merge. Each application's version sits beside the platform's, a site
  carries production and staging work alike, and whether a piece of work
  follows the newest release or holds a pin is said per piece. The 4am
  standing order is re-pointed at what Renovate opens. Repository rules may
  change to fit it.
- **Releases are signed**, and Flux and the contractor verify before using
  one. Until then nothing proves that the digest on a site's line was built
  by the fabricator from `main`, or that the version written beside it is
  the one the registry holds under that digest. The digest is what runs, so
  what a site runs cannot change under it; what is missing is where it came
  from.

Not designed beyond this. It adds a tool and a workflow, so the design is
agreed before either is built.

### Under consideration: the operator's terminal is masked too

The agent holds no vault access (the privilege wall), and still reads vault
values: what the operator runs and pastes into a session. On 2026-12-04 a
node list pasted to diagnose a converge carried the site's name in every
machine's name. The wall keeps the agent from reaching the vault, and the
paste walks the value past it.

The masked action that holds a job's vault values (#970,
`.github/workflows/masked`) answers this at the source. `task kubectl`,
`task talosctl` and `task plan` run their command under `op run` with every
value the site's token reads, so what the operator sees, and pastes, is
already masked. The operator's own tools keep the unmasked form for when a
value is the point.

The operator likes it (2026-12-04). Not designed beyond this: it changes
verbs every operator uses, so the design is agreed before it is built.

## Acceptance tests

1. **The planner finds a trigger that has genuinely fired**, and the issue it
   opens is one somebody acts on rather than closes as noise.
2. **The clerk's handover audit finds a failure that
   `tests/go/repo/forkable_test.go` cannot express** — a semantic assumption
   rather than a literal name.

If either role cannot pass its test, it is decorative and comes out. A
mechanism whose output nobody acts on is worse than no mechanism, because it
looks like coverage.

### And the gap the pools were built to close is sealed

The operator, 2026-10-15: "How do we not forget to measure the heavy lanes
and to get them merged and the gap SEALED?" The epoch does not close until
all three hold, beside the two above:

1. **Every job a pull request starts runs on the estate's pools.** The heavy
   lanes - the Go and OpenTofu tests, the ledger, the invariants,
   validation, vetting and the JavaScript tests - moved only after they
   have been tried there: each is run on its pool every night (the nightly
   form in `pr-validation.yml`), and what each took and used is read off
   those nights, not guessed. Code scanning and the dependency review are
   counted with them.
2. **The runner check stops a job again.** A job on a runner that is not
   held stops, as it did before #725 loosened it, because no pull request's
   job is left on a runner where that can happen. #725 closes with this.
3. **Each pool's runner is sized from what its jobs were measured to use
   under load**, and the record says which nights the figure came from.
4. **Every job is in exactly one of two places, and a guard refuses a
   third** (the operator agreed, 2026-10-15, as the bare minimum):
   - **on the estate's runners, with its network held to what it
     declared**, and on the untrusted worker if it runs a pull request's
     code. That includes the estate's own runners on the trusted workers,
     which run only reviewed code from `main` and hold the site's vault
     token, and whose network is not held yet (#411); or
   - **on GitHub's runners, with nothing to steal and nothing it writes
     trusted by anything after it**: no secret, a token that can only
     read, no cache saved from a pull request, and no artifact a later
     trusted job takes in.

   A job that needs a credential that writes, and cannot run on the
   estate, is a defect to fix and not a third kind. Today there is one,
   the Fabricator, which builds images with a Docker daemon the
   unprivileged pools do not have and holds the token that publishes
   them; it moves with #503. When it has, nothing is left for
   StepSecurity's runner hardening to hold, and it comes out with the two
   lanes that exist to prove it works. The guard is written when it can
   pass: written first, it would hold an exception, and this estate
   does not keep a list of those.

**What GitHub gives a public repository for nothing, taken up (2026-10-15).**
No second CI vendor: CircleCI, Buildkite, GitLab and Jenkins were weighed,
and each is a second permission model, a second store of secrets and a
second source of checks for what GitHub's own Actions and the estate's pools
already do. Two of GitHub's own features are taken instead:

- **Secret scanning's push protection**, which refuses a push holding a
  credential GitHub recognises before it lands. Set from git with the rest
  of the repository's settings (#729).
- **Artifact attestations** for every image the Fabricator publishes: a
  signed record of the commit and the workflow that built it, so a digest
  pinned here can be shown to have come from here. Signed first. Having the
  cluster refuse an image that is not signed is a component of its own, and
  is decided separately.

### Compared: an agent with its permissions bypassed and a hook

[ionfury/homelab](https://github.com/ionfury/homelab), read at `150097e` on
2026-09-11, runs its implementation agent with permissions bypassed and a hook
guarding `kubectl`. This estate's boundary is structural instead: the agent
holds no infrastructure credential at all, cannot approve a pull request, and
cannot change a workflow. A hook is a guard the agent's own process could get
around; an absent credential is not there to get around. Keep it structural.

## Gotchas

- **`ListModels` reports the catalogue, not the entitlement.** `gemini-2.5-pro`
  and `gemini-3.1-pro-preview` are both returned by the free-tier key, and both
  show 0 RPM / 0 TPM / 0 RPD on the account's rate-limit dashboard. Only a
  `generateContent` call settles whether a model is actually served. Pinning
  from the model list alone produces something that 429s on first use.
- **Free-tier budgets are not uniform across a generation.** Measured on the
  account, 2026-09-03: every full Flash model — 2.5, 3, 3.5, 3.6, 3.7, 3.8 — is
  capped at **20 requests/day** at 5 RPM. The Lite models `3.1-flash-lite` and
  `3.5-flash-lite` get **500/day** at 15 RPM. Both bands share 250K TPM. That
  constraint maps onto the roles rather than fighting them: the inspector sits
  in the merge path and takes the plentiful Lite model, the clerk's sweep has no
  deadline and can afford the scarcer, stronger one across days.
- **`gemini-3.8-flash` spends thinking tokens by default.** Six prompt tokens
  and one output token cost 88 thinking tokens on a "reply with one word"
  probe; `3.5-flash-lite` used seven tokens total with no thoughts. Chunk sizing
  has to budget thinking, not just input and output.
- **`serviceTier: standard` in a response is the latency tier, not the billing
  tier.** What actually guarantees free is that the project has no billing
  account attached.
- **An epoch branch cannot be deleted, force-updated, or moved by a ref write.**
  Its ruleset carries `deletion`, `non_fast_forward` and `pull_request`
  together, so a pull request into it is the only mechanism that exists. That
  makes a stale epoch branch expensive: cutting one fresh from `main` costs a
  single ref creation, and repairing one afterwards costs a pull request whose
  head is the default branch — a degenerate shape that Super-Linter's commit
  range computation does not handle. Cut the branch when the epoch starts, not
  before.

## Outcome

In progress.

## Deferred

- **A guard against credential creep.** Agreed in shape 2026-10-05, not built: a
  verb that holds different credentials from its siblings forces a role split.
  Each verb declares what it holds, and the program's import graph proves it.
  Trigger: the surveyor and engineer split (epoch 04).
- **Anything on small pull requests.** Trigger: the epoch pull request review
  proving useful enough to be worth the cost more often.
