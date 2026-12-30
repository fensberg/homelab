#!/usr/bin/env bash
# Installs tools from scripts/deliveries.lock, refusing any file whose SHA256
# the lock does not list.
#
#     scripts/take-delivery.sh semgrep                      # installs semgrep
#     scripts/take-delivery.sh pre-commit pre-commit-hooks  # installs both
#     scripts/take-delivery.sh hadolint                     # installs hadolint
#     scripts/take-delivery.sh --print semgrep              # prints its lock lines, installs nothing
#
# This is the only place in the repository that runs `pip install` or installs
# a tool the lock covers, and policy/semgrep/deliveries.yml refuses any
# other. That is the point: a version pin written anywhere else fixes the tool
# and lets everything it depends on float, and a binary downloaded anywhere
# else is checked against whatever that one place remembered to check (#416).
#
# Where things land, for every caller alike, and never anywhere needing root -
# the CI lanes run with sudo removed (#410):
#
#   pypi   one isolated virtual environment, ~/.local/share/deliveries/pypi,
#          with each named tool's own commands linked into ~/.local/bin and
#          the environment's Python there as `delivered-python`
#   fetch  ~/.local/bin/<name>; an archive gives up the one file named <name>
#          (opentofu's is tofu, and so is the command); go, node and pnpm
#          are kept whole in ~/.local/share/deliveries/whole/<name>, with
#          their commands in ~/.local/bin
#   library the same environment as pypi, for the tools in it to import; it
#          puts no command on PATH, because it has none
#   schema ~/.local/share/deliveries/schemas/<name>/, each file under the last
#          directory of its address - v1.36.3-standalone-strict/ or
#          cert-manager.io/ - which is the layout a validator's schema
#          template names; read, never run, so nothing is put on PATH
#
# WHY AN ISOLATED ENVIRONMENT (#423). The first version installed into the
# user site with --break-system-packages, and the first real workstation run
# showed what that costs. pip's --require-hashes checks what it downloads, not
# what it finds installed, so a package the OS already ships - jinja2, from
# Debian - was accepted with no hash compared at all. And the user site comes
# before the OS's own packages on sys.path, so the locked packaging 23.2
# replaced Debian's 25.0 for every Python program that account ran, the OS's
# own included. An environment created without system site packages sees
# neither: every package in it arrived by hash, and nothing in it is visible to
# anything else.
#
# `delivered-python` is a wrapper rather than a link: a symlink to a virtual
# environment's Python starts the system interpreter without the environment.
#
# Under GitHub Actions, ~/.local/bin is added to GITHUB_PATH, so later steps
# find what was delivered by name.
#
# WITH NO NETWORK (#1159). DELIVERED_TOOLS names a directory of what was
# downloaded already: each file under its SHA256, and each Python package as
# its publisher named it. A pull request's checks install from one, because
# they run with no network (.github/workflows/offline). It changes where the
# bytes come from and nothing else: each is still held to the lock's hash.
#
# Several Python tools at once are one pip run: each tool's section is its
# closure within ONE resolution of every tool together, so lines shared between
# sections are identical and are de-duplicated before pip sees them.
set -euo pipefail

lock="$(cd "$(dirname "$0")" && pwd)/deliveries.lock"
bin="${HOME}/.local/bin"

usage() {
	echo "usage: $0 [--print] <name>..." >&2
	echo "installs each named delivery from scripts/deliveries.lock, by hash" >&2
	exit 2
}

print=false
if [ "${1:-}" = "--print" ]; then
	print=true
	shift
fi
[ "$#" -gt 0 ] || usage

# header <name> prints the one lock header naming it: "# [kind: name KEY=version]".
header() {
	awk -v name="$1" '
		/^# \[[a-z]+: / {
			split($0, f, " ")
			if (f[3] == name) print
		}' "$lock"
}

# section <header> prints the lines between that header and its # [end].
section() {
	awk -v h="$1" '$0 == h { on = 1; next } $0 == "# [end]" { on = 0 } on' "$lock"
}

# What has been taken, and as what: one file per delivery, holding the hash of
# the lock lines it was installed from. A delivery whose lines are the ones on
# record is already here and is not fetched again - which is what lets an
# image be built with its tools in it and a job in that image start at once,
# by the same step that installs them anywhere else. A lock that has moved
# since has different lines, and that delivery is taken afresh.
taken="${HOME}/.local/share/deliveries/taken"

pypi=""
fetches=()
schemas=()
took=()
for name in "$@"; do
	# The name is matched literally against a header, but checking its shape
	# first means a typo reads as a typo rather than as a missing delivery.
	if ! [[ $name =~ ^[a-z0-9][a-z0-9-]*$ ]]; then
		echo "'$name' is not a delivery name as the lock writes them." >&2
		exit 2
	fi
	h="$(header "$name")"
	if [ -z "$h" ]; then
		echo "$name is not in scripts/deliveries.lock. Declare how it is delivered (pypi:, library:, fetch: or schema:) on its tools: entry in scripts/approved-suppliers.yml, pin its version in scripts/versions.env, and run: task order-deliveries" >&2
		exit 1
	fi
	if [ "$(printf '%s\n' "$h" | wc -l)" -ne 1 ]; then
		echo "$name has more than one section in scripts/deliveries.lock, so which to install is not decided. security guard-deliveries refuses this lock." >&2
		exit 1
	fi
	lines="$(section "$h")"
	if [ -z "$lines" ]; then
		echo "$name's section in scripts/deliveries.lock is empty." >&2
		exit 1
	fi
	if [ "$print" = true ]; then
		printf '%s\n' "$lines"
		continue
	fi
	if [ -f "$taken/$name" ] && [ "$(cat "$taken/$name")" = "$(printf '%s\n' "$lines" | sha256sum)" ]; then
		echo "$name is already here, as the lock orders it"
		continue
	fi
	took+=("$name")
	case "$h" in
	"# [pypi: "* | "# [library: "*) pypi="${pypi}${lines}"$'\n' ;;
	"# [fetch: "*) fetches+=("$name") ;;
	"# [schema: "*) schemas+=("$name") ;;
	*)
		echo "$name is a kind of delivery this script does not know how to take: $h" >&2
		exit 1
		;;
	esac
done
[ "$print" = false ] || exit 0

# download <name> <url> <sha256> <file> puts the file the lock orders at
# <file>, and refuses any other before anything reads it, let alone runs it.
handed="${DELIVERED_TOOLS:-}"
download() {
	if [ -z "$handed" ]; then
		# Asked again, up to three times, by curl itself: a supplier that drops
		# one connection is not a broken change (#1155). Each attempt is said,
		# and what lands is still held to the hash below.
		curl --proto '=https' --tlsv1.2 -fsSL --retry 3 --retry-delay 15 --retry-all-errors -o "$4" "$2"
	elif ! cp "$handed/$3" "$4"; then
		echo "refusing $1: $2 is not in $handed, where DELIVERED_TOOLS says what was downloaded is" >&2
		exit 1
	fi
	if ! echo "$3  $4" | sha256sum -c --quiet -; then
		echo "refusing $1: $2 is not the file scripts/deliveries.lock was ordered with. If the publisher changed it on purpose, order again: task order-deliveries" >&2
		exit 1
	fi
}

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$bin"

if [ -n "$pypi" ]; then
	venv="${HOME}/.local/share/deliveries/pypi"
	# Rebuilt when its interpreter no longer runs - an OS upgrade that moves
	# python3 leaves an environment pointing at a Python that has gone.
	if ! "$venv/bin/python" -c '' 2>/dev/null; then
		rm -rf "$venv"
		python3 -m venv "$venv"
	fi
	printf '%s' "$pypi" | sort -u >"$work/requirements.txt"
	from=()
	if [ -n "$handed" ]; then from=(--no-index --find-links "$handed"); fi
	"$venv/bin/python" -m pip install "${from[@]}" --require-hashes -r "$work/requirements.txt"

	printf '%s\n' \
		'#!/bin/sh' \
		'# Written by scripts/take-delivery.sh: the Python of the environment every' \
		'# locked Python tool is installed into. Hooks run their checks with it.' \
		"exec \"$venv/bin/python\" \"\$@\"" >"$bin/delivered-python"
	chmod 0755 "$bin/delivered-python"

	# Each named tool's own commands, and nothing its dependencies bring: those
	# are the tool's business, and linking them would put a hundred commands
	# on PATH that nobody asked for. Read from the files the package itself
	# installed into bin/, because a command is not always an entry point -
	# zizmor ships a compiled binary.
	# A library has none, and says so by its kind.
	for name in "${took[@]}"; do
		case "$(header "$name")" in "# [pypi: "*) ;; *) continue ;; esac
		commands="$("$venv/bin/python" -c 'import sys, os
from importlib.metadata import distribution
d = distribution(sys.argv[1])
bindir = os.path.realpath(os.path.join(sys.prefix, "bin"))
for f in d.files or []:
    p = os.path.realpath(d.locate_file(f))
    if os.path.dirname(p) == bindir and not p.endswith(".cmd"):
        print(os.path.basename(p))' "$name")"
		if [ -z "$commands" ]; then
			echo "refusing $name: it installed no command, so there is nothing to put on PATH - is it a library rather than a tool?" >&2
			exit 1
		fi
		for command in $commands; do
			ln -sf "$venv/bin/$command" "$bin/$command"
		done
	done
fi

for name in "${fetches[@]}"; do
	h="$(header "$name")"
	read -r url hash <<<"$(section "$h")"
	sha="${hash#--hash=sha256:}"
	version="${h##*=}"
	version="${version%]}"
	file="$work/${url##*/}"

	download "$name" "$url" "$sha" "$file"

	case "$file" in
	*.tar.gz | *.tgz | *.tar.xz | *.zip)
		mkdir "$work/$name.d"
		case "$file" in
		*.zip) unzip -q "$file" -d "$work/$name.d" ;;
		*) tar -xf "$file" -C "$work/$name.d" ;;
		esac
		# A program that needs its archive beside it is kept whole, in a fresh
		# directory of this account's, and linked into the bin directory. Each
		# is named here, as installers are below: pnpm's binary loads its own
		# dist/ at start and fails without it.
		case "$name" in
		pnpm)
			keep="${HOME}/.local/share/deliveries/whole/$name"
			# Run as its own script on the pinned Node, as pnpm's npm package
			# runs it: the archive's binary bundles a Node of its own that
			# needs libatomic, which a runner image need not hold (#877).
			if [ ! -f "$work/$name.d/dist/$name.mjs" ]; then
				echo "refusing $name: its archive does not hold dist/$name.mjs" >&2
				exit 1
			fi
			chmod -R a+rX,go-w "$work/$name.d"
			rm -rf "$keep"
			mkdir -p "$(dirname "$keep")"
			mv "$work/$name.d" "$keep"
			rm -f "$bin/$name"
			printf '#!/bin/sh\nexec node "%s" "$@"\n' "$keep/dist/$name.mjs" >"$bin/$name"
			chmod 0755 "$bin/$name"
			echo "took delivery of $name $version"
			continue
			;;
		go | node)
			# Its programs find the rest of it beside them, so all of what
			# holds bin/ is kept, whatever the archive calls it.
			found="$(find "$work/$name.d" -type f -path "*/bin/$name")"
			if [ -z "$found" ] || [ "$(printf '%s\n' "$found" | wc -l)" -ne 1 ]; then
				echo "refusing $name: its archive does not hold exactly one bin/$name" >&2
				exit 1
			fi
			whole="${found%"/bin/$name"}"
			if [ "$name" = go ]; then
				# A Go module holds no go.mod but its own and no file that can
				# be run, so the archive carries each as _go.mod and unmarked.
				# This is what the go command does with one it downloads.
				find "$whole/bin" "$whole/pkg/tool" -type f -exec chmod 0755 {} +
				find "$whole/lib" -type f -name 'go_?*_?*_exec' -exec chmod 0755 {} +
				find "$whole" -type f -name _go.mod -execdir cp _go.mod go.mod \;
			fi
			chmod -R a+rX,go-w "$whole"
			keep="${HOME}/.local/share/deliveries/whole/$name"
			rm -rf "$keep"
			mkdir -p "$(dirname "$keep")"
			mv "$whole" "$keep"
			for program in "$keep"/bin/*; do
				ln -sf "$program" "$bin/${program##*/}"
			done
			echo "took delivery of $name $version"
			continue
			;;
		esac
		# What its archive and everyone who runs it call it, where that is not
		# what the lock does.
		case "$name" in
		opentofu) program=tofu ;;
		cilium-cli) program=cilium ;;
		*) program="$name" ;;
		esac
		found="$(find "$work/$name.d" -type f -name "$program")"
		if [ -z "$found" ] || [ "$(printf '%s\n' "$found" | wc -l)" -ne 1 ]; then
			echo "refusing $name: its archive does not hold exactly one file called $program" >&2
			exit 1
		fi
		install -m 0755 "$found" "$bin/$program"
		;;
	*.sh)
		# A publisher's installer downloads the program itself, which no hash
		# in the lock covers. Order the program.
		echo "refusing $name: it is an installer script, and the lock's hash does not cover what it would install" >&2
		exit 1
		;;
	*)
		install -m 0755 "$file" "$bin/$name"
		;;
	esac
	echo "took delivery of $name $version"
done

for name in "${schemas[@]}"; do
	h="$(header "$name")"
	version="${h##*=}"
	version="${version%]}"
	into="${HOME}/.local/share/deliveries/schemas/$name"
	# Taken whole, into a fresh directory, so a schema a new order dropped
	# is gone rather than left for a validator to find.
	mkdir "$work/$name.d"
	while read -r url hash; do
		sha="${hash#--hash=sha256:}"
		file="${url##*/}"
		dir="${url%/*}"
		dir="${dir##*/}"
		# Both become a path on this machine, so each is one plain name.
		for part in "$dir" "$file"; do
			if ! [[ $part =~ ^[A-Za-z0-9_][A-Za-z0-9._-]*$ ]]; then
				echo "refusing $name: ${url} does not end in a directory and file this can file it under" >&2
				exit 1
			fi
		done
		mkdir -p "$work/$name.d/$dir"
		download "$name" "$url" "$sha" "$work/$name.d/$dir/$file"
	done <<<"$(section "$h")"
	chmod -R a+rX,go-w "$work/$name.d"
	rm -rf "$into"
	mkdir -p "${into%/*}"
	mv "$work/$name.d" "$into"
	echo "took delivery of $name $version"
done

# Recorded last, and only once everything asked for is in place: a run that
# failed part-way records nothing, and takes all of it again.
mkdir -p "$taken"
for name in "${took[@]}"; do
	section "$(header "$name")" | sha256sum >"$taken/$name"
done

if [ -n "${GITHUB_PATH:-}" ]; then
	echo "$bin" >>"$GITHUB_PATH"
fi
