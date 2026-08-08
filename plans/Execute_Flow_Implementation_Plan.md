# Execute Flow Implementation Plan

## Overview

The Execute flow automates the label print-and-apply cell after Prepare completes.
Three concurrent sub-flows run under the PLC (engine) as master: **Printing**
(printer + IPC), **Label Application** (robot + conveyor), **Label Verification**
(scanner + IPC). Currently `StartCycle` is a pure countdown (engine.go:385) with
no IPC, no per-label steps, and no device model. This plan replaces it with a
per-label Execute controller.

Phase scope decisions (locked):
- **Box feed**: auto-feed timer + manual "Feed Box" button.
- **M2 role**: keeps its own parallel cycle; M1 syncs verification stats to M2.
- **E-Stop**: new `FAULTED` top-level shared state with `EventEmergencyStop` /
  `EventResetSystem`.
- **Animation integration**: deferred to a later phase (canvas stays standalone).
- **Incomplete batch handling**: deferred; recorded as TODO.

---

## 1. Signal contract between PLC and IPC

### Session is the single source of truth

IPC sessions (keyed by OPERATOR) already store OBD, WKST, BCID, MAT, LOT, QTY
after `IPCSelectOBD` / `IPCPreparePrint`. The PLC keeps `types.Batch` only as a
**mirrored cache** refreshed from IPC responses (as `bcid`/`clearID` are today).
The PLC never feeds the batch back into requests.

Minimal payloads for Execute:

| Endpoint | Dir | Payload | Response | Purpose |
|---|---|---|---|---|
| `/ipc/IPCPrintRequest` **NEW** | PLC→IPC | `OPERATOR, FLAG` (`0`=reprint current seq, `1`=advance to next) | `success, message, seq, labelCode, labelsPrinted, labelsTotal, complete` | PLC-triggered print of a specific label; IPC keeps the count |
| `/ipc/IPCVerifyLabel` (exists, cleanup) | PLC→IPC | `OPERATOR, BC2D` (blank on scan failure) | `success` | scanner data → verify; blank/mismatch → `false` → reject |
| `/ipc/IPCStatus` **NEW (optional)** | IPC→PLC | `OPERATOR` | `printerState, labelsPrinted, labelsTotal, complete, fault` | poll for UI / future OPC UA parity |

Server behavior:
- Look up session by `OPERATOR`; derive `obd/bcid/labelsTotal` from the session.
- Optional cross-check: accept an optional `BCID` field; if present and
  mismatched, return a clear "session/batch mismatch" error.
- `ipcProvider` interface stays explicit; the test fake uses a small session
  stub instead of per-call OBD/BCID arguments.

### Print tracking (port `ipc_oldcode/goLSB_POC/verification/printtracker.go`)

- `IPCPreparePrint` resets the tracker (`<bcid>.prints.json`).
- `IPCPrintRequest(FLAG=1)` advances `seq` then "prints" (picks
  `label-N.prn` by seq, calls `printer.SendToPrinter` — log-only for now);
  `FLAG=0` reprints the current `seq`.
- `complete=true` when `labelsPrinted == labelsTotal`. This response **is** the
  "print complete signal to PLC" (delivered on the last print request).
- Flip `batches.Summary.PrintTracking` from hardcoded `false` to real; the
  dashboard Batches tab shows seq / printed / verified.

---

## 2. Embedding robot, printer and sensors in the PLC simulation

New package **`plc-simulator/internal/cell`** — a deterministic device model
driven on the engine's 1ms scan tick.

| Device | States | Signals |
|---|---|---|
| **Printer** | `idle → printing → ready → (dispense) → plate-empty` | `PrintRequest`(out), `Dispense`(out), `LabelReady`, `LabelPlateEmpty` (rising edge = "plate empty" → triggers next print), `PrinterFault` |
| **Robot (SCARA)** | `idle → reaching → picking → holding → waiting_box → tracking → applying → returning` | `PickRequest`(out), `PasteRequest`(out), `PickComplete`, `PickFailed`, `HoldingLabel`, `PasteComplete`, `PasteFailed` |
| **Conveyor** | box phases `spawning → conveying → in_position → to_scanner → sorting → done` | `Release`(out), `BoxInPosition`, `BoxAtScanner`; auto-spawn timer + `FeedBox()` |
| **Scanner** | reads code with configurable `failRate` (decodable → BC2D or blank) | `ReadOK`, `ScanResult` (typed) |
| **Sorter** | `pass` / `reject` chutes | `RejectGate`(out), `RejectConfirmed` |

- Timings default from `animation/factory-sorting-sim.html` (print ~1.5s large /
  0.9s small, robot ~1s, box feed interval, paste ~0.6s); all configurable plus
  a **speed multiplier**.
- Named **I/O map** over `DigitalIO[0..13]` so every signal has a fixed slot in
  the existing snapshot. Add engine helpers `SetDigitalInput()` and
  `GetDigitalOutput()` (only the reverse exists today).
- `cell.Snapshot()` merged into `Engine.getSnapshot()` under a `cell:` key for
  the HMI.

---

## 3. How the PLC simulates the three sub-flows

The Execute controller (in `engine`) runs two concurrent chains advanced from
`scanCycle`, matching the animation model.

### Printing chain (IPC is slave, PLC triggers)

```
StartCycle → first IPCPrintRequest(FLAG=1, seq=1)
plate-empty rising edge (after robot picks) → IPCPrintRequest(FLAG=1, next seq)
IPC success → trigger Dispense → printer prints → LabelReady
pick-error reset → IPCPrintRequest(FLAG=0, reprint same seq)
complete=true (last seq) → printChainDone
```

### Apply + verify chain (robot/conveyor/scanner are slaves)

```
LabelReady & robot idle → PickRequest → pick complete → (plate empty detected above)
Robot waits (holding label) → BoxInPosition → PasteRequest
  paste fail → keep label, wait for NEXT box (cycle continues)
Paste success → box travels to scanner → scan (read or blank)
→ IPCVerifyLabel(code or "") → pass → Release | reject → RejectGate
box clears sorter → labelsApplied++ / labelsRejected++
```

- **Cycle complete** = `printChainDone && apply chain drained && no boxes on
  line` → `EventCycleComplete`. Print-complete and cycle-complete are
  deliberately different signals.
- **IPC is async**: requests go through a small dispatcher goroutine → reply
  channel; `scanCycle` polls the channel non-blocking so HTTP timeouts never
  stall the cell timers.
- **Pipelining**: printing runs ahead of application (next label prints while the
  robot applies the current one).
- `CycleTimeMs` becomes an *estimate* (per-label cadence × qty) for the timer UI;
  `QuantityCompleted` counts real applied labels.
- M2 runs its own independent prepare→run→acknowledge cycle as today. M1 syncs
  live verification outcomes (`labelsVerified`, `labelsRejected`) to M2 via a new
  `SyncExecuteStats`.

---

## 4. Error handling and critical stops

Fault enum on the execute controller + a `fault`/`faultType` field in the
snapshot.

| Event | Behavior | Operator action |
|---|---|---|
| Printing error | Pause both chains; keep seq | **Reset Error** → re-issue `IPCPrintRequest(FLAG=0)` (reprint same) → resume |
| Robot pick error | Pause; PLC requests **same label** (`FLAG=0`) | **Reset Error** (after removing label) → reprint → resume |
| Robot paste error | **Continue** — robot keeps label, pastes on next box; unlabelled box → blank scan → rejected | none |
| Scan failure (blank) | `IPCVerifyLabel("")` → `false` → reject box | none |
| Verification mismatch | `IPCVerifyLabel(code)` → `false` → reject box | none |
| E-Stop / critical fault | Halt immediately; **batch retained as incomplete** | **Reset System** |

### E-Stop / FAULTED state

- `types.State`: add `FAULTED = 8` (+ name).
- `types.Event`: add `EventEmergencyStop = 12`, `EventResetSystem = 13`.
- M1 transitions: `RUNNING --EventEmergencyStop--> FAULTED`,
  `FAULTED --EventResetSystem--> PREPARED` (OBD/Workstation/batch retained,
  cycle counters + execute state cleared, cell reset).
- M2 transitions: same pair (RUNNING→FAULTED, FAULTED→PREPARED). M1 re-syncs.
- Engine: `EmergencyStop()` halts execute controller + cell, sets fault;
  `ResetSystem()` validates the fault is active then restores. Logout blocked
  from FAULTED.
- Manager: `HandleEmergencyStop()` stops both engines + cells atomically;
  `HandleResetSystem()` resets both.
- HMI actions `estop` / `resetSystem` replace the dummies; frontend
  `estop-active` reflects backend state; header Reset System shows a confirm
  flow.
- Pauses during RUNNING stay **inside** RUNNING as fault flags (banner + Reset
  Error in the `panel-main` zone).

---

## 5. Data model changes

- `types.Batch`: add `LabelsPrinted`, `LabelsTotal` (later `Status` for
  incomplete batches).
- `types.State`: add `FAULTED`; `types.Event`: add `EventEmergencyStop`,
  `EventResetSystem`; update `StateNames`/`EventNames`.
- `types.PLCState` snapshot: add `fault`, `faultType`, `cell` block.
- `ipc-server`: `printtracker` store (port oldcode), `batches.Summary.PrintTracking
  = true`, extended detail rows.
- `shared/config`: cell timing / fail-rate / speed settings.

---

## 6. Frontend changes (app.js, cache-bump v=16)

- RUNNING screen: live cell strip — printer state, robot state,
  `seq printed/total`, pass/reject counters, manual **Feed Box** button.
- Pause banner (`panel-message` error) + **Reset Error** button on
  printing/pick faults.
- Wire E-Stop + Reset System buttons to real `estop` / `resetSystem` actions;
  remove "(dummy)" text.
- `stateColors.FAULTED`; FAULTED screen shows batch summary + Reset System.
- M2 RUNNING screen: show synced verification stats.

---

## 7. Phased implementation

1. **P1 – Data/IO**: extend `types` (Batch fields, FAULTED, events, snapshot),
   engine I/O helpers, named I/O map.
2. **P2 – Cell model**: `internal/cell` printer/robot/conveyor/scanner + unit
   tests.
3. **P3 – IPC**: `IPCPrintRequest` + print tracker (client, server route/handler,
   minimal payloads, contract tests); clean up `IPCVerifyLabel` payload; enable
   `PrintTracking`.
4. **P4 – Execute controller**: rewrite `StartCycle`/`scanCycle`, async
   dispatcher, print + apply/verify chains, fault enum, reprint / blank-verify
   paths, M2 `SyncExecuteStats`.
5. **P5 – E-Stop & reset**: `FAULTED` state + transitions, engine
   `EmergencyStop`/`ResetError`/`ResetSystem`, manager + HMI actions.
6. **P6 – Frontend**: RUNNING cell UI, banners, real estop/reset, FAULTED screen,
   Feed Box button, cache-bump v=16.
7. **P7 – Tests/e2e**: cell unit tests, execute-controller tests with `simIPC`
   (flag sequence, reprint on pick error, blank→reject), ipc-server handler
   tests, full `fakeLoftware` e2e, `node --check`.

---

## TODO (deferred)

- **Incomplete batch resume**: "Confirm & Close" semantics, batch `Status`
  field, resume path re-arming from `PREPARED` with the retained batch.
- **Animation integration**: wire `animation/factory-sorting-sim.html` canvas to
  engine cell state over WS as the live cell visual.
