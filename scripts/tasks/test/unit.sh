#!/usr/bin/env bash
#
# task test:unit: does it behave? Every Go module's unit and contract tests,
# with coverage held to its floor; the guards' helpers, held to theirs; every
# function those tests did not run declared; and every OpenTofu root's
# invariant tests. Hermetic - no 1Password, no hypervisor, no cluster - so a
# fork's pull request runs it in full and still cannot reach a credential.
#
# The contractor asks the address plan module through `tofu console`, so the
# Go tests need tofu; the engineer's own tests run a real scheduler over a
# small site (kwokctl, etcd, kube-apiserver, kube-scheduler, kubectl), and
# skip where its programs are absent unless ENGINEER_NEEDS_SCHEDULER says
# they were delivered.
set -euo pipefail
profiles="${GO_COVERAGE_PROFILES:-$(mktemp -d)}"
export GO_COVERAGE_PROFILES="$profiles"
mkdir -p "$profiles"
group() { if [ -n "${GITHUB_ACTIONS:-}" ]; then echo "::group::$1"; else echo "== $1"; fi; }
endgroup() { if [ -n "${GITHUB_ACTIONS:-}" ]; then echo "::endgroup::"; fi; }

# Every Go module under scripts/, discovered rather than listed: a list of
# what to test is an allow list, and everything missing from it is invisible
# rather than red. Each module's tests run once and write their coverage to
# one directory, which the gates and the guard below read (#815).
for dir in scripts/*/ .github/workflows/*/*/; do
	[ -f "$dir/go.mod" ] || continue
	group "$dir"
	go test -C "$dir" -covermode=atomic -coverprofile="$profiles/$(basename "$dir").out" ./...
	endgroup
done

# A ratchet, one floor per module: a change may not push coverage below the
# committed floor (tests/coverage-baseline.json), and is free to leave it
# exactly where it found it. The gate refuses a module it has no floor for.
for dir in scripts/*/ .github/workflows/*/*/; do
	[ -f "$dir/go.mod" ] || continue
	module="$(basename "$dir")"
	pct="$(go -C "$dir" tool cover -func="$profiles/$module.out" |
		awk '/^total:/ {print substr($3, 1, length($3)-1)}')"
	bash scripts/coverage-gate.sh "go/$module" "$pct"
done

# The guards' helpers, held to their floor as the modules are: a bug in one
# makes a guard wrong rather than absent, which looks green (#792). Each
# package that holds code, by its own tests; Go instruments no _test.go file,
# so the guards themselves are not in the figure.
mapfile -t packages < <(go -C tests/go list -f '{{if .GoFiles}}{{.ImportPath}}{{end}}' ./...)
go -C tests/go test -covermode=atomic -coverprofile="$profiles/tests-helpers.out" "${packages[@]}"
pct="$(go -C tests/go tool cover -func="$profiles/tests-helpers.out" |
	awk '/^total:/ {print substr($3, 1, length($3)-1)}')"
bash scripts/coverage-gate.sh "go/tests-helpers" "$pct"

# Every function the tests above did not run is declared, judged on the
# profiles they wrote. task test:policy skips it by OWN_LANE_TESTS.
GOFLAGS=-v go test -C tests/go ./repo/ -run "$OWN_LANE_TESTS"

# Every OpenTofu root with a tests/ directory, discovered rather than listed:
# fixtures and mocks only, so nothing here needs a credential.
for root in $(git ls-files '*.tftest.hcl' | xargs -n1 dirname | xargs -n1 dirname | sort -u); do
	group "$root"
	tofu -chdir="${root}" init -backend=false -input=false
	tofu -chdir="${root}" test
	endgroup
done
