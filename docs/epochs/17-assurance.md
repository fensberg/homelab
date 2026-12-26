# Epoch 17 — Assurance (working title)

- **Tier / path:** `tests/`, `policy/`, `scripts/`, `.github/workflows/`
- **Branch:** one per piece, from `main`
- **PR:** #
- **Status:** Proposed 2026-11-30. Nothing here is agreed or built. The order
  against the other epochs is in [the log](README.md#where-we-are-headed).
- **Closed:**

## Goal

Every guarantee the repository claims has one mechanism that is shown to catch
its break, and recovery is proved by running it. What only counts, lists or
checks other checks, and protects nothing, is gone.

## Why

Two outside reviews were made on 2026-11-16, against `d4f0bb48`. The first read
the tests, the coverage machinery, CI and the home-made tools. The second
matched each check to what it protects: 82 guarantees.

| Class                           | Guarantees |
| ------------------------------- | ---------- |
| One mechanism, shown to fire    | 60         |
| More than one mechanism         | 10         |
| A mechanism, no proof on record | 6          |
| Nothing, in whole or in part    | 6          |

What they found, in order of harm:

- **No automatic check runs `restore`.** The nightly check reads a backup's age,
  size and header. Nothing shows that it decrypts, or that a site comes back.
- **The estate's teardown gate is run by no test.** `-confirm` on
  `demolish-estate` sits in `main`. Of 187 operators flipped in a sample, tests
  caught 143 of 157 on lines they run, and 0 of 30 on lines they do not. The
  gate is not the only protection: the verb also refuses while any site's
  tunnel has a connector, and that refusal has a test.
- **Some rules hold only in a hook, which can be skipped.** See criterion 6.
- **Half the upkeep is upkeep of lists.** 126 of 243 merges since 2026-09-15
  edited a bookkeeping file under `tests/`.

The reports are dated evidence and are kept outside the repository. This record
replaces the roadmap drawn from them.

## What the reports got wrong

Found by checking them on 2026-11-30. Do not act on these parts as written.

- **TruffleHog does not replace gitleaks.** The report called the secret
  scanners duplicates without comparing them. On throwaway secrets in a scratch
  repository, gitleaks reported all seven. TruffleHog missed an age key, a
  generic API key and a database password, even with unverified results
  included. As the repository runs it, its answer on three private keys varied
  between runs.
- **The scanner overlaps are by family, not by finding.** Trivy, Checkov, Semgrep's
  public rules, CodeQL and zizmor were compared by kind. None is retired on that.
- **Two lists were to be deleted with no replacement:** the strings that cross
  a module boundary, whose guard failed four real runs, and the test counts per
  tier. That breaks criterion 10.
- **"36 of 270 guards have ever failed CI" is a floor.** It matches current
  names, so a renamed or moved guard loses its history. Nothing is retired on
  that number.
- **A linter does not retire what the roadmap said.** `deadcode` retires two
  guards. `golangci-lint` retires none; it closes two gaps.
- **The site's teardown gate is already held** by a test and a logic mutation.
  Only the estate's is open.

## Scope

In scope: recovery shown to work, gates on destructive verbs, who enforces each
guarantee, and the bookkeeping under `tests/`.

Owned elsewhere, and not restated here:

| Work                                                        | Owner                        |
| ----------------------------------------------------------- | ---------------------------- |
| Pull request time, lanes, runners, thin workflows           | [16](16-fast-feedback.md)    |
| The static removal check                                    | 16, piece 7                  |
| Signed releases, and Flux following a site's release        | 16, piece 13 and decision 11 |
| Duplicated code (jscpd), and each language meeting Go's bar | [06](06-consolidation.md), 7 |
| Renovate                                                    | [18](18-renovate.md)         |
| No shell, standard tools in place of the contractor         | 06, criteria 6 and 8–15      |
| The site's keys                                             | [15](15-expiring-keys.md)    |

## Guardrails for every kind of file, shifted left

Agreed in direction with the operator on 2026-12-03, on #929. Each layer is
agreed before it is built.

**Why.** A test that expected OpenTofu to refuse a config named an object
holding 26 checks. It passed whenever any of them refused, so two checks were
held by nothing, and seven had no case at all. Neither the author nor the
reviewer saw it; turning each check off by hand did. #929 closes that one
class for OpenTofu, by structure. This is the system that closes such classes
for every kind of file, mechanically, trusting neither who writes a change nor
who reviews it.

**What it builds on.** `tests/languages.yml` declares every kind of tracked
file, and `languages_test.go` refuses a file of a kind nobody declared: that
is what makes "every directory, every past file, every future file"
reachable. What it records per kind is prose ("read by"), not a mechanism
checked to run, and every gap found on #925 to #929 was inside a declared
kind.

1. **Every kind declares a mechanism for each question, and a guard checks the
   mechanism runs on those files in CI.**
   - **Format and lint:** the tool.
   - **Parse:** what the guards read it with.
   - **Test:** what exercises its behaviour.
   - **Proof:** how a test of it is shown to fail when the behaviour breaks: a
     mutation tool, a structure guard like #929's, or a rule's own tests at
     full coverage.

   A missing field is written down, and the count of them may only fall.
   Closes #405, where the guards stop at the Go boundary.

2. **Every changed line is run by a test, and its tests are shown to fail, on
   the pull request.**
   - Diff coverage, in every language that writes a coverage report.
   - Mutation testing of changed lines.
   - Structure where no mutation tool exists: #929 for OpenTofu, the same
     next for Ansible plays.

   Pieces 8 and 9.

3. **Acceptance criteria live as code.** A criterion is a test that states it
   and proves it. A guard can then list every epoch's criteria, say which
   hold, and refuse an epoch closed while one is missing or red. The records
   keep the narrative and link to the criteria. A finished epoch's record is
   not rewritten: this holds for criteria from here on. The operator: "the AC
   should live as code."
4. **Everything runs as far left as it can, and whatever a hook refuses, CI
   refuses.**
   - Fast checks at commit and push, inside ten seconds.
   - Heavy ones on the pull request.
   - What only a real site shows, by a monitor.

   Piece 4 holds the second half.

**Not covered by any of these:** inputs nobody imagined. Fuzzing, piece 14, and
monitors on the site are the standard answer, and each is a piece of its own.

## Pieces

Each is agreed before it is built, names the criterion it moves, and reaches
`main` as its own pull request. Sizes are agent working days.

1. **The owed proofs.** Write the 15 that can be written; the break for 14 is
   known, and 13 were seen to fire one at a time. Delete
   `TestSetupConfiguresCommitSigning`, which cannot fail and whose subject
   `TestSetupWiresTheHooksAndSigning` holds (#906), then `owed_ceiling` and its
   guard, and the two entries naming files that are gone. Give the SNAT test a
   deadline: a hang fails it only after Go's ten minutes. Criterion 4. 0.75.
2. **`restore` in the whole-verb test,** with real `age` and a throwaway key
   (#472). Criterion 1. 1.
3. **The estate's teardown gate** moves out of `main` into a function with a
   test. Then the two survivors inside the site's teardown,
   `scripts/contractor/internal/phases/destroy.go:494` and `:565`.
   Criterion 3. 0.5.
4. **What a hook enforces, CI enforces,** as one workflow patch: `go vet` over
   every module (#905), OpenTofu formatting over the tree (#907), commit
   messages (#908), and a secret scan of the pull request's own commits that
   finds what gitleaks finds. Which tool does the last is part of the proposal.
   Criterion 6. 1.
5. **The restore drill,** proposed first: it may need `restore` to load into a
   scratch store, which is a new flag. It is the state dump's part of
   [04](04-observability.md), criterion 21, and not a second scheme beside it.
   Criterion 2. 0.5 to write.
6. **The second CI patch,** for what the review timed and 16 does not name:
   `main` skips the ledger when the queue proved the same tree (question 6),
   the roll tests run in a job of their own, and a guard already failing on the
   untouched tree is reported once. It counts towards 16's criteria 3 and 5. 1.5.
7. **`golangci-lint` and `deadcode`,** two supplier pull requests and one lane.
   Retires `TestNoFunctionIsReachableOnlyFromItsTests` and
   `TestEveryPreconditionRunnerIsCalled`, after `deadcode` is shown to catch
   the break each one catches. Criteria 5 and 7. 2.5.
8. **Diff coverage.** `diff-cover` with a converter for Go's profiles, two
   suppliers, or about 80 lines of ours. Then `tests/coverage-exemptions.yml`
   and its tests go. Criterion 8. 1.5.
9. **A Go mutation tool.** Nightly it reports. On a pull request it fails only
   for a survivor on a changed line of a package that destroys or publishes.
   Nothing is recorded as debt. Then `tests/logic-mutations.yml` and its guard
   go. Criteria 9 and 13. 3 to 4.

   It is the backstop for what one language's structure cannot hold. OpenTofu
   has no standard mutation tool, so there the structure holds it: one check
   to an object, and a guard that every check has a case and every case names
   only what it means (#929, 2026-12-03). That was built after a test that
   named an object of 26 checks was found passing because a check it did not
   mean refused.

10. **The remaining lists.** Each entry of `tests/coverage-blocklist.yml` becomes
    a criterion of its epoch or is done, and the file goes with the escape it
    gives `TestEveryLocalGuardIsAlsoEnforcedInCI`. A refusal of "read nothing"
    in each of the 22 or fewer Conftest rules without one, and one count in the
    Semgrep wrapper, then the proofs about selectors and places go. Criteria 10
    and 11. 1.5.
11. **Text checks become Semgrep rule files.** Their rules run inside
    `TestTheCodeRulesHold`, not in scan / code. Needs the rule against reading
    text changed first. Criterion 11. 1 to 2.

12. **A finding silenced from a command line names its guard too.** The
    suppression guard reads marks in files and each tool's own configuration.
    It does not read flags, and scan / code runs Semgrep with `--exclude` and
    `--exclude-rule`, whose reasons no guard proves. Nor does it read the lists
    under `tests/` that excuse something; piece 10 retires some of those.
    Criterion 12. 1.

13. **Every image is pinned, at the door and where it runs (#1141, found
    2026-12-20).** "Pin everything" is an invariant, and an audit after
    #1139 found it guarded only where an image is a plain `image:` field in
    what Flux applies. Running at a tag a registry can move:
    - images charts bring that their values don't set: the runner controller
      and its listener, the CloudNativePG operator, all of OpenEBS;
    - the state database's Postgres image, which is the operator's default;
    - Talos's Kubernetes components and installer, by version tag, and its
      disk image, downloaded with no checksum.

    Pinned only by whoever wrote them: chart images given as maps
    (`repository`, `tag`, `digest`), which `supplier_images` does not read,
    and images scripts pull (#1049).

    Proposed, three parts, each answering what the others cannot:
    - **Where it runs:** a `ValidatingAdmissionPolicy`, Kubernetes' own,
      refusing a pod whose images are not named by digest, whatever created
      it. The images that run unpinned today are pinned first.
    - **At the pull request:** `supplier_images` reads the map forms of chart
      values, and a rule holds the images scripts and workflows pull to an
      approved registry and a digest (#1049).
    - **What admission cannot see:** Talos starts its control plane before
      there is an API server to ask. Its images are pinned in the machine
      config and held by a rule over the plan, or recorded as the floor with
      a reason.

    - **One pin per image (decided by the operator 2026-12-20, #1143).** An
      image used in several places is pinned once, under kustomize's
      `images:`, and every manifest names it without a digest. This is the
      standard answer, and Renovate bumps it. The rules read the built output
      (`lib.rendered_layers`), so what is judged is what deploys. A file
      applied without a kustomize build, which today is Flux's install, keeps
      its digest written in it, as #963 decided for that case. Set aside: keeping
      the copies and refusing any that disagree, which is a guard of our own
      and keeps the copies. #1139, which the copies caused, is fixed by hand
      for now (epoch 05).

    Criterion 14. 2 to 3.

14. **Input nobody imagined, everywhere (#1207).** Decided by the operator on
    2026-12-23: one piece for the whole repository, no one-off fuzz tests
    before it, and it covers functions nobody has written yet. Recorded and
    not built. Two of about 35 functions that read outside text or hide a
    private value have a fuzz test today, and CI runs only its written
    examples.

    Proposed:
    - what has to be covered is found from the code's types, not listed, so a
      new function is refused until it is covered;
    - what holds for every function is generated: it never crashes, it
      finishes, and a refusal hands back nothing to use;
    - what holds for one is written with it, where it hides a value or builds
      an address, a path or a command;
    - passes are counted and not timed: a fixed number on a pull request for
      what it changes, many more every night;
    - nothing that touches files, programs or the network is given random
      input;
    - every kind in `tests/languages.yml` says how it is covered, or why it
      need not be.

    Which standard tool generates it is open. Criterion 15.

**Order:** 1 to 4 need no new tool. 5 to 7 follow. 8 to 11 wait for 7, since
they retire some of the same guards. 12 can go at any time after 4.

**Held:** removing any scanner or secret hook, the cross-module string list and
the test counts per tier, until each has a replacement shown to catch the same
break, finding by finding. Only question 4 can end the last of these otherwise.

## Acceptance criteria

1. `restore` is run by a check on every pull request. Breaking how it picks the
   newest backup, or how it reads the key, fails that check.
2. A restore drill of the state dump with the real key has been held, and a
   check goes red when the last one is more than 100 days old. Restores of every
   other kind are 04's, criterion 21.
3. Flipping a destructive verb's confirmation fails a test, in both lifecycle
   programs.
4. Every guard is proved or declared unprovable. None is owed.
5. An outside dependency added to a program that holds credentials fails a pull
   request (#904).
6. Whatever a local hook refuses, a pull request refuses. An age key committed
   past the hooks is the test for secrets.
7. **A function added and never called fails a pull request.** Moved from 06,
   criterion 5, which keeps the reasoning.
8. A line a change adds and no test runs fails a pull request, in every language
   that writes a coverage report.
9. An operator flipped on a changed line, in a package that destroys or
   publishes, fails a pull request. No list of survivors is kept.
10. A mechanism is retired only in a change that names what holds its guarantee
    afterwards and shows that fire.
11. Over a month, fewer than one merge in five edits a bookkeeping file under
    `tests/`.
12. Every silencing names the guard that proves it, whether it is a mark in a
    file, a tool's configuration, a flag on a command, or an entry in a list.
13. **A test that expects a refusal fails when the check it names is broken,
    and passes for no other reason, in every language with such tests.** Go
    by mutation of changed lines (piece 9); OpenTofu by one check to an
    object, held by `TestEveryOpenTofuCheckIsItsOwnObjectAndHasATest`; Rego
    by each rule's tests at full coverage. A language whose refusal tests
    have none of these fails a pull request. Added by the operator on
    2026-12-03.
14. **A pod whose image is not named by digest is refused where it runs, and
    a change that brings one fails its pull request,** wherever the image
    comes from: a manifest, a chart's values or defaults, an operator, a
    script. Talos's own images are held the same way, or written down as the
    floor with a reason (#1141). An image used in several places is pinned
    in one (#1143).
15. **A function added that takes text or decoded data, with no cover for
    input nobody imagined, fails its pull request,** without anybody having
    listed it (#1207).

## Open questions

The operator's to answer. Each has a recommendation, and none is decided.

1. **When did a real restore, and the build from nothing, last run?** Recommend
   holding the drill each quarter. If neither has run since September, piece 5
   moves beside piece 2.
2. **Is a second site likely within three months?** If so, 16's piece 13 and
   decision 11 come straight after pieces 1 to 4 here.
3. **Does 06 come off hold,** for six to ten weeks with little new capability?
   Recommend not yet.
4. **Is the inspector's tally read?** Answered 2026-12-22: no, and it is
   retired (#1069; 16, decision 16). So the test counts per tier stay.
5. **Is the roll's canary the only reason left for the pools?** Answered
   2026-12-22: it was, and the roll no longer needs it, so the pools go (16,
   decision 16; 05).
6. **Is the ledger still wanted on `main`,** now that the queue proves it?
   16's decision 10 put it there. Recommend skipping it for a tree already
   proved.
7. **May the rule that guards never read text allow a declared plain search?**
   Recommend yes, where the pattern is computed at run time.
8. **Does "none of the security lanes comes out" stand?** Recommend yes, until
   the overlaps are compared finding by finding.

9. **Which restores run by themselves?** `docs/ideas.md` asks for a nightly
   restore of the state dump and the database, and #529 for the game world.
   Recommend the state dump by hand, since nothing automatic may hold the
   break-glass key, the database nightly, and #529 left until somebody plays.

10. **How is an acceptance criterion written as code?** A test that opens by
    stating its criterion and its epoch, which a guard finds? Or a declaration
    per epoch, each entry naming its test? Recommend reusing a standard form if
    one fits, such as Go test naming or Gherkin feature files with a runner,
    over inventing one. Criterion 13 moves into code in whichever form is
    chosen.
11. **Which mutation tools,** for Go and for Rego and Ansible if any exists,
    checked against the suppliers list?

## Decisions

1. **A mutation tool's gate is every mutant killed, not a score (agreed
   2026-12-11).** Piece 9 stands as planned. A survivor on a changed line
   fails the pull request; no mutation score or percentage is a threshold,
   as for the mutants written by hand (epoch 16, decision 20). A mutant no
   test can kill because it changes nothing observable is marked so, and
   the mark is a silencing that names its proof (`tests/silencers.yml`).
2. **Rego waits for a mutation tool, for now (agreed 2026-12-11).** No
   released tool mutates Rego today. Until one is chosen, what holds the
   configuration rules is `TestEveryRefusalHasAMutant` (epoch 16, decision
   19): every refusal has a mutant, and the mutant is killed. Open question
   11 stays open for Rego, to be asked again when piece 9's survey runs.

3. **Untested new code is refused, and old code's tests only improve (the
   operator, 2026-12-26).** No slack, one direction, and the end goal is
   100%. Recorded only: Renovate (epoch 18) comes first.

   What prompted it: the percentage floors in `tests/coverage-baseline.json`
   rise only by hand, and 9 of 15 sat below what CI measured, `procurement` by
   10.6 points and `security` by 10.7. The half point of tolerance is there
   for wobble between runs, and seven full runs showed next to none: 12 of 14
   Go modules gave the same figure every time.

   **A total cannot hold this, as a percentage or as a count.** Untested new
   code can be paid for with a throwaway test of old code, and the total stays
   where it was. `tests/coverage-exemptions.yml` has the same hole, since it
   counts per file. So it takes two checks that cannot be traded against each
   other: new and changed lines are tested, and old lines only get better.

   Proposed for pieces 8 and 9, to be agreed when each is built:

   - Piece 8 also compares with `main` line by line: a line tested there is
     still tested. No number is left to raise, so the percentage floors go
     along with the exemptions file.
   - Piece 9 fails a pull request for a survivor on any changed line, not only
     in a package that destroys or publishes. A line that ran does not show
     that a test looked at the result. This would widen criterion 9.
   - Code that only runs against real machines has its decisions split out and
     tested, or the first change to such a file is stuck.
   - Shell has no line coverage yet. Until it does, it keeps the rule that a
     test runs every script.

## Deferred

- **A shorter `CLAUDE.md`** (#836), after the guards it describes have changed.
- **The two stale lines in `tests/README.md`** (that the nightly has never run,
  and that guards read source as text) go with the first piece that edits it.

## Outcome

_To be filled in at close._
