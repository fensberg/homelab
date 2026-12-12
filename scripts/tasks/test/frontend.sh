#!/usr/bin/env bash
#
# task test:frontend: the JavaScript and TypeScript tier. The type checker
# reads the same tsconfig.json a developer's editor does and is the sole
# owner of TypeScript correctness; vitest runs the unit tests with coverage,
# held to the floor in tests/coverage-baseline.json.
set -euo pipefail
pnpm install --frozen-lockfile
pnpm typecheck
pnpm test:coverage
# v8 reports "Unknown" rather than a number when there is nothing to
# instrument; that is coerced to 0, so the gate compares a number.
pct="$(node -e 'const p=require("./coverage/js/coverage-summary.json").total.statements.pct;console.log(Number.isFinite(p)?p:0)' 2>/dev/null || echo 0)"
bash scripts/coverage-gate.sh js "$pct"
