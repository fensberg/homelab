#!/usr/bin/env bash
#
# Every manifest as Flux applies it, one file per thing Flux reads, written
# into DIR: every layer of the core, every site's entry and every
# environment of every application, built and with the placeholders Flux
# fills filled. task validate:infrastructure checks each against its
# schema; task render-crds reads them for the charts they install and the
# kinds they use. One way to say "what Flux applies", so the two cannot
# disagree about it.
#
#   scripts/tasks/validate/manifests.sh DIR
#
# Each file opens with a comment naming what it was made from.
set -euo pipefail

[ "$#" -eq 1 ] || {
	echo "usage: $0 DIR" >&2
	exit 2
}
into="$1"
mkdir -p "$into"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

# Substituted, so what is read is what Flux will apply. Shape is exactly
# what went unchecked before - a nodePort has to be an integer, and on disk
# it is the string "${STATE_DB_NODEPORT}". The stand-in values are in
# tests/flux-substitutions.env, which a guard holds to the manifests in
# both directions.
set -a
# shellcheck source=tests/flux-substitutions.env
. tests/flux-substitutions.env
set +a

# And the ones the file does not list: what the platform hands a site's
# applications - where releases are published, and the address of each
# route an application declares - derived so that the list of stand-ins
# names no application and holds nothing only an application uses.
.github/scripts/application-standins.sh >"$scratch/application-standins.env"
set -a
# shellcheck source=/dev/null
. "$scratch/application-standins.env"
set +a

n=0
# unit LABEL: standard input, substituted, as the next file. Counted here
# rather than in unit, which runs at the end of a pipeline, in a subshell
# whose count is lost.
next() { n=$((n + 1)); }
unit() {
	{
		echo "# ${1}"
		envsubst
	} >"$(printf '%s/%03d.yaml' "$into" "$n")"
}

for dir in infrastructure/*/; do
	next
	kustomize build "${dir}" | unit "${dir}"
done

# Every site's entry - the directory its Flux is pointed at - found by the
# kustomization.yaml that makes it one rather than listed: a list only
# covers what somebody remembered to add to it, and the next site's
# directory is not one anybody will remember. Each file as Flux reads it,
# since the kustomization.yaml itself is kustomize's own and has no schema
# to hold it to; and the directory built, because a site reaches its Flux
# install through it.
for dir in clusters/*/; do
	[ -f "${dir}kustomization.yaml" ] || continue
	for file in "${dir}"*.yaml; do
		[ "$(basename "$file")" = kustomization.yaml ] && continue
		next
		unit "${file} (Flux entrypoint)" <"$file"
	done
	kustomize build "${dir}" >/dev/null
done

# Every application's settings for every environment it has them for: each
# directory of an application's own, but its base, that holds a
# kustomization. Globbed rather than listed, so the next application and
# the next environment are covered by existing rather than by somebody
# remembering this line.
for dir in modules/applications/*/*/; do
	[ -f "${dir}kustomization.yaml" ] || continue
	[ "$(basename "$dir")" = base ] && continue
	next
	kustomize build "${dir}" | unit "${dir}"
done
