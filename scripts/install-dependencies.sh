#!/usr/bin/env bash
# One-time workstation setup for the homelab project. Run once, on a fresh
# Linux devbox. Installs every tool the ignition CLI (scripts/contractor) needs.
#
# Deliberately plain bash, not Go: this script's job includes installing Go
# itself, so it cannot depend on Go already being present to run.
#
# Safe to re-run, and tests/go/repo/install_dependencies_test.go proves it: a
# second run must not regenerate the signing key, because replacing the one
# GitHub knows about turns a working setup into refused pushes.
#
# Mostly presence rather than version. Anything already on PATH is left alone -
# with two exceptions that are checked against the pin and REPLACED when they
# differ, rclone and task, because both are consumed by scripts that depend on
# their behaviour rather than merely their existence. This header used to say
# presence-only without qualification, which stopped being true when those two
# gained version checks.
set -euo pipefail

info() { printf '  -> %s\n' "$1"; }
ok() { printf '  \033[32m[ok]\033[0m %s\n' "$1"; }
skip() { printf '  \033[90m[skip]\033[0m %s\n' "$1"; }
warn() { printf '  \033[33m[warn]\033[0m %s\n' "$1"; }
fail() { printf '  \033[31m[FAIL]\033[0m %s\n' "$1"; }
step() { printf '\n\033[36m=== %s\033[0m\n' "$1"; }

has() { command -v "$1" >/dev/null 2>&1; }

# Tool versions live in one file, shared with the runner image's Dockerfile.
# See scripts/versions.env for why they are not restated in either place.
# shellcheck source=scripts/versions.env
. "$(dirname "$0")/versions.env"

ARCH="$(uname -m)"
case "$ARCH" in
x86_64) GOARCH=amd64 ;;
aarch64) GOARCH=arm64 ;;
*)
	fail "Unsupported architecture: $ARCH"
	exit 1
	;;
esac

# Where scripts/take-delivery.sh puts every tool it installs. On PATH for the
# rest of this run, because a machine being set up for the first time usually
# does not have it yet - Debian's ~/.profile adds it only if the directory
# existed at login - and the steps below call what was just delivered.
export PATH="$HOME/.local/bin:$PATH"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

need_apt=()

step "Base packages (git, jq, curl, unzip)"
for pkg in git jq curl unzip; do
	if has "$pkg"; then
		skip "$pkg already present"
	else
		need_apt+=("$pkg")
	fi
done
if [ "${#need_apt[@]}" -gt 0 ]; then
	info "installing: ${need_apt[*]}"
	sudo apt-get update -qq
	sudo apt-get install -y "${need_apt[@]}"
	ok "base packages installed"
fi

step "Go (pinned)"
if has go; then
	skip "go already present ($(go version))"
else
	info "downloading go${GO_VERSION}.linux-${GOARCH}.tar.gz"
	curl -fsSL -o "$TMP/go.tar.gz" "https://go.dev/dl/go${GO_VERSION}.linux-${GOARCH}.tar.gz"
	sudo rm -rf /usr/local/go
	sudo tar -C /usr/local -xzf "$TMP/go.tar.gz"
	# Quoted, so that $PATH and $HOME are written as they are and expand when
	# .bashrc is later sourced, not now.
	grep -q '/usr/local/go/bin' ~/.bashrc 2>/dev/null ||
		cat >>~/.bashrc <<'PROFILE'
export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin
PROFILE
	export PATH="$PATH:/usr/local/go/bin"
	ok "go ${GO_VERSION} installed"
fi

step "Node.js (pinned)"
# Needed only by the JavaScript/TypeScript test tier (vitest, playwright,
# tsc - see tests/README.md). Nothing in the ignition path touches Node, so a
# failure here does not stop the button working; `task test:frontend` self-skips
# when it is absent.
#
# Installed from the official tarball rather than apt for the same reason Go
# is: Debian ships whatever it ships, and this project pins. Both checksums
# are recorded here rather than fetched from SHASUMS256.txt at run time -
# fetching the checksum from the same place as the artefact proves only that
# the download was not corrupted in transit, not that it is the file this
# repository was tested against.
case "$GOARCH" in
amd64) NODE_ARCH=x64 NODE_SHA256=14b342e71204f811bde6153be8e04b62aef63c236fef92b55f9c83154b409647 ;;
arm64) NODE_ARCH=arm64 NODE_SHA256=01443c1e1a29e531ccad5a46fefa6df490d2189c49f7955904aecdbb0fe86fdc ;;
esac
if has node; then
	skip "node already present ($(node --version))"
else
	info "downloading node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz"
	curl -fsSL -o "$TMP/node.tar.xz" \
		"https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz"
	echo "${NODE_SHA256}  $TMP/node.tar.xz" | sha256sum -c -
	sudo rm -rf /usr/local/node
	sudo mkdir -p /usr/local/node
	sudo tar -C /usr/local/node --strip-components=1 -xJf "$TMP/node.tar.xz"
	for bin in node npm npx corepack; do
		sudo ln -sf "/usr/local/node/bin/${bin}" "/usr/local/bin/${bin}"
	done
	ok "node ${NODE_VERSION} installed"
fi

step "pnpm (pinned)"
# From scripts/deliveries.lock by hash, at the version scripts/versions.env
# pins, like every locked tool (#877). Not corepack, which installed whatever
# package.json's packageManager named, with no hash; package.json names none
# now, and pnpm-workspace.yaml's pmOnFail refuses one named later rather than
# letting pnpm download it. Into ~/.local/bin, ahead of a pnpm corepack once
# linked into /usr/local/bin.
info "taking delivery of pnpm ${PNPM_VERSION}"
"$(dirname "$0")/take-delivery.sh" pnpm
ok "pnpm installed into ~/.local/bin"
# The Node packages pnpm-lock.yaml pins, by their hashes: the test tier's, and
# prettier, markdownlint-cli2 and commitlint, which the commit hooks run
# through `pnpm exec` (#877). Without them a commit fails at its first hook.
info "installing the Node packages pnpm-lock.yaml pins"
(cd "$(dirname "$0")/.." && pnpm install --frozen-lockfile)
ok "Node packages installed"

step "OpenTofu (pinned)"
# Through the installer script scripts/deliveries.lock pins by hash, rather
# than whatever get.opentofu.org serves today being run unchecked (#416). Into
# ~/.local like every delivery, so no sudo, and not skipped when tofu is already
# present - every locked tool is installed from the lock, every run, so a
# machine converges on what the lock says rather than on what it once had.
info "taking delivery of tofu ${TOFU_VERSION}"
"$(dirname "$0")/take-delivery.sh" opentofu
ok "tofu ${TOFU_VERSION} installed"

step "1Password CLI"
if has op; then
	skip "op already present ($(op --version))"
else
	info "installing op via 1Password's apt repo"
	curl -fsSL https://downloads.1password.com/linux/keys/1password.asc |
		sudo gpg --dearmor --output /usr/share/keyrings/1password-archive-keyring.gpg
	echo "deb [arch=${GOARCH} signed-by=/usr/share/keyrings/1password-archive-keyring.gpg] https://downloads.1password.com/linux/debian/${GOARCH} stable main" |
		sudo tee /etc/apt/sources.list.d/1password.list >/dev/null
	sudo apt-get update -qq
	sudo apt-get install -y 1password-cli
	ok "op installed"
fi

step "kubectl (pinned)"
if has kubectl; then
	skip "kubectl already present ($(kubectl version --client -o yaml 2>/dev/null | grep gitVersion | head -1))"
else
	# KUBECTL_VERSION comes from versions.env, like every other pin.
	#
	# This line used to overwrite it with `curl .../stable.txt`, so the
	# workstation took whatever upstream called stable that day while the
	# runner image honoured the pin - two clients against one cluster, from
	# the file whose whole job is stopping exactly that. The talosctl block
	# directly below was always correct, which is what made it an oversight
	# rather than a decision. #178.
	info "installing kubectl ${KUBECTL_VERSION}"
	curl -fsSL -o "$TMP/kubectl" "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${GOARCH}/kubectl"
	chmod +x "$TMP/kubectl"
	sudo mv "$TMP/kubectl" /usr/local/bin/kubectl
	ok "kubectl ${KUBECTL_VERSION} installed"
fi

step "talosctl (pinned)"
if has talosctl; then
	skip "talosctl already present"
else
	info "installing talosctl ${TALOSCTL_VERSION}"
	curl -fsSL -o /usr/local/bin/talosctl \
		"https://github.com/siderolabs/talos/releases/download/${TALOSCTL_VERSION}/talosctl-linux-${GOARCH}"
	sudo chmod +x /usr/local/bin/talosctl
	ok "talosctl ${TALOSCTL_VERSION} installed"
fi

step "flux (pinned)"
if has flux; then
	skip "flux already present"
else
	info "installing flux ${FLUX_VERSION}"
	curl -fsSL "https://github.com/fluxcd/flux2/releases/download/v${FLUX_VERSION}/flux_${FLUX_VERSION}_linux_${GOARCH}.tar.gz" \
		-o "$TMP/flux.tar.gz"
	tar -C "$TMP" -xzf "$TMP/flux.tar.gz" flux
	sudo mv "$TMP/flux" /usr/local/bin/flux
	ok "flux ${FLUX_VERSION} installed"
fi

step "helm (pinned)"
# Only ever used to render a chart this repository commits -
# scripts/tasks/render/chart.sh, behind task render-cni, render-gateway-api
# and render-crds - never to install anything into a cluster. From the lock,
# and not skipped when a helm is already here: this step used to skip any
# helm it found, whatever its version, so a machine rendered with whichever
# it once had. A /usr/local/bin/helm an earlier run left is behind
# ~/.local/bin for the render, which puts that first.
info "taking delivery of helm ${HELM_VERSION}"
"$(dirname "$0")/take-delivery.sh" helm
ok "helm ${HELM_VERSION} installed into ~/.local/bin"

step "age (pinned)"
# From the lock, and not skipped when an age is already here: Debian's package
# was installed and kept whatever its version, and the one it ships is older
# than v1.3.0, which cannot encrypt to the post-quantum recipient a backup is
# held to, nor make one with age-keygen -pq. ~/.local/bin is ahead of the
# package's /usr/bin on PATH.
info "taking delivery of age ${AGE_VERSION}"
"$(dirname "$0")/take-delivery.sh" age age-keygen
ok "age ${AGE_VERSION} installed into ~/.local/bin"

step "rclone (pinned)"
# Presence is not the same question as version, and this step is the one place
# that difference has teeth. Debian ships an rclone package that arrives as a
# dependency of other things, so the binary can already be on PATH years older
# than the pin - and `has rclone` would then skip, print whatever it found, and
# leave the step called "pinned" enforcing nothing. R2 is the backend least
# tolerant of that: an old client fails S3 operations R2 answers with 501
# NotImplemented, and rclone's own retry can turn that into a success nobody
# reads, which is how a broken backup passes for a working one.
rclone_installed_version() {
	rclone version 2>/dev/null | awk 'NR == 1 { sub(/^v/, "", $2); print $2 }'
}
if has rclone && [ "$(rclone_installed_version)" = "$RCLONE_DEB_VERSION" ]; then
	skip "rclone already at the pinned ${RCLONE_DEB_VERSION}"
else
	if has rclone; then
		# Includes distribution rebuilds, which report a -DEV suffix and so
		# never compare equal to the pin. That is deliberate: the pin names a
		# release binary, and a rebuild of the same version number is not it.
		warn "rclone $(rclone_installed_version) is not the pinned ${RCLONE_DEB_VERSION} - replacing it"
	fi
	# Not the official install script: it pipes an unpinned, unverified
	# remote script straight into `sudo bash`, which is both a real
	# supply-chain risk and unpinned, contrary to this project's own rule.
	# A pinned .deb from the same GitHub release everything else here
	# downloads from is no less official and never executes anything the
	# way a fetched shell script would.
	info "installing rclone ${RCLONE_DEB_VERSION}"
	curl -fsSL -o "$TMP/rclone.deb" \
		"https://github.com/rclone/rclone/releases/download/v${RCLONE_DEB_VERSION}/rclone-v${RCLONE_DEB_VERSION}-linux-${GOARCH}.deb"
	sudo apt-get install -y "$TMP/rclone.deb"
	ok "rclone ${RCLONE_DEB_VERSION} installed"
fi

step "task (go-task)"
# From the lock, like every other tool here that has no ecosystem of its own:
# the release's static archive, refused unless its SHA256 matches. It used to
# be the .deb from the same release, installed with sudo and checked against
# nothing. CI is to run it too (epoch 16, piece 3), and both then run the
# one binary.
info "taking delivery of task ${TASK_VERSION}"
"$(dirname "$0")/take-delivery.sh" task
ok "task installed into ~/.local/bin"

step "gh (GitHub CLI)"
if has gh; then
	skip "gh already present ($(gh --version | head -1))"
else
	info "installing gh via GitHub's apt repo"
	curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg |
		sudo dd of=/usr/share/keyrings/githubcli-archive-keyring.gpg
	echo "deb [arch=${GOARCH} signed-by=/usr/share/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" |
		sudo tee /etc/apt/sources.list.d/github-cli.list >/dev/null
	sudo apt-get update -qq
	sudo apt-get install -y gh
	ok "gh installed"
fi

step "Python tools, from the lock"
# Every Python tool this machine uses, installed from scripts/deliveries.lock
# by hash (#416), and deliberately NOT skipped when a tool is already present.
# "Present" is not "at the version the lock pins": a tool installed before the
# lock existed would otherwise stay at whatever it was, with dependencies
# nobody checked, while every check here assumed otherwise. pip does nothing
# when every pin is already satisfied, so running this every time costs a few
# seconds and is the only way the machine converges on the one version.
#
# pre-commit-hooks is here because .pre-commit-config.yaml runs its checks as
# local hooks from this install; without it every commit fails on "No module
# named pre_commit_hooks".
#
# Into an isolated environment rather than the user site (#423). The first
# version of this installed them with pip --user, where a package the OS
# already ships satisfied the lock with no hash compared, and the locked
# packages replaced Debian's own for every Python program this account runs.
# Whatever that left behind is removed first - only packages the lock names,
# and only from the user site - so nothing still shadows the OS.
user_site="$(python3 -m site --user-site 2>/dev/null || true)"
leftovers=()
if [ -n "$user_site" ] && [ -d "$user_site" ]; then
	locked_names="$("$(dirname "$0")/take-delivery.sh" --print ansible-core pre-commit pre-commit-hooks checkov zizmor codespell semgrep | sed 's/==.*//')"
	for dist in "$user_site"/*.dist-info; do
		[ -d "$dist" ] || continue
		name="$(basename "$dist" .dist-info)"
		name="${name%-*}"
		if printf '%s\n' "$locked_names" | grep -qx "$(printf '%s' "$name" | tr '[:upper:]_.' '[:lower:]--')"; then
			leftovers+=("$name")
		fi
	done
fi
if [ "${#leftovers[@]}" -gt 0 ]; then
	info "removing ${#leftovers[@]} locked packages an earlier install left in the user site"
	python3 -m pip uninstall --break-system-packages --yes "${leftovers[@]}"
fi
info "installing ansible-core, pre-commit, pre-commit-hooks, checkov, zizmor, codespell and semgrep from the lock"
"$(dirname "$0")/take-delivery.sh" ansible-core pre-commit pre-commit-hooks checkov zizmor codespell semgrep
ok "python tools installed at the locked versions"

step "Ansible collections"
# ansible-core does not bundle community collections the way the full
# 'ansible' package does, so that package is taken as well: community.crypto
# and ansible.posix for hypervisor-prep.yml, kubernetes.core and the Python
# client it imports for the machine roll. From the lock, by hash, like every
# other delivery - they used to come from Galaxy on version ranges with
# nothing checking what arrived.
"$(dirname "$0")/take-delivery.sh" ansible kubernetes
ok "ansible collections installed at the locked versions"

step "pre-commit"
# Installing the tool is not enough on its own: without this, pre-commit only
# ever runs when invoked by hand (`task fix`), never automatically on `git
# commit` - which is exactly how an unformatted file landed in a real commit
# on this checkout. This writes .git/hooks/pre-commit so a commit cannot skip
# it by simply forgetting to run `task fix` first.
# Point git at the versioned shims rather than at pre-commit's own generated
# hook, and the reason is the ordering of one thing.
#
# pre-commit clones a hook repository and installs its environment BEFORE it
# runs any hook, and installing runs setup code - npm install, pip install, a
# Go build. So a supplier guard that is itself a pre-commit hook runs after the
# code it exists to refuse has already executed on this machine.
#
# githooks/pre-commit is what git invokes. Nothing third-party has run at that
# point. It runs the guard, and only reaches pre-commit if the guard passes.
#
# Versioned rather than written into .git/hooks: a hook that lives only there
# is a hook nobody can review, and `pre-commit install` would overwrite it.
info "wiring the git hooks"
(
	cd "$(dirname "$0")/.."
	git config core.hooksPath githooks
	# Delete remote-tracking refs whose branch is gone, on every fetch and pull.
	#
	# GitHub deletes the head branch when a pull request merges, and without this
	# the ref pointing at it stays in every checkout forever - so the branch
	# picker fills with branches that no longer exist anywhere. Repository-local
	# rather than --global: this repository's habits are not everyone's.
	#
	# It does nothing about LOCAL branches, which nothing deletes ever. That is
	# what `task clear-branches` is for.
	git config fetch.prune true

	# Still install pre-commit's own hook environments, so the first real
	# commit is not also the first download. `install-hooks` clones and builds
	# without running anything - and it happens here, once, where somebody is
	# watching, rather than inside a commit.
	pre-commit install-hooks

	# And drop the clones no hook uses any more. The supplier guard refuses a
	# cached repository the configuration does not name, so a hook repository
	# that moved elsewhere - pre-commit-hooks, into scripts/deliveries.lock
	# (#416) - would otherwise refuse every commit on a machine set up before
	# the move, with the fix only in the refusal's last paragraph.
	pre-commit gc
)
ok "git hooks wired to githooks/, with the supplier guard ahead of pre-commit"

# ---------------------------------------------------------------------------
# Commit signing
# ---------------------------------------------------------------------------
#
# The pre-push hook refuses to publish unsigned commits. That is deliberate,
# but it is only reasonable if signing actually works here, and it did not:
# the agent publishes through the GitHub App, which has no user account and so
# no signing key, while a human has an account and can hold one. The human was
# told the three commands in a chat message and blocked twice by the hook in
# the meantime, which is the wrong way round - a step a computer can do is not
# a step to ask somebody for.
#
# Configured for this repository only. Nothing here should quietly change how
# somebody's other checkouts behave.
#
# REGISTERING THE KEY WITH GITHUB IS REQUIRED, and this comment used to say the
# opposite - that it "only earns the Verified badge" and was safe to leave as an
# optional note. That is false, and it cost an evening.
#
# The local hook does ask only whether a signature exists, so it passes. GitHub
# asks something stricter: the "all branches" ruleset carries
# required_signatures, and a signature GitHub cannot verify is not one it
# accepts. It can only verify against a key registered to the signer's account.
# So an unregistered key produces a commit the hook waves through and the remote
# refuses - and the editor's sync button reports "failed to push some refs" with
# no reason, because it does not surface git's stderr.
#
# That is the worst arrangement available: every local check green, the push
# refused, and nothing anywhere saying why. So the registration happens here,
# and a failure to register is a warning with the exact command rather than a
# silent gap.

step "hadolint and shellcheck (pinned)"
# Single static binaries from their publishers' releases, installed only if
# their SHA256 matches scripts/deliveries.lock, and deliberately NOT skipped
# when already present: a binary on PATH says nothing about which file it was.
# A download is cheap next to a check that runs on a binary nobody verified.
#
# Why shellcheck is here at all:
#
# Not only for the lint / shell lane's local equivalent.
#
# actionlint finds shellcheck by NAME on PATH and, when it is not there, it
# disables the integration and exits 0. Its own help says so: with an empty
# value, "shellcheck integration will be disabled". So a machine without the
# binary runs `task validate:infrastructure` and the pre-commit actionlint hook unable to
# report any SC-class finding in a workflow run: block, and they report clean
# rather than reporting that they did not look (#398).
#
# (Written as one sentence rather than starting a line with the tool's name
# and a space, which ShellCheck reads as a directive and then refuses to
# parse - SC1072, caught by this very lane on the commit that added it.)
#
# ubuntu-latest ships shellcheck preinstalled, so CI's actionlint had it and
# the devbox's did not. That is not hypothetical: a Go formatting check was
# added to the Validate lane, `task fix`, `task validate:infrastructure` and `task test` all
# exited 0 locally, and CI then failed the Format lane with SC2046 - a real
# finding, since unquoted command substitution splits on whitespace and, with
# no files matched at all, gofmt reads stdin and blocks until the job times out.
info "taking delivery of hadolint ${HADOLINT_VERSION} and shellcheck ${SHELLCHECK_VERSION}"
"$(dirname "$0")/take-delivery.sh" hadolint shellcheck
ok "hadolint and shellcheck installed into ~/.local/bin"

# The binaries the format hooks run as system hooks: actionlint, shfmt and
# gitleaks, from the lock by hash rather than cloned and built by pre-commit
# (#877). A commit runs them, so a machine without them cannot commit.
info "taking delivery of actionlint ${ACTIONLINT_VERSION}, shfmt ${SHFMT_VERSION} and gitleaks ${GITLEAKS_VERSION}"
"$(dirname "$0")/take-delivery.sh" actionlint shfmt gitleaks
ok "actionlint, shfmt and gitleaks installed into ~/.local/bin"

# kustomize, the renderer the drafter builds an application's directory with
# (scripts/drafter), so that the plan's capacity check renders here what it
# renders on a pull request's runner.
info "taking delivery of kustomize ${KUSTOMIZE_VERSION}"
"$(dirname "$0")/take-delivery.sh" kustomize
ok "kustomize installed into ~/.local/bin"

# kubeconform and the Kubernetes schemas it checks against, so that task
# validate:infrastructure checks here what it checks on a pull request,
# with nothing fetched while it runs.
info "taking delivery of kubeconform ${KUBECONFORM_VERSION} and the schemas of Kubernetes ${KUBERNETES_VERSION}"
"$(dirname "$0")/take-delivery.sh" kubeconform kubernetes-json-schema
ok "kubeconform and its schemas installed under ~/.local"

# Conftest, which runs the configuration rules in policy/conftest. The guards
# that run at push are among them (TestTheConfigurationRulesHold), so a
# workstation without it cannot push.
info "taking delivery of conftest ${CONFTEST_VERSION}"
"$(dirname "$0")/take-delivery.sh" conftest
ok "conftest installed into ~/.local/bin"

# OPA, which reads the configuration rules themselves: a guard that runs at
# push (TestOnlyTheSelectorsReadTheInput) asks it for each rule's syntax tree.
info "taking delivery of opa ${OPA_VERSION}"
"$(dirname "$0")/take-delivery.sh" opa
ok "opa installed into ~/.local/bin"

# Regal, which lints the configuration rules: the push hook runs it over every
# change to one (rego-lint, TestTheConfigurationRulesAreWrittenAsTheirLinterWouldHaveThem),
# so a workstation without it cannot push a policy change.
info "taking delivery of regal ${REGAL_VERSION}"
"$(dirname "$0")/take-delivery.sh" regal
ok "regal installed into ~/.local/bin"

# TruffleHog, which the push hook runs over the commits a push would publish
# (security guard-secrets), so a workstation without it cannot push.
info "taking delivery of trufflehog ${TRUFFLEHOG_VERSION}"
"$(dirname "$0")/take-delivery.sh" trufflehog
ok "trufflehog installed into ~/.local/bin"

# Trivy, which the scan / vulnerabilities lane runs: the same binary here, so
# the lane's one command runs on this machine too.
info "taking delivery of trivy ${TRIVY_VERSION}"
"$(dirname "$0")/take-delivery.sh" trivy
ok "trivy installed into ~/.local/bin"

step "commit signing"
repo_root="$(cd "$(dirname "$0")/.." && pwd)"

if git -C "$repo_root" config --get commit.gpgsign | grep -qx true; then
	skip "commit signing already configured"
else
	signing_key=""
	for candidate in ~/.ssh/id_ed25519.pub ~/.ssh/id_rsa.pub; do
		if [ -f "$candidate" ]; then
			signing_key="$candidate"
			break
		fi
	done

	if [ -z "$signing_key" ]; then
		info "no ssh key found; generating one for signing"
		ssh-keygen -q -t ed25519 -N "" -f ~/.ssh/id_ed25519
		signing_key=~/.ssh/id_ed25519.pub
	fi

	git -C "$repo_root" config gpg.format ssh
	git -C "$repo_root" config user.signingkey "$signing_key"
	git -C "$repo_root" config commit.gpgsign true
	ok "commits from this checkout are now signed with $signing_key"

	# The agent has no user account by construction, so there is nothing to
	# register a key against and nothing to warn about - it publishes through
	# signedpush, which has GitHub sign on its behalf through the API.
	if ! has gh || ! gh api user --jq .login >/dev/null 2>&1; then
		info "no GitHub user account here, so nothing to register"
		info "  (the agent signs through signedpush, not with a key)"
	elif gh ssh-key list 2>/dev/null | grep -qF "$(awk '{print $2}' "$signing_key")"; then
		skip "that key is already registered with GitHub"
	elif gh ssh-key add "$signing_key" --type signing --title "$(hostname -s) git signing" >/dev/null 2>&1; then
		ok "registered it with GitHub as a signing key"
	else
		warn "could not register the signing key, and pushes WILL be refused without it"
		warn "run these two, then push again:"
		warn "  gh auth refresh -h github.com -s write:ssh_signing_key"
		warn "  gh ssh-key add $signing_key --type signing --title \"$(hostname -s) git signing\""
	fi
fi

echo
ok "all dependencies present."
info "Run 'task test' to check everything still behaves, then 'task start' to ignite."
