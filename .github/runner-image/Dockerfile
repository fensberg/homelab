# The image CI runs contractor in.
#
# The stock actions-runner image is deliberately minimal - no op, no tofu, no
# age, no rclone - so `contractor plan` failed at Render with "1Password CLI not
# found on PATH". This layers exactly the binaries contractor shells out to, and
# nothing else.
#
# Versions are build arguments fed from scripts/versions.env, the same file
# scripts/install-dependencies.sh reads to provision a workstation. They are
# not restated here: a plan produced by one version of tofu and applied by
# another is a difference nobody sees until it matters, and a self-hosted
# runner is exactly where that drift hides.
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
FROM ghcr.io/actions/actions-runner:${RUNNER_VERSION}@sha256:e5496277be5d09bc968b3d64911b74e219ac4a3f2edce956a3ecf9271bea1ef4

ARG TOFU_VERSION
# Deliberately not named RCLONE_VERSION. rclone configures every one of its
# flags from a matching RCLONE_<FLAG> environment variable, and docker puts a
# build argument into the environment of the RUN that uses it - so an ARG by
# that name reads to rclone as `--version=1.75.0`, and --version is a boolean.
# Every rclone invocation during the build then dies on
# `strconv.ParseBool: parsing "1.75.0": invalid syntax`, which is exactly how
# this was found.
#
# This used to be an alias: versions.env said RCLONE_VERSION and the workflow
# mapped it onto this name. That fixed the build and left the same trap set for
# everyone else, because .github/actions/versions exports the pins into the job
# environment too - and the nightly Backup phase walked into it (#487). So the
# pin itself is now RCLONE_DEB_VERSION and this is simply its name.
ARG RCLONE_DEB_VERSION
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
# and `kubectl version | head -3` checks at the end would pass without their
# binary ever having run. That is the same masked-exit-code failure that made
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
# actually decide what contractor does (the runner, tofu, rclone, kubectl) are
# pinned explicitly, from release artefacts that do not disappear.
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

# OpenTofu, from the release archive rather than the official install script.
# Same reasoning as install-dependencies.sh: that script is unpinned and
# unverified and gets piped into a shell.
RUN curl -fsSL -o /tmp/tofu.zip \
        "https://github.com/opentofu/opentofu/releases/download/v${TOFU_VERSION}/tofu_${TOFU_VERSION}_linux_${TARGETARCH}.zip" \
    && unzip -q /tmp/tofu.zip tofu -d /usr/local/bin \
    && chmod +x /usr/local/bin/tofu \
    && rm /tmp/tofu.zip \
    && tofu version

# rclone, from the pinned .deb - the same artefact the workstation installs,
# and the version whose absence made every backup fail its first attempt with
# a 501 until the pin was actually enforced.
RUN curl -fsSL -o /tmp/rclone.deb \
        "https://github.com/rclone/rclone/releases/download/v${RCLONE_DEB_VERSION}/rclone-v${RCLONE_DEB_VERSION}-linux-${TARGETARCH}.deb" \
    && apt-get update \
    && apt-get install -y --no-install-recommends /tmp/rclone.deb \
    && rm -rf /tmp/rclone.deb /var/lib/apt/lists/* \
    && rclone version | head -1

# age, from its author's release at the version the workstation takes from
# the lock. Debian's package is older than v1.3.0 and cannot encrypt to the
# post-quantum recipient a state backup is held to (epoch 05, the rebuild).
ARG AGE_VERSION
RUN curl -fsSL -o /tmp/age.tar.gz \
        "https://github.com/FiloSottile/age/releases/download/v${AGE_VERSION}/age-v${AGE_VERSION}-linux-${TARGETARCH}.tar.gz" \
    && tar -xzf /tmp/age.tar.gz -C /usr/local/bin --strip-components=1 age/age age/age-keygen \
    && rm /tmp/age.tar.gz \
    && age --version

# kubectl, for the Health phase. Pinned to the Talos-supported minor rather
# than "stable", so an upstream release cannot change what CI runs overnight.
ARG KUBECTL_VERSION
RUN curl -fsSL -o /usr/local/bin/kubectl \
        "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl" \
    && chmod +x /usr/local/bin/kubectl \
    && kubectl version --client=true --output=yaml | head -3

# talosctl, for the Health phase's etcd membership check.
#
# The converge runs here, and until now this image had no way to reach the
# Talos API at all - so the one question that would have caught a scale-up
# where a new member joined and did not vote could not be asked on the path
# that performs scale-ups (#137). Same pinned version the workstation
# installs, from scripts/versions.env, for the reason versions.env exists.
ARG TALOSCTL_VERSION
RUN curl -fsSL -o /usr/local/bin/talosctl \
        "https://github.com/siderolabs/talos/releases/download/${TALOSCTL_VERSION}/talosctl-linux-${TARGETARCH}" \
    && chmod +x /usr/local/bin/talosctl \
    && talosctl version --client --short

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
