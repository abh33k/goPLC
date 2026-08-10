# goPLC — Project Context for AI Assistants

## Project Overview

A PLC/HMI simulator for a label print-and-apply line. Two machines run in
tandem:

- **M1 (PLC1)** — Label Print & Apply (Loftware SLH): login → select OBD →
  print/confirm sample → line clear → prepare print → run cycle.
- **M2 (PLC2)** — Label Verification: login → prepare verify → run cycle →
  acknowledge completion.

The PLC simulator uses a real HTTP IPC client. The IPC server forwards requests
to Loftware over REST and exposes an embedded operational dashboard. Daily-
rotating log files (`applogs/YYYY-MM-DD.ipc.log`, `applogs/YYYY-MM-DD.plc.log`)
capture both standard and structured dashboard logs.

## Go Workspace (go.work, go 1.26)

| Module | Purpose |
|--------|---------|
| `shared/` | `types` (State/Event/Batch/PLCState) + `workflow` (M1/M2 state machines) + `logging` (buffer + daily file writer) |
| `plc-simulator/` | Engine, manager, HMI server, OPC-UA TCP server, web frontend |
| `ipc-server/` | IPC REST bridge, sessions, dashboard, and contract tests |
| `tests/` | Permanent mock Loftware, frontend contracts, and end-to-end test utilities |

## Commands

```bash
# Must use GOTOOLCHAIN=local in this environment
GOTOOLCHAIN=local go build ./shared/... ./plc-simulator/... ./ipc-server/... ./tests/...
GOTOOLCHAIN=local go vet ./shared/... ./plc-simulator/... ./ipc-server/... ./tests/...

# Full validation: unit, integration, mock-server, and frontend contract tests
./tests/run_tests.sh all
```

Run the existing test suite before changing application code or adding tests.
Read `AGENTS.md`, `rules.md`, and `tests/README.md` first. Reuse the permanent
Loftware helper in `tests/mock/`; do not create ad-hoc Loftware servers.

## Run

```bash
cd /home/abheek/projects/goPLC
GOTOOLCHAIN=local go build -o bin/plcserver ./plc-simulator/cmd/server
./bin/plcserver -web-root . -port 8081
# HMI: http://localhost:8081  (M1 tcp:4840, M2 tcp:4841)
```

Optional `-log-dir` flag (default `applogs`) controls the log file directory
for both the IPC and PLC servers.

Frontend cache-busting: every app.js change must bump
`/static/js/app.js?v=N` in `index.html`.

## State Machines

8 states: `IDLE, LOGGED_IN, OBD_SELECTED, SAMPLE_CONFIRMED, LINE_CLEARED,
PREPARED, RUNNING, CYCLE_COMPLETED`. 12 events.

### M1 flow
```
IDLE --login--> LOGGED_IN --selectOBD--> OBD_SELECTED --confirmSample-->
SAMPLE_CONFIRMED --clearLine--> LINE_CLEARED --preparePrint--> PREPARED
--startCycle--> RUNNING --(M2 completes first)--> CYCLE_COMPLETED
CYCLE_COMPLETED --runSameOBD--> SAMPLE_CONFIRMED
CYCLE_COMPLETED --runNewOBD--> LOGGED_IN
```

### M2 flow (mirrors M1 via StartMirrorCycle)
```
IDLE --login--> LOGGED_IN --prepareVerify--> PREPARED --startCycle-->
RUNNING --cycleComplete--> CYCLE_COMPLETED --acknowledgeCompletion--> LOGGED_IN
```

M2 uses `StartMirrorCycle` which has no independent countdown timer. M1
completes its cell cycle first, then M2 reaches CYCLE_COMPLETED. The operator
acknowledges M2, which triggers M1's final completion. M1 stays RUNNING until
M2 acknowledges.

## Continuous Conveyor Model

Boxes move through the belt without stopping:

```
spawning → conveying (robot apply zone) → to_scanner → to_sorter → sorting → done
```

- The robot tracks moving boxes and pastes while the belt runs.
- No `OutConveyorRelease` signal is needed; the conveyor is continuous.
- The sorter waits for M2 verification results before routing.
- Cycle complete = belt drained (BoxCount == 0) + printDone.

## Robot States

Simplified 5-state SCARA arm model:

```
idle → picking → waiting → tracking → pasting → idle
```

- `picking` = reach + grab label from printer (timing: ReachMs + PickMs).
- `waiting` = holding label, waiting for a box in the apply zone.
- `tracking` = following the moving box on the belt.
- `pasting` = applying the label to the box.
- After pasting, the arm returns directly to idle (no separate returning state).

## Verification Flow

1. **PreparePrint** downloads label files and creates the batch manifest.
2. M1 `PreparePrint` explicitly calls M2 `PrepareVerify()` → `IPCPrepareVerify`.
3. `IPCPrepareVerify` parses `<BCID>.lbl` and creates `<BCID>.verify.json`.
4. During a cycle, each box crossing the scanner emits a `ScanEvent`.
5. M1 forwards the event to M2, which calls `IPCVerifyLabel`.
6. The IPC server validates the BC2D against `.verify.json` internally.
7. The result is associated with the box by ID, and the sorter routes it.

### Label Code Propagation

- `IPCPrintRequest` returns `labelCode` in the response.
- The code is stored as `pendingLabelCode` when the print response arrives.
- When the robot picks the label, it transfers to `heldLabelCode`.
- Paste uses `heldLabelCode` (not the fabricated `BC2D-XXXX` fallback).
- This prevents print responses for later labels from overwriting the one
  currently being applied.

### IPCVerifyLabel Logging

Every incoming verification request is logged as:

```
IPCVerifyCalled {"BC2D":"CODE-1","OPERATOR":"admin"}
```

This includes blank/empty scan requests, so all PLC scanner events are observable.

## IPC Conventions

`plc-simulator/internal/engine/ipc_client.go` contains the IPC provider
abstraction. `IPCProvider` is implemented by:
- `httpIPC` (HTTP client for `IPCLogin, IPCSelectOBD, IPCPrintSample,
  IPCConfirmSample, IPCLineClear, IPCPreparePrint, IPCPrepareVerify,
  IPCVerifyLabel`, and `IPCLogout`; the global default, `engine.NewHTTPIPCProvider()`,
  used by tests and any engine without a mailbox provider).
- `MailboxIPC` (`internal/opcua/mailbox.go`) — routes every engine IPC operation
  (login through label applied) over the simulated PLC's OPC UA mailbox tags
  (`shared/mailbox`). Each op is a round-trip: write Req_* params + code, bump
  Req_Seq, raise Req_Strobe, poll Resp_Seq until the correlated response lands,
  then clear the strobe. Data-carrying ops read back `Resp_BCID/ClearID/
  LabelCode/SeqNo/LabelsPrinted/LabelsTotal/Complete` into `IPCResult.Data`.

`Manager.AddPLC` wires each engine to a `MailboxIPC` provider whose request tags
it writes directly on the PLC's own OPC UA server node (in-process, no network),
while the ipc-server reads/writes those same tags over UA-TCP. This is what makes
M1's login visible to the IPC client. Engine-local providers can be swapped via
`Engine.SetIPCProvider`; the global `ipc` var is for tests (`SetIPCForTesting`).

Most engine IPC calls return success/failure to the state machine. Data-carrying
calls return `IPCResult` so `clear_id` and `bcid` can be stored in the batch.
The M2 login interlock is enforced before M1 prepares print.

Mailbox strobe note: the IPC client executes on the **rising edge** of
`Req_Strobe`. If the engine clears and re-raises the strobe within one publish
interval (~200 ms), the edge can be coalesced away and the op times out. Pace
automated drivers like an operator (~700 ms between ops) so the falling edge is
observed before the next raise.

`BCID` and `ClearID` are IPC-provided values stored in `types.Batch` and shown
on both PLC screens. The IPC dashboard has Logs, Sessions, and a read-only
Batches tab. Print tracking and Confirm & Close remain deferred.

## Feed Control

- **AUTO FEED** toggle in the animation pane (default OFF).
- ON feeds one box every 3 seconds during the execute cycle.
- OFF stops future automatic feeds (existing boxes continue).
- The `autoFeed` field is exposed in the PLC snapshot for UI state tracking.

## Frontend Conventions

- Theme: see `DESIGN.md` — monospace (Berkeley Mono stack), cream canvas
  `#fdfcfc`, ink `#201d1d`, hairline borders, no shadows/gradients.
- Layout: 10px gap between scaled PLC panel column and animation panel column.
- Each machine panel = 5 zones: `panel-user` (operator + logout, logout disabled
  during RUNNING/CYCLE_COMPLETED), `panel-main` (interactions), `panel-message`
  (feedback), `panel-vars` (OBD, Workstation, MAT, LOT, QTY, BatchCard, ClearID;
  unknown = `[TBC]`), `panel-state` (`[M1] STATE` in state color).
- Buttons: full-width block, `white-space: nowrap`; `.btn-row` = side-by-side
  with 8px gap. Forms: label 30% / input 70% side by side.
- `preset.ini` pre-populates input fields on load (`[M1]`/`[M2]` sections).
- M2's batch data syncs from M1 via `Engine.SyncBatch` on PreparePrint.
- Label files are stored under the configured `LabelDL` root during PreparePrint.
- Animation driven by 50ms WebSocket snapshots with velocity-based interpolation.
- Box position is authoritative from the backend; the canvas renders the
  interpolated `renderPosition` from precomputed phase-based progress.

## Key Decisions

- Confirm Sample is the operator confirmation after sample printing; no SAMPLE_PRINTED state.
- runSameOBD/runNewOBD/logout/acknowledgeCompletion perform NO IPC.
- Logout blocked during RUNNING (engine) and disabled in UI during
  RUNNING/CYCLE_COMPLETED.
- Prepare Print always shows Submit; IPC determines success (no M2-login gate).
- Restart System (header button) reboots both simulated PLCs to IDLE in-process
  via `Manager.RestartAll`: engines + OPC-UA TCP servers are recreated fresh on
  the same ports, interlocking re-wired, HMI dashboard stays connected, and a
  `type:"restart"` WebSocket broadcast resets every client. Engines/servers are
  never reused (Stop() closes their stopChan). `HandleResetSystem`/`ResetSystem`
  (FAULTED → PREPARED, batch retained) remain for engine-level tests only.
- M2-first completion: M1 remains RUNNING until M2 acknowledges.
- Manual box feed by default; auto-feed can be toggled in the animation pane.
- ScanFailRate defaults to 0 for the ideal no-fault cycle (re-enable for testing).
- Cell `lastScannedCode` replaces the fabricated next-code display in the animation panel.
- Verification data is prepared by `IPCPrepareVerify`, not by `IPCPreparePrint`.
- All IPC verification requests are logged as `IPCVerifyCalled` with the full JSON payload.
- Batch display fields (OBD/Workstation, SamplePrinted, LineCleared/ClearID,
  Mat/Lot/Qty/BCID) are assigned **before** the state transition, with
  `notifyUpdate()` last, so a panel snapshot can never show an advanced state
  with stale/empty values (the HMI renders panels only on state changes).
- Daily-rotating log files capture both stdout log output and the IPC dashboard buffer.
