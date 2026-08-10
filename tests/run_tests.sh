#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export GOTOOLCHAIN=local

run_unit() {
  go test ./shared/... ./plc-simulator/internal/... ./ipc-server/internal/... ./ipc-server/cmd/...
}

run_integration() {
  go test ./plc-simulator/e2e_test/... ./ipc-server/e2e_test/...
}

run_e2e() {
  (cd "$ROOT/tests" && go test -timeout 120s ./e2e/...)
}

case "${1:-all}" in
  unit) run_unit ;;
  integration) run_integration ;;
  e2e) run_e2e ;;
  all)
    run_unit
    run_integration
    run_e2e
    ;;
  *)
    printf 'usage: %s [unit|integration|e2e|all]\n' "$0" >&2
    exit 2
    ;;
esac
