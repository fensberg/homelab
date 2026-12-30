# Epoch 19 — Least Privilege

- **Tier / path:** `infrastructure/`, `modules/infrastructure/cluster/`,
  `policy/conftest/`, `tests/charts/`
- **Branch:** one per piece, from `main`
- **PR:** one per piece
- **Status:** Not started. Agreed 2026-12-29. Begins when
  [18](18-renovate.md) closes
- **Closed:**

## Goal

Everything we install is scanned as it will run, with our settings. Each
finding is mended, or accepted by name with its reason. No program holds a
right its work does not need, and an update that asks for a wider one is
refused until somebody accepts it.

## Why

A chart says little of what it makes. No scan read that until the Renovate
work brought the charts' packages into the repository. Rendered with our
settings on 2026-12-29, they give 36 high or critical findings (#1453). Most
are about rights: Grafana can read every Secret in the cluster and has no need
to (#1261).

Trivy skips the packages until this is done. The skip was accepted so that the
Renovate work came first, and taking it out is a requirement here.

## Scope

In scope:

- Scan what every chart makes, one chart at a time (#1262)
- Take out Trivy's skip of the packages (#1453)
- Grafana and kube-state-metrics stop reading every Secret (#1261)
- The OpenEBS provisioner runs as root (#315)
- Cilium's and the cloud controllers' manifests are read by our rules and by
  Trivy (#1263). The machines get these as they start, so Flux applies none of
  them, and they do not have to wait for the charts

Explicitly out of scope (and which epoch owns it instead):

- A second scanner beside Trivy (#1374): [17](17-assurance.md). That is how far
  a scanner is trusted, not what we install
- A level of Pod Security the whole cluster enforces (#273):
  [03](03-workload.md). #315 decides part of what it costs
- Whether a chart's new version works: [18](18-renovate.md)

## Decisions

### An epoch of its own

**Chose (2026-12-29, the operator):** the chart project is an epoch, named
Least Privilege.
**Because:** it was spread over five issues, most of them under
[06](06-consolidation.md). That epoch takes things out, and this adds a
guarantee.
**Rejected:** doing it inside 18, which would have put off the update engine.

### How a finding is dealt with

**Chose (2026-12-24 and 2026-12-29, the operator):** what a setting of ours can
mend is mended first. The rest is excused, one rule on one object for a stated
reason. Nothing is skipped.
**Because:** an excuse for a whole file hides the next finding of its kind. One
for the Prometheus Operator's right to Secrets also hid Grafana's.
**Rejected:** `.trivyignore.yaml`, which takes a rule and a file and nothing
narrower. The design, and what each chart needs, is in #1262.

### Who may read every Secret is a list

**Chose (2026-12-30):** #1261 is done ahead of the epoch, because Tuppr's key
will be a Secret (#1520). `TestNoChartReadsEverySecretUnlessItSaysWhy` renders
each chart with our settings and refuses a ClusterRole that reads every Secret,
unless it is named with its reason.
**Because:** the charts give the right without a word. Of six programs that had
it, two needed it for nothing. The four that are left are #1519.

## Outcome

## Deferred

## Gotchas
