# goPLC Test Suite

The repository uses three test tiers:

- `unit`: colocated package tests for workflow, cell, engine, IPC core,
  persistence, handlers, HMI actions, and mailbox contracts.
- `integration`: module-level tests under `plc-simulator/e2e_test/` and
  `ipc-server/e2e_test/`.
- `e2e`: public frontend asset contracts and reusable mock-server tests under
  `tests/`.

Run all validation with:

```bash
./tests/run_tests.sh all
```

`tests/mock/FakeLoftware` is the permanent Loftware helper. Configure endpoint
responses with `SetResponse`, label listings with `SetLabels`, and inspect
payloads with `FindRequest` or `Requests`.

The live process test builds and starts both applications with dynamically
allocated ports. Run it explicitly with:

```bash
GOPLC_PROCESS_E2E=1 GOTOOLCHAIN=local go test -timeout 120s ./tests/e2e -run TestProcessWorkflowAgainstMockLoftware
```

It validates HMI actions, PLC engines, OPC-UA mailbox transport, IPC dispatch,
Loftware requests, and downloaded label artifacts in one workflow.
