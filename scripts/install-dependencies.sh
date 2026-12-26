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
# With --tools it does one part of that and nothing else: it brings the tools
# here to the versions this checkout pins, and is silent when they are there.
# githooks/pre-commit runs it on every commit, so that a machine follows the
# pins without anybody remembering to. It never needs root.
#
# What that part does not cover is checked by presence: op and gh come from
# their publishers' apt repositories, and talosctl and rclone have no hash in
# scripts/deliveries.lock yet, so nothing may install them unasked.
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

# Every tool this machine takes from scripts/deliveries.lock: what the hooks,
# the guards that run at push and the tasks a person runs find on PATH.
belt=(
	# The hooks and the checks. actionlint finds shellcheck by name, and where
	# it is not there it reports no finding in a workflow's shell and exits 0
	# (#398).
	actionlint checkov codespell gitleaks hadolint pre-commit pre-commit-hooks
	semgrep shellcheck shfmt task trivy trufflehog zizmor
	# The configuration rules: what runs them, reads them and lints them.
	conftest opa regal
	# What a site is given, rendered and validated as a pull request's runner
	# does it.
	flux helm kubeconform kubectl kubernetes-json-schema kustomize
	# The plan, the plays and the backups. ansible is the collections, and
	# kubernetes the client they import.
	age age-keygen ansible ansible-core kubernetes opentofu
	# The Node packages' manager.
	pnpm
)

# toolbelt brings Go, Node, every tool in the belt and the Node packages to
# what this checkout pins. Presence is not the question: "already present"
# left kubectl, flux, Go and Node at whatever a machine once had. It says what
# it changes, changes nothing that is right already, and needs no root:
# everything lands under ~/.local, ahead of an older copy elsewhere on PATH.
toolbelt() {
	local scripts root whole
	scripts="$(cd "$(dirname "$0")" && pwd)"
	root="$(dirname "$scripts")"
	whole="$HOME/.local/share/deliveries/whole"
	mkdir -p "$whole"

	# One at a time: two checkouts may commit at once, and both would write
	# the same files.
	exec 9>"$HOME/.local/share/deliveries/updating"
	flock 9

	# Go takes the version it is told to, and checks it against Go's own
	# checksum database. Taken first and told after, because a Go told of a
	# version it could not download runs nothing at all. +auto, so a project
	# elsewhere that asks for a newer one still gets it.
	if [ "$(cd "$root" && go env GOVERSION)" != "go${GO_VERSION}" ]; then
		info "updating go to ${GO_VERSION}"
		(cd "$root" && GOTOOLCHAIN="go${GO_VERSION}" go version >/dev/null)
		go env -w "GOTOOLCHAIN=go${GO_VERSION}+auto"
	fi

	# From the official archive, by the checksum recorded here: one read from
	# beside the download would prove only that it arrived whole. `task
	# order-deliveries` writes them when the version moves.
	local NODE_ARCH NODE_SHA256
	case "$GOARCH" in
	amd64) NODE_ARCH=x64 NODE_SHA256=14b342e71204f811bde6153be8e04b62aef63c236fef92b55f9c83154b409647 ;;
	arm64) NODE_ARCH=arm64 NODE_SHA256=01443c1e1a29e531ccad5a46fefa6df490d2189c49f7955904aecdbb0fe86fdc ;;
	esac
	if [ "$(node --version 2>/dev/null)" != "v${NODE_VERSION}" ]; then
		info "updating node to ${NODE_VERSION}"
		curl -fsSL -o "$TMP/node.tar.xz" \
			"https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-${NODE_ARCH}.tar.xz"
		echo "${NODE_SHA256}  $TMP/node.tar.xz" | sha256sum -c --quiet -
		mkdir "$TMP/node"
		tar -C "$TMP/node" --strip-components=1 -xJf "$TMP/node.tar.xz"
		rm -rf "$whole/node"
		mv "$TMP/node" "$whole/node"
		mkdir -p "$HOME/.local/bin"
		for bin in node npm npx corepack; do
			ln -sf "$whole/node/bin/${bin}" "$HOME/.local/bin/${bin}"
		done
	fi

	# Each by hash, and one the lock orders as it is here is not fetched.
	"$scripts/take-delivery.sh" "${belt[@]}" | sed '/ is already here, as the lock orders it$/d'

	# prettier, markdownlint-cli2, commitlint and the test tier's packages, by
	# the hashes in pnpm-lock.yaml. pnpm keeps a copy of the lock it installed.
	if ! cmp -s "$root/pnpm-lock.yaml" "$root/node_modules/.pnpm/lock.yaml"; then
		info "updating the Node packages to pnpm-lock.yaml"
		(cd "$root" && pnpm install --frozen-lockfile)
	fi
}

if [ "${1:-}" = --tools ]; then
	toolbelt
	exit 0
fi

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

step "Go"
# The first Go on a machine. toolbelt, below, moves it to the pinned version.
if has go; then
	skip "go already present"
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

step "The toolbelt, from the lock"
# The first version of the Python tools' install put them in the user site
# with pip --user, where a package the OS already ships satisfied the lock
# with no hash compared, and the locked packages replaced Debian's own for
# every Python program this account runs (#423). Whatever that left behind is
# removed first - only packages the lock names, and only from the user site -
# so nothing still shadows the OS.
user_site="$(python3 -m site --user-site 2>/dev/null || true)"
leftovers=()
if [ -n "$user_site" ] && [ -d "$user_site" ]; then
	locked_names="$("$(dirname "$0")/take-delivery.sh" --print ansible-core pre-commit pre-commit-hooks checkov zizmor codespell semgrep | sed 's/==.*//')"
	for dist in "$user_site"/*.dist-info; do
		[ -d "$dist" ] || continue
		name="$(basename "$dist" .dist-info)"
		name="${name%-*}"
		if grep -qx "$(printf '%s' "$name" | tr '[:upper:]_.' '[:lower:]--')" <<<"$locked_names"; then
			leftovers+=("$name")
		fi
	done
fi
if [ "${#leftovers[@]}" -gt 0 ]; then
	info "removing ${#leftovers[@]} locked packages an earlier install left in the user site"
	python3 -m pip uninstall --break-system-packages --yes "${leftovers[@]}"
fi
toolbelt
ok "every tool is at its pin"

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

step "commit signing"
repo_root="$(cd "$(dirname "$0")/.." && pwd)"

if grep -qx true < <(git -C "$repo_root" config --get commit.gpgsign); then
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
	elif grep -qF "$(awk '{print $2}' "$signing_key")" < <(gh ssh-key list 2>/dev/null); then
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
