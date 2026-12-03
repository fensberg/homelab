# Tests

This project writes tests before the code they test, so this directory is
scaffolding for work that has not happened yet as much as it is a home for
work that has. Read this before adding a test: the tier a test belongs to
decides where it lives, what it may touch, and whether a pull request can run
it at all.

## The tiers

| Tier            | Answers                                                                   | May touch                       | Runs on a PR |
| --------------- | ------------------------------------------------------------------------- | ------------------------------- | ------------ |
| **unit**        | Does this function do what it says?                                       | Nothing outside the process     | Yes          |
| **contract**    | Do two implementations of one rule agree?                                 | Files in this repository        | Yes          |
| **tofu**        | Does the config refuse what it should refuse?                             | Files in this repository        | Yes          |
| **js**          | Does the TypeScript do what it says?                                      | Nothing outside the process     | Yes          |
| **fuzz**        | What happens on input nobody thought of?                                  | Nothing outside the process     | Yes (seeds)  |
| **integration** | Does the built estate still look right, and did last night's backup work? | A real, already-built estate    | No           |
| **api**         | Does the vendor's API still behave as assumed?                            | A real vendor API               | No           |
| **e2e**         | Can this build an estate from nothing?                                    | Creates and destroys real infra | No           |

**This table is data, not prose.** `TestTheDeclaredTiersAreTheMeasuredOnes`
reads the bold name in each row and requires it to match the tiers
`tests/coverage-baseline.json` floors and the census actually counts, in both
directions. A tier declared here with no tests is red, and a tier the census
counts that nobody declared is red too.

That is not decoration. Everything in this repository makes each tier fail
closed - units enumerated from the filesystem, estate surfaces from the
repository, uncovered functions from the coverage profile - and all of it
answers _within_ a tier. Nothing checked that the list of tiers was complete,
which is an allow list in exactly the way this repository spent a day removing
everywhere else (#310). It had already drifted: this table declared five tiers
while the census counted eight, so `tofu`, `js` and `fuzz` were measured,
floored, and absent from the one place a reader looks to find out what tiers
exist.

Asking the question deliberately is still the only thing that finds a MISSING
pillar - nothing can make somebody think of one. What this makes impossible is
a pillar that exists and is not written down.

The line that matters is between the hermetic tiers and the last three. Everything
above it is hermetic: no 1Password, no hypervisor, no cluster, no credentials
of any kind. That is what lets `pr-validation.yml` run it in full on a pull
request from a fork without exposing anything. Everything below it needs a
real estate, runs on the self-hosted runner, and cannot be triggered by a
pull request at all.

## Where each tier lives, and why

```text
scripts/contractor/**/*_test.go            unit + contract (Go)      — no dependencies
modules/infrastructure/cluster/tests/*.tftest.hcl  unit (OpenTofu)           — native tofu test
modules/infrastructure/cluster/tests/fixtures/     the shared config corpus
tests/go/repo/                         contract: the repo's own files (hermetic)
tests/go/{integration,api,e2e}/        needs a real estate — build-tagged
tests/js/                              unit, integration, api, e2e (JS/TS)
tests/coverage-baseline.json           the coverage floor
```

**Go unit tests sit beside the code they test.** That is the Go convention, it
keeps a test from outliving its subject, and it is why `config_test.go` is in
`scripts/contractor/config/` rather than here.

**`tests/go` is a separate Go module on purpose, and the protection runs one
way.** `scripts/contractor` has zero external dependencies, and that is
load-bearing: it is why the Validate lane needs no `go.sum` cache, why Trivy's
`gomod` scan of the shipped binary has nothing to find, and why Dependabot
never opens a pull request against the one program that can destroy
infrastructure. Terratest brings roughly 280 transitive modules. They stay
over here.

But a requirement is recorded in the _requirer's_ `go.mod`, so this module
depending on the contractor costs the contractor nothing. These tiers import
the contractor's public packages - `config` and `repopath` - through a local
`replace`, and read the rendered config with the program's own reader.

**They used to keep a copy instead**, because everything shared sat under
`internal/`, which Go forbids another module to import. The copy was defended
as an independent reader that would catch a misreading. It caught none. When
the object-storage block changed shape the program's reader was updated and
the copy was not, Go filled the missing fields with empty strings, and the
nightly reported healthy backups as broken. The copy also counted machines
without the untrusted-zone class, so it would have failed a healthy cluster
the first time a zone was declared. **Import the building block; do not
restate it.** The guard that holds this line is in `tests/go/repo`.

## The config contract

`modules/infrastructure/cluster/registry.tf` and `scripts/contractor/config/config.go`
implement the same rules twice - octet bounds, vendor attestation, node
counts - so that a bad config is refused whether it arrives through the start
button or through a bare `tofu plan`. Defence in depth is only defence while
both halves say the same thing, and nothing about the languages forces that.

`modules/infrastructure/cluster/tests/fixtures/manifest.json` is the index that
makes them agree. Every case in it is run twice: through `registry.tftest.hcl`
on the HCL side and through `contract_test.go` on the Go side. The tests also
check the corpus itself - a fixture added to one side and forgotten on the other
fails the build rather than quietly halving its own coverage.

**To add a case:** write the fixture, add an entry to `manifest.json`, and add
a `run` block of the same name to `registry.tftest.hcl`. Leaving out any of
the three is a failing test with a message telling you which one.

**Every check is an object of its own, and every run names the checks it
expects to refuse** (#929). Each check in `registry.tf` is a `terraform_data`
with one precondition, named for what must hold. A run targets
`terraform_data.every_check`, which plans every check and none of the
machines, and names in `expect_failures` exactly the checks its fixture
breaks. OpenTofu then fails the run if one of those passes or another refuses.
A new check goes into `every_check` too, and needs a case that it refuses;
`TestEveryOpenTofuCheckIsItsOwnObjectAndHasATest` refuses either missing, in
every module. A check on what the module makes of a config, which no config
can break, gets its case in `address_plan_shape.tftest.hcl`, with the address
plan overridden.

## test / repo policy, and where gotchas go

`tests/go/repo` checks this repository's own files rather than the
infrastructure they describe. It is hermetic and untagged, so `go test ./...`
in `tests/go` runs it and compiles none of the tiers that need an estate.

It exists because of one class of defect: **a key written twice, where the
parser keeps the last one and says nothing.** Every format this project
configures itself in behaves that way — an env file read by `docker
--env-file`, a JSON object decoded by `encoding/json`, a YAML mapping loaded
by the PyYAML behind pre-commit's `check-yaml`. No formatter, linter or
schema validator in this pipeline has anything to say about it.

That is not hypothetical: a merge produced a duplicated `VALIDATE_TERRAGRUNT`
by the linters then in use, all eleven pre-commit hooks passed the file,
and it was found only by diffing two resolutions of the same merge against
each other. The same merge duplicated a `variable "config_path"` block in
`variables.tf`, which `tofu validate` did catch — so that half stays
`tofu validate`'s to own, and this package does not repeat it.

**This is where a gotcha becomes a rule.** When something bites once and no
existing tool catches it, the fix is a check here, not only a comment
explaining the trap. Two things keep such a check honest:

1. **Test the detector, not just the repository.** A check that only ever
   asserts "everything is clean" is indistinguishable from one that is
   silently broken. Each detector has unit tests over synthetic known-bad
   input, so the check is proven to fail when it should.
2. **Make it general.** Catch the class, not the file. The duplicate-key
   check found nothing on the day it was written — it is there for the next
   merge, in whichever of the three formats that one lands in.

**Rules over configuration are Conftest's.** `policy/conftest/` holds them,
one Rego file per topic with its own `_test.rego` beside it. Conftest parses
every file `tests/languages.yml` hands it (`parsed_by: [conftest]`) the way
that file's own tool would, and a rule is written over the parsed structure,
so a comment is not there to be matched. `TestTheConfigurationRulesHold` runs
them over the tree, and `TestEveryConfigurationRuleProvesItself` runs their
tests, so the mutation ledger proves each rule refuses what it guards exactly
as it proves a Go guard. `conftest.toml` says how they are run, so this
package, a lane and a terminal run them alike.

This file once said Conftest was the wrong shape: one lexical assertion, and
no parser for env files. Both were true of that day and neither is now - there
are a hundred and more rules over workflows, manifests and HCL, and Conftest
reads `.env`. A guard that crosses into Go source, or asks git, stays a Go
guard here (decided 2026-10-16).

### Reaching the self-hosted runner from a pull request

`policy/conftest/rules/pull_request_runners/pull_request_runners.rego` guards
the one line this repository used to cross deliberately: a pull request's code
running on the estate's runner. The plan of a pull request did, reading real
state with real credentials, behind a fork guard and an environment reviewer -
and a fork guard is not a same-repo-branch guard, so every collaborator, bot and
leaked token was one branch away from the estate's network.

It no longer does. `plan-infrastructure.yml` plans each site against the
as-built record on GitHub's runner, with no credential (#554), and the rule is
now the plain one: no job a pull request can start runs on the management
pool, and a runner the rule cannot identify is refused. The converge, which
does need the estate, runs only on a push to `main`, in
`deploy-infrastructure.yml`.

### The vault check cannot disclose a secret

`repo/vaultcheck_test.go` guards `contractor check-inventory`. That command's whole
value is that it is safe to run and safe to share — it reports `ok` / `empty` /
`missing` per reference, and the output is meant to be pasteable into an issue
or a pull request.

That property cannot be left to the type system, because of a constraint
recorded in the epoch log: **`op` has no existence check that does not also
return the value.** Probing necessarily reads the secret. The design answer is
to make the value unreachable rather than to handle it carefully —
`onepassword.Probe` reads it into a local, measures it, and returns a `Status`
and nothing else. A caller cannot print what it was never handed.

Three rules keep that from being undone by an ordinary-looking edit:

1. `Probe` keeps its one-return-value signature. Widening it to hand back the
   value — even "just for a better error message" — removes the guarantee.
2. Nothing in the check's three files fetches or stores a secret
   (`onepassword.Read`, `Inject`, `WriteField`, `EnsureField`).
3. Nothing in them writes a file. That is what makes this the one ignite mode
   with nothing to sterilize afterwards; a file written here is a file somebody
   has to remember to delete, which is the property this project already
   decided not to rely on.

A fourth asserts the check still exists and is still driven by `Probe`, so the
three above cannot pass by guarding a function nobody calls. All four were
confirmed to fail against a deliberately broken copy before being committed —
the "test the detector" rule above.

## Where the building code live

Three places, and the distinction is what each one can see:

| Rule about                      | Lives in                                                     |
| ------------------------------- | ------------------------------------------------------------ |
| The repository's own files      | `tests/go/repo/`                                             |
| Two implementations of one rule | `scripts/contractor/config/contract_test.go`                 |
| A config that must be refused   | `modules/infrastructure/cluster/registry.tf` (preconditions) |

`tests/go/repo` is the one to reach for when the rule is "the source must never
do X" — it reads the source as text, so it can assert things no compiler or
linter has an opinion about: the break-glass identity never appearing in
OpenTofu, no unguarded `pull_request` path to the self-hosted runner, no
credential in the Flux sync, and the vault check above.

## Running things

```sh
task test              # every hermetic tier. Seconds. No credentials.
task test:go           # Go unit + contract
task test:tofu         # OpenTofu invariants against the fixture corpus
task test:repo         # the repository's own files
task test:js           # vitest + tsc
task test:coverage     # the above, with coverage checked against the floor

task test:integration  # needs a rendered config and a real estate
task test:api          # needs a rendered config and live vendor APIs
task test:e2e          # DESTRUCTIVE. See below.
```

The three below the gap read `config/management.rendered.json`, the same file
the start button reads. So the setup step is the render phase and the
teardown is `task clean-secrets` - no separate secret plumbing exists for
tests, and nothing is left on disk that ignite would not have left there.

> **A wrinkle worth knowing.** `contractor build-site -phase render` sterilizes
> the workspace on the way out, which deletes the config it just wrote. Pass
> `-keep-on-failure` to stop it: `./toolshed/contractor build-site -site site0
-phase render -keep-on-failure`. The flag name describes the failure path
> rather than this one; see `docs/ideas.md`.

**Tearing an estate down** is `contractor demolish-site`, which is what the e2e
tier calls and what a human should call. It renders the config first - that is
the credential check, not a formality: without a 1Password session there is no
Proxmox token and no hypervisor endpoint, so somebody with a terminal and a copy
of this repository can run it all day and destroy nothing. `-confirm` must name
the site's key again, and the command then asks for the site's real name as its
vault holds it, which guards against the wrong site in the hands of somebody who
_does_ hold the credentials. A person types it; the e2e tier reads it from the
vault and hands it in on standard input.

```sh
task destroy SITE=site0     # prints the command; does not run it
./toolshed/contractor build-site -site site0 -destroy -whatif
./toolshed/contractor demolish-site -site site0 -confirm site0
```

## The backup alarm

The integration tier carries one check whose ordering matters: the nightly
workflow runs the Backup phase immediately before it, then asserts against
what landed.

Asking "how old is the newest backup?" on its own would mean nothing here,
because backups otherwise happen only during an ignition run — a month-old
copy is both normal and indistinguishable from a pipeline that broke three
weeks ago. Taking one first exercises the whole path every night (pull,
encrypt, upload, confirm it landed, prune the old generation) and makes
freshness a question worth asking.

It verifies shape, not contents: that the newest object is fresh, large enough
to be real, and begins with an age header. It cannot decrypt anything, because
the age identity is deliberately offline — see
[`docs/state-and-secret-rotation.md`](../docs/state-and-secret-rotation.md).
It also reads `pg_stat_archiver` directly to confirm WAL archiving is not
currently failing, and asserts the stored generation count is still bounded,
which is how a prune that silently stopped would surface.

**The alert is the workflow failing.** GitHub already emails on that, which is
one fewer moving part than a monitoring stack — and the nightly backup doubles
as the repair: if last night's was missing or stale, tonight's replaces it.

### Estate names are checked in two tiers, on purpose

`repo/forkable_test.go` is hermetic and holds no names. It checks a shape:
anything written as a control-plane VM name must use a documented placeholder,
because those names are derived from the site's own name and are the likeliest
thing to be pasted out of a terminal into a fixture.

`integration/forkable_test.go` is the complete check. It reads the real names
from the rendered config at runtime and searches the tree for them, so nothing
is written down. That is the whole reason it lives here rather than in the
hermetic tier: the first version of this check held the names in order to look
for them, which committed them permanently to the repository it was protecting.

It never prints the name it matched. CI logs on a public repository are public.

**It checks the site and the hypervisor, and deliberately not the
organization.** That exclusion is the one hole in the guard, so it is written
down rather than left to be rediscovered.

Checked, the organization reported sixteen tracked files on every run, and
every occurrence was this project's own identity rather than an estate secret:
the repository slug in the Flux git source, in `CODEOWNERS`, and in the
`GITHUB_REPOSITORY` a dozen tests set; the bot's own account name in
commitlint's rule and the records describing it; the digest-pinned runner image
at `ghcr.io/<org>/homelab-runner`; and the `LICENSE` copyright holder.

Two things settle it. **None can be removed without breaking what names them** -
and the image is pinned by digest precisely because a mutable tag is a pointer
somebody can move, so weakening that to satisfy this would trade a real
invariant for a nominal one. And **the organization is not a secret**: it is in
the clone URL, so anyone reading this file already has it.

What a fork must actually replace is the site and the hypervisor. Those are
what the vault holds, and they are what a pasted terminal transcript leaks -
which is the failure this exists for. Both were measured at **zero
occurrences** when this was decided, so narrowing the rule gave up nothing that
was working.

The alternative was sixteen exemption entries, each answering epoch 06's "what
condition removes this" with "never, it is in the clone URL". Sixteen entries
all saying never is not an exemption list; it is a rule that was wrong.

**It asks git for the tracked set rather than walking the filesystem.** The
question is "is this committed", and a tree walk answers "is this on disk" -
a different thing during a run that has just rendered secrets.
`management/hypervisor/inventory.yml` is written by Render, removed by
Sterilize, gitignored and untracked, and holds the hypervisor's hostname
because that is what it is for; the walk reported it as committed every time.
Asking git also retired the two path exemptions that used to be needed for the
rendered config and its placeholder - the same false positive found twice, and
a third rendered artifact would have been found a third time.

## Running the real-estate tiers for the first time

`integration-tests.yml` has never run. Before it can, two things have to exist
that live outside this repository.

**1. A GitHub environment called `integration`.** Settings -> Environments ->
New environment. The workflow names it, and that is what gates access to the
secret below.

**2. A secret in it called `OP_SERVICE_ACCOUNT_TOKEN`.** The value is a
1Password service account token. Piping it avoids the value ever appearing in a
terminal or a shell history:

```sh
op read "op://homelab-automation/OP_SERVICE_ACCOUNT_TOKEN/credential" \
  | gh secret set OP_SERVICE_ACCOUNT_TOKEN --env integration --repo <owner>/homelab
```

> **The thing most likely to break the first run.** That service account must
> be the site's: read and write on **`site0`**, read on **`site0-shared`** and
> **`estate-shared`**, and nothing else. `config/management.tpl.json` reads
> from those three, and the contractor refuses a token that can see any other
> vault, so both too little and too much stop the run at its first step. Check
> before dispatching:
>
> ```sh
> OP_SERVICE_ACCOUNT_TOKEN="$(op read 'op://homelab-automation/OP_SERVICE_ACCOUNT_TOKEN/credential')" \
>   op vault list
> ```
>
> Exactly `site0`, `site0-shared` and `estate-shared` must appear in that list.

**Then dispatch it by hand rather than waiting for 04:00.** Actions ->
Integration Tests -> Run workflow, tier `integration`. The first run is
information either way: it either proves the tier works, or it names the first
thing that does not.

Expect the API tier to need a second pass. Those tests assert on live vendor
API shapes, and the assertions were written against this project's own code
rather than against observed responses - see `tests/go/api`.

## The e2e tier

`tests/go/e2e` builds an estate from nothing and destroys it again. It is
gated two ways and passes neither of them for you:

1. A build tag, so `go test ./...` does not compile it.
2. `HOMELAB_E2E_CONFIRM` must equal `HOMELAB_TEST_SITE`, spelled out.

A third gate is not this tier's own: its teardown is `contractor
demolish-site`, which asks the safety officer first. Against a site holding
something that should outlive it, with no copy young enough, the tier is
refused like anybody else - which is the point of the officer, and means the
tier wants a site that holds nothing.

```sh
HOMELAB_TEST_SITE=site0 HOMELAB_E2E_CONFIRM=site0 task test:e2e
```

There was a third guard - the site must not be `site0` - written when a
disposable second estate looked likely. It is not coming, and that guard was
not making this tier safer; it was making it unrunnable, which is worse than
not having the tier at all. The estate here is disposable by design, so the
risk worth guarding is destroying the _wrong_ one, and naming the site twice is
exactly what `contractor demolish-site` asks of a human. See `docs/ideas.md`.

It covers the whole ignition sequence - Render through Backup, including
moving state off local disk into cluster Postgres and pushing an encrypted
copy off-site. Teardown runs `contractor demolish-site`, the same supported entrypoint
a human uses, rather than driving `tofu destroy` itself: a test that tore down
its own way would be exercising the test's teardown instead of the one that
has to work at 2am.

It is absent from CI entirely. A destructive nuke-and-pave should not be one
dropdown selection away in a web UI.

## Coverage

Report and ratchet, not a fixed threshold. A pull request may not push
coverage below the floor in `tests/coverage-baseline.json`; it is free to
leave it exactly where it found it. Raising the floor is a deliberate
committed change, so it records a decision rather than whatever the last green
run happened to hit.

A fixed threshold was considered and rejected: any number high enough to be
worth having would block the very pull requests that add the missing tests.

## The JavaScript/TypeScript tier

There is no application here yet. The toolchain is scaffolded ahead of one so
that the first thing added has somewhere to land, and so the framework
decision is not made under pressure later. Vitest owns unit and integration;
Playwright owns api and e2e. Both self-skip cleanly while there is nothing to
point them at, and `task test:js` skips entirely if Node is not installed -
a workstation that only touches the OpenTofu and Go tiers should not need it.

When an application does arrive, its unit tests belong next to its source
(`src/**/*.test.ts`), which `vitest.config.mts` already includes. `tests/js/`
is for tests with no single source file to sit beside.
