# The image a pull request's jobs run in: a runner with its tools already in
# it, so that a job starts on its work rather than on its installs.
#
# It is not the image a converge runs in (.github/runner-image). That one
# carries what reaches the estate - the vault's client, the cluster's, the
# machines' - and this one carries none of them, because what runs here is
# whatever a pull request says to run. What is here is what the checks use:
# Go, Node, and the tools scripts/deliveries.lock holds.
#
# Nothing in a job changes to use it. The steps that install these tools stay
# where they are and find them here:
#
#   - Go and Node sit in the runner's tool cache, at the versions
#     scripts/versions.env pins, where setup-go and setup-node look before
#     they download anything.
#   - The locked tools are installed by scripts/take-delivery.sh itself, which
#     records what it delivered and does not fetch it twice.
#
# So a job that asks for a version this image was not built with gets that
# version the slow way, exactly as it does on any other runner, and is never
# handed the wrong one.
#
# One runner runs one job and is thrown away, so nothing a job leaves here is
# seen by the next.
ARG RUNNER_VERSION
ARG GO_VERSION
ARG NODE_VERSION

# Where Go and Node come from: the publishers' own images, pinned by digest,
# and only as a source to copy from - nothing of them runs here.
#
# The digest decides and the tag is for the reader, as in
# .github/runner-image/Dockerfile. Here that has a sharper edge, because the
# tag comes from versions.env and the digest is written beside it: move the
# version and leave the digest, and docker builds the old toolchain under the
# new name without a word. So the build below asks each one what version it
# is, and fails when that is not the version pinned.
#
# UPGRADING: each digest moves with its version, in the same commit:
#
#   TOKEN=$(curl -fsS "https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/golang:pull" | jq -r .token)
#   curl -fsSI -H "Authorization: Bearer $TOKEN" \
#     -H "Accept: application/vnd.oci.image.index.v1+json" \
#     "https://registry-1.docker.io/v2/library/golang/manifests/<tag>" | grep -i docker-content-digest
FROM golang:${GO_VERSION}-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS go
# Between the two, so that they are not on lines that touch: an update of one
# would be in conflict with the other's once either is merged.
FROM node:${NODE_VERSION}-bookworm-slim@sha256:a9f5f7c91a432850b2a8a7797adf5eadb6c733ceed61167806cee7ea7fbc29df AS node

# The same runner, at the same digest, as the converge's image: see the note
# on this line there for how it is resolved.
FROM ghcr.io/actions/actions-runner:${RUNNER_VERSION}@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f

ARG GO_VERSION
ARG NODE_VERSION

# Numeric, here and at the bottom, for the reason given in
# .github/runner-image/Dockerfile: a kubelet asked for runAsNonRoot cannot
# resolve a name.
USER 0

# A pipe's failure is the build's failure.
SHELL ["/bin/bash", "-o", "pipefail", "-c"]

# What the installs below and the jobs themselves need of the distribution:
# git for the checkout and for every guard that asks what is tracked; python3
# and its venv for the locked Python tools; gettext-base for envsubst, which
# fills in Flux's substitutions before validation; the rest to fetch and
# unpack.
# No compiler: nothing here builds with cgo.
#
# Unpinned for the reason .github/runner-image/Dockerfile gives - the archive
# keeps only the current version of a package - and on a base that cannot
# move.
# proved by TestTheConfigurationRulesHold (policy/conftest/rules/image_bases/image_bases.rego)
# hadolint ignore=DL3008
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates curl gettext-base git gnupg jq python3 python3-venv unzip xz-utils \
    && rm -rf /var/lib/apt/lists/*

# The runner's tool cache, where setup-go and setup-node look for a version
# before they download one. A version is found there by its directory and the
# marker beside it, which is what the two RUNs below make.
ENV RUNNER_TOOL_CACHE=/opt/hostedtoolcache

COPY --from=go --chown=1001:1001 /usr/local/go /opt/hostedtoolcache/go/${GO_VERSION}/x64
COPY --from=node --chown=1001:1001 /usr/local/bin /opt/hostedtoolcache/node/${NODE_VERSION}/x64/bin
COPY --from=node --chown=1001:1001 /usr/local/lib/node_modules /opt/hostedtoolcache/node/${NODE_VERSION}/x64/lib/node_modules

# Each is asked what it is before it is marked as that version: this is where
# a digest left behind by its version stops the build.
RUN "/opt/hostedtoolcache/go/${GO_VERSION}/x64/bin/go" version | grep -F "go${GO_VERSION} " \
    && "/opt/hostedtoolcache/node/${NODE_VERSION}/x64/bin/node" --version | grep -Fx "v${NODE_VERSION}" \
    && touch "/opt/hostedtoolcache/go/${GO_VERSION}/x64.complete" "/opt/hostedtoolcache/node/${NODE_VERSION}/x64.complete" \
    && chown 1001:1001 /opt/hostedtoolcache \
        /opt/hostedtoolcache/go "/opt/hostedtoolcache/go/${GO_VERSION}" "/opt/hostedtoolcache/go/${GO_VERSION}/x64.complete" \
        /opt/hostedtoolcache/node "/opt/hostedtoolcache/node/${NODE_VERSION}" "/opt/hostedtoolcache/node/${NODE_VERSION}/x64.complete"

# The uid an offline job's container runs as
# (.github/workflows/offline), asserted for the reason given in
# .github/runner-image/Dockerfile: upstream is free to renumber its account.
RUN echo "the runner account is uid $(id -u runner); an offline job expects 1001" \
    && test "$(id -u runner)" = "1001"

USER 1001

# On PATH for a step that uses a tool without first asking a setup action for
# it. ~/.local/bin is where take-delivery.sh puts what it installs.
ENV PATH=/home/runner/.local/bin:/opt/hostedtoolcache/go/${GO_VERSION}/x64/bin:/opt/hostedtoolcache/node/${NODE_VERSION}/x64/bin:${PATH}

# The locked tools, by the one script allowed to install them and from the
# lock every other machine installs from - so each arrived by its hash, here
# as anywhere. As the runner's own account, because that is whose home a job
# looks in.
#
# The script and its lock are mounted for this step and are in no layer: the
# order for this image (scripts/work-orders.json) names them as what the build
# reads, the fabricator hands them over as the context called reads, and a
# change to either is a new image.
#
# Every delivery a pull request's job takes is here, and nothing else;
# TestThePullRequestRunnerCarriesExactlyWhatItsJobsTake holds this list to
# the workflows. task is among them because every job runs one task, and
# mobilize takes delivery of it for every job (epoch 16, decision 18).
# kubectl is among them for the cluster the plan tries a
# change in, which it starts itself and which holds nothing, and oras for the
# platform's release it plans with (#1055), and cosign for who signed it
# (#286).
RUN --mount=type=bind,from=reads,target=/reads \
    bash /reads/scripts/take-delivery.sh \
        actionlint ansible ansible-core codespell conftest cosign etcd flux gitleaks hadolint kube-apiserver kube-scheduler \
        kubeconform kubectl kubernetes kustomize kwokctl opa opentofu oras pnpm pre-commit pre-commit-hooks regal \
        semgrep shellcheck shfmt task trivy zizmor

# Each one runs, as the account a job runs as, before the image is published.
RUN for b in go node git envsubst tofu actionlint codespell conftest cosign etcd flux gitleaks hadolint kube-apiserver \
        kube-scheduler kubeconform kubectl kustomize kwokctl opa oras pnpm pre-commit regal semgrep shellcheck shfmt task \
        trivy zizmor; do \
        command -v "$b" >/dev/null || { echo "missing: $b"; exit 1; }; \
    done
