# The image CI runs contractor in.
#
# The stock actions-runner image is deliberately minimal - no op, no tofu, no
# age, no rclone - so `contractor plan` failed at Render with "1Password CLI not
# found on PATH". This layers exactly the binaries contractor shells out to, and
# nothing else.
#
# The tools come from scripts/deliveries.lock, by the script every other
# machine takes them with, so a workstation, a check and a converge run one
# file each, held to one hash. A plan produced by one version of tofu and
# applied by another is a difference nobody sees until it matters, and a
# self-hosted runner is exactly where that drift hides.
# No default. GitHub retires runner versions server-side: a deprecated one
# registers, is refused by the broker with "Runner version vX is deprecated and
# cannot receive messages", and the pod exits - so the scale set churns pods
# while every job sits queued, with nothing on GitHub's side saying why. The
# version therefore belongs in versions.env with the others, where it is one
# line to see and to change.
ARG RUNNER_VERSION
# Pinned by digest as well as by tag, and the digest is what actually decides.
#
# This file's own comment two paragraphs up says a version belongs in
# versions.env where it is one line to see and to change, and that is still
# true - the tag stays, and it is what a person reads. But a tag is a pointer
# somebody upstream can move, so a tag alone is the one pin that silently is
# not one. That is the same argument infrastructure/configs
# /runner-scale-set.yaml makes at length about the image this Dockerfile
# produces; it was not being applied to the image it consumes. Scorecard
# flagged it as `containerImage not pinned by hash`.
#
# Written literally rather than taken as a build argument because the argument
# would have to be passed by .github/workflows/runner-image.yml, which the
# agent cannot write. The same choice, for the same reason, as the Flux
# component digests in infrastructure/flux-system/kustomization.yaml.
#
# UPGRADING: this moves with RUNNER_VERSION, in the same commit. Re-resolve it
# for the new tag rather than copying from anywhere:
#
#   TOKEN=$(curl -sSfL "https://ghcr.io/token?scope=repository:actions/actions-runner:pull&service=ghcr.io" | jq -r .token)
#   curl -sSfI -H "Authorization: Bearer $TOKEN" \
#     -H "Accept: application/vnd.oci.image.index.v1+json" \
#     "https://ghcr.io/v2/actions/actions-runner/manifests/<tag>" | grep -i docker-content-digest
#
# Docker resolves image:tag@digest by the digest and ignores the tag, so the
# two disagreeing is a readability bug rather than a silent downgrade.
FROM ghcr.io/actions/actions-runner:${RUNNER_VERSION}@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f

ARG TARGETARCH=amd64

# Numeric on purpose, here and at the bottom of the file. A name means the
# runtime has to resolve it through /etc/passwd before it can say whether the
# user is root, and a kubelet asked for runAsNonRoot cannot do that at all -
# which is the whole reason the scale set had to pin runAsUser by hand. The
# number is the thing being asserted anyway, so declare the number. hadolint
# DL3066 says the same.
USER 0

# Every RUN below that pipes needs pipefail, or the exit status is the last
# command's alone: `curl ... | gpg --dearmor` would write an empty keyring and
# report success when the download failed, and the `rclone version | head -1`
# and `kubectl version | head -3` checks would pass without their binary ever
# having run. That is the same masked-exit-code failure that made
# the Plan job post an empty comment instead of failing, so it is worth the
# line here. The base image is Ubuntu; bash is present.
SHELL ["/bin/bash", "-o", "pipefail", "-c"]

# ca-certificates and curl to fetch the rest; gnupg for 1Password's repository
# key; jq because the workflows use it. python3 and python3-venv for the machine
# roll: it is an Ansible play, and ansible-core and the Kubernetes client its
# modules import are taken from the lock at the start of the job, into an
# environment of their own (scripts/take-delivery.sh), rather than baked here
# where nothing would check them.
#
# hadolint's DL3008 wants these apt packages pinned to exact versions. Not
# here: Ubuntu's archive keeps only the current version of a package, so a
# pinned one stops existing the moment a security update supersedes it and the
# image fails to build outright - and until it does, the pin holds the image on
# a version that is deliberately not receiving those updates. The versions that
# actually decide what contractor does are pinned: the runner by the base's
# digest, and its tools by the lock.
# proved by TestTheConfigurationRulesHold (policy/conftest/rules/image_bases/image_bases.rego)
# hadolint ignore=DL3008
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates curl gnupg jq unzip python3 python3-venv \
    && rm -rf /var/lib/apt/lists/*

# 1Password CLI, from 1Password's own repository - the same source
# install-dependencies.sh uses. Pinned by the repository's own release stream
# rather than a version argument, because that is how the vendor ships it.
#
# proved by TestTheConfigurationRulesHold (policy/conftest/rules/image_bases/image_bases.rego)
# hadolint ignore=DL3008
RUN install -d -m 0755 /usr/share/keyrings \
    && curl -fsSL https://downloads.1password.com/linux/keys/1password.asc \
        | gpg --dearmor -o /usr/share/keyrings/1password-archive-keyring.gpg \
    && echo "deb [arch=${TARGETARCH} signed-by=/usr/share/keyrings/1password-archive-keyring.gpg] https://downloads.1password.com/linux/debian/${TARGETARCH} stable main" \
        > /etc/apt/sources.list.d/1password.list \
    && apt-get update \
    && apt-get install -y --no-install-recommends 1password-cli \
    && rm -rf /var/lib/apt/lists/*

# What a converge runs, from the lock and each by its hash. Until #1321 every
# one was downloaded here with nothing checked.
#
# The script and its lock are mounted for this step and are in no layer: the
# order for this image (scripts/work-orders.json) names them as what the build
# reads, and a change to either is a new image. Delivered into a home of its
# own and moved to where every account finds them, because a job's own
# ~/.local/bin holds what that job took and comes first.
#
# Each then runs, because the check below only asks that it is there.
# talosctl asks etcd for its members in the Health phase (#137), and age is
# not Debian's, which is too old to encrypt to the post-quantum recipient a
# state backup is held to (epoch 05, the rebuild).
RUN --mount=type=bind,from=reads,target=/reads \
    HOME=/tmp/delivered bash /reads/scripts/take-delivery.sh age age-keygen kubectl opentofu rclone talosctl \
    && install -m 0755 /tmp/delivered/.local/bin/* /usr/local/bin/ \
    && rm -rf /tmp/delivered \
    && age --version \
    && kubectl version --client=true --output=yaml | head -3 \
    && rclone version | head -1 \
    && talosctl version --client --short \
    && tofu version

# Prove the toolchain is complete before the image is ever published. A missing
# binary here surfaces as a job that fails at Render, on the runner, minutes
# into a converge - which is exactly how this image came to exist.
RUN for b in op tofu age rclone kubectl talosctl jq python3; do \
        command -v "$b" >/dev/null || { echo "missing: $b"; exit 1; }; \
    done

# The uid is part of the contract between this image and
# infrastructure/configs/runner-scale-set.yaml, and nothing
# at runtime would report the two disagreeing: the pod would come up as an
# unknown uid with no write access to its own home, and the runner would fail
# for reasons that look nothing like a renumbered account.
#
# So the number is asserted here rather than assumed, which is also what makes
# the numeric USER below safe. `runner` is the base image's account, not ours,
# and upstream is free to renumber it; a name would follow that silently while
# a number would not. This assertion is what turns that into a loud build
# failure instead, at the only moment it is cheap to notice.
RUN echo "the runner account is uid $(id -u runner); the scale set expects 1001" \
    && test "$(id -u runner)" = "1001"

USER 1001
