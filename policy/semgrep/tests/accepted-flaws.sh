# shellcheck shell=bash
set -euo pipefail

# ruleid: nothing-runs-semgreps-mcp-server
semgrep mcp --transport stdio
# ok: nothing-runs-semgreps-mcp-server
# semgrep mcp is the one part of it that uses the package
# ok: nothing-runs-semgreps-mcp-server
semgrep scan --config policy/semgrep
