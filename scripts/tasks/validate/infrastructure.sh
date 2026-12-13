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

# Checked against schemas, and nothing fetched: the lane runs with no
# network (epoch 16, decision 16). A Kubernetes kind against the schema
# delivered for the Kubernetes a site runs; a custom resource against the
# one task render-crds made from the definition the estate installs. A kind
# with no schema is refused rather than passed unread, which is what
# -ignore-missing-schemas did for every kind its address did not answer.
# The one kind named instead is a CustomResourceDefinition, which is the
# schema of the kinds it defines rather than one held to a schema.
schemas="${DELIVERED_SCHEMAS:-${HOME}/.local/share/deliveries/schemas}"
kubernetes="$(sed -n 's/^KUBERNETES_VERSION=//p' scripts/versions.env)"
# Delivered to a workstation by install-dependencies, and to the lane by the
# offline action. Without them every kind would be refused as having no
# schema, and the cause would be named nowhere.
[ -d "${schemas}/kubernetes-json-schema/v${kubernetes}-standalone-strict" ] || {
	echo "::error::No schemas for Kubernetes ${kubernetes} in ${schemas}: run bash scripts/take-delivery.sh kubernetes-json-schema."
	exit 1
}
bash scripts/tasks/validate/manifests.sh "$scratch/manifests"
for manifest in "$scratch"/manifests/*.yaml; do
	echo "==> $(head -1 "$manifest" | cut -c3-)"
	kubeconform -strict -summary -kubernetes-version "${kubernetes}" \
		-skip CustomResourceDefinition \
		-schema-location "${schemas}/kubernetes-json-schema/{{ .NormalizedKubernetesVersion }}-standalone{{ .StrictSuffix }}/{{ .ResourceKind }}{{ .KindSuffix }}.json" \
		-schema-location "scripts/tasks/validate/crds/{{ .Group }}-{{ .ResourceKind }}-{{ .ResourceAPIVersion }}.json" \
		"$manifest" || {
		echo "::error::$(head -1 "$manifest" | cut -c3-) does not hold to its schemas. A kind with no schema: run task render-crds."
		exit 1
	}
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
