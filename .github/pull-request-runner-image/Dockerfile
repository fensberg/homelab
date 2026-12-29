# The image a pull request's jobs run in: a runner with its tools already in
# it, so that a job starts on its work rather than on its installs.
#
# It is not the image a converge runs in (.github/runner-image). That one
# carries what reaches the estate - the vault's client, the cluster's, the
# machines' - and this one carries none of them, because what runs here is
# whatever a pull request says to run. What is here is what the checks use:
# Go, Node, and the tools scripts/deliveries.lock holds.
#
# Every tool is installed by scripts/take-delivery.sh from
# scripts/deliveries.lock, Go and Node among them, and the script records
# what it delivered. So a check whose change orders a tool at another version
# is told by the lock that this image holds the one before, and installs the
# one ordered over it (.github/workflows/offline). Go and Node used to come
# from their publishers' own images instead, where nothing could tell, and a
# change that moved either was checked on the version before (#1444).
#
# One runner runs one job and is thrown away, so nothing a job leaves here is
# seen by the next.
ARG RUNNER_VERSION

# The same runner, at the same digest, as the converge's image: see the note
# on this line there for how it is resolved.
FROM ghcr.io/actions/actions-runner:${RUNNER_VERSION}@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f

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

# The uid an offline job's container runs as
# (.github/workflows/offline), asserted for the reason given in
# .github/runner-image/Dockerfile: upstream is free to renumber its account.
RUN echo "the runner account is uid $(id -u runner); an offline job expects 1001" \
    && test "$(id -u runner)" = "1001"

USER 1001

# Where take-delivery.sh puts what it installs.
ENV PATH=/home/runner/.local/bin:${PATH}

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
        actionlint ansible ansible-core codespell conftest cosign etcd flux gitleaks go hadolint helm kube-apiserver kube-scheduler \
        kubeconform kubectl kubernetes kustomize kwokctl node opa opentofu oras pnpm pre-commit pre-commit-hooks regal \
        semgrep shellcheck shfmt task trivy zizmor

# Each one runs, as the account a job runs as, before the image is published.
RUN for b in go node git envsubst tofu actionlint codespell conftest cosign etcd flux gitleaks hadolint helm kube-apiserver \
        kube-scheduler kubeconform kubectl kustomize kwokctl opa oras pnpm pre-commit regal semgrep shellcheck shfmt task \
        trivy zizmor; do \
        command -v "$b" >/dev/null || { echo "missing: $b"; exit 1; }; \
    done
