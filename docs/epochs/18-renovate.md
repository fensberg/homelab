# Epoch 18 — Renovate

- **Tier / path:** `.github/renovate.json`, `scripts/procurement/`,
  `scripts/tasks/update/`, `.github/workflows/`, `infrastructure/`
- **Branch:** one per piece, from `main`
- **PR:** one per piece, listed under [History](#history)
- **Status:** In progress. Began 2026-12-22 on #1098, which held this record
  until 2026-12-26
- **Closed:**

## Roadmap

As of 2026-12-27. A pull request that finishes a step ticks it here.

| Work           | Where it stands                                                                                                                                            | What is left         |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------- |
| **Runner fix** | Done 2026-12-26. Both sets of runners run the new version, and deploys run again (#1308, #1311)                                                            | Nothing              |
| **Signing**    | Done 2026-12-26. `main` signs what it publishes, everything here refuses what is unsigned, and so does every machine for the runners' image (#1314, #1316) | Nothing              |
| **Cache**      | Done 2026-12-26. `main` fills it and the checks use it (#1312, #1313)                                                                                      | Nothing              |
| **Renovate**   | It can move every version here. It has run clean, and runs at 01:00 and 05:00 UTC (2026-12-27)                                                             | Dependabot's removal |

### Runner, cache and signing, in this order

- [x] **1. The new runner version merges** (#1308), and `main` builds and signs
      the image. Done 2026-12-26.
- [x] **2. Both sets of runners move to that image** (#1311). Done 2026-12-26.
      A deploy ran on the main set three minutes after the merge, and the
      nightly integration tests on the batch set.
- [x] **3. GitHub's cache action is let in** (#490, #1312). Done 2026-12-26. The
      operator added it to the setting by hand, because the merge stopped the
      converge that would have (#1266).
- [x] **4. The checks use the cache** (#490, #1313). Done 2026-12-26. `main`
      saves the downloads and the compiled dependencies, and a job fetches only
      what its own change moves.
- [x] **5. The cluster refuses a runner image `main` did not sign.** With it: a
      check that Sigstore answers before a machine is restarted, and the way
      back by hand, written down. Trying that way out is #1305. Done
      2026-12-26 (#1314, #1316): all six machines list the rule.
- [x] **6. The runners use `latest`.** Done 2026-12-26. A tool that moves
      reaches them with one pull request. The rules that want every image pinned
      by digest let this one by, and `validate / updates` passes over no other
      image of ours.

### Renovate

This does not wait for the list above.

- [x] **7. The last pieces.** Done 2026-12-26.
  - [x] What `main` holds already does not wait the week again (#1317).
  - [x] A fix for an npm package that only the lock names does not wait the
        week (#1233). Built 2026-12-26: before a run, GitHub's advisories are
        asked about every package the lock holds, in a few requests, and pnpm
        is told of each version that mends one. It waits pnpm's own day all
        the same (the operator, 2026-12-26), since a poisoned release can be
        called a fix. Tried on `semver` 7.8.5: held back it stays, and named
        it moves to 7.8.6. No run of Renovate has used it yet; step 8 will.
  - [x] A tool's security fix has a pull request of its own, so one our
        checks refuse holds up no other (2026-12-26).
  - [x] `.github/workflows/offline/image.yml` goes. Nothing reads it since
        #1303. It went with step 6.
- [x] **8. A clean run,** started by hand. Done 2026-12-27. There had been
      none since 2026-12-23. What made the last one red was mended first
      (#1284), and what was built after it ran for the first time: Talos and
      Kubernetes (#1290), Flux (#1293) and the fixes for vulnerabilities
      (#1297, #1300).
  - [x] The first try, 2026-12-26, was red. Its pull requests opened, ten of
        them with no lock. What it showed is mended: see "A bad minute at
        GitHub" below.
  - [x] The next one built those ten again and was green (2026-12-27). Every
        lock is of its own version, Go's fix has its pull request, and the one
        label is on the one critical fix.
- [x] **9. The timer,** at 01:00 and 05:00 UTC, and the cluster's watch on
      whether it ran. Built 2026-12-27. The watch reaches a site with the
      platform release it moves to next.
- [ ] **10. Dependabot goes,** once Renovate has run on its own timer. It takes
      checks away, so it comes alone. #1098 closes with it, and this epoch
      closes when both lists are done.
- [ ] **11. An update brings the files generated from it,** so that more of them
      arrive green. It need not wait for step 10. Renovate stops there: it
      does not judge a new version, change our settings or migrate anything
      (the operator, 2026-12-27).
  - [x] Cilium, the cloud controllers and Flux: what each renders to, and the
        schemas of Cilium's and Flux's definitions (#1348).
  - [x] The schemas of a chart's definitions, where a manifest here uses one:
        CloudNativePG, cert-manager and the Prometheus stack. A chart's update
        still waits for somebody to read the chart, until #1262.

### Afterwards, and not needed to close

| What                                                                                  | Where                               |
| ------------------------------------------------------------------------------------- | ----------------------------------- |
| What each chart makes is committed and scanned. Chart updates wait for it             | [19](19-least-privilege.md) (#1262) |
| Pick the version to be on by one rule: supported, a week old, no serious flaw. Done   | #1299                               |
| Remove a tool whose project is over, and look hard at one that has gone quiet         | #1367                               |
| One writer to the Actions cache, checked before it saves. The sweeper clears it. Done | #1304                               |
| Trials for a red security pull request. Parked, 2026-12-26                            | Below                               |
| Newer versions, as commits on a branch the agent has committed to. Parked, 2026-12-26 | Below                               |
| Each image is pinned once                                                             | #1143                               |
| A site's pin moves itself                                                             | [16](16-fast-feedback.md), piece 14 |

Renovate's own pull requests may sit open and red meanwhile. This is building
Renovate, not working through what it proposes (the operator, 2026-12-24).

## Goal

Every version this repository pins has something that proposes its next
release, by itself, and an announced vulnerability is proposed at once. One
tool does it. A tool that moves is in use when its pull request has merged,
with no second one behind it, and a stranger's server having a bad minute does
not stop the work.

**Where this leads (2026-12-27, the operator):** to be so sure of a pull
request of Renovate's that approving and merging it by itself, after some time,
can be considered as a rule. Nothing of that is decided or built. Two things
follow for the work here. A green one has to be the one best choice, since
nobody would look. And a red one is mended at its cause, for every update of its
kind, and never only made green.

**An update is red until the engine can deliver it (2026-12-28, the operator).**
The open pull requests are the engine's acceptance tests: they wait until it
builds them, confirms them and accepts them itself. A green one that should
not be is a gap in what is tested, and worse than a red one, because nobody
looks at it. So a green one is read as critically as a red one, and turning
the dishonest greens red comes before what makes them green again. The first
is Talos, whose plan passed with a notice. For the rest, nothing runs an
update before the live site does (#1409).

## Why

Talos 1.14.0 came out on 2026-09-16. Nothing had proposed it three months
later, when the operator noticed (#1098). Dependabot failed on every run for
the machines' providers, because it cannot read OpenTofu's lock, and nothing
read `scripts/versions.env` at all.

Dependabot was a stopgap, used until there was a cluster to run anything on
([01](01-ignition.md)). It cannot move a chart, or an image inside a workflow's
`container:` block. It also never runs this repository's hooks, so what a hook
tidies became an exception written for a bot.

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
presets), which is one more reason.

**Why the runners and the cache are here.** Both follow from versions that
move. The checks image fell 23 tools behind, because a line named it by digest
and nothing moved that line, so every job downloaded those tools again. On
2026-12-25 such downloads failed several runs, one of them in the merge queue.
The same day the estate's runners stopped, on a runner version from August.

## Scope

In scope: what proposes a version, what refuses one, how an update reaches the
image it is used from, and what a check downloads.

Owned elsewhere:

| Work                                          | Owner                                    |
| --------------------------------------------- | ---------------------------------------- |
| Signing what `main` publishes                 | [16](16-fast-feedback.md), piece 13      |
| How a check finds its image                   | [16](16-fast-feedback.md), "Which image" |
| A site's pin moving itself                    | [16](16-fast-feedback.md), piece 14      |
| Moving Kubernetes on a site that stands       | [05](05-node-lifecycle.md)               |
| The cluster refusing any other unsigned image | [17](17-assurance.md), piece 13          |

## Acceptance tests

"Built" means merged. It is ticked when it has been seen to work.

- [x] **1. A provider's release opens a pull request.** Proxmox's did (#1258).
- [ ] **2. A Talos, Kubernetes or tool release opens one.** A tool's did
      (#1256). Talos and Kubernetes are built (#1290), and no run has happened
      since.
- [ ] **3. An announced vulnerability has its fix proposed in the next run,**
      with no wait, marked as security, whatever kind of version it is. Every
      other update still waits. Built (#1297, #1300); no run since.
- [x] **4. A version Renovate cannot move, or with nowhere to look up its
      vulnerabilities, fails the check** (#1240, #1297).
- [ ] **5. Renovate runs by itself, twice a day.**
- [ ] **6. Dependabot is gone,** not merely joined. `.github/dependabot.yml` is
      deleted, and Renovate has landed at least one update Dependabot could not
      reach: a chart's version or a workflow's `container:` digest. "Renovate
      is configured" is not the test. From [06](06-consolidation.md).
- [ ] **7. A bump raised by Renovate passes the Format lane without a person
      running `task fix`.** From [06](06-consolidation.md).
- [ ] **8. A tool that moves reaches the runners with one pull request.**
- [ ] **9. A check downloads only what its change moves** (#490).
- [ ] **10. A package only a lock names gets its major version offered by
      name** (#1439). With such a package a major version behind, a run opens a
      pull request that names the package and both versions, and nobody had to
      write its name down first. The lock's own refresh still brings every
      smaller update, without that major version, and is green. A major version
      its tool cannot take is on the issue of what is held back. The pull
      request is green only if a check ran what uses the package. For uv's lock
      and for pnpm's. Refusing a hidden one is built; offering it is not.

## Decisions

Dates are when the operator decided.

### How Renovate runs

**Chose (2026-12-22):** Renovate alone, on GitHub's runner, as an App of its
own whose key nobody holds. It proposes and can never merge.
**Because:** signing in with no stored key works only from a GitHub job, and a
job there has no way into a site.
**Rejected:** running it in the cluster, as 06 had planned. A dashboard,
because an issue that never closes says nothing: a run that had a problem fails
instead. Its GitHub Action, which writes the token on a command line; the
project's own image is run directly. Merging small updates by itself, because
the operator's approval is the only gate before the estate.

- **One file defines what it does (2026-12-23):** `.github/renovate.json`.
  Rules are not spread over the repository. A version Renovate cannot read by
  itself gets a pattern there that matches the text as it stands, not a comment
  beside the version.
- **Twice a day (2026-12-23), both in the early morning (2026-12-26).** One
  run fills the runners for hours, so it is not to meet anybody at work (the
  operator). The first run brings the shared pull request up
  to date. The second, after its checks have had time to finish, tries what
  failed and sets the culprit aside, so a refused update holds up the rest for
  hours and not a day. They start at 01:00 and 05:00 UTC (2026-12-27, the
  operator): clear of the mutation tests at 02:00, the converge at 03:13 and
  the integration tests at 04:00. If the checks are still running at five, it
  is left to the next day.
- **It can still be started by hand.** The cluster watches the timer's runs
  as it does every other schedule's: one that failed, and none in thirty
  hours, are each an alert.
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
- **A branch the agent has committed to still gets newer versions, as commits
  (2026-12-23).** Renovate can only replace a branch, so it leaves such a one
  alone and its version stands still. Our own run adds the newer version on
  top. Not built, and parked (2026-12-26, the operator). Without it the version
  that was fixed is merged, and the next run proposes the newer one.

### What goes in one pull request

**Chose (2026-12-22):** one open pull request with every routine update. Each
run adds to it, and the next starts when it has merged. A major version and a
security fix are apart from it.
**Because:** the twenty runners are to be used well, and each pull request that
moves a tool costs a whole run.
**Rejected:** a weekly schedule, and a limit on open pull requests. Both were
agreed earlier the same day and dropped for this. A rule that takes the
runner's version out of the shared one (2026-12-26): one sitting open for days
is a sign of this being built, not of normal running.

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
  - **Charts have one each from the start.** Each is judged by the pods the
    new chart makes, and stays refused until it has been tried.
  - **OpenTofu is the first.** From 1.13 a plan no longer says what a
    scripted step runs under, and the rule that reads it refuses a plan that
    does not say.
  - **What stopped OpenTofu 1.13 is mended (2026-12-24).** The rule on
    scripted steps takes from the plan which steps there are, and
    from the `.tf` files what runs each.

- **An update that nothing here has run leaves without a trial (2026-12-29,
  the operator, #1446).** It is refused by a rule and by no check that a trial
  can run, so the shared pull request stayed red and a run said nothing had
  failed. The run now asks the rule itself which updates it refuses there, and
  gives each a pull request of its own. It asks whatever the checks say, and
  as `main` has the rule.
  - **At the next run, and not before it gets in.** The rule judges what a
    change does to the files, and before the shared pull request is built there
    is no change to judge. Earlier would take a second copy of the rule.
  - **By name:** a pin by its own, a provider by its own, and anything else by
    the one file it is in. A directory was the plan, and can hold several.
  - **The job that asks can only read.** The one after it holds the token that
    writes, and is handed the names.

### An update that leaves is out of the code

**Chose (2026-12-28, the operator):** a pull request cannot hold an update it
does not name (#1398). A run decides first and writes nothing: which update
goes in which pull request. One that holds more than that is then built from
`main`, and not from what was on its branch.
**Because:** a pull request is approved by what it says. setup-go was set aside
from #1234 and left its description, and stayed in its code. Renovate adds to a
branch that is there, and sees that an update has left it only by its own
cache, which a run here starts without.
**Rejected:** letting it write and mending what came out wrong, which was built
first. The operator wants it made impossible, and not looked for afterwards.
Keeping Renovate's cache, because the day it is lost the fault is back with no
word of it.

- **The commit says what it was built from,** a line for each update
  (`commitBody` in `.github/renovate.json`). It is with the code it is about, so
  there is nothing to lose. `main`'s history then says as well what "update all
  non-major dependencies" moved.
- **If it cannot be told what has to leave, nothing is written.**
- **It holds however an update leaves:** set aside, left out for a flaw, or
  needing more than we run.
- One that holds several updates and does not say which, from before this, is
  built from `main` once: five were open. One that somebody else has committed
  to is left alone, by Renovate and by this.
- Deciding takes a run about five minutes. What it looked up is kept for the
  writing, in the same run.

### What the shared pull request comes to

**Chose (2026-12-28, the operator):** of ten updates of which seven fail, the
operator is handed one red pull request with all ten, and after the next run
eight: the seven, each red by itself, and one green one with the other three.

- One look parts all seven, because each is tried alone.
- **All of them can be refused.** When every update a check takes failed, the
  run put it down to the check and parted none. `main` is now tried beside
  them each time, and when that passes, it is the updates.
- **Not eight from the start,** which the operator would have liked best: it is
  known which seven only when each has been through every check. A pull request
  that moves a tool took 199 runner-minutes, so ten would be about 2,000 before
  the first is opened.
- An update refused only by the plan, or only together with another, is not
  found this way. The run says which check it could not try.

### A bad minute at GitHub

The run of 2026-12-26 moved or opened 23 pull requests. Ten had no lock,
because the order that writes it downloaded some fifty files again for each
one, and GitHub refused one of them (503).

- **An order downloads only what moved.** A file whose version and address are
  the lock's keeps its line. What is installed is held to the hash either way.
- **A lock that was not written is tried again by the next run.** Renovate did
  that only when somebody ticked a box. A pull request somebody else has
  committed to since is left as it is.
- **A pull request with no lock is stopped by its first job** (the operator).
  Renovate opens one all the same and has no setting against it, and closing it
  would tell Renovate the version is not wanted. Each of the ten had every
  check run on it. The check takes 12 milliseconds in a job every lane waited
  for already.
- **The lock says at what version every pin was ordered.** Node had moved with
  the checksums of the version before, and every check passed (#1337): they are
  in a file that does not say what version they are of. The base images,
  Sigstore's list and the cloud controllers were open to the same. An order
  writes the lock last, and the next one makes up for one that failed.
- **Pull requests go in whichever comes first (2026-12-27, the operator).**
  Node's was in conflict the moment Go's was merged (#1337): the two images
  were on lines that touch, which git reads as one change. It was the only such
  place. There is a line between them now, and `security guard-updates` refuses
  another. Two kinds are left that can still be in each other's way: npm's
  packages with the refresh of their lock, and Go's packages with those that
  have no releases. Each pair writes one lock, worked out for all of its
  packages at once, and two of those put together are one nobody worked out.
- **The trials ran for nothing.** The shared pull request was in conflict, and
  GitHub had not worked that out yet, so it is found here now. Two trials broke
  on a directory whose name starts with a dot.
- **Each problem is one line with its cause.** The log was 142,000 lines, 98%
  of them one page of release notes that GitHub did not serve, 36 times over.
  Release notes that are missing are said and no longer fail the run.
- **Only a critical flaw gets a label** (the operator), `severity:critical`.
  One with two critical flaws looked the same as one with a single medium. A
  label for every severity was built first and taken out: when everything has
  a label, nothing stands out. How bad the others are is in the description.
  Renovate leaves its own label out when it finds one of somebody else's, and
  the one that asks for a rebuild counts as that (#1334). So a run puts back
  what Renovate meant, after it (`scripts/tasks/update/labels.sh`,
  2026-12-28).

### Which versions move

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
- **Go moved here on 2026-12-23,** every package, those taken in through
  another included, with `go mod tidy` run in the same commit. A release
  that needs a newer Go than ours is not proposed until Go has moved. Four
  packages have no releases, and Renovate does not look at which Go they
  need, so they had one pull request between them. Since 2026-12-27
  the step before Renovate looks: a package whose newest commit needs a newer
  Go than we run is left out until Go has moved, and the others go ahead
  (#1254, the operator). It stays at the commit it has, because Renovate can
  propose the newest one and no other. With that, nothing was left to keep
  them apart for, and they share the pull request of the rest (2026-12-29, the
  operator): `go.sum` is one sorted list, so two that each move Go packages
  meet in it, as #1234 and #1254 did. Two lines cannot be kept apart there, as
  Go's and Node's are in the runner's image, because Go writes the file again
  at each update and drops what it did not put there. When one breaks
  a check, its whole module is set aside, since what moves is one `go.sum`.
  Dependabot's entries for it left after it, with the rule that held them:
  a retirement comes alone.
- **npm moved here on 2026-12-23,** with its lock. A package only the lock
  names is moved by making the lock again (#1233), looked at in every run
  and in a pull request of its own, since Renovate does not mix that with
  other updates. The week's wait is handed to pnpm for those too, and a rule
  holds that it is: without it pnpm's own wait of a day is all there is. A
  fix for one of them therefore waits a week, where a fix for a package
  `package.json` names does not. Dependabot's entry for it left after it,
  with the rule that held its cooldown.
- **The week is for what is new (2026-12-26, the operator).** An update less
  than a week old is not taken, and nothing moves to an older version. pnpm
  holds the whole lock to the week, what `main` holds already included, so two
  packages Dependabot had moved early had an update two months old refused,
  and its pull request opened with no lock (#1278). A fix merged the day it
  came out would do the same for a week. So `task update:versions` tells the
  pnpm Renovate runs each version `main`'s lock holds, read in every run and
  written down nowhere (#1317).
  - **Tried** with the pnpm in Renovate's image: the refused update got its
    lock, one two days old was still refused, and a lock made again from
    nothing moved nothing back, where without the list it moved two packages
    back.
  - **As flags, through a program of the same name found first.** Renovate
    gives pnpm flags of its own, and pnpm then reads no setting that says the
    same.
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
- **An image a chart ships is switched off by a rule, and the guard follows
  each (2026-12-24).** It moves with its chart, and proposed by itself it
  would leave that chart. So the rule stays, and passes only while every
  version it matches is moved by something else.
- **Every chart moves (2026-12-24).** cert-manager's, CloudNativePG's and
  the monitoring stack's waited for a run to make the schemas of what they
  define. A run did not, because that took a program run from the update's own
  branch, which is what a run may not do. Since 2026-12-27 it does: `main`'s
  script draws them from the chart that is rendered for its images.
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
- **An image a manifest, a script or a test of ours names is moved by
  Renovate itself (2026-12-24)**, its version and its digest together: the
  tunnel's connector, the exporter that watches the scheduled workflows,
  BuildKit, and the image a test holds a volume with. Quay and Kubernetes'
  registry each say when an image was put there, in a list Renovate does
  not read for it, so each is asked for that. The workstation's connector
  is the same program and moves in the same pull request.
- **An image a Dockerfile starts from moves with its version
  (2026-12-24).** The version is in `versions.env` and the digest in the
  Dockerfile, so the order that writes the tools' lock writes it as well:
  Go's and the runner's, and Node's with the checksums of its files, which
  the workstation's install script holds them to.
- **Cilium and the cloud controllers move, a pull request for each family
  (2026-12-24, the operator).** Merged, a new version waits for a platform
  release, and the plan refuses one that alters a machine before it. The
  controllers' charts are dated by GitHub's API like the others, and the
  order writes the digest of the image each ships into the values it is
  rendered with. What is rendered is in the pull request too (below).
  Talos and Kubernetes came next (below), because Talos says which
  Kubernetes it can run and nothing refused one it cannot: 1.38 was released on
  2026-12-16, and Talos 1.14 runs none newer than 1.37.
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
  - Two versions are nobody's to choose, and the order pins them with the
    one they come with: etcd with Talos, and kustomize with kubectl. Both had
    been left behind: etcd was 3.6.10 where Talos 1.14.7 runs 3.7.4, and
    kustomize 5.7.1 where kubectl 1.36.4 has 5.8.1. The Gateway API was a
    third until 2026-12-27 (below).
  - **A site that stands keeps its Kubernetes** until epoch 05's Kubernetes
    stage is built, because a converge sends it to every machine at once.
    The plan refuses it on the pull request that moves the pin, and not only
    on the release that would carry it: merged, it would be in every later
    release of the platform, and each would be refused whatever else it
    held (`policy/conftest/rules/plan_keeps_a_sites_kubernetes`).
- **Flux moves, in a pull request of its own (2026-12-24, the operator).**
  The order writes the digest of each controller from the install that
  version's release publishes, and the install is rendered in the pull
  request (below). Unlike Cilium it does not wait for a platform release:
  each site's Flux reads `main`, and applies a new Flux to itself once it is
  merged.
- **Those three arrive rendered (2026-12-27, the operator).** What a version
  renders to was left to a person at first, and so every pull request of
  Cilium's or Flux's arrived red (#1328, #1340). The order now renders it, and
  draws the schemas of Cilium's and Flux's definitions again.
  - **Nothing of the branch is run,** which is why it had been left out: the
    order runs beside a token that can write. The scripts and helm are
    `main`'s, and the branch gives them versions and values, as text.
  - **Flux is put together without its new program.** Its release publishes
    the parts the program is made with, and
    `scripts/tasks/render/cluster.sh` puts them together as it does. A
    pull request's checks hold no token, and they compare the result with what
    the new program itself makes
    (`TestFluxsInstallIsWhatItsRenderMakes`). Tried at 2.9.4 and at 2.10.2:
    the same 31 objects.
  - **Not `install.yaml`,** which the release publishes whole: it has every
    controller, and none of the labels and network policies.
  - A proof that quoted the version it starts from failed on every move. Those
    of Cilium, the cloud controllers and Flux no longer quote one.
- **The Gateway API comes from its own project (2026-12-27, the operator).**
  Its definitions came through a chart of Traefik's, whose newest version
  still carries 1.5.1. Traefik 3.8 was built for 1.7.0. It watches a kind
  that 1.5.1 does not define, waits for it without end, and answers that it
  is well: by its source, and not tried here, every address would have
  stopped and the rollout read as a success (#1339).
  - **The project's own file, by its hash,** the standard channel. The order
    writes what Flux applies from it, on the pull request that moves it, so
    no person renders anything.
  - **Its admission policy is left out.** It refuses older definitions and
    the experimental ones, which our own pull requests do already.
  - **Never older than our Traefik was built for.** Traefik names the
    version in its source. It is read when Traefik's chart moves, into
    `scripts/carried-versions.json`, and
    `policy/conftest/rules/carried_versions` refuses older definitions. When
    this was made, 1.5.1 was already older than the 1.6.2 that Traefik
    3.7.14 names, and nothing had said so.
  - **The definitions go first,** in a pull request of their own and live
    before the Traefik that needs them, so that a fault in one is not taken
    for a fault in the other.
- **The workflows' actions and GitHub's runner images (2026-12-24, the
  operator: next and not last).** Renovate's App may change a workflow
  file from here on, on its own branches. The vault's credential goes to
  `main` alone and the estate's runners admit named workflows as they are
  on `main`. But a workflow on a branch can write to the registry, and main
  reused and delivered what it found there, so this waited until nothing is
  reused, delivered, planned or converged onto unless main signed it (#286;
  epoch 16, piece 13). What is left: one can report a check of any name as
  passed, and cannot approve; and no site's cluster asks who signed the
  runner's image, which is pinned by digest in a reviewed change (steps 5 and
  6 of the roadmap end that). CodeQL's
  action was pinned to a tag Renovate cannot order, and is pinned to a
  release now.

- **Nothing is proposed that needs more than we run (2026-12-27, the
  operator).** _"I'd want it to give us the full package update of our current
  and then if and only if we update to 1.27 then it starts feeding us 1.27
  updates."_ One rule says it for everything, and names no kind of package.
  Renovate reads what a version needs for each kind whose publisher says so,
  and before each run it is told which Go and Node are in
  `scripts/versions.env`. Python is written in `.github/renovate.json`,
  because it is the oldest one the tools' lock is made for and none we run.
  - **Two kinds Renovate does not read, and we do.** A chart says which
    Kubernetes it needs, and Helm refuses to render it for another. Every
    later chart is rendered already to see what it runs, so each is rendered
    for our Kubernetes, and one Helm refuses is neither proposed nor taken as
    a fix. A Go package with no releases is asked of Go's own index.
    Renovate reads `.github/renovate.json` after what a run hands it, so what
    is left out this way is said in `force`. The first run without that took
    the package all the same (#1254).
  - **What nobody reads is said in each run,** counted by kind: an image, a
    program from a GitHub release, a provider. Cilium's chart is among them,
    since it is not rendered here at each later version. Only the checks on
    their own pull request can tell. So is what was left out, of what is newer
    than ours. How many versions said what they need is not known: Renovate
    writes down only those it left out.
  - **Why the Go is told as `<=1.26.12`.** That is how Renovate itself writes
    the Go of a `go.mod`, but only to the minor, so a package that needed a
    newer patch than ours got through. A bare version lets through everything
    of the same major. Python is written to the patch, because Renovate warns
    of `3.12` on every Go package, and a warning fails a run.
  - A fix for a flaw that needs more than we run is not found, and the run
    fails and names it, so that somebody moves what it waits for.

### What stands in the way of a newer version

**Chose (2026-12-28, the operator):** one issue for each thing that holds
others back, as tech debt: "Python is holding back newer versions", with each
that waits for it. A serious flaw with no fix keeps one too. A run opens it,
writes the list again when it changes, and closes it when nothing waits.
**Because:** the run's log said it, and nobody reads that, so one old version
could hold back others with nobody knowing.
**Rejected:** saying it on a pull request. There is none for what is held back.

- The week every version waits is not said, and neither is a flaw nobody rated.
- A run that could not ask everybody leaves the issues as they are. It would
  close one for what it missed.
- The run that proposes keeps them, as it puts back labels. A job of its own
  would name hosts of its own, and a new host has to come alone. Renovate is
  never handed the token that writes an issue.
- **Talos and Kubernetes keep a pull request for each minor version.** Their
  publishers support no other way. A roll that walks several by itself was
  offered and refused: the operator would rather be handed each. Nothing else
  goes in steps.
- **The shared pull request keeps its mix,** a new minor version of Go with it.

- **A major version does not arrive unseen in a lock (2026-12-31, the operator,
  #1439).** A lock made again takes any version the package above allows, and
  its pull request says "all locks refreshed" and no more. #1380 took
  `python-dateutil` from 2.9 to 4.0 so, and every check was green.
  `policy/conftest/rules/majors_are_named` refuses it under
  `scan / weakening`, in uv's lock and in pnpm's, unless something our own files
  name moved in the same change and brings it. Then the change says what it
  updates, and what that needs is its publisher's to choose.
  - **Its way in is to be named.** Once a file of ours names the package,
    Renovate proposes its major versions by themselves, as it does any other.
  - **A year is no major version.** `certifi` and `tzdata` are numbered by it.
  - **Go is not read.** A major version of a Go package is another package.
  - **What it held when it was made.** Of nine changes to a lock it refused one,
    #1380.
  - **Not built, and set aside for Tuppr (the operator):** what then offers the
    major version. Until it is, one such package holds back that lock's other
    updates, and naming it by hand is the only way in. It is acceptance test 10.

### An update a site runs is red until something has run it

- **Refused until its kind is run (2026-12-28, the operator, #1409).** A
  chart, an image, Cilium, Talos or Kubernetes at another version was green
  once it rendered, its settings fitted and it planned. Nothing had started
  it, or put it over the version the site runs. A green that is not true is
  worse than a red check, because it hides what is not covered. So
  `policy/conftest/rules/site_updates_are_run` refuses every such update,
  security fixes too, and its `run_by` names the check that runs each kind.
  It is empty today. A check that runs one lands with its line there, and
  that kind can be green again.
- **It is asked where the weakening gate is asked.** That one already hands
  main's rules every file a change touches, before and after, and is
  required. So there is no new job and no new check to require, and the
  refusal shows under `scan / weakening`. A job of its own was the other way,
  and would have read the same files again to say it under a better name.
- **A version nobody has placed is refused.** Each name in
  `scripts/versions.env` is something a site runs or a tool the checks run
  on. A tool's update stays free: the change's own checks are run with it.
- **That was not so of Go and Node (2026-12-29, #1444).** A pull request is
  checked in the image `main` built last, with each tool it moves installed over
  it from the lock. Go and Node were not in the lock, so #1337 was green on the
  Node before it. They are deliveries like any other now: approved first, as a
  new supplier comes alone, and then ordered and installed the same way. Go's
  is the archive its own command downloads, from the module proxy every check
  reaches already. Node's needs one new host, for the two checks that run Node
  and the one that tries an update again.
- **The lock is the one place that says which Go and Node (2026-12-29).** The
  image took them from their publishers' images, by digests of its own, and a
  workstation held Node to checksums of its own. Both take them from the lock
  now, and the workstation's checksums go next, alone, because taking a guard
  out comes by itself. A workstation's Go still comes by the `go` command,
  which holds it to Go's own checksum database.
- **A check says it takes Go or Node when it runs them,** and a guard refuses
  one that does not. Another holds every version let through as a tool to one
  the lock can hand a check. A change that raises the `go` line of a `go.mod`
  past the Go in the image still comes after the change that moves Go: the
  half that downloads runs only what the image holds.
- **Nor of what the rule never looked at (2026-12-29, the operator, #1449 and
  #1466).** Every open update was read for a green it had not earned. None that
  was wholly green had one, and the red of #1234 hid two: a provider, which a
  pull request only plans with no network, and an action that `main` alone uses.
  `age`, `rclone`, `uv` and `talosctl` were listed as tools and taken by no
  check. All are refused now, and an action by its name, so one nobody placed is
  refused too. Two tests hold the lists: one to what the workflows of a pull
  request take and use, in both directions, and one to the kinds of file
  Renovate moves versions in.
- **They stay refused until a check uses them.** For `age`, `rclone` and `uv`
  that can be a test that runs the real program. What counts as having tried a
  provider is not decided: a pull request holds no credential, and is not to
  get one. It comes before #1446, which takes refused updates out of the shared
  pull request, and with them the red that hid these.
- **What it held when it was made.** Of 17 open updates it refused 10. Three
  of those had been green: the monitoring chart, Cilium and Kubernetes. Of the
  last 40 merges it would have refused three, each an update to a site.
- **What runs them is a mock-up of the site (2026-12-28, the operator).** The
  update's pull request builds a small copy of the site at the versions it
  runs, moves it to the new ones, and is green only if everything still
  works. The whole design is on #1409.
- **Real Talos machines, by Talos's own command.** kind was planned for #897,
  and can never run a Talos update, so it would have been replaced. It costs
  the same. #897 uses this one instead.
- **`talosctl` itself, and not the action that wraps it.** The operator asked
  for a common tool over one of our own, and `talosctl` is that tool. The
  action Talos's documentation points to makes and removes the machines, and
  cannot take their network away, serve images from a copy, or boot the image
  we hold by its hash. We would have written those ourselves.
- **QEMU goes on the job's own machine, from Ubuntu's archive.** It is what
  runs the virtual machines there, as Proxmox does at a site. The QEMU guest
  agent is something else, and stays out as epoch 01 decided.
- **Its machines are made from the release's image without the overlay
  (2026-12-29).** The first run showed why: Talos counts a machine as started
  when all its services have, and the overlay's waits for a key the mock-up
  does not hold, so none of the three ever did. It is the same Talos, and the
  image the untrusted zone is made from. So a mock-up that comes up says
  nothing about the overlay, which stays red with the others below.
- **The cluster's list is the only list (2026-12-29, the operator).** Which
  charts there are, their versions and their settings are read from
  `infrastructure/controllers` as Flux reads it. A first version had the
  charts it could move in a list of its own, and in the job's trigger, so
  the same thing had to be said twice. What the list cannot say is how to
  tell that a chart works, and that is all a chart brings:
  `scripts/tasks/mock-up/works/<chart>.sh`. A chart without one is not tried,
  and stays refused. One left behind by a chart that went fails a test.
- **What it does with one.** Flux puts it on as `main` has it, which is what
  a site runs, and moves it to what the change has. Ready is not enough,
  because it can be said of the old version: the new one has to be the one
  that runs, and then its test is asked. cert-manager, the first, has to give
  a certificate and renew one the old version gave.
- **The rule that refuses an update also says which are tried.** The merge
  gate asks it of every change (`task gate:updates-to-try`), from the one
  reading of the change, so the two cannot disagree. Most changes touch
  nothing a site is given, and are answered at once with no mock-up built. A
  change to the mock-up itself has it tried too. It comes in three steps,
  because a change is judged by main's copy: the question, then the job that
  asks it and is required, then the rule that lets through what was tried.
- **The job is one of the merge gate's own (2026-12-29).** It was a workflow
  with a list of the files that start it, and nothing waited for it. Now
  `tests passed` does, and takes a mock-up that was skipped as passed only
  when the question was answered with nothing to try. It tries the charts
  that moved (2026-12-30). It tried every chart that has a test until there
  were four, which took 23 of its 30 minutes. A change to the mock-up itself
  still tries them all. A change to how one chart is told to work tries that
  chart (the operator).
- **Each chart has a mock-up of its own (2026-12-30, the operator).** They were
  tried one after another on the same machines, so every chart added made the
  job longer, and it was given 45 minutes. Now each is a job, side by side. A
  run takes as long as its slowest chart, a chart that fails hides no other,
  and none is tried on what the one before it left. Each builds its machines
  again, which is five minutes: the four charts are about 38 runner-minutes
  and not 23. The limit is 30 again.
- **An update is taken back as well (2026-12-29, the operator).** What mends a
  site after a bad update is its revert, so the mock-up does that too. In order:
  the version the site runs; the update; the same update with images that are not
  there; and the site's version once more. Each has to work but the third, which
  has to be refused, and for that reason.
  - **Four steps, and once five (2026-12-30, the operator).** The site's version
    was put back twice, after the update and after the broken one. Once is
    enough: the update has run by then, so what it rewrites of its own data is
    rewritten, and the version put back has to work with that and with an update
    that failed. That is the harder of the two. When it does not work, the
    mock-up does not say which of the two was the cause.
  - **On every update,** because whether one can be taken back is different for
    each. One that cannot is red, says so, and waits for the operator.
- **The mock-up downloads each chart from its publisher, as a site does
  (2026-12-29, the operator).** Reading the packages kept in `tests/charts`
  was tried and taken back. It would have saved two hosts and gone on working
  with a publisher offline. But nothing asks the publisher again about a package
  once it is here, so one that was altered would have been tried, and green, in
  place of what the site installs. The hosts a chart needs are named first, in
  a change that does nothing else.
- **Traefik is the second chart that is tried (2026-12-29).** It works when it
  answers over HTTPS for a name, with that name's certificate and what is
  behind it, and still answers for the name it was given before it moved. The
  pod asked is the one of the version it is at now. The first run asked the
  youngest, and after the broken version that was the broken pod on its way out,
  because Kubernetes goes back to the pods it had.
- **A test asks what an update could break of ours, and no more (2026-12-30,
  the operator).** That is our settings, the rules every pod here keeps, and
  what we have written for a chart. How good a version is, its publisher has
  tested. Whether Prometheus still reads last week's data was proposed for the
  next one, and left out for that.
- **The monitoring is the third chart that is tried (2026-12-30).** It takes a
  rule and a target written the way ours are, and Grafana shows what they come
  to. Its operator replaces Prometheus after Helm has finished, so that is waited
  for, and only what was made since then counts.
- **What a site has before its charts is in `scripts/tasks/mock-up/site.yaml`
  (2026-12-30, the operator).** The monitoring's settings are tried as they
  stand, so it finds what they ask for: its namespace, and a disk of the kind a
  site has, on a worker's second disk. The Secret that says where alerts go is
  made by the script, each field holding its own name, because no Secret is
  written in the tree. What Flux fills in is filled in from
  `tests/flux-substitutions.env`. So neither the storage driver nor a real alert
  is tried.
- **OpenEBS is the fourth chart that is tried (2026-12-30).** It gives a disk
  asked for the way the state database's is, where our settings put it, that a
  program which is not root can write on, and it takes away the one the version
  before it gave. It makes a disk with a pod of its own, so the mock-up has the
  rule that says for that pod what it needs, as a site has.
- **Cilium is the fifth chart that is tried, and the first Flux does not move
  (2026-12-30).** A converge gives a site its network, from a file made of the
  chart, and starts its agents again. The mock-up does the same, and takes it
  through the steps of the other charts. Two answers of Cilium's own check are
  not taken as they come. It leaves out a test it does not know and passes, so
  how many ran is counted. And it looks only for the encryption Cilium says there
  is, so that is asked first. The check's pods do not say what they need, so the
  rule that says it for OpenEBS's pods is there for these too.
- **An update of Cilium that was tried is let through (2026-12-30).** The rule
  let through a chart that Flux moves and nothing else, so it refused Cilium's
  though the mock-up could try it. Now what moves in the network's own file is
  tried. Its pin is let through only beside that file: alone, it is a version
  nothing has run.
- **Talos is tried too, and brings its own checker (2026-12-30, the
  operator).** It is no chart. The roll moves it, so the mock-up moves it by the
  roll's command, `talosctl upgrade`, one machine after another, the workers
  first. Then it is asked, in Talos's words where it has them:
  - `talosctl health`, as the roll asks it of a site.
  - Every volume is there, a worker's for its data among them.
  - Each machine is still of the platform it was built as. Reading the installers
    showed that ours was not: the roll named the one for bare metal, and the
    machines are built for `nocloud`. It now follows from the disk image (#1495).
  - Cilium's own check, because a new Talos is a new kernel, and the network's
    encryption and its rules run in it.

  The machines are made by the release's own `talosctl`. The one an update
  brings makes machines for its own Talos. Our machine configuration is not
  tried: OpenTofu makes it, with a site's secrets, and the mock-up's machines
  have another. `talosctl validate` is Talos's own check of one (#1409).

- **A hypervisor is updated by the engine too, after Kubernetes (2026-12-30, the
  operator).** Nothing updates Proxmox today. Its versions are to be written
  here and proposed by Renovate, and the host fetches the signed release and
  installs them itself, with `ansible-pull`. So nobody needs a way in or a key to
  it, and a merge is all it takes. It has a break glass, and is built for one
  host, in a way that more hosts do not change (#1499).

- **An update is judged against the version of that chart it replaces
  (2026-12-30, the operator).** Whether the charts work with one another is
  the integration tests' question, asked of the site itself. So the job
  tries the charts that moved and no others.
- **A tool's own checker is looked at before a check is written (2026-12-30,
  the operator).** Cilium's opens connections before a move and says
  afterwards whether any was cut, which is how Cilium tries its own upgrades.
  So the mock-up is to run that, and of its checks only those of what we use:
  connections that survive the move, pods that reach each other across
  machines, traffic between machines encrypted, and Kubernetes' own network
  rules. The four charts before it were looked at again for one:
  - cert-manager's asks whether the cluster would take a Certificate, and
    makes none. Ours is given one, which asks that and more.
  - Traefik's says that it is running, and nothing of what it answers.
  - The monitoring chart brings none.
  - OpenEBS keeps an upgrade test with its source. It asks what ours does. But
    it installs a chart that is a part of the one a site has, with settings of
    its own, and refuses an install it did not make. So it says that OpenEBS
    can be updated, and nothing of our settings.
- **A chart that is tried is let through (2026-12-29).** The rule says that
  main's mock-up tries it, and `tests passed` waits for whether it works, so
  a run without those jobs is refused. An update that also changes what tries
  it is refused too: it could say of itself that it works.
- **An update of Talos that was tried is let through (2026-12-30),** with the
  `talosctl` that moves beside it, which is what the mock-up moves it with. Both
  only beside the new version's disk images, which a site is sent to.
- **An update that is a pin and nothing beside it is tried as well (2027-01-02,
  the operator).** Each update comes in by itself, whatever it is of, and is
  green or red on what it does to the site as it runs now. An update that only
  moves a line of `scripts/versions.env` could not be: the gate looked at a
  site's files alone, so it was refused and nothing could ever try it. Now the
  gate looks at the pins too, and the rule names what a mock-up tries each under
  (`by_pin`). Kubernetes is the first. The mock-up moves it with `talosctl
upgrade-k8s`, the command Tuppr runs, in the same four steps and with no way
  out. Tuppr itself is not tried by it (#1576).
- **Only a chart's update gets a mock-up, and only its own chart (the
  operator).** GitHub runs a limited number of jobs at once.
- **What it holds a chart's pods to (2026-12-29).** Every container asks for
  processor and memory. Every pod has a priority class of ours, stays off the
  control planes, refuses root and more rights, and drops every capability. A
  pod that does not is named with the container and the reason, and an excuse
  no longer needed is refused. So is a kind of object nobody has said makes a
  pod or not. The first run found Grafana's two sidecars asking for no
  processor time, which the list of settings could not see. The spelling
  check accepts one more word for it, Kubernetes' operator `NotIn`.
- **What cannot run there stays red.** The storage driver, the runners, the
  tunnel, the overlay and the cloud controllers need the hypervisor or a key.
  "Fail closed": each is looked at case by case, and the operator decides.
- **The charts themselves are kept here (2026-12-29, the operator).** A chart
  that stops reading a setting of ours says nothing, and its pods lose their
  size, place or priority. The test for that reads our settings, so it needs
  a person to read the chart again at every version. The finished pods say it
  themselves. So the package of each chart we install is in
  `tests/charts`, brought by Renovate in the update's own commit, and the test
  renders it with our settings as they stand and holds every pod to our
  rules. A generated file of what each pod asks for was proposed first. It
  would have needed the chart from the network, or a second copy to keep up,
  whenever one of our settings changed.
- **Helm runs in the checks for that,** so the five jobs that run the
  repository's tests may fetch it from its own site when a change moves it. The
  test itself has no network.
- **What a scan finds in the charts waits, by name (2026-12-29, the
  operator).** Trivy skips the packages, because it reads the publishers'
  settings and not ours. With ours it finds 36 things, and some are real.
  Mending them is #1262's work, and taking the skip out (#1453) is a
  requirement of it. The updates are finished first.

### How long a version waits

**Chose:** seven days, for what a bot proposes. A version we pick ourselves
does not wait, and neither does a fix for a vulnerability.
**Because:** the week protects against a release somebody poisoned.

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
- **A lock made again is dated by the tool that makes it (2026-12-29, the
  operator).** It names no version, so Renovate found no date and said of its
  pull request that it waits, for ever: #1394 and #1380, whose packages had
  all waited their week. Renovate goes by pnpm's own hold once it knows which
  pnpm runs. That is the one in its image and not ours, so each run asks the
  image. It has no such thing for uv, whose project holds every package to
  the week, so there alone a date may be missing, and the rule on the wait
  allows it nowhere else. It takes no version sooner.
  The first run after it did both, and ended red: Renovate says a warning of
  each date it goes without, and a run fails on any warning. That one is now
  no problem for a lock made again, and still one for any other update.
- **Renovate moves its own image (2026-12-24, the operator).** It comes from
  GitHub's registry, which gives no dates, and GitHub's API lists every
  build, hundreds a day, so the seven days could not be held to it. Its
  dates and digest are read from Docker Hub, where the publisher puts the
  same image. **This is the one exception** to dating a version by whatever
  serves it: the digest is what makes it safe, since one that differed would
  not be found where the image is pulled from. It goes when GitHub's
  registry says when a version reached it.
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
    first chart that carries them mended, or a later one as below.
  - **The fix is the latest safe version (2026-12-28, the operator),** and not
    the smallest that mends it: _"I'd want the LATEST, SAFE one that meets all
    of our criteria."_ It is a week old, on a line still supported, brings no
    serious flaw the smallest fix is free of, and keeps to the same major
    version, or for a platform part the same minor. The smallest had Node at
    24.22.1 with two later security releases out. When no such version is a week
    old, the smallest fix is proposed at once. Renovate is let every safe
    version from the fix up and takes the newest that needs no more than we run.
    Every kind is dated where we take it from: a registry for an image or a
    chart, npm, PyPI, Go's own index. GitHub's alerts for npm and Go packages
    are mended by Renovate itself with the smallest version it may take, so it
    may take the latest safe one alone. For a platform part the next line's fix
    is named as well. Each says what is wrong, who announced it and when.
  - **Each fix has a pull request of its own (2026-12-26, the operator),** a
    tool's as well as a platform part's, a provider's and a chart's. The tools
    shared one, which never came to be opened, and a fix our checks refused
    would have held up the rest. Trying each fix alone, as the routine shared
    pull request does, was designed for that and is parked: with nothing
    shared there is nothing to try. What it costs is a whole run for each,
    when several tools have a fix at once.
  - A version with nowhere to look is one to replace, and
    `validate / updates` refuses it. There is no list to put it on. A
    project that has a place and has announced nothing is not one.
  - **What a chart runs is asked on the pull request too (2026-12-31).** #1338
    was green and brought `bats`, with nowhere to look, and the night failed
    on it after the merge. Both now read the same images: those the site runs,
    which leaves out a chart's own tests unless its release asks for them.
    `bats` was one of those, so it fails neither.
  - A place that cannot be read fails the run at its end, after every other
    fix is proposed. So does a fix Renovate was told of and did not propose.
    A hole with no fix yet, and an announcement that is not clear about the
    version here, are said by name.
  - Each release line is judged by its own fix. One out for an older line
    says nothing of a later one, whose own may still be coming.
  - What is left: a project taken over could announce a fix that is its
    poison, which the review and the checks still stand before.
- **Going back to an older version (2026-12-25, #1299).** When nothing newer
  has the fix, a tool goes back to the newest older version with no
  serious flaw, judged by release line, and the bad one stays blocked until a
  fix is announced. For a platform part, a provider or a chart the run only
  says so. Kept out of this epoch: standing Renovate up does not need it.
- **One rule picks the version (2026-12-27, #1299).** Going back became part of
  it. The operator: _"We are not experts in every tool ever so we must rely on
  something else to tell us which version we should actually be currently on or
  which version to move to."_ Of the versions a week old, the newest on a line
  its publisher still supports with no serious flaw, or the least bad one.
  Serious is high or critical, and a lesser flaw is fine to have. Known
  flaws come from the places asked already, and supported lines from
  endoflife.date, approved for that (#1366). How it works:
  - The lookup before each run tells Renovate which versions to leave out: each
    newer one with a serious flaw ours is free of, reported as malicious, or on
    a line that is over. Renovate then proposes the newest of the rest, and
    withdraws a pull request for one that was left out since. The run says why.
  - A chart and Flux are judged by what each newer version of them runs. In the
    first try on the real pins, eight versions of Traefik's chart were left out
    for a flaw in the Traefik they run, and Node 25 for being over.
  - A tool goes back by a pull request, to a version at least a week old and of
    the same major version. Renovate's `rollbackPrs` does not do it by being
    told what is allowed, as first read from its source. It goes back only when
    it does not find the version we have, so it is shown the older one alone.
  - A flaw is looked up under its other names before it counts as unrated.
    One still unrated is said by name and decides nothing (#1375).
  - **Talos and Kubernetes go one line at a time (2026-12-27, the operator).**
    _"I want to trust the PRs open that are green being the one and only best
    choice."_ Talos had two, 1.14.9 and 1.15.0, because a patch was given a pull
    request of its own beside the minor version. Now the newest patch of our
    line is proposed, and the next minor version once we are on it, which is
    what Talos itself advises. The next comes first when our line is over, or
    when it alone is free of a serious flaw.
  - What it does not see: which line a chart is on, a product endoflife.date
    does not have (Talos, Helm, Trivy, rclone, semgrep), and an older version of
    Go or of a package in Go's index, which are dated only when newer. That one
    is named only as a flaw with no fix.

### The Python packages the tools bring

**Chose (2026-12-27):** `uv` chooses and locks them, in
`scripts/python/uv.lock`. They move in a pull request of their own, which
Renovate makes, and stay where they are when a tool moves.
**Because:** `scripts/deliveries.lock` names 161 Python packages, and every
order took the newest of each. An update of OPA brought five packages nobody
had asked for, one of them an hour old. Pull requests built either side of a
release were in conflict: 18 pairs of the first nine (#1034).
**Rejected:** our own resolver taught to hold them, which was built and closed
(#1364): Python would have been the one kind of package that did not come
through Renovate. And `pip-compile`, compared by running both: it locks for
one Python at a time, and can let no single package past the week, so a fix
would wait or everything would skip it.

- **The nine versions stay in `scripts/versions.env`,** like every other
  tool's. The order writes them into a project file for `uv`, has it lock, and
  writes the Python part of `scripts/deliveries.lock` from that. So what
  installs the tools did not change, and `uv` runs only where an order does.
- **`uv` holds every package to the week by itself.** What `main` holds that is
  younger is let past, to the day it came out, or `uv` would move it back. The
  tools are let past: which version to take is chosen in `versions.env`.
- **A flaw announced in one is said by name in every run,** with the version
  that mends it. A fix waits a day and not the week, and comes in the packages'
  pull request once the tools can do with it. With Checkov gone, one serious
  flaw is left on 2026-12-27: `mcp`'s, which semgrep holds at a flawed version
  (#1371). `virtualenv` takes its fix here. Trivy does not refuse any of them:
  it reads `uv.lock`, takes them for development packages and leaves them out.
  GitHub's dependency review does.
- **One of those gets no pull request of its own.** `uv` refuses a fix a tool
  does not accept, so it would have no lock in every run. GitHub does raise an
  alert for it from now on, because it reads `uv.lock`. Until Dependabot goes
  (step 10), its security updates may open one too.
- **Nothing is built to be locked.** A package with no wheel would run its own
  code to say what it needs, beside Renovate's token.
- **Tried** with Renovate's own commands: with `certifi` put back a version, an
  update of Semgrep left it there and changed Semgrep's lines alone, and the
  packages' update moved it and nothing else.
- **What changed in the lock:** no version. `uv` lists only the files our
  machines can install. It also left out `tomli` and `typing-extensions`
  where only an older Python than ours needs them.
- `uv` belongs to OpenAI, which was said when it was approved (#1365). It
  reads PyPI and holds no credential.
- **The old resolver went in the same change.** Its tests are replaced by more
  of the new one's, so nothing is checked less.

### When to leave a package, and when to take a major version

**Chose (2026-12-24):** a step at the end of the run opens one issue for a
package when a reason to leave it first appears: no release for a year, an
archived repository, its author marked it deprecated, a vulnerability with no
fix, or nothing uses it any more. It is replaced, dropped, or kept with the
reason written, and it fails no check. Not built.

**Changed (2026-12-27, the operator, #1367):** a tool whose project is over
gets a pull request that removes it, and one that has only gone quiet is
looked at hard. An old release does not tell the two apart:
`pre-commit-hooks` had none for 16 months, and was worked on that week.

**When a new major version is taken (2026-12-25).** We expect to move, and
early is easier, while less depends on it. How early is weighed by what breaks
if it is bad. Whoever reviews the pull request judges it, and no check does.

- A new tool starts on the current one, unless its authors call it a preview.
- Tests and tooling move early, once the checks pass: a bad one costs a red
  check. goldmark's second version is the first taken so (#1260).
- What the site runs on moves once the new one has settled, and always before
  the old one loses support.
- One that waits stays open and says what it waits for. That the old one still
  works is no reason. Closed, Renovate never names that major again.

### The runners use `latest`, and the cluster checks who signed it

**Chose (2026-12-26):** tools are pinned in code and changed by one reviewed
pull request. `main` builds the image, signs it, and only then calls it
`latest`. The runners name `latest`, and Talos refuses a runner image that
`fabricator.yml` on `main` did not sign.
**Because:** the review already happened when the tool was approved. An image's
digest exists only after it is built, so pinning it always takes a second pull
request. The operator: _"A 2nd PR every time is a non starter."_
**Rejected:** a name made from what the image is built from, written with the
tool. New runners would wait for every build. Storing a signing key of our own:
a stolen key signs as us from anywhere, and today only a run on `main` can.

- **It covers our runner image only.** Covering what a site needs to come back
  up would let an outage at Sigstore keep the site down. Widening it is a new
  decision.
- **The digest rule stays for every other image.** Ours goes without one only
  while the Talos check covers it.
- **Sigstore is asked right before a machine is restarted,** and the run stops
  with that reason if it does not answer. Talos fetches the list of trusted
  signers from there at boot and once a day, keeps it in memory, and cannot
  read the copy in this repository. The operator asked for this ahead of a
  machine's pull request. It sits before the restart instead, because a pull
  request can wait for hours between its check and its merge.
- **What it costs.** Jobs run on the old image while the new one builds, 13
  minutes at the last build, and until it is mended if the build fails. No
  runner starts while the registry is down. `latest` could be pointed back at
  an older image `main` signed.
- **The image's name is a committed fact, held to the scale sets.** Talos pulls
  an image no rule names without a word, so a wrong name checks nothing. Made
  from the site's config, the name would sit in the vault, where no check could
  compare it (2026-12-26, #1314).
- **Sigstore is asked after the drain,** the last thing before the machine
  changes. If it does not answer, the machine has its work back.
- **The check cannot be taken out by a pull request while Sigstore is down.** The
  machines' configuration arrives as a release, and a release has to be signed.
  It is taken off by hand, and a converge puts it back.
- **An image a machine still has is started without asking.** Talos checks at
  the pull.
- **Tried:** Talos 1.14.7's own check, on the workstation, against the real
  images. It takes the newest runner image, refuses it when another branch is
  expected, and refuses the unsigned one in use today.
- **The registry is asked at every start (2026-12-26).** `latest` with
  `imagePullPolicy: Always`, which a rule holds. A machine that has an older
  image would otherwise start the next runner from that.
- **A runner waits while the registry is down, by the source and not by a
  trial (2026-12-26).** Kubernetes 1.37.1 tries the pull again, at most five
  minutes apart. The runner controller 0.14.2 counts a runner whose container
  has not ended as running, so it neither gives up on it nor makes another.
  Trying it takes a registry that fails and comes back, and nothing here can
  make GitHub's do that.

### The downloads are kept in GitHub's Actions cache

**Chose (2026-12-26):** `main` saves what the checks download, and each job
restores the parts it uses. The cache comes before the Talos check, because it
takes network calls away before that adds any.
**Because:** a check that stops on somebody else's server is a fault of ours to
remove.
**Rejected:** dropping it because the checks image is current since #1303.
Putting the downloads in the checks image. Fetching the pinned actions' files
once per run, as a small fix.

- **Measured 2026-12-25:** tools and providers 679 MB, Go modules 186 MB. A
  419 MB copy was restored in 7 to 8 seconds. Saved whole, the smallest jobs
  would lose time by it, which is why it is saved in parts.
- **Two pull requests,** because GitHub refuses a job that names an action the
  repository does not allow yet, and what is allowed is applied after a merge.
- **What a pull request's checks spend, measured 2026-12-26** on #1260's run:
  184 runner-minutes in 48 jobs. 32 of them pull the checks image, 13 fetch what
  the locks name, and 128 are the checks themselves.
- **The Go cache Warm Caches writes is read by no check.** It was built for them
  on 2026-09-24 (#506). They have run in the checks image since, which looks for
  compiled code in a place of its own, and only the nightly integration tests
  ask for a Go cache now. That run keeps its own, under another path.
- **So every Go check compiles the same dependencies again.** It takes 9 to 27
  seconds before the first test in each mutation and policy shard, about 9
  minutes over the run, and `lint / vet` is 172 seconds of little else. In a
  scratch copy with four processors, compiling the repository's tests took 17
  seconds from nothing and 2 with the dependencies kept.
- **Chose (2026-12-26): Warm Caches becomes the one job that saves.** It runs
  `task cache:warm` in the checks image, the way the checks run, and replaces
  the job that saved the unread Go cache. It saves four parts: the Go modules,
  the providers, the pinned actions' files, and the compiled dependencies. A
  check restores only the parts it uses. It runs when `main` moves any of them.
- **No test result is saved,** so a check cannot pass on an old one.
- **The compiled part, measured 2026-12-26:** 95 seconds to make from nothing.
  1479 MB unpacked, and 264 MB as it is stored.
- **An action just added stopped the converge that allows it.** GitHub refuses
  a whole workflow that names an action the setting does not allow, and the job
  that proves the setting named every one in the converge's own workflow. The
  list moves into an action of ours, read only when that job is set up (#1313).
- **The compiled dependencies and the actions' files are taken as `main` made
  them.** No lock has a hash for either. Only `main` saves, and a pull request
  cannot change what it saved.
- **What a check does not find it fetches,** as it does today, so an empty or
  refused cache costs time and fails nothing.
- **What it saved, measured 2026-12-26** on #1314's first run, the first with the
  cache filled, against #1313's. Both ran 2 policy and 2 unit shards. The jobs
  that are not mutation shards went from 43 runner-minutes to 39, and
  `lint / vet` from 233 seconds to 102. 80 parts were restored, none was
  missing, and no job met a 503. The whole run went from 180 to 125, but most of
  that is 13 mutation shards in place of 25, which the shard count's fix and the
  size of the change decide.
- **Left out: the Node packages.** Saving them needs one more host allowed, and
  that comes in a pull request of its own (#1315).
- **The schemas are kept too (2026-12-27, #1351).** They were left out and
  nobody noticed: `validate / infrastructure` fetched 18 files on every run,
  and one that answered 503 three times put #1349 out of the merge queue. An
  older copy can hold a schema the lock has dropped, so only a file with a hash
  in the lock is taken from it.
- **What the cache holds, measured 2026-12-27.** Four current parts, 566 MB,
  each under the key `main`'s files give. The providers are within 0.2% of what
  their publishers serve, and the Go modules within 0.7% of a fresh download. In
  the last two runs the checks asked for a part 68 times, and each was there.
- **The store is over its limit already:** 10.7 GB against 10, about 9.4 GB of
  it copies nothing will read again (#1304).
- **One job writes to it (2026-12-27, the operator, #1304).** Every job could,
  by GitHub's default, and what `main`'s jobs write is what every pull request's
  checks read. Now each workflow says `cache-mode`, GitHub holds its jobs to it,
  and `policy/conftest/rules/cache_writers` refuses a second writer.
  - The nightly integration run was one. It keeps no Go cache now, and compiles
    its tests each night.
  - actionlint does not know the key, and is told to let it by until it does
    (#1352).
- **What goes in is held to its lock (2026-12-27, the operator, #1304):** "The
  real guards need to be about what goes IN the cache." It is checked last, as
  it is about to be saved, because the job compiles and starts test programs
  after it has downloaded. Anything changed, or that no lock names, fails the run
  and nothing is saved.
  - Go does not notice a module changed after it was unpacked. `go mod verify`
    does, but holds a module only to the hash noted beside it, so that hash is
    held to `go.sum` as well.
  - Compiled code and the pinned actions' files still have no lock. The first is
    made only here. The second is asked for by commit.
  - On the real downloads it takes 2 seconds: 133 modules, 7 providers and 18
    schemas.
- **The sweeper clears it (2026-12-27, the operator, #1304).** Daily, it deletes
  what nothing has read for two days. Tried without deleting, that was 84 of 95
  entries and 8.8 GB. It asks nothing about what an entry is for: an empty cache
  is not a fault, because the checks fetch what they do not find.
- **It is filled every night,** after the sweep. The run fails if a part the
  checks use is not there at its end, because a save that failed only warns.
  - It is the eleventh scheduled workflow the cluster asks GitHub about, which at
    every 20 minutes is over the half of GitHub's allowance it may use. It asks
    every 25 now.

### Checkov is replaced by rules of our own

**Chose (2026-12-27, the operator):** Checkov goes. What it alone caught
becomes rules in `policy/conftest`, in a change before the one that removes it.
**Because:** it brings 61 of the 161 Python packages our tools need. Two of
them have flaws nobody has mended, one critical, and it holds back a mended
`virtualenv`. Trivy reads the same files, and is not Python. The operator: _"At
what point does it make more sense to migrate to a different tool than to
force a broken tool to fit?"_
**Rejected:** an install of its own, which works around it and keeps its
flaws. And going back to the last version with none, from December 2023, which
knows 170 checks fewer and would stay there.

- **Why we had it.** It came inside Super-Linter on 2026-08-17, and no reason
  was written. When that was split up it was kept, as "the only tool here that
  has produced a finding nothing else caught": `CKV_GHA_7`. Since then that
  check has been skipped, and `dispatch_inputs` does its work.
- **What speaks for it.** Trivy and Semgrep overlapped with it on purpose, as a
  second opinion. In October it objected to a playbook reading the host's
  metrics over plain HTTP, and they went over to TLS. So it goes only once each
  check that applies is caught by something else.
- **Tried by breaking a copy of the repository once per check.** Of 55 checks,
  Trivy catches 17 as its lane runs it, and zizmor and our own rules 14. That
  left 24. Its other 56 are about the control plane's own pods, which Talos
  runs and nobody writes here. It never read our Dockerfiles, because it leaves
  out directories whose name starts with a dot. gitleaks found each planted
  secret it did.
- **Seven rules hold 22 of the 24:** `restricted_pods`, `pod_probes`,
  `pod_network_policy`, `cluster_identity`, `cluster_rights`,
  `default_namespace` and `playbook_downloads`. They judge what kustomize
  builds and what OpenTofu plans, and not the files.
- **Two are dropped by name (the operator):** `CKV_K8S_40`, a user above 10000,
  because not being root is what counts; and `CKV2_ANSIBLE_3`, that a block
  handles its own errors, which is style.
- **Flux's own install is judged too.** Checkov was told to leave it out
  (#1263). A pod says how it speaks to the cluster's API by a setting, or by
  naming an account of its own, as Flux's do.
- **What a chart makes is not judged yet,** as before. That waits for #1262,
  where Trivy and these rules read it.
- **Taken out the same day, once the rules were on `main`.** Its lane, its hook
  before a push, its configuration and 97 lines of the lock went with it. No
  guard and no proof did: the proof that an exclusion written too wide is
  caught now breaks gitleaks' list, which is read the same way.
- **A second scanner may come back, Checkov too (the operator, #1374).** It went
  for what it brought with it, not because one reader is enough. Lowering
  Trivy's threshold is no stand-in: of 15 more findings, none was worth mending.

**The bar for a known flaw (2026-12-27, the operator):** high or critical, for
the whole repository. One that is accepted is named in code, and has an issue
to take it out again. The operator: _"No BAD known flaw. It can have a minor
issue."_ What a flaw nobody has rated counts as is open (#1375).

- **It is written in `.github/dependency-review.yml`,** which GitHub's review of
  a pull request reads. Until now that refused any flaw at all.
- **One is accepted: `mcp` 1.29.0** (#1371). Only semgrep's own MCP server uses
  it, and a rule refuses anything here that runs that. The entry is for that
  version alone: once `uv.lock` holds another, a test asks for it to go.
- **The next one comes alone,** as every added exemption does. This one came
  with the switch that made GitHub see it, because each needs the other.

## History

| Date       | What happened                                                                                                                                                                         |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-12-17 | The operator finds Talos three months behind. #1098 is filed and parked                                                                                                               |
| 2026-12-22 | Taken up: Renovate alone, on GitHub's runner. Approved and configured (#1186, #1190)                                                                                                  |
| 2026-12-23 | The workflow, and the first pull requests (#1195, #1197). Renovate could not update its own pull requests, and said nothing (#1208)                                                   |
| 2026-12-23 | A refused update is found and set aside by the run (#1223, #1230, #1232). The agent may add commits to one (#1235)                                                                    |
| 2026-12-23 | The operator is shown the 40 versions switched off, and wants a check that refuses any version out of reach, before more is built. It finds 255 (#1236, #1239, #1240)                 |
| 2026-12-23 | Go, npm and the providers move here, and leave Dependabot (#1241 to #1248)                                                                                                            |
| 2026-12-24 | Charts and images (#1250 to #1264). What a chart makes becomes a project of its own (#1262)                                                                                           |
| 2026-12-24 | Signing is brought forward, because a workflow on a branch can write to the registry (#1267 to #1272). Then the actions (#1265)                                                       |
| 2026-12-24 | Node, Renovate itself, Cilium, the cloud controllers, Talos, Kubernetes and Flux (#1286, #1287, #1289, #1290, #1293). A refused update no longer reads as a failed run (#1284)        |
| 2026-12-25 | The check that no version is out of reach merges at zero gaps (#1240). Announced fixes skip the wait (#1296, #1297, #1300)                                                            |
| 2026-12-25 | The checks find their image by what it is made from (#1303). Downloads fail in several runs. The estate's runners stop (#1307)                                                        |
| 2026-12-26 | The runners' design and the cache are agreed, the new runner version merges (#1308), deploys run again (#1311), and this record is made                                               |
| 2026-12-26 | The whole flow is reviewed before more is built. The shared security pull request goes, and two pieces are parked. The clean run is next                                              |
| 2026-12-26 | The first try at a clean run is red: ten pull requests have no lock after a bad minute at GitHub. What it showed is mended, and security fixes say how bad they are                   |
| 2026-12-27 | `uv` takes over the Python packages the tools bring (#1034), after our own resolver for it was built and closed (#1364). One rule is to pick every version (#1299)                    |
| 2026-12-27 | The first `uv.lock` shows GitHub the flaws in what Checkov brings. It is to be replaced, and `uv` waits for that (#1368)                                                              |
| 2026-12-27 | Seven rules of our own hold what only Checkov held (#1372), and Checkov is taken out, with 61 Python packages only it brought                                                         |
| 2026-12-27 | Taking Checkov out (#1373) leaves one serious flaw in what the Python tools bring. It is accepted by name, and `uv` goes ahead (#1368)                                                |
| 2026-12-27 | One rule picks every version (#1299): serious flaws and lines that are over are left out, and a tool with a serious flaw nothing newer mends goes back                                |
| 2026-12-27 | The Gateway API's definitions come from their own project, because the newest Traefik needs newer ones than its own chart carries (#1339)                                             |
| 2026-12-27 | Nothing is proposed that needs more than we run, whatever kind of thing it is, after one of four Go packages held up the rest (#1254)                                                 |
| 2026-12-28 | A fix goes to the latest safe version and not the smallest, found when 13 open pull requests were read one by one: Node, pnpm and Cilium were each behind a safer one                 |
| 2026-12-28 | An update that was set aside stayed in the code of #1234, which no longer named it. A run now decides first, and builds such a pull request from `main` (#1398)                       |
| 2026-12-28 | A new Kubernetes was green, though a site that stands refuses it: nothing had planned it. A change to any file the modules read is planned now (#1402)                                |
| 2026-12-28 | An update to what a site runs is refused until a check has run it over the version before (#1409): three open ones were green with nothing having started them                        |
| 2026-12-29 | The charts we install are kept here, so what they make of our settings is tested and no person has to read each new one (#1409)                                                       |
| 2026-12-29 | A run that had no problem ended red: it could not take its own cache away, which is its image's user's. The image takes it away now (#1400)                                           |
| 2026-12-29 | An update of a provider, an action or a tool that no check of a pull request uses is refused, and tests hold the lists to the workflows (#1449, #1466)                                |
| 2026-12-29 | Each version is to be written in one place, agreed with the operator. cloudflared is the first: the order writes the site's image from its pin (#1446)                                |
| 2026-12-29 | An exact version written in more than one file is refused, a tool and its image read as one thing (#1446)                                                                             |
| 2026-12-29 | Each action's commit is written once: the list that proves the setting reaches ours, and no rule passes it by any more (#1446)                                                        |
| 2026-12-29 | An update that nothing here has run leaves the shared pull request at the next run, by the rule that refuses it (#1446)                                                               |
| 2026-12-29 | The mock-up takes each update back, and has to refuse one that cannot start, so its green says both that it works and that a revert would (#1409)                                     |
| 2026-12-29 | Traefik can be tried, the second chart that can. Reading the charts from the packages kept here was tried and taken back (#1409)                                                      |
| 2026-12-30 | The monitoring can be tried, the third, with a stand-in for what a site has before its charts (#1409)                                                                                 |
| 2026-12-30 | OpenEBS can be tried, the fourth. An update is judged against the version of its own chart, and no other chart (#1409)                                                                |
| 2026-12-30 | The mock-up tries only the charts that moved. For Cilium it is to run Cilium's own checker (#1409)                                                                                    |
| 2026-12-30 | Cilium can be tried, the fifth, with its own check of a cluster (#1409)                                                                                                               |
| 2026-12-30 | Talos can be tried, by its own tools, and each update goes through four steps and not five (#1409, #1495)                                                                             |
| 2026-12-30 | Proxmox is to be updated by the engine as well, by the host itself, after Kubernetes (#1499)                                                                                          |
| 2026-12-30 | The first run with every mock-up: Cilium, Traefik, the monitoring and OpenEBS were tried and let through. Talos stopped at a broken download, whose second fetch never worked (#1442) |
| 2026-12-31 | A chart's images are asked about on its pull request, and a test pod Flux never runs no longer fails the night (#1338)                                                                |
| 2027-01-02 | An update that is a pin and nothing beside it is tried on a mock-up, Kubernetes the first (#1576)                                                                                     |

## Deferred

- **Renovate's image is dated by Docker Hub** and pulled from GitHub's
  registry. It is the one exception to the rule on dates, and is meant to be
  closed: when GitHub's registry says when a version reached it, or when the
  image is pulled from Docker Hub as well.
- **Kubernetes' pull requests stayed red** from 2026-12-24 until Tuppr could
  carry one out (2027-01-02, [05](05-node-lifecycle.md)). The first came green,
  because nothing planned it, and merged it would have stopped every later
  release of the platform (#1402).
- **"Merged" is not "fixed" for a machine.** It takes a new version with a
  platform release, which comes later.
- **Scanning inside the images we run,** for projects that announce nothing.

## Gotchas

- **Renovate can finish green having done nothing.** It logs a refused push at
  debug level and leaves it out of its report. The job looks in the log for
  its words, and `validate / updates` refuses a Renovate that has others.
- **A new major version of a Go package is not tidied (found 2026-12-24).**
  Renovate leaves `go mod tidy` out for one, whatever is configured, because
  the imports are still the old version's. The first, #1260, was green: it
  asked for the new version, imported it nowhere, and put the old one back from
  1.8.7 to 1.4.13. No earlier update had done that. A guard refuses a `go.mod`
  that asks for what nothing imports, so such a pull request is red until its
  imports are moved, on the pull request itself.
- **A proof must not name the version it starts from.** Four did, and stopped
  finding their place when the version moved, which made the shared pull
  request red with no update to blame.
- **An old runner can stop every deploy.** The estate's runners stopped on a
  version from August. GitHub refusing it is the likely cause, as it was in
  August (#77), but the refusal itself was not seen. Version 0.14.2 of the
  runner controller does not recover from it by itself. By its own bug report,
  a change to the runners' settings clears it (#1307).
- **A digest says which bytes, not who made them.** Renovate's App was nearly
  given the right to change workflows on the reasoning that sites pin by
  digest, while `main`'s build took up whatever the registry held under a tag
  (#286).
- **The npm gap keeps one part of Dependabot on.** Its security updates are a
  setting of the repository, apart from `.github/dependabot.yml`, and mend
  packages only a lock names. They stay until step 7 covers those.
