# goPLC — Project Context for AI Assistants

## Project Overview

A PLC/HMI simulator for a label print-and-apply line. Two machines run in
tandem:

- **M1 (PLC1)** — Label Print & Apply (Loftware SLH): login → select OBD →
  print/confirm sample → line clear → prepare print → run cycle.
- **M2 (PLC2)** — Label Verification: login → prepare verify → run cycle →
  acknowledge completion.

The PLC simulator now uses a real HTTP IPC client. The IPC server forwards
requests to Loftware over REST and exposes an embedded operational dashboard.
Label downloading and verification are now implemented. The next major stage is
porting deferred print tracking and batch lifecycle/dashboard behavior.

## Go Workspace (go.work, go 1.22)

| Module | Purpose |
|--------|---------|
| `shared/` | `types` (State/Event/Batch/PLCState) + `workflow` (M1/M2 state machines) |
| `plc-simulator/` | Engine, manager, HMI server, OPC-UA TCP server, web frontend |
| `ipc-server/` | IPC REST bridge, sessions, dashboard, and contract tests |

## Commands

```bash
# Must use GOTOOLCHAIN=local in this environment
GOTOOLCHAIN=local go build ./...
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test ./...
node --check plc-simulator/web/static/js/app.js
```

## Run

```bash
cd /home/abheek/projects/goPLC
GOTOOLCHAIN=local go build -o bin/plcserver ./plc-simulator/cmd/server
./bin/plcserver -web-root . -port 8081
# HMI: http://localhost:8081  (M1 tcp:4840, M2 tcp:4841)
```

Frontend cache-busting: every app.js change must bump
`/static/js/app.js?v=N` in `index.html`.

## State Machines

8 states: `IDLE, LOGGED_IN, OBD_SELECTED, SAMPLE_CONFIRMED, LINE_CLEARED,
PREPARED, RUNNING, CYCLE_COMPLETED`. 12 events.

### M1 flow
```
IDLE --login--> LOGGED_IN --selectOBD--> OBD_SELECTED --confirmSample-->
SAMPLE_CONFIRMED --clearLine--> LINE_CLEARED --preparePrint--> PREPARED
--startCycle--> RUNNING --cycleComplete--> CYCLE_COMPLETED
CYCLE_COMPLETED --runSameOBD--> SAMPLE_CONFIRMED
CYCLE_COMPLETED --runNewOBD--> LOGGED_IN
```

### M2 flow (independent of M1)
```
IDLE --login--> LOGGED_IN --prepareVerify--> PREPARED --startCycle-->
RUNNING --cycleComplete--> CYCLE_COMPLETED --acknowledgeCompletion--> LOGGED_IN
```

`printSample` is IPC-confirmed but does NOT transition (stays OBD_SELECTED until
Confirm Sample). M1 `PreparePrint` checks M2 readiness, then one successful
IPC call prepares the downloaded batch and transitions both M1 and M2 to
`PREPARED`. M2 `AcknowledgeCompletion` clears M2's batch.

## IPC Conventions

`plc-simulator/internal/engine/ipc_client.go` contains the HTTP client for
`IPCLogin, IPCSelectOBD, IPCPrintSample, IPCConfirmSample, IPCLineClear,
IPCPreparePrint, IPCPrepareVerify, IPCVerifyLabel`, and `IPCLogout`.
Client, handler, bridge, and cross-process integration contracts are tested.

Most engine IPC calls return success/failure to the state machine. Data-carrying
calls return `IPCResult` so `clear_id` and `bcid` can be stored in the batch.
The M2 login interlock is enforced before M1 prepares print.

`BCID` and `ClearID` are IPC-provided values stored in `types.Batch` and shown
on both PLC screens. The IPC dashboard has Logs, Sessions, and a read-only
Batches tab. Print tracking and Confirm & Close remain deferred.

## Frontend Conventions

- Theme: see `DESIGN.md` — monospace (Berkeley Mono stack), cream canvas
  `#fdfcfc`, ink `#201d1d`, hairline borders, no shadows/gradients.
- Each machine panel = 5 zones: `panel-user` (operator + logout, logout disabled
  during RUNNING/CYCLE_COMPLETED), `panel-main` (interactions), `panel-message`
  (feedback), `panel-vars` (OBD, Workstation, MAT, LOT, QTY, BatchCard, ClearID;
  unknown = `[TBC]`), `panel-state` (`[M1] STATE` in state color).
- Buttons: full-width block, `white-space: nowrap`; `.btn-row` = side-by-side
  with 8px gap. Forms: label 30% / input 70% side by side.
- `preset.ini` pre-populates input fields on load (`[M1]`/`[M2]` sections).
- M2's batch data syncs from M1 via `Engine.SyncBatch` on PreparePrint.
- Label files are stored under the configured `LabelDL` root during PreparePrint.

## Key Decisions (this phase)

- Confirm Sample is the operator confirmation after sample printing; no SAMPLE_PRINTED state.
- runSameOBD/runNewOBD/logout/acknowledgeCompletion perform NO IPC.
- Logout blocked during RUNNING (engine) and disabled in UI during
  RUNNING/CYCLE_COMPLETED.
- Prepare Print always shows Submit; IPC determines success (no M2-login gate).
