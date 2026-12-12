#!/usr/bin/env bash
#
# task validate:infrastructure: prove the code resolves. Linting says the
# code is tidy; this says the OpenTofu resolves, that the config template
# still carries every key the OpenTofu reads, that the manifests Flux will
# apply are valid Kubernetes - which no linter could tell, because on disk
# they are templates full of ${...} placeholders - and that the Go is
# gofmt-clean with the pinned toolchain. Every module's go vet is task
# lint:vet's.
#
# `tofu test` and `go test` are task test:unit's: this answers "does it
# resolve", that answers "does it behave", one owner per check.
set -euo pipefail
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch" config/management.placeholder.json' EXIT

# No 1Password credentials, and none wanted. The rendered config is a
# stand-in with the same shape, which is enough for validate and is itself a
# check: it fails if the template stops being valid JSON once injected, or
# stops carrying a key the OpenTofu reads. It writes its own filename, never
# the Render phase's, so nothing here can collide with a real run.
bash .github/scripts/placeholder-config.sh

tofu fmt -check -recursive management/

# A site is two roots: the cluster, and what is put on it. `tofu validate`
# takes no -var flag, hence the environment. A root fetches its modules from
# a release of the platform; validating a change means validating the
# modules as they are in this checkout, which only a check names
# (TF_VAR_unreleased); a run against a site clears it. Each root written out
# rather than looped over: tests/go/repo/opentofu_roots_test.go reads which
# roots are validated from these lines.
TF_VAR_unreleased=../.. tofu -chdir=management/cluster init -backend=false -input=false
TF_VAR_unreleased=../.. TF_VAR_config_path=../../config/management.placeholder.json tofu -chdir=management/cluster validate
TF_VAR_unreleased=../.. tofu -chdir=management/platform init -backend=false -input=false
TF_VAR_unreleased=../.. TF_VAR_config_path=../../config/management.placeholder.json tofu -chdir=management/platform validate
# The estate's root reads none of a site's config, so it is validated against
# its own test fixture rather than the placeholder above.
tofu -chdir=management/estate init -backend=false -input=false
TF_VAR_config_path=./tests/fixtures/valid.json tofu -chdir=management/estate validate

# Build the kustomization and substitute the placeholders before validating,
# so what is checked is what Flux will apply. Shape is exactly what was going
# unchecked - a nodePort has to be an integer, and on disk it is the string
# "${STATE_DB_NODEPORT}". The stand-in values are in
# tests/flux-substitutions.env, which a guard holds to the manifests in both
# directions.
set -a
# shellcheck source=tests/flux-substitutions.env
. tests/flux-substitutions.env
set +a

# And the ones the file does not list: what the platform hands a
# site's applications - where releases are published, and the
# address of each route an application declares - derived so that
# the list of stand-ins names no application and holds nothing
# only an application uses.
.github/scripts/application-standins.sh >"$scratch/application-standins.env"
set -a
# shellcheck source=/dev/null
. "$scratch/application-standins.env"
set +a

schema='https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'
for dir in infrastructure/*/; do
	echo "==> ${dir}"
	kustomize build "${dir}" | envsubst | kubeconform \
		-strict -summary -ignore-missing-schemas \
		-schema-location default -schema-location "${schema}" -
done

# Every site's entry - the directory its Flux is pointed at - found
# by the kustomization.yaml that makes it one rather than listed: a list
# only validates what somebody remembered to add to it, and the next
# site's directory is not one anybody will remember. The
# kustomization.yaml itself is kustomize's own and has no schema to
# hold it to. Substituted like the directories above, because Flux
# substitutes these too.
for dir in clusters/*/; do
	[ -f "${dir}kustomization.yaml" ] || continue
	echo "==> ${dir} (Flux entrypoints)"
	for file in "${dir}"*.yaml; do
		[ "$(basename "$file")" = kustomization.yaml ] && continue
		envsubst <"$file" | kubeconform -strict -summary -ignore-missing-schemas \
			-schema-location default -schema-location "${schema}" -
	done
	# And the directory builds: a site reaches its Flux install through it.
	kustomize build "${dir}" >/dev/null
done

# Every application's settings for every environment it has them
# for: each directory of an application's own, but its base, that
# holds a kustomization. Globbed rather than listed, so the next
# application and the next environment are validated by existing
# rather than by somebody remembering this line.
for dir in modules/applications/*/*/; do
	[ -f "${dir}kustomization.yaml" ] || continue
	if [ "$(basename "$dir")" = base ]; then
		continue
	fi
	echo "==> ${dir}"
	kustomize build "${dir}" | envsubst | kubeconform \
		-strict -summary -ignore-missing-schemas \
		-schema-location default -schema-location "${schema}" -
done

# Formatting, with the pinned toolchain: task lint:format skips go-fmt and
# tofu-fmt because its runner's Go is not necessarily the one this
# repository pins. NUL-delimited and piped, so a path with a space reaches
# gofmt as one path, and xargs -r declines to run gofmt - which would read
# stdin and wait - on an empty list.
unformatted="$(git ls-files -z '*.go' | xargs -0r gofmt -l)"
if [ -n "$unformatted" ]; then
	echo "::error::these files are not gofmt-clean:"
	echo "$unformatted"
	exit 1
fi
