# Epoch 06 — Consolidation

- **Tier / path:** repository-wide
- **Branch:** `epoch/06-consolidation`
- **PR:** #
- **Status:** On hold from 2026-10-31, for [15](15-expiring-keys.md) and
  [16](16-fast-feedback.md). Not started
- **Closed:** `<date>`

## Goal

Go over the whole repository with a fine-tooth comb and remove what has
accumulated. Every other epoch adds; this one is the only one whose success is
measured in things that are gone, and it exists because a repository that only
ever grows becomes one nobody can hold in their head.

At the end, every mechanism here should be one somebody could justify out loud,
and there should be one way to do each thing rather than two that drifted apart.

## The five questions

Every file, workflow, script and check gets asked the same five things. They are
deliberately blunt, and "it works" is not an answer to any of them.

1. **Does this help?** Not "is it correct" — does it catch, prevent or enable
   something real? A check that has never fired and could not fire is
   decoration.
2. **Can this be consolidated?** Two things doing nearly the same job is two
   versions to keep in step, and that is how the OpenTofu pin drifted two minors
   between CI and the workstation without anyone noticing.
3. **Is there a flow that already does this?** The cheapest new mechanism is the
   one already running. A second container pipeline, a second version file, a
   second way to publish an image — each is a new thing to learn and to maintain.
4. **How can we reduce this while maintaining function?** The function is not
   negotiable; the amount of machinery delivering it is.
5. **What does this silently replace?** An override is not wrong for being an
   override - `core.hooksPath` buys the only interception point that runs before
   pre-commit installs third-party code, and it earns its place. What is wrong is
   an override that is total and silent, because the displaced thing then stays
   present, correct and inert, and both halves look healthy to anyone inspecting
   either one. That is how a `commit-msg` hook sat in `.git/hooks` enforcing
   nothing while `.pre-commit-config.yaml` truthfully said it was installed.

   The rule: **whatever takes a total override owns everything it displaced, and
   something must enumerate what that was.** Note where the guard belongs - the
   kustomize `images:` transformer is the estate's one well-guarded example, and
   its check does not verify the transformer, it verifies the outcome the
   transformer exists to produce. A tag reaching the cluster unpinned is a red
   build whether the transformer was misspelled, mis-scoped or deleted.

   The estate has four members of this class and guards one. See #258.

## Scope

In scope:

- **Retire "ignition" and finish the construction naming.** The verbs were
  renamed - `break-ground` replaced `ignite`, `demolish` replaced `destroy` -
  and the noun was left behind. "Ignition" still names the tier in `CLAUDE.md`,
  the title of epoch 01, and roughly 200 occurrences across 40 files including
  phase comments, workflow names and test names. One concept currently has two
  names, which is exactly what this epoch exists to remove.

  **Proposed replacement: `groundwork`.** It is a real construction term for
  site preparation and foundations, it pairs with the verb that already exists
  (`break-ground` does the groundwork), and it obscures no term of art -
  unlike `converge` and `kubeconfig`, which were deliberately kept because
  practitioners already know them.

  Deliberately not folded into other work. A rename touching forty files makes
  every unrelated diff unreviewable, and this repository's own rule is that
  renaming an established component is its own piece of work. It also has to
  wait for epoch 01 to close, because renaming an epoch while it is being
  signed off is churn at the worst possible moment.

  One instance was **not** deferred, because it was a defect rather than a
  name: `contractor -h` listed `ignite` and `destroy`, verbs the program
  rejects. Following the program's own help produced an error from the program
  itself. Fixed, with a test comparing the help against the verb list, so the
  two cannot drift again - that check is the cheap half of a rename, and it is
  worth having before the expensive half rather than after.

- **Migrate the Semgrep lane's container onto the runner-image flow.** Today
  there are two ways a container enters this repository: `.github/runner-image/`
  builds and publishes one to ghcr, pinned by digest and tracked by Renovate;
  and `pr-validation.yml`'s Semgrep lane pulls one straight from Docker Hub.
  That is question 3 answered badly. The shape is to generalise
  `.github/runner-image/` into a matrix over `.github/images/{runner,semgrep}/`
  and point the lane at `ghcr.io/<org>/semgrep@sha256:...`.

  Be honest about what this buys. It does not remove Docker Hub — the mirror
  job still pulls from it to republish. What it changes is _when_ a Docker Hub
  outage hurts: an image rebuild rather than a required check on every pull
  request. Docker Hub timed out three times in forty seconds on one run and
  failed a required check that had nothing to do with the change under review.

  One constraint that does not bend: the Semgrep lane stays on GitHub-hosted
  runners. It runs on pull requests from forks, and moving it to the
  self-hosted runner would put fork-controlled code inside the estate.

- **Retire Dependabot for self-hosted Renovate.** Dependabot is a stopgap,
  not a choice: it was what the estate could use before it had a cluster to
  run anything on. That trigger has fired, and the deferral in
  [`01-ignition.md`](01-ignition.md) records it.

  This is question 2 and question 3 in the same entry. Two dependency-update
  mechanisms is two to keep in step, and the second one already exists - the
  cluster, running Flux - so the cheapest new mechanism is the one already
  running.

  What Dependabot cannot do at all: a Flux `HelmRelease`'s chart version, and
  a digest-pinned image inside a workflow's `container:` block. Both are
  manual bumps today. What it does badly, which matters more here because it
  accumulates: it commits through GitHub's API and so never runs this
  repository's hooks, so every check a hook normalises becomes an exception
  written to accommodate a bot. `.prettierignore` exists because of exactly
  that. Renovate self-hosted runs somewhere we control, which means it can
  run the same hooks a human does, which means that class of exception stops
  being needed.

  **Found 2026-12-17: what kept Dependabot from fixing a critical advisory.**
  Thirteen advisories in the test toolchain, one critical (vite), sat open
  while Dependabot ran every day and reported "No update possible", for
  three reasons:
  1. It updates a nested package with `pnpm update <name> -r`, which pnpm 11
     does nothing with outside a workspace. A `pnpm-workspace.yaml` naming
     the root fixed it.
  2. Vite is a peer of vitest that pnpm installed without anything naming
     it, and pnpm will not update such a peer by name. Vite is named in
     `package.json` now.
  3. Vitest's packages name each other at exact versions, so none can move
     alone. Dependabot aims at the newest version, a major the group leaves
     out, so it proposed nothing, not even the 4.1 patch. #399's rule that
     majors stay out of every group was changed for this (the operator,
     2026-12-17): a named family of packages released together takes its
     majors in a group of its own, left out of the group taking everything.

  The workspace file brought Semgrep's pnpm rules with it, which ask pnpm
  to refuse a version under seven days old. pnpm waits one day instead (the
  operator, 2026-12-17): at seven, pnpm refused the vite release
  Dependabot's security update aimed at, so a package releasing weekly could
  never be fixed. Renovate still holds routine updates seven
  days, and `policy/conftest/rules/release_age` holds both waits.

  Renovate groups packages released together on its own (its monorepo
  presets), which is one more reason in this entry.

  **Designed 2026-12-22, and built one kind of dependency at a time (#1098).**
  Renovate runs every day on GitHub's runner, as an App of its own whose key
  nobody holds. One pull request holds every routine update and each run adds
  to it; a major version and a security fix each get their own, and only the
  security fix skips the seven days. There is no dashboard, because an issue
  that never closes says nothing; a run that had a problem fails instead.
  It runs from the project's own image and not its GitHub Action, which
  writes the token on a command line.

  - **It starts by hand.** `renovate.yml` runs when somebody starts it, until
    a run has been read. The daily timer comes after, with the cluster's
    watch on it.
  - **Its branches are its own (2026-12-23).** It brings a pull request up to
    date by replacing the commit, and the rule against rewriting a branch
    refused that, silently. So its branches have a rule of their own, as
    Dependabot's do: only its App makes or moves them, and every commit is
    signed. The job fails when GitHub refuses a commit.
    - **The agent may add a commit to one (2026-12-23, the operator).** What
      a refused update needs is built on its own pull request, not in another
      one and a run after it. The agent's App adds signed commits, and cannot
      make one of these branches or rewrite Renovate's commits. Nobody may
      leave a commit unsigned there, Renovate included. Renovate
      leaves a branch alone once somebody else has committed to it: it can
      only replace what is there, never add to it.
  - **No version is out of its reach (2026-12-23, the operator).** Every
    version is locked to a fingerprint where its format allows it, and
    Renovate can move both together. `task validate:updates` fails while there
    is one it cannot, and the check `validate / updates` runs it on every pull
    request. The check came in a pull request of its own, as a job with hosts
    to reach has to, and that one waited, red, until nothing was out of reach.
    Renovate reads the repository twice, with nothing held back and as it is
    set, and what only the first finds is a version
    that would fall behind with nothing said. A fingerprint
    Renovate does not see at all is found in the files. There is no list of
    versions to let off, and no setting may switch one off, but for two that
    leave nothing behind: our own Go modules, which have no releases, and a
    major version of a Go package taken in through another, which in Go is a
    different package. Left out are what
    names no version of a publisher's, a file a program renders from a version
    that is held, and this estate's own images and releases, which what builds
    them moves.
  - **What goes first:** the tools in `scripts/versions.env`, with their lock
    ordered in the same commit; the providers of the estate and platform
    roots; and the charts a bump of which is the whole change.
  - **What waits, and why, is written beside each in
    `.github/renovate.json`.** Machines and Kubernetes move with a release.
    Four charts leave something behind when they move: the digests their
    values pin, or a rendered schema. Ten tools are written down a second
    time.
  - **An update our checks refuse gets a pull request of its own, and
    Renovate's run finds which one it is (2026-12-23).** One refused version
    held up all the rest. Now, when the shared pull request is red, the run
    tries each update alone against each check that failed, if the check takes
    the tool it moves: on main, with no network and no credential. One that is
    refused gets its own pull request, which stays open and red until the work
    is done and so shows what is waiting on it (the operator), and the shared
    one is built again without it. Nothing is written down: while that pull
    request is open its update is set aside, and once it is merged the tool is
    back with the rest. If no update fails alone, the run says so, and builds
    the shared one again on main as it is.
    - **A refusal is not a failure (2026-12-24).** A run of Renovate that
      worked was red three times over: two trials that did their job by
      finding the refused update, and a lock pnpm would not write because a
      package in it was younger than our own week (the operator). A trial now
      says "passed" or "refused" as a notice and passes either way, and a
      wait is said as a notice too. Red is left for what broke, and a trial
      that broke blames no update.
    - **Why not a pull request for each update:** the twenty runners. A pull
      request that moves a tool took 199 runner-minutes, 157 of them mutation
      tests, and all of them change the same two files, so each merge would
      check the others again.
    - **Mutation tests** are not run on the pull request of an update that
      was set aside; the merge queue runs them before it lands. They are tried
      only when nothing else failed, since they fail with any test that does.
    - **Charts have one each from the start.** `workload_placement_test.go`
      refuses every chart's new version until somebody has read it.
    - **OpenTofu is the first.** From 1.13 a plan no longer says what a
      scripted step runs under, and the rule that reads it refuses a plan that
      does not say.
  - **Renovate moves its own image (2026-12-24, the operator).** It comes from
    GitHub's registry, which gives no dates, and GitHub's API lists every
    build, hundreds a day, so the seven days could not be held to it. Its
    dates and digest are read from Docker Hub, where the publisher puts the
    same image. **This is the one exception** to dating a version by whatever
    serves it: the digest is what makes it safe, since one that differed would
    not be found where the image is pulled from. It goes when GitHub's
    registry says when a version reached it.
  - **Go moved here on 2026-12-23,** every package, those taken in through
    another included, with `go mod tidy` run in the same commit. A release
    that needs a newer Go than a `go.mod` says is not proposed until Go has
    moved. Four packages have no releases, and Renovate does not look at which
    Go they need, so they have one pull request between them. When one breaks
    a check, its whole module is set aside, since what moves is one `go.sum`.
    Dependabot's entries for it left after it, with the rule that held them:
    a retirement comes alone.
  - **A new major version of a Go package is not tidied (found
    2026-12-24).** Renovate leaves `go mod tidy` out for one, whatever is
    configured, because the imports are still the old version's. The first,
    #1260, was green: it asked for the new version, imported it nowhere, and
    put the old one back from 1.8.7 to 1.4.13. No earlier update had done
    that. A guard refuses a `go.mod` that asks for what nothing imports, so
    such a pull request is red until its imports are moved, on the pull
    request itself, or it is closed.
  - **A new major version waits (2026-12-25, the operator): boring and stable,
    and not the newest.** It is taken when the old one stops getting fixes, or
    when something here needs it. #1260 was closed on that: goldmark's first
    version still gets fixes, and its second calls itself early.
  - **npm moved here on 2026-12-23,** with its lock. A package only the lock
    names is moved by making the lock again (#1233), looked at in every run
    and in a pull request of its own, since Renovate does not mix that with
    other updates. The week's wait is handed to pnpm for those too, and a rule
    holds that it is: without it pnpm's own wait of a day is all there is. A
    fix for one of them therefore waits a week, where a fix for a package
    `package.json` names does not. Dependabot's entry for it left after it,
    with the rule that held its cooldown.
  - **Every provider moved here on 2026-12-23.** Proxmox's and Talos's write
    the machines, and the plan refuses one that alters a machine until the
    site's release moves with it. A run cannot try an update against the plan,
    so those two have a pull request each from the start. A module has no lock
    of its own any more and is tested on its root's: the two had parted, and
    the cluster's module was tested on Proxmox's provider 0.114.0 while the
    site ran 0.111.1. Dependabot's entries for the roots left after it.
  - **An image a chart ships moves with the chart (2026-12-23, the
    operator).** Renovate moves the chart, and before it commits runs
    `task render-image-digests`' own program on the file: the chart is asked
    which version of each image it ships, and that version's digest is written
    beside it. Not Renovate moving each image by itself, which could put one
    ahead of its chart. A version that did not change keeps its digest, so an
    old version pointed at a new image is not carried in with something else.
    Traefik's is the first, and the storage driver's the second.
  - **A chart on GitHub's registry is dated by GitHub's API (2026-12-24).**
    The registry gives no dates, and without one a version is never proposed.
    The API at `api.github.com` says when each version reached it, to the
    token Renovate already has, so nobody new is asked. A version pushed again
    under its old number is dated again, and waits its week again: the storage
    driver's chart 0.5.13 was, sixteen days after its release.
    The rule for all of them (the operator): a version is dated by whatever
    serves the file we install. So the runner charts are dated there too, and
    not by their project's releases, and a package from PyPI or Docker Hub is
    dated by PyPI or Docker Hub: GitHub's date would be the source's, and a
    bad file uploaded today for an old release would not wait.
  - **An image a manifest, a script or a test of ours names is moved by
    Renovate itself (2026-12-24)**, its version and its digest together: the
    tunnel's connector, the exporter that watches the scheduled workflows,
    BuildKit, and the image a test holds a volume with. Quay and Kubernetes'
    registry each say when an image was put there, in a list Renovate does
    not read for it, so each is asked for that. The workstation's connector
    is the same program and moves in the same pull request.
  - **Every chart moves (2026-12-24).** cert-manager's, CloudNativePG's and
    the monitoring stack's waited for a run to make the schemas of what they
    define. A run does not: that takes a program run from the update's own
    branch, which is what a run may not do. So such an update fails until the
    schemas are made on its own pull request (`task render-crds`).
  - **Cilium and the cloud controllers move, a pull request for each family
    (2026-12-24, the operator).** Merged, a new version waits for a platform
    release, and the plan refuses one that alters a machine before it. The
    controllers' charts are dated by GitHub's API like the others, and the
    order writes the digest of the image each ships into the values it is
    rendered with. What is rendered is made again on the pull request, which
    fails until it is (`task render-cni`, `task render-cloud-controllers`).
    Talos and Kubernetes came next (below), because Talos says which
    Kubernetes it can run and nothing refused one it cannot: 1.38 was released on
    2026-12-16, and Talos 1.14 runs none newer than 1.37.
  - **A chart in a registry is locked to its fingerprint (2026-12-24, the
    operator).** The runner controller's, its runners' and the storage
    driver's were taken by version, and a version in a registry can be moved.
    Each is now a source of its own, by version and digest, as an
    application's release is, and Renovate moves the two together: GitHub's
    API gives a version's digest beside its date. The source is named for the
    chart it holds (`policy/conftest/rules/releases`), because that name is
    how the rules about the runners and the storage driver find them.
    What it costs: a chart and its values reach the cluster as two objects,
    so an upgrade that changes both may run once with the old chart, and is
    tried again five minutes later as every release here is.
  - **A version Renovate could not look up fails the run (2026-12-24).** It
    writes that beside the version and not among its problems, so a run that
    found nothing for an image said it had no problem.
  - **A fix for a vulnerability does not wait (2026-12-25, the operator).**
    The week protects against a release somebody poisoned, and a hole that is
    announced is the worse of the two. Renovate knew of the ones GitHub raises
    alerts for, which are Go and npm packages, so before each run
    `procurement vulnerabilities` looks up every version and hands it a rule
    for each fix.
    - It asks the project's own advisories on GitHub, OSV, and the list
      Kubernetes, Node and Tailscale each keep. None of them is enough alone:
      OSV has nothing for some Talos and Kubernetes releases that do have
      holes. A chart is looked up by the programs it runs, and its fix is the
      first chart that carries them mended.
    - The fix is the smallest in the line we run, and for a platform part
      the next line's as well. The tools share one pull request; a platform
      part, a provider and a chart have one each. Each says what is wrong, who
      announced it and when.
    - A version with nowhere to look is one to replace, and
      `validate / updates` refuses it. There is no list to put it on. A
      project that has a place and has announced nothing is not one.
    - A place that cannot be read fails the run at its end, after every other
      fix is proposed. So does a fix Renovate was told of and did not propose.
      A hole with no fix yet, and an announcement that is not clear about the
      version here, are said by name.
    - Each release line is judged by its own fix. One out for an older line
      says nothing of a later one, whose own may still be coming.
    - What is left: a project taken over could announce a fix that is its
      poison, which the review and the checks still stand before; and a
      package only a lock names is not looked up by this.
  - **Talos and Kubernetes move, each by itself (2026-12-24, the operator).**
    What fits together decides what can merge, and never what we are told. So
    they are not a pair: a Kubernetes our Talos runs is proposed when it is a
    week old, however old the Talos is. One it does not run is not proposed
    until it fits. A fix for a vulnerability in the
    version we have is proposed at once whether it fits or not, red and
    saying what is in its way, as below.
    - Talos writes the oldest and newest Kubernetes it runs in its source.
      The order reads them when Talos moves, into
      `scripts/carried-versions.json`; Renovate is told of them before each
      run, and `policy/conftest/rules/carried_versions` refuses a pair that
      does not fit, whichever of the two moved.
    - Three versions are nobody's to choose, and the order pins them with the
      one they come with: etcd with Talos, kustomize with kubectl, and the
      Gateway API with the chart its definitions are rendered from. Two had
      been left behind: etcd was 3.6.10 where Talos 1.14.7 runs 3.7.4, and
      kustomize 5.7.1 where kubectl 1.36.4 has 5.8.1.
    - **A site that stands keeps its Kubernetes** until epoch 05's Kubernetes
      stage is built, because a converge sends it to every machine at once.
      The plan refuses it on the pull request that moves the pin, and not only
      on the release that would carry it: merged, it would be in every later
      release of the platform, and each would be refused whatever else it
      held (`policy/conftest/rules/plan_keeps_a_sites_kubernetes`).
  - **Flux moves, in a pull request of its own (2026-12-24, the operator).**
    The order writes the digest of each controller from the install that
    version's release publishes, and the install is rendered again on the pull
    request, which fails until it is (`task render-flux-digests`). Unlike
    Cilium it does not wait for a platform release: each site's Flux reads
    `main`, and applies a new Flux to itself once it is merged.
  - **An image a chart ships is switched off by a rule, and the guard follows
    each (2026-12-24).** It moves with its chart, and proposed by itself it
    would leave that chart. So the rule stays, and passes only while every
    version it matches is moved by something else.
  - **The workflows' actions and GitHub's runner images (2026-12-24, the
    operator: next and not last).** Renovate's App may change a workflow
    file from here on, on its own branches. The vault's credential goes to
    `main` alone and the estate's runners admit named workflows as they are
    on `main`. But a workflow on a branch can write to the registry, and main
    reused and delivered what it found there, so this waited until nothing is
    reused, delivered, planned or converged onto unless main signed it (#286;
    epoch 16, piece 13). What is left: one can report a check of any name as
    passed, and cannot approve; and no site's cluster asks who signed the
    runner's image, which is pinned by digest in a reviewed change. CodeQL's
    action was pinned to a tag Renovate cannot order, and is pinned to a
    release now.
  - **An image a Dockerfile starts from moves with its version
    (2026-12-24).** The version is in `versions.env` and the digest in the
    Dockerfile, so the order that writes the tools' lock writes it as well:
    Go's and the runner's, and Node's with the checksums of its files, which
    the workstation's install script holds them to.
  - **What is left:** what waits above, `.github/dependabot.yml` and the rule
    that reads it, which go together once a run has moved an action, and a
    site's pin (epoch 16, piece 14).

- **One set of pull-request pools for the estate, not one per site.** The
  pools (`clusters/core/infrastructure/configs/pull-requests-*.yaml`) are in
  the core every site applies, so each site would run and register three
  pools of its own, named `pr-<pool>-<site>`, while a pull request's jobs
  already ask for one site's by a single estate variable
  (`pull_request_runners_site`). With one site that costs nothing; with a
  second, it is a second set of pools nobody sends work to. Sites share what
  they can: the pools, and what they need around them - the sweeper, its
  namespace and its alerts - live where that variable says and nowhere else.
  The operator's ruling, 2026-10-15: this is consolidation, not the second
  site's work. **Overtaken: the pools are deleted
  ([16](16-fast-feedback.md), decision 16).**

- **A register of every total override, against question 5.** The audit's own
  output rather than a check: each override named, with what it displaces and
  what asserts the outcome - or a declared reason it is unguarded. That is the
  shape `tests/mutations.yml` and `scripts/approved-suppliers.yml` already use,
  and it is what makes silence refusable. #258 has the four found so far.
- The workflow lanes, against question 1. Several exist because a tool was
  available rather than because a defect was found.
- The `docs/` tree, which has grown a document per incident.
- The four `task` verbs and what each actually owns.
- Duplicated constants that contract tests currently hold together. A contract
  test is the right answer when a value genuinely must exist twice; it is the
  wrong answer when the second copy could simply be deleted.

Explicitly out of scope (and which epoch owns it instead):

- Anything that removes a safety property. Reducing machinery is the goal;
  reducing what the machinery guarantees is not, and the two are easy to
  confuse when the machinery is annoying.
- Node lifecycle mechanisms — epoch 05.
- Observability — epoch 04.

## Acceptance tests

1. **Dependabot is gone**, not merely joined. `.github/dependabot.yml` is
   deleted, Renovate runs (on GitHub's runner, decided 2026-12-22: it signs in
   with no stored key only from there), and it has opened and landed at least
   one update in an ecosystem Dependabot could not reach at all - a
   `HelmRelease` chart version or a workflow `container:` digest. Both
   running at once is the state this epoch exists to end, so "Renovate is
   configured" is not the test; "Dependabot is deleted" is.
2. **A dependency bump raised by Renovate passes the Format lane without a
   human running `task fix`.** This is the accumulation half, and it is what
   distinguishes replacing the tool from re-hosting it: an update that
   arrives having run the same hooks a human's commit runs needs no
   exception written to accommodate it.
3. **Every remaining ignore entry names the condition that removes it** -
   `.gitignore`, `.prettierignore`, `.github/super-linter.vars`, and
   `approved-suppliers.yml`'s exemptions. "Never, because a lockfile's format
   belongs to its package manager" is a passing answer. Silence is not. The
   audit driving this is in [`02-abstraction.md`](02-abstraction.md); this
   epoch is where the answer has to exist for all of them.
4. **Every test double exists once.** One fake of each outside thing, and one
   builder per shape of input, shared by every test that needs it: a test says
   only what makes it different. Measured by #575, which added two config
   fields and a routes file and touched the same stand-ins again each time:

   | Double                                       | Copies when #575 merged                                              |
   | -------------------------------------------- | -------------------------------------------------------------------- |
   | A whole config, as a fixture file            | 21 (17 cluster, 4 estate), each restating every field to vary one    |
   | A site built by hand in Go                   | 30 literals across the config tests, the repo guards and the harness |
   | A binary faked on `PATH` (`tofu` and others) | 8 test files, each writing its own shell stub                        |
   | The GitHub API for a `github-script`         | 2 test files, each with its own object                               |
   | A sites map for the address plan             | the module's tests, the estate fixtures, the cluster fixtures        |

   Measured again by #643, which added one block under a site's hypervisor
   (the storage driver's token) and wrote the same five lines fourteen
   times across 13 fixture files, one of which holds two sites. Nothing
   checked that the fourteen agreed with each other, only that each still
   parsed.

   The shapes that pass: a base config plus a per-case patch, merged at test
   time - the pattern [`02-abstraction.md`](02-abstraction.md) records under
   "the config fixture corpus does not scale", now owned here - read by the
   HCL and Go halves alike; one Go builder of a valid site that every Go tier
   imports; one helper that puts a fake binary on `PATH`; one fake GitHub for
   the scripts. **The test is a change, not a count:** adding a config field
   touches the base and nothing else, and a new case is the lines that differ.

   Why it belongs here rather than in each epoch that adds tests: every copy
   was written correctly by the change that needed it, which is exactly how a
   repository accumulates them. And a stand-in drifts the way production code
   does, but silently - a fixture nobody updated keeps passing while asserting
   the wrong shape. The guard that keeps it true is the one
   [`02-abstraction.md`](02-abstraction.md) already asks for, pointed at
   tests: a new fake or fixture builder outside the shared ones is refused
   unless declared, with a reason.

   Measured a third time on 2026-10-08, by what a real plan is handed and
   not by a stand-in. The contractor gives a plan of a root three things the
   committed files do not hold: a token to fetch the site's release with,
   the hypervisors' facts, and the config template with the site's
   applications added. The integration tier plans for itself, on purpose - a
   second plan that agrees is what makes a failure believable - and rebuilt
   each of the three by hand. Each fell behind when the contractor changed
   (#663, #670, #671), and the nightly reported an estate that had changed
   when it had not. The operator: "Of course we want shared inputs... Shared
   pieces are built once - not 15 times." **The shape that passes:** what a
   plan of each root must be handed is declared once and read by the
   contractor and the test harness alike, and the plans stay separate - each
   still runs OpenTofu itself and reads the result itself. That shared piece
   is where the proof belongs that a test given a changed input reports a
   change: built once with it, not as another thing that runs every night.

5. **Nothing unused is kept, and something says so.** Moved 2026-11-30 to
   [17](17-assurance.md), criterion 7, which owns it; the reasoning stays here.
   Only `go vet` reads
   the Go here, and it does not report a function nothing calls; a fuller
   linter is named in two comments and run by nothing. The guards that
   exist each catch one kind of leftover - an exemption no longer needed,
   a declaration naming something gone, an image nothing runs, a set of
   runners no job asks for (#661, where the operator asked for this: "Shouldn't
   there be a guard against unused, dead code? It's anti-bloat") - and none
   catches plain unused code. The tools for it are built: the Go team's
   `deadcode`, which reports what no program's entry point reaches, and
   `staticcheck`, which reports what is unused inside a package. One of
   them, pinned, as a lane of its own, and what its first run finds taken
   out. **The test is a change:** a function added and never called fails
   a pull request.
6. **No shell is left, and the language is retired with every check that
   exists for it.** The operator, 2026-10-29: "Ideally there is no shell
   left in the repo after this and we can deprecate that language and all
   of its checks." Measured that day: 16 shell files (2,152 lines, the
   bootstrap, the git hooks and an application image's scripts among them),
   145 workflow `run:` steps (94 of them more than one line), 83 task
   commands, 24 Dockerfile `RUN`s, 16 Ansible `shell:` and 76 `command:`
   tasks, and one `sh -c` in a manifest. Each becomes Go - a verb of an
   existing program, or a small program of its own - or the shell-free form
   of its tool: an exec-form `RUN`, an Ansible module or a `command` with
   `argv`, pre-commit's own hooks calling Go, the workstation's Ansible
   installing Go in place of the bootstrap stub. Then the Shell Lint lane,
   `shfmt`, `.shellcheckrc`, the shell reader in `tests/go/parsed` and the
   guards that read shell text go, and `.sh` is refused in
   `tests/languages.yml`. The refusal of whole-value string matching in the
   configuration rules lands with it, since what those rules match today is
   text inside shell. Open: how a workflow step is free of shell when GitHub
   runs every `run:` with bash - a one-line call with bash only launching
   it, or a `shell:` of the estate's own. **The test is a change:** a shell
   file, or a step or task that is a shell script, fails a pull request.
7. **Nothing new is written where the guards do not reach, and a language
   earns its place by meeting Go's bar.** Agreed 2026-11-12, after five
   hand-written copies of one signed-commit procedure were found in workflow
   `run:` steps: the duplicate guards read Go alone, and the rest went
   unwatched. The rule is no-new, not no-shell; shell is only today's case.
   - **The bar is Go's, derived, not written.** Every guard the ledger
     proves on `.go` files is a property Go is held to. `tests/languages.yml`
     holds a table: those properties against every language, each cell the
     guard that holds that language to it. A cell counts only if the guard
     exists, has a ledger proof that breaks a file **in that language**, and
     reads every file of it, unknown meaning fail; "not applicable" needs a
     reason, as an unprovable guard does. A new Go guard raises the bar for
     every language, and the pull request adding it covers them or says why.
   - **A language is watched when its row is full.** One that is not may
     not grow: a guard measures it, embedded code included (`run:` steps,
     task commands, Dockerfile `RUN`s), at a pull request's base and head,
     and fails a head with more. Nothing is stored. Fixing or removing
     existing code passes; adding goes to Go.
   - **TypeScript is held until it reaches the bar.** Today it has a type
     check and a coverage floor against Go's dozen or so properties, so its
     missing guards come first, before the TypeScript the estate means to
     write. Duplicates are found by jscpd (agreed), which reads TypeScript
     and most of what else is here.
   - **Order:** jscpd on the suppliers list; the table and its meta-guard;
     the growth guard; today's unwatched code that grew moved to Go (the
     five signed-commit copies, onto signedpush with a token and a verb
     that opens the pull request); TypeScript's missing guards.

   **The test is a change:** a pull request that adds code to a language
   whose row is not full fails, and so does one that adds a Go guard
   without covering the other watched languages.

### Custom programs give way to standard tools

Agreed 2026-10-15, about the contractor; widened on 2026-12-13 to every
program of ours. The operator: "We only build custom when it makes sense
to." A program of ours stays only where no standard tool does its job. The
engineer is one: catching a change that would overfill a site at its pull
request, before anything is deployed, has no standard equivalent. The
standard stack catches it only when the change is deployed.

Agreed 2026-10-15. Reading the contractor against what Epoch 05's roll
needed showed much of it doing, in Go, jobs standard tools already do: it
had become an orchestrator and a secrets renderer and a health checker of
its own. The operator: "It feels like we wasted a lot of time re-inventing
the wheel. I don't like that." So each of its pieces is a criterion here,
and the epoch does not close until each is replaced or is shown to have no
standard equivalent.

Each is done the same way, and in this order: **the piece's guarantee moves
first, then the function.** What the piece guaranteed is written as a test,
a guard or a rule of the tool, held against the new home, and seen to fail
there before anything moves. Only then does the standard tool take the job,
and the Go is deleted. A piece moved without its guarantee is not done, and
a guarantee written after the move is one nobody saw fail (the operator,
2026-12-03).

- **6. Secrets are never rendered to disk.** The config's vault values reach
  OpenTofu through its 1Password provider, as ephemeral values that never
  reach state, and reach Ansible through `op run` and its own 1Password
  lookup. _Keeps:_ nothing secret is ever written to a file, and a value
  that was never written needs no wiping; the Sterilize phase shrinks to
  what remains, or goes. _Replaces:_ render, the rendered secrets, most
  of Sterilize.
- **7. The hypervisor is prepared by Ansible, run directly** -
  `op run -- ansible-playbook` - and not through the contractor. _Keeps:_
  the same play, the same refusals inside it. _Replaces:_ the hypervisor
  phase and the inventory it renders.
- **8. The site's roots are ordered by Terragrunt**, split where a provider
  needs what an earlier root created, and nothing is applied with
  `-target` as routine. _Keeps:_ every step applied in the order the
  steps list gives today, and a plan of the converge's own steps.
  _Replaces:_ the steps list, the targeted applies and per-step plans of
  the compute and cluster phases. The steps list is a workaround for
  using `-target` routinely, which OpenTofu's and HashiCorp's own guidance
  says not to do.
- **9. The health gate is the platforms' own checks**: `talosctl health`,
  `kubectl wait` on Flux's layers and on the state database, run as steps.
  _Keeps:_ every question the gate asks today that the stock checks do not
  (every etcd member voting, the database seen at rest twice, a DaemonSet
  short of a machine), as a wait of its own or with an argument that it is
  not needed. _Replaces:_ health, health_etcd, atrest, most of their 1700
  lines.
- **10. The state is backed up by a scheduled job** of three standard tools,
  `tofu state pull | age | rclone`, with no Go. _Keeps:_ the plaintext
  state never touches a disk, the dump goes to the bucket of its own, and
  a backup that is late is said (epoch 04, criterion 12). _Replaces:_ the
  Backup phase.
- **11. Moving the state from a local file to the database is
  `tofu init -migrate-state`**, run once by the ignition. _Keeps:_ the
  refusal to copy an empty backend over a populated one. _Replaces:_ the
  Migrate phase's own copying.
- **12. A credential lives as long as its command, by `op run`.**
  `talosctl kubeconfig` and `talosctl config` under `op run --`, with
  nothing written that outlives the command. _Keeps:_ a credential is
  never kept between uses. _Replaces:_ the kubeconfig and talosconfig
  wrappers.
- **13. The hypervisor's memory budget is an OpenTofu precondition**, read
  from the Proxmox provider's own data about each host, so it is checked
  at plan by the tool that would make the machines. _Keeps:_ a site is
  refused machines its host cannot hold, at plan time, and the plan of a
  pull request says so. _Replaces:_ the budget package and the hardware
  survey, or the part of it the provider's data covers.
- **14. Each rule about the config lives in the config's own checks**:
  OpenTofu `precondition` and `check` blocks, where the build's and the
  converge's preconditions are really rules about what the config says.
  _Keeps:_ every refusal, with a case in the contract corpus. _Replaces:_
  most of the build and converge preconditions.
- **15. What is left of the contractor is named, and each has no standard
  equivalent**, written down beside it: planning a pull request against
  the as-built record with no credential; taking the record and the
  capacity snapshot; restoring from the break-glass key; and refusing to
  attach to an empty state backend, which nothing standard can tell from
  a full one. A piece on that list that turns out to have a standard
  equivalent goes back above.

- **16. Every site's Flux follows Flux's recommended layout** (#961,
  #962, #963). Each site keeps a directory of its own for as long as it
  exists, and that is its Flux's path; the shared infrastructure sits in
  `infrastructure/`; only Flux reads the Flux tree; Flux is installed and
  given its path by its own mechanism. _Keeps:_ a site with no application
  still reconciles the core. _Replaces:_ the platform root's read of the
  tree, `site_directory`, and the sed and kubectl that install Flux.
- **17. A converge waits for its state database, not for Flux** (#964).
  _Keeps:_ #690's protection, that nothing is applied against a database
  being restarted. _Replaces:_ the wait for Flux to have applied the
  converge's commit, which left the two waiting on each other (#956).
  _Amended 2026-12-23 (#1220):_ the layers the database rests on have
  applied a converge's commit when they are at one that holds it, not only
  at that one. Flux follows main and does not go back, so a converge that
  main had moved past halted, though #957 had it go ahead. GitHub says
  whether one commit holds another; unanswered, the converge still waits.
- ~~**18. A merge waits until the site has taken the one before it**~~
  (#965). **Withdrawn 2026-12-07:** the signal it was for already exists, and
  a gate costs more than it buys. See
  [A stuck site is told, not gated](#a-stuck-site-is-told-not-gated).
- **19. OpenTofu owns an untrusted zone's network** (#1216, agreed
  2026-12-23), as it owns the zone's machine, so a zone taken out of the
  config takes its network away with nothing run by hand. A cleanup in the
  playbook would run first and take the network from under a machine still
  running. _Keeps:_ the isolation rules are in place before the machine
  starts, and the host's network is reloaded only when something changed.
  _Replaces:_ the playbook's vnet and subnet tasks, and the list in
  [03](03-workload.md) to clear by hand. To settle first: the provisioning
  token may only use networks today. It comes in this epoch's order, and
  before a site next declares a zone.

Epoch 05's roll of machines is the first piece built the new way: an
Ansible play, one machine at a time, and not a phase of the contractor
(the operator, 2026-10-15). #626's Go was closed for it.

## Decisions

### One enumeration primitive, and the walk root was the stale part

Guards discovered their subjects two ways and the two disagreed. Some asked
`git ls-files`; others walked from the repository root with a hand-written
`skipDirs` map. That fork was not a matter of style. The walk existed because
the mutation ledger proves a guard against a _copy_ of the tracked files, that
copy was not a git repository, and `git ls-files` there exited 128 — so any
guard that had to survive the ledger could not use it.

The reason turned out to be removable: the ledger now runs `git init` and
`git add` in the scratch tree, which costs milliseconds. `trackedFiles` in
`tests/go/repo/tracked_test.go` is now the single primitive, and `skipDirs` is
deleted.

**What that changed conceptually.** "Walk the whole repository" was already the
rule here, and several guards satisfied it by walking from a named subtree —
`clusters/`, `scripts/`, `tests/go/repo` — which buys nothing, because moving
the subject silently shrinks what the guard covers while it stays green. The
sharper rule, and the one the primitive enforces by taking no directory
argument at all: **hardcode what a guard asserts about, never where it looks.**
A declaration list naming specific paths is correct; a walk root never is.

It also answers acceptance test 3 for one of the four files. The exclusion
question is now split in two. Generated directories — `node_modules`,
`coverage`, `.terraform` — are untracked, so `.gitignore` answers for them and
it is maintained for its own reasons rather than as a guard's private list.
What remains is `notAuthoredHere`: files this repository _tracks_ but did not
write (Flux's generated install, `go.sum`, `pnpm-lock.yaml`). That is a claim
about specific subjects, so naming paths in it is right, and a guard requires
every entry to still exist.

**A defect the ledger caught during the change.** Entries that PLANT a file
went green against the planted violation, because the plant happened after the
index was written and an untracked file is invisible to `git ls-files`. The
index has to describe the tree at the moment the guard runs, not at the moment
the copy was made. That is the ledger doing exactly its job: the guard would
otherwise have passed while covering less, which is the failure this whole
regime exists to make loud.

### harden-runner and checkout, written once

`step-security/harden-runner` is pinned in 31 jobs and `actions/checkout` in 30.
The first attempt at consolidating them was a guard requiring every copy to
match a declaration file. It was reverted: it enforced agreement between 91
copies while keeping all of them, and the declaration was a 92nd place the
commit was written. It was also chosen for the wrong reason - it avoided a patch
to a protected path - which this estate has already said is not a reason.

**This had been tried before, and the record of why it failed was wrong.**
`.github/actions/secure-checkout` combined both steps on 2026-08-19 and was
deleted the same day with a commit message citing "clarity and
maintainability". The real reason is in that run's annotations: every job
failed with "Can't find 'action.yml' ... Did you forget to run actions/checkout
before running your local action?" It was referenced with `./`, which is read
out of the workspace, and it was the step that fills the workspace.

**`$/` removes that constraint and nothing else.** GitHub's self-repository
reference, generally available since 2026-07-30, resolves an action at the
running commit with no checkout. So one composite action can now run first.

It lives at `.github/workflows/mobilize/action.yml` rather than under
`.github/actions/`, because it decides what every job may reach and whether a
token is left on disk. Beside the workflows it sits behind the `workflows`
permission the agent deliberately lacks, so changing it takes the same human
hand-over as changing a workflow. GitHub loads workflows only from the top of
that directory, so it is never run as one. The cost is that actionlint's hook
reads the whole tree and mistakes action metadata for a workflow; the hook now
reads top-level files only. zizmor audits it correctly as a composite action.

**The blocker #387 recorded was narrower than stated.** It said the only way to
satisfy both zizmor and actionlint about `$/` was an actionlint ignore covering
the format check for every `uses:`. actionlint's ignore matches the message,
and the message names the reference, so it can be scoped to references into
`.github/workflows`. Tested: with the exemption in place, `uses: someone/else@`
is still reported.

**One thing no document settles, so a lane settles it.** harden-runner installs
its policy in a pre-step (`src/setup.ts`; the main step never reads
`egress-policy`), and GitHub documents `runs.pre` as unsupported for local
actions. If the pre-step does not run when harden-runner is nested, every job
moved onto the action is unwatched and green. harden-runner's own report is not
evidence either: it falls back to audit on several errors and carries on.

So nothing is migrated until `.github/workflows/egress-proof.yml` answers it.
Three jobs, because one proves nothing on its own: the probe host must answer
under audit (so a refusal is the policy, not an outage), must be refused under
block with harden-runner direct (so the method can see a known block), and must
be refused under block with harden-runner inside `mobilize`. Each also requires
an allowed host to answer, so refusing everything cannot pass as blocking
correctly. It stays afterwards as standing proof that a block policy blocks.

A dedicated lane cannot replace per-job hardening, which was considered:
harden-runner watches only the runner it is installed on, and every job gets a
fresh one.

**It passed, and the proof showed more than it asked.** All three jobs were
green, and the nested run lists "Pre Mobilize" and "Post Mobilize" executing
harden-runner's own pre and post steps and checkout's cleanup. So under `$/` a
nested action gets its whole lifecycle - which also settled two wrappers that
depend on a post-step: `create-github-app-token` revokes its token there, and
`setup-go` saves its cache there.

**Then every duplicated action got one home.** Six composites under
`.github/workflows` hold the only literal commit of an action that was written
more than once: `mobilize` (harden-runner, then checkout through the next one),
`checkout`, `setup-go`, `upload-sarif`, `github-script` and `app-token`. Actions
used once stay where they are. `TestEveryActionCommitIsWrittenOnce` refuses a
second `uses:` line for any action path, and two commits across paths of one
repository - codeql-action's `init` and `analyze` are separate paths, and may
not name separate commits.

Three details worth keeping:

- **Checkout is its own action, not only a step of `mobilize`.** The clerk
  resolves which pull request to read before it knows what to fetch, so it
  mobilizes with `checkout: "false"` and checks out later. A second harden-runner
  call would have been wrong, and a checkout written in the clerk would have
  been a second copy.
- **`app-token` refuses a call that names no permission.**
  `create-github-app-token` requests every permission the installation holds
  when given none, so a wrapper whose permission inputs all default to empty
  would silently widen any caller that forgot one.
- **`setup-go` takes no version.** It reads `GO_VERSION` and refuses to run
  without it, so the wrapper cannot become a way to restate the pin.
- **Scripts are files, not inputs.** The first `github-script` wrapper took the
  script as an input and forwarded it as `script: ${{ inputs.script }}`. zizmor
  and Semgrep both reported that line, and they were right about the effect if
  not the line: they treat github-script's `script` as a place code runs and
  check it for template injection, and behind a wrapper they could no longer
  see the callers' code at all. So the plan-comment scripts moved into files
  beside the action, callers name one, and there is no `${{ }}` in any of them
  for injection to hide in.

**Semgrep's `github-actions-mutable-action-tag` rule is excluded.** It exempts
`./` and `docker://` but not `$/`, so it fires on every job. zizmor's
`unpinned-uses` already owns pinning under a blanket hash policy and reads
composite actions as well as workflows - checked with a tag-pinned step in
each - so the rule was a second owner of one check, and the wrong one.

**The direct control job was dropped from the proof.** It existed so a refusal
through `mobilize` could be told apart from a probe that sees nothing. With
that answered, keeping it would be the one place harden-runner is still written
twice. The lane now keeps `reachable` and `nested`, and asserts that a calling
step's env reaches a shared script step - the plan comments read their values
that way and run only on infrastructure changes.

**Scorecard is migrated with publishing still on, knowingly.** OpenSSF's API
rejects results from a job with steps outside its approved action list, and a
`$/` step is not on it. Its documented rules also forbid a workflow-level
`defaults:` block, which `scorecard.yml` has had while runs succeeded, so the
documentation does not predict what is enforced. Scorecard runs only on `main`,
so nothing proves this before merge. If it is rejected, the choice is between
turning publishing off and one declared exception.

### The egress proof is a lane, not a gate, and sudo is the protection that holds

A separate Egress Proof workflow was folded into `pr-validation.yml` as two
lanes. The question it answered - does a nested harden-runner enforce - needed a
real runner, so it could never be a Go test, but it did not need its own file.

Making it a gate every lane waits behind was considered, and so was a
start-of-job check inside `mobilize`, and both were rejected as theater against
the threat that motivates egress control at all:

- **Every job gets its own VM,** so a gate proves nothing about another job, and
  a gate in `pr-validation.yml` cannot reach the workflows holding real
  credentials.
- **GitHub-hosted runners give passwordless sudo,** so a check at the start of a
  job is undone by the compromised step it exists to contain: root can stop
  harden-runner's agent. What makes "enforced at the start" stay true is
  removing sudo, which `mobilize` now requires every job to decide on (#410).
- **harden-runner does nothing on the self-hosted ARC runner.** It writes its
  policy for a StepSecurity cluster agent that is not installed, and a real
  converge's log records no destinations. The jobs holding the vault token were
  labelled `audit` and were neither restricted nor recorded. The proposed fix,
  transcribing their observed destinations and flipping them to `block`, had no
  log to transcribe and would have blocked nothing. That work belongs at the
  cluster's network layer (#411), and a guard now refuses any self-hosted job
  claiming `block` in the meantime.

The lane stays because it is cheap and catches the systemic break: a
harden-runner bump or a change to how GitHub runs nested actions goes red on the
pull request that introduces it. It also checks that sudo really is gone.

### A language nobody declared is a language nothing checks

Every tool in this estate is bound to a file type — shellcheck to `.sh`, tofu
to `.tf`, vitest to `.ts`, hadolint to Dockerfiles. That follows from #365: the
one aggregate that held a default opinion about unfamiliar files was removed
because it hung more often than it caught anything, and each replacement is a
dedicated tool with a dedicated subject.

The cost was never written down. Adding a `.rs` or a `.py` here produced
silence — not vetted, not built, not linted, no coverage floor, no mutation
proof — and nothing reported it, because no check had heard of the extension.
`approved-suppliers.yml` was not the backstop either: nothing reads its
`tools:` section, which its own header admits (#385).

`tests/languages.yml` now declares what reads each kind of file, and
`languages_test.go` enumerates every tracked file and refuses a kind that is
not named. **The bar is deliberately not "a new language must arrive with
tooling"** — that would be worked around. It is that somebody must write down
that it has none, at which point the hole is countable and the ceiling may only
fall.

Its limits are stated in the guard rather than left to be discovered: a
language sharing an extension with a declared one is invisible to it, and so is
a declared kind whose named reader has quietly stopped running. The one
reachable gap — an extensionless script naming an interpreter nothing here can
check — is closed separately by reading shebangs, because `githooks/` is
executable code that runs on every commit and its files have no extension to
classify.

### One version, one lockfile (#416)

A version pin is half a pin. `checkov==3.3.17` fixed checkov and let the
hundred-odd packages it pulls in resolve fresh on every install, within
whatever ranges their maintainers declared; pre-commit's hook repository did
the same inside a virtualenv nobody could see; and the Format lane restated
pre-commit's version in the workflow while `versions.env` held another copy.
Binaries were better only by luck of the hand that wrote each lane: hadolint,
shellcheck and trufflehog had a checksum beside their version, kubeconform had
none, and the OpenTofu installer script was fetched and executed as served.

`scripts/deliveries.lock` is now the one place anything is pinned by hash, for
every tool with no lockfile of its own ecosystem:

- **Versions are decided in `scripts/versions.env` only.** The three
  `*_SHA256` keys left it: a hash is a fact about what a supplier served for a
  version, not a decision, and one written by hand could be anything.
  `.github/actions/versions` now exports only `*_VERSION`, so a checksum key is
  refused by the test that already refuses a key the action would skip.
- **How a tool arrives is one field on its `tools:` entry** -
  `pypi: <package>` or `fetch: <url>` with `{version}` where the publisher puts
  it. trufflehog, kubeconform and OpenTofu gained entries; all three were in
  use and never written down.
- **Ordering writes the lock, security checks it.** `task order-deliveries`
  runs `procurement order` then `security guard-deliveries`. The PyPI tools
  are resolved together, once, for CPython 3.12 (ubuntu-latest) and 3.13
  (Debian 13), and ordering refuses if the two disagree; each section is its
  tool's closure within that one resolution, with the SHA256 of every file
  from PyPI's JSON API. A fetched file is downloaded and hashed by ordering
  itself - one path for every publisher, rather than GitHub's asset digest for
  some and three checksum formats for the rest. The three hashes that already
  existed came out identical, and kubeconform's matched the `CHECKSUMS` file
  its publisher ships.
- **`scripts/take-delivery.sh` is the only installer.** pip with
  `--require-hashes`, or a download refused before anything reads it when its
  hash differs; everything lands in `~/.local` for every caller, so no lane
  needs sudo (#410). `TestNothingInstallsFromPyPIOutsideTakeDelivery` refuses a
  second one.
- **Python tools live in one isolated environment**,
  `~/.local/share/deliveries/pypi`, created without system site packages, with
  each tool's own commands linked into `~/.local/bin` and the environment's
  interpreter there as `delivered-python` (#423). The first version used
  `pip install --user --break-system-packages`, and the first real workstation
  run showed two things wrong with it. pip's `--require-hashes` checks what it
  downloads, not what it finds installed, so Debian's jinja2 satisfied the
  lock with no hash compared. And the user site precedes the OS's own packages
  on `sys.path`, so the locked `packaging` 23.2 replaced Debian's 25.0 for
  every Python program that account ran. `delivered-python` is a two-line
  wrapper rather than a link, because a symlink to a virtual environment's
  interpreter starts the system Python without the environment - checked
  rather than assumed. `install-dependencies.sh` removes what the first
  version left in the user site, and only packages the lock names.
- **pre-commit-hooks became local system hooks** running `delivered-python -m
pre_commit_hooks.<module>` with the upstream 4.6.0 types, stages, args and
  excludes, so its version lives in `versions.env` too. The hookshim guard lets
  such a hook run in the Format lane only when the lane takes delivery of that
  module's package from the lock before running pre-commit.
- **ShellCheck in CI** no longer comes through `ludeeus/action-shellcheck`,
  which downloaded the binary and checked nothing. The lane takes delivery
  and selects files the way the action did, from what git tracks.

Two decisions taken mid-build, recorded on #416. The kind for a fetched file
is `fetch:`, not `release:`, because "release" already names the expedite job
that holds a bypass. And the OpenTofu installer's own hash is locked rather
than the installer being replaced with the release archive: the operator chose
it knowing the cost, which is that the lock goes stale whenever OpenTofu edits
the script, with no version change to explain the refusal.

**Replaced by the release archive (2026-12-23, #1159).** Checks now run with
no network, and an installer that downloads the program cannot run there. The
archive's hash is the program's own, where the script's covered only the
script, and nothing goes stale without a version. take-delivery.sh refuses any
installer script.

Out of scope, and why: `go.sum`, `pnpm-lock.yaml` and `.terraform.lock.hcl`
are their ecosystems' own locks; action commits and container digests are
pinned where they are used; and the runner image's downloads (tofu, rclone,
kubectl, talosctl) are built by another pipeline and filed as #421.

### A push costs seconds, and only what cannot be undone runs there

Measured while building #416: committing took about a second, and pushing
took 160. The `pre-push` hook ran `task validate` and the whole of `task
test`, and `tests/go/repo` was 143 seconds of it - 54 in the
comment-stripping re-run and 53 in the mutation ledger, both checks on the
checks, and both run again by the Test lane on the pull request. The push was
paying twice for feedback it would get anyway, while the operator waited.

The operator set the bar: commit and push together under ten seconds, running
only what cannot be undone and what is genuinely fast. What a push must stop is
what no later push repairs - an unsigned commit, a secret, a real name or
address in a public repository. Everything else is a red check fixed by the next
push.

So the hook runs `go test -C tests/go -count=1 -short ./repo`, about six
seconds. A guard that costs whole seconds calls `heavy(t, why)` and skips
under `-short`, which is Go's own mechanism for exactly this rather than a
list somebody keeps.
The skip is honest only while something runs those guards, so
`TestHeavyGuardsRunOnEveryPullRequest` refuses a workflow that passes `-short`,
and the ledger proves it.

**A conflict with main cost a pull request, and no longer does**
(2026-10-11). One line of conflict in the mutation ledger closed #686 and
reopened it as #687, with the operator applying the same workflow patch
twice. The operator: "Our system should work for and protect us, not be one
giant round-a-bout circus that's pedantic." Three causes, none of which
was protecting anything:

- The ledger was one list with a count at its head, so any two changes that
  added a guard conflicted. Each proof is a file of its own under
  `tests/mutations/`, and that directory is a sensitive path: a removed
  proof is a deleted file that opens a review, which is what the count was
  for.
- No branch may be rewritten, and `signedpush` refused every merge, so a
  conflict left a new branch as the only way forward. It refused merges
  because it replayed each commit with one parent, and a merge flattened
  that way republishes what it brought in. It now replays a merge of main
  as a merge, with main's own commit as its second parent, and refuses any
  other. Tried on GitHub before it was relied on: a branch nine workflow
  files behind main was brought up to it, and the merge came back signed
  with both parents. Not tried: a branch that also carries its own applied
  patch while main's workflows have moved.
- The hook's guards answered from Go's kept results, which passed a tree
  on one machine that the same guards refused on another. It runs with
  `-count=1`.

What remains is the patch itself: applying one is five steps for the
operator, and is #688.

### A candidate: one versions file that everything reads, and Renovate driving it

**Decided against, 2026-10-29.** One file of every version is not a
standard: each ecosystem keeps its own manifest, Renovate updates each where
it is, and a value repeated inside one tool is said once by that tool's own
mechanism. The operator: "drop the custom file, and use each tool's own
mechanism." What repeats today is #842. `scripts/versions.env` stays the
tools file, read by Renovate through its annotations. The note below is
kept as it was read.

**Not decided** (as read on 2026-09-11). From [ionfury/homelab](https://github.com/ionfury/homelab),
read at `150097e` on 2026-09-11.

Their `versions.env` is genuinely single: their OpenTofu reads it for Talos,
Kubernetes and the Cilium bootstrap, Flux substitutes it into chart versions,
their upgrade controller reads it, and Renovate updates it through one generic
regex manager over `# renovate:` annotations - the format this estate already
writes, for a Renovate that does not run (#375). Renovate runs self-hosted in
Actions with its own GitHub App, and patch and minor updates automerge only
after a soak (a day for patches, three for minors); majors never do.

**Version holds** are the part worth taking even without the rest. A downgrade
forced by an upstream regression goes into the versions file with an entry in
a holds file naming the constraint, the reason and the upstream issue, and a
weekly job opens an issue here when that upstream issue closes. A hold that
cannot be forgotten is the fail-closed form of a comment saying "pinned because
of a bug".

What would have to differ here:

- **Signed commits.** The "all branches" ruleset requires signatures with no
  bypass, so Renovate needs `platformCommit: "enabled"` to have GitHub sign its
  commits, or every one of its pull requests is refused with no readable
  reason.
- **This estate's own images are not Renovate's to bump.** The fabricator that
  builds a digest records it; asking a bot to rediscover it is circular.
- **Flux cannot read `scripts/versions.env` itself.** It needs a ConfigMap
  generated from it and handed to `postBuild.substituteFrom`, or the file is one
  of two again.
- Renovate is a new supplier, and its workflow arrives as a patch.

It bears on #334 and #339, and on the third-party half of #375.

### The site's front door is Flux's layout, and a merge waits for the site

Decided 2026-12-03, after a day on which the site took no change for
three and a half hours and nothing said why.

**What happened.** #921 removed the last application from site0, and with
it `clusters/site0/`. That directory was not only the site's list of work:
the platform root chose the site's Flux path by whether it existed. So the
site's Flux went on reconciling a path that no longer existed and refused
every commit after it. The converge that would have moved the path waits,
before anything else, for Flux to have applied its own commit (#690), so
each waited on the other (#956). Four converges halted (the issues are
listed in #956), each opening its own issue that said to try again once
the cluster settled. It never would have, and all four named the same
stuck revision. Meanwhile the merge queue merged six more pull requests,
two in the same second, onto a site that took none of them, and they were
reported as done. The converge of the last one stood down for a newer
commit that started no converge, and the roll after it failed without
saying why (#957, #955).

**What it taught.** Two structural mistakes and one missing check:

- _Something long-lived depended on something short-lived._ The site's
  front door lives as long as the site; its list of work changes whenever
  an application comes or goes. A thing may depend only on things that
  last at least as long as it does. This is the same rule as data being
  valuable for the lifetime of its scope, applied to dependencies.
- _A circle._ The converge set Flux's path and waited for Flux before
  setting anything. Of two things that wait on each other, one has to be
  the foundation.
- _Merged is not running._ The queue proved that code fits with code. It
  did not prove that the site took the last change before the next one went
  in.

**The direction: Flux's own layout, followed rather than designed.**
Flux's recommended repository structure gives every cluster a permanent
directory, holds the shared infrastructure apart from the clusters, and
leaves the Flux tree to Flux. An audit of the tree against it on
2026-12-03 found:

| Where                                         | What differs from Flux's layout                                                     | Work |
| --------------------------------------------- | ----------------------------------------------------------------------------------- | ---- |
| `management/platform/root.tf`                 | The site's Flux path is chosen by whether a directory exists                        | #961 |
| `clusters/core/flux-system/gotk-sync.yaml`    | One sync object shared by every site, its path put in by sed and applied by kubectl | #963 |
| `clusters/core/infrastructure/`               | The shared infrastructure sits under `clusters/`, so `core` looks like a cluster    | #962 |
| `clusters/core/*.json`, `clusters/bootstrap/` | Files in the Flux tree read by OpenTofu and the estate's programs, not by Flux      | #962 |

**#962, built 2026-12-09.** The shared infrastructure is `infrastructure/`
at the top of the repository: `controllers/`, `configs/`, and Flux's own
install in `flux-system/`. Each site says which layers of it the site runs,
in `clusters/<site>/infrastructure.yaml`, rather than one list every site
shares: decided per site so that one site's change cannot reach another
("That way Site0 can't poison site1"). The files the modules and programs
read moved beside their readers: the core's routes, names, holds and
sizing are one declaration, `modules/infrastructure/core.json`, in an
application's shape and read by the same package; the CNI's manifest and
the Flux install's render are in the cluster module (`cni/`, `flux/`).
`clusters/` now holds only the sites' entries.

What holds it is a guard that finds the tree by what Flux applies and not
by where it is: `homelab/details/flux` follows each site's entry as Flux
does, through kustomizations and the Flux Kustomizations they hold, and
`TestOnlyFluxReadsTheFluxTreeAndEachSiteHasItsOwnEntry` refuses a file in a
directory Flux applies from that Flux does not apply, a module reading any
of it but Flux's own install, a shared layer naming a site, and a site with
no entry or a second sync. The guards and the configuration rules that read
"the Flux tree" read the same answer (`lib.flux`), and the capacity check
reads a site as its Flux does.

Kept, deliberately: each application stays one directory under
`modules/applications/` with its base and its settings per environment.
That is Flux's base-and-overlay pattern, kept whole with its OpenTofu and
its tests because an application is removed by removing one directory. The
site's values still reach Flux by substitution from Secrets the converge
writes, because some of them are names kept out of git; that is a Flux
feature, and #964 removes the circle it took part in. Flux following
`main` rather than each site's pin stays #618's.

Then the converge waits only for its state database (#964), and a merge
waits until the site has taken the one before it (#965). These are
criteria 16 to 18 above. The last was withdrawn on 2026-12-07, below.

### The build installs Flux once, and Flux runs itself (#963)

Agreed with the operator 2026-12-08. #963 comes before #962, because the
platform module reading Flux's install files is the one reader of the Flux
tree that only #963 removes.

What #963 objects to is narrow: a sync object shared by every site, its path
put in by sed, and the whole install applied again by kubectl whenever its
files change. That Flux manages its own install from git is not the defect.
It is what `flux bootstrap` leaves behind, and it stays.

**The design.**

- Each site's directory holds its own `flux-system/`: Flux's components and
  a sync whose path is that site's directory, written literally. No sed and
  no substituted path.
- Talos creates both once, as the cluster's inline manifests. They are
  attached as a patch on the control planes' configuration data source in
  the cluster root, so the build plans with no cluster running. Talos
  v1.13.9's `manifest_apply.go` was read for this: it applies namespaces
  first, then custom resource definitions, then the rest. It sets aside a
  kind that is not defined yet and tries it again, and skips any object that
  already exists. It never updates or deletes one. That is "create once"
  without anything of ours doing it.
- Talos applies plain YAML and does not run kustomize, so there is one
  rendered install that both read. `task render-flux-digests` runs the pinned
  `flux install --export`, resolves a digest for each controller, applies the
  patches in `clusters/core/flux-system/render/` and writes
  `gotk-components.yaml`, with the patches and digests in it and without the
  Namespace. Flux's raw output is not committed. Flux's components stay
  shared, one copy for every site; each site's `flux-system/` holds only its
  own sync.
- **OpenTofu keeps creating the namespace** (the operator, 2026-12-08). The
  platform root puts the site's secrets in it, so Talos must not create it
  too, or the platform root's create fails on a build. Talos retries what
  fails until the namespace exists. The Namespace is its own file,
  `namespace.yaml`, which Flux reads and Talos does not.
- **The guards follow the design** (the operator, 2026-12-08: "we can update
  the guards to look at the NEW correct design"). They read the rendered
  file, which is what deploys: placement and priority from its Deployments,
  the digests from its images, and each site must hold exactly one sync whose
  path is its own directory.
- **One rendered file, not a copy** (the operator, 2026-12-08). The first
  build committed a second, rendered copy beside the overlay Flux reconciled,
  with a guard holding the two together. It was large, and it was a copy of a
  fact; rendering the one file Flux and Talos both read removed the copy and
  its guard. An earlier proposal had bent the design to avoid the copy by
  other means, and was withdrawn.
- **`--override-manager=talos` on kustomize-controller.** A field Talos and
  Flux both set is owned by both, so a field a later Flux release drops would
  survive Flux's forced apply. The flag removes Talos's ownership before each
  apply.
- Flux's path includes `flux-system/`, so from its first reconcile Flux
  manages its own install. Upgrading Flux stays as it is today: regenerate
  the components with the existing task, merge, and Flux applies it.
- Gone: the sed and kubectl step, `GITOPS_PATH`, `site_directory`, and the
  core's `gotk-sync.yaml` (the second pull request, after site0 shows Flux
  reconciling from its own sync).

Nothing runs beside Flux, nothing new holds a privilege, no supplier is
added, and no shell and no contractor code is added. The site writes nothing
to the repository, and the sync needs no credential because the repository
is public.

**What it costs.** Reviewing the change is the same as today: a Flux upgrade
is a diff of Kubernetes objects in the pull request. The control planes'
machine configuration grows by about 290 KB. The provider marks it
sensitive, so the plan of a Flux upgrade shows one `(sensitive value)`
change for each control plane and not the manifest. The converge then sends
the control planes a configuration whose only effect is that Talos finds
every object already there.

**Checked before building, 2026-12-08, in the pinned sources:**

- **No reboot.** Talos v1.13.9's `CanApplyImmediate` lists `.cluster` among
  the changes applied at once, and the inline manifests are under
  `.cluster`. A Flux upgrade's change to the control planes' configuration
  needs no reboot.
- **Flux takes the objects over, with one catch.** Talos applies them by
  server-side apply as field manager `talos`. kustomize-controller v1.9.4,
  on fluxcd/pkg `ssa` v0.76.1, applies with `ForceOwnership`, so it never
  hits a conflict. But where both set the same value, both own the field,
  and server-side apply keeps a field while any manager still owns it. A
  field that a later Flux release drops would stay, because `talos` still
  owns it. The cure is kustomize-controller's own flag,
  `--override-manager=talos`. Flux then removes `talos`'s entries before
  each apply, and Flux alone owns its install. The flag is one more patch
  baked into the generated components, with the others.

**How it got here (2026-12-08).** The first version had the platform root
create both through the Kubernetes provider. The step check on #963 showed
that `kubernetes_manifest` asks the API server for each kind's schema when it
plans, so it cannot plan from nothing, and `steps.PlanUnbuiltAt` would go red.
The provider has no typed resource for a custom resource definition or a
custom resource. `alekc/kubectl` plans one with no cluster, but it is a new
third-party supplier. The pinned kubectl binary run from Go by the
contractor would be new contractor code while the contractor is giving way
to standard tools. Both were set aside.

**Why Cilium does not move the same way.** 03 rejected inline manifests for
Cilium because "Talos only creates missing resources". That holds only
because Cilium is not in Flux's path. If Flux kept it up to date after
Talos created it, it would be reconciled. What stops that is a different
reason: Flux fetches the repository over Cilium's network. A bad Cilium
release applied by Flux would cut off the revert by the same route, while
the current step applies Cilium from outside the cluster. That is a separate
decision, and #963 does not change it.

**Considered and set aside the same day:**

- `flux bootstrap` and the provider's `flux_bootstrap_git`. Both push to the
  repository.
- `kubernetes_manifest`, `alekc/kubectl`, and the contractor running kubectl
  from Go. See "How it got here" above.
- The Flux Operator and a `FluxInstance`, installed either by the operator's
  install module (a Job whose image can be pinned only by tag) or by our own
  `helm_release`. Either way the operator is one more privileged controller
  running all the time. Its value is managing upgrades, and that is not used
  here, because versions are pinned exactly and moved by pull request. It
  was agreed and then withdrawn within the hour, once the question was asked
  of everything it would leave running: what is it for after the build?

  Asked again on 2026-12-09 for a larger role than installing Flux, and set
  aside again. Following a release is plain Flux: a site's entry names its
  release by digest, and the pin moves by pull request, so the input
  providers and their schedules have nothing to do. Managing many clusters
  from a hub does not apply, because this estate is a model of one client's,
  and its sites each pull their own. Previews of a pull request in the
  cluster are refused while the untrusted worker holds what a public
  repository's pull requests run. What remains is `ResourceSet` generating a
  site's application blocks from a list, which saves a few lines per
  application, while the parts that vary still come from inputs and from
  OpenTofu. That is not worth a privileged controller from a single vendor
  running all the time.

**The move on a running site takes two pull requests.** Flux reads `main`,
and the self-managing Kustomization prunes. Deleting the shared
`flux-system/` before the site's own copy is in Flux's path would delete
Flux's controllers and custom resource definitions, and with the
definitions every object of those kinds. So the first pull request adds the
site's own `flux-system/` with the same objects, and the second removes the
shared one and the sed and kubectl step, merged only once the site shows
Flux reconciling from its own copy. On a running site, Talos finds every
inline object already there and skips it. Then #962's move and its rule follow:
nothing but Flux and the build's one-time install reads the Flux tree.

### A stuck site is told, not gated

Decided 2026-12-07, withdrawing criterion 18 (#965, closed).

**What was designed.** Each site would post a commit status for every commit
Flux applied, and the merge queue would require one more check: the commit
the queue is built on carries "applied" from every site. Two ways to post
the status were weighed. Flux's notification-controller can post it
itself, but needs a GitHub credential on the site. The operator refused
that: "We don't need an external app to tell an external party what the
internal state is." A job on the site's own runner, posting with the
workflow's token, needed a read-only identity for the runner pods, two new
verbs, a new workflow and a required check.

**Why it was not built.** Asked of it, in the operator's words: does this
have a standard tool, is it brittle custom code, where can it go wrong, and
what is actually necessary.

- _No standard tool does the gate._ GitHub's queue checks the commit it is
  about to merge, not whether main is running anywhere. Its "required
  deployments" rule asks the opposite question. Every version is glue at
  both ends.
- _It can go wrong in ways worse than what it prevents._ The report would
  share the site's runners with converges, so the queue stalls behind a
  converge while the site is fine. Any layer not Ready, whether an
  application's health check or a machine mid-roll, freezes every merge,
  documentation included. The pull request that repairs a broken site cannot
  merge without the bypass, and a bypass used routinely gates nothing.
  Merges become one at a time, each waiting minutes.
- _What was necessary was the signal, and it existed._ The harm on
  2026-12-03 was not the six merges: nothing was pruned and nothing lost.
  It was that the site took no change for three and a half hours. The cause
  is gone (#961, #964), and a halted converge now says why (#1008).
  `ALayerOfTheSiteHasNotBeenApplied`
  (`clusters/core/infrastructure/configs/running.yaml`, #721) fires when
  any Kustomization has not been Ready for ten minutes, read from Flux's own
  objects by kube-state-metrics, as Flux's documentation sets it up. It
  fired to the estate's alerts on 2026-12-03 with reason `ArtifactFailed`.
  It was easy to miss beside four converge issues; it was not missing.

**So:** merged still does not mean running, and the queue goes on merging
onto a site that is behind. The operator is told within ten minutes that it
is behind, and the converge's issue says why. If a second site makes a
stuck site cost more than a missed alert, the gate is to be weighed again,
starting from this record.

An earlier draft of this review said nothing alerted when Flux stopped
applying. That came from a search for the word "flux" in alert names, which
the existing alert's name does not contain. A claim that something is
missing is checked against what the alert rules say, not against a name.

### The guarantee moves first, then the function

Decided 2026-12-03, after two failures on the first roll that touched a
machine, both of the same kind. The roll was the first piece built outside
the contractor (epoch 05), and the function moved without the guarantees
that held it inside.

- **The roll printed a vault value in public.** The contractor's output is
  held to structure, and the as-built record refuses any vault value that
  survives its replacing. Neither guarantee applies to Ansible. A machine's
  name begins with the site's name, which is a vault value, and the roll
  printed it in its public log and in the title of the issue its aftermath
  opened (#968, #970). The converge's log of the same run held no
  occurrence.
- **The roll's test passed against a world more forgiving than the real
  one.** Its stand-in kubectl sent a header the real one never sends, so
  the step that silences a machine's alerts passed in the test and was
  refused by Alertmanager on the site (#969).

So a guarantee is migrated before the function it guards, and it is shown
to fail first. The order is visible in the history of the change that does
it: the test or rule in one commit, red, then the function in the next. A
note in an agent's memory does not hold any of this. Only code holds it, so
each lesson is a test, a rule or a mechanism, or it has not been learned.

### A vault value is stopped at the boundary, not kept out of names

Decided 2026-12-03, after the roll printed the site's name in a public log
and in the titles of two issues (#968, #972).

The September design stands. The site's human name is a vault value, so it
never reaches git, and the machines and the cluster carry it, so the people
running the estate see names they know. What failed was a public channel
with nothing in front of it: the roll's log, and the issue built from it.
The converge's log of the same run held no occurrence, because its output
passes through the as-built record's replacing.

So the protection is at the boundary, once, and not in each program:

- **One way for a job to hold the vault.** A shared action runs a command
  with the vault and sends everything it prints through 1Password's own
  masking (`op run`), with every vault reference of the site, before it
  reaches the log or anything built from the log. A rule refuses the
  vault's token anywhere else, so a new job cannot hold the vault without
  the mask in front of it.
- **No new program of ours.** The masking is the vault vendor's. The open
  question is a value printed in a derived form, such as a name as its
  lower-case slug, which `op run` masks only if its matching covers it.
- **Coverage first.** The rule, and a test that a derived form is caught,
  land red before any job moves onto the action.

Renaming machines by key was considered and rejected: it trades away the
operators' names to fix a missing boundary.

**As built, 2026-12-04.** The action is `.github/workflows/masked`, and
`policy/conftest/rules/vault_token` refuses the token anywhere but its
`token`. It also refuses `--no-masking` and every secret taken at once,
which would carry the token past it. Three points were settled while it was
built:

- **Every value the token can read, not the template's references.** The
  roll and the playbooks read references the config template does not hold,
  the cluster's access and the hypervisor's key among them. So the action
  masks every field of every item in every vault the token reaches. The
  token is the scope.
- **The proof runs on every use.** Before the command, each value is printed
  inside a longer word under the same `op run`, and every line must come
  back as the mask alone. If one does not, the command does not run. The
  open question above is answered by the first run, and by every one after,
  rather than by reading 1Password's matching.
- **What the command writes is masked too, not only what it prints.**
  `op run` masks the stream. The step's outputs and the log a later step
  quotes (`roll.log`, `converge.log`) are written by the command. So the
  action keeps the masked stream as `record`, passes the outputs through
  the masking as one JSON object, `said`, and withholds the step summary and
  the job's environment from the command.

**The past record is kept (the operator, 2026-12-07).** The site's name stays
where it is: in the edit history of #968 and #972, in the logs of runs
47209122148 and 47213451440, and in three commit messages on `main`. The
name is a dumb secret: it is kept out of public view, but its real value is
as a canary. If it can leak, a token or a password could leak the same way,
and those are the secrets that matter. So the leak is kept as the lesson,
and the work goes into the boundary rather than into scrubbing.

The case question is settled. On the devbox (2026-12-03), `op run` printed
the name as stored, in lower case and in upper case. The first two came back
concealed, and only the upper-case form showed, which nothing in the estate
prints. The action's own proof then showed a machine's name as
`<concealed by 1Password>-wk-201` (2026-12-04).

## Deferred

- **One schema for the config (#567).** The config's shape is implemented
  twice - the HCL's reader and `scripts/contractor/config` - and held together
  by contract tests over a shared fixture corpus. A published JSON Schema that
  the editor, CI and both readers validate against removes the second
  implementation rather than checking it; what a schema cannot say, such as
  unique octets, stays in code as the stated exception. It is the same goal as
  the "two config-contract implementations" entry in `docs/ideas.md`. Found in
  epoch 02's abstraction review, 2026-09-27.
- **One mask for everything a job publishes (#970).** Today each published
  file keeps vault values out its own way: the as-built record refuses one
  that "holds anything real", the converge and the roll quote their logs
  through the masked action's `record`, and the action passes its outputs
  through `op run`. One mechanism should do it: every file a job uploads or
  quotes passes through the same masking before it leaves the runner. Agreed
  with the operator 2026-12-04 as a consolidation candidate.

  Two limits bound it. 1Password masks a value only as it is stored, so a
  value base64-encoded or escaped gets through. The next step is the masked
  action also registering each value with `::add-mask::`, so the runner masks
  its base64 (at all three alignments), JSON, URL and XML forms in the job
  log (actions/runner, `src/Runner.Common/HostContext.cs`). That covers the
  log only, not files. And tofu's state holds secrets the vault never sees:
  the Talos cluster secrets, the kubeconfig's key, the tailnet keys and a
  generated password. So the contractor still prints tofu's errors only as
  summaries. Masking makes that unnecessary only for values the vault holds.

## Outcome

_To be filled in at close._
