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

| Work                                                          | Owner                         |
| ------------------------------------------------------------- | ----------------------------- |
| Pull request time, lanes, runners, thin workflows             | [16](16-fast-feedback.md)     |
| The static removal check                                      | 16, piece 7                   |
| Signed releases, and Flux following a site's release          | 16, piece 13 and decision 11  |
| Duplicated code (jscpd), and each language meeting Go's bar   | [06](06-consolidation.md), 7  |
| Renovate, no shell, standard tools in place of the contractor | 06, criteria 1, 2, 6 and 8–15 |
| The site's keys                                               | [15](15-expiring-keys.md)     |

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

## Open questions

The operator's to answer. Each has a recommendation, and none is decided.

1. **When did a real restore, and the build from nothing, last run?** Recommend
   holding the drill each quarter. If neither has run since September, piece 5
   moves beside piece 2.
2. **Is a second site likely within three months?** If so, 16's piece 13 and
   decision 11 come straight after pieces 1 to 4 here.
3. **Does 06 come off hold,** for six to ten weeks with little new capability?
   Recommend not yet.
4. **Is the inspector's tally read?** If it is, the test counts per tier can go.
   Recommend keeping them until it is.
5. **Is the roll's canary the only reason left for the pools?** It is asked
   again in 16, decision 16.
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

## Decisions

None yet.

## Deferred

- **A shorter `CLAUDE.md`** (#836), after the guards it describes have changed.
- **The two stale lines in `tests/README.md`** (that the nightly has never run,
  and that guards read source as text) go with the first piece that edits it.

## Outcome

_To be filled in at close._
