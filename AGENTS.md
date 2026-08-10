# Agent Test Policy

## Required Workflow

1. Read the existing tests and `tests/README.md` before writing test code.
2. Run `./tests/run_tests.sh unit` before application changes when practical.
3. Add coverage to the existing test file or the nearest established test tier before creating a new test package.
4. Run `./tests/run_tests.sh all` after changes, followed by `GOTOOLCHAIN=local go vet ./shared/... ./plc-simulator/... ./ipc-server/... ./tests/...` and `GOTOOLCHAIN=local go build ./shared/... ./plc-simulator/... ./ipc-server/... ./tests/...`.

## Test Placement

- Unit tests stay next to the package under test as `_test.go` files.
- Cross-package tests live in the module-level `e2e_test/` directories.
- Public frontend and full-process checks live under `tests/e2e/`.
- Shared test infrastructure lives under `tests/mock/`.

## Loftware Mock

`tests/mock/` is the permanent Loftware test helper. Extend `FakeLoftware` when
the API contract changes; do not create one-off `httptest.Server` implementations
for Loftware in individual tests.

## Test Isolation

- Use `t.TempDir()` for files and label batches.
- Reset global IPC, bridge, core, and session state in test cleanup.
- Avoid fixed production ports in tests unless the test explicitly validates a
  running service or OPC-UA endpoint.
- Do not skip a test without documenting the environmental reason.
