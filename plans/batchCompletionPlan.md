# Batch Completion Plan

## Overview

Feature branch: `feature/incomplete-batch`

Handles incomplete batches in the label print-and-apply simulator. A batch is
**complete only when `verified == total`**. Incomplete batches (fewer labels
printed than the total, or labels printed but not all verified) get exactly two
operator actions:

- **Complete** — resume the same BCID on M1; the simulator prints the remaining
  labels and reprints unverified ones until `verified == total`, then the batch
  is closed normally.
- **Cancel batch card** — abandon the batch (record `status: "cancelled"`, keep
  the directory); the operator re-runs a fresh batch (new BCID).

There is **no partial close**. Rejected labels must be reprintable so a batch
can always reach `verified == total`.

## Current batch lifecycle

| Step | Endpoint | Effect |
|------|----------|--------|
| 1. Prepare Print | `/ipc/IPCPreparePrint` | Generates + downloads labels, writes `batch.json`, resets `prints.json`, binds session BCID |
| 2. Prepare Verify | `/ipc/IPCPrepareVerify` | Writes `<BCID>.verify.json` with every code `verified: false` |
| 3. Print Request | `/ipc/IPCPrintRequest` | Prints seq, records `prints.json` (server-authoritative seq via `CurrentSeq + FLAG`) |
| 4. Verify Label | `/ipc/IPCVerifyLabel` | Marks one code `verified: true` in `verify.json` |
| 5. Confirm & Close | `/ipc/IPCCompleteBatch` | Forwards verified codes to `JnJConfirmCompletion`; today deletes the batch dir |

Today an incomplete batch is stuck: with `verified == 0` the dashboard's
"Confirm & Close" button is disabled, and with a partial verification the close
silently syncs only the verified subset and deletes the dir (data loss, no
record). Rejected labels never get re-verified, so `verified < total` forever.

## Key mechanism: server-authoritative completeness

`PrintRequest` becomes authoritative on batch completeness.

- Normal printing keeps `CurrentSeq + FLAG` semantics (1 = advance, 0 = reprint
  current).
- When `FLAG=1` would push past `total` **but unverified codes remain**, the
  server returns the **first unverified seq as a reprint**
  (`reprint: true`, increment its `Prints`, mark it outstanding),
  `complete: false`.
- `complete: true` is returned **only when `verified == total`**.
- An in-memory "outstanding reprint" set per BCID prevents re-serving the same
  unverified seq twice before its box is verified; `VerifyLabel` clears the
  marker when that code verifies.
- The engine stops printing only on `complete: true`; auto-feed is continuous
  (2-on-belt), so the engine keeps cycling with no print-chain/feed changes.

## Implementation steps

### ipc-server

1. **`internal/verification/store.go`**
   - Add `Merge(bcid, obd, mat, lot, codes)`: if `<BCID>.verify.json` exists,
     load it, **preserve `Verified` flags**, append any codes missing from the
     `.lbl`; otherwise behave like the current `Prepare`.
   - Add an in-memory outstanding-reprint set per batch (guarded by the existing
     `mu`): seqs re-served as reprints awaiting verification. Cleared on fresh
     prepare / merge and when that code is verified.

2. **`internal/batches/store.go`**
   - `CloseRecord{BCID, OBD, Status, SyncedCount, Total, ClosedAt}` with
     `WriteClosed` / `ReadClosed` (`<BCID>.closed.json`,
     `status: "closed" | "cancelled"`).
   - `Summary` gains `Status` (`open` / `closed` / `cancelled`).

3. **`internal/handlers/handlers.go`**
   - `PrintRequest` — server-authoritative completeness as above.
   - `CompleteBatch` — reject when `verified < total` ("batch incomplete Z/Y —
     complete on PLC or cancel the batch card"); on full success write
     `closed.json` `"closed"` and **keep the dir**.
   - New `CancelBatch` — requires explicit confirm; writes `closed.json`
     `"cancelled"`; keeps dir.
   - `PreparePrint` — **resume mode**: if payload `BCID` exists under
     `LabelDL/<OBD>/`, skip `JnJGenerateLabels` + download, reuse manifest
     MAT/LOT/QTY, **skip `ResetPrintTracking`** (seq continuity is the point of
     resume), return the existing BCID. Otherwise fresh path unchanged.
   - `PrepareVerify` — call `Merge` instead of rebuild.

4. **`cmd/ipc/routes.go`** (+ `routes_test.go`) — add `/ipc/IPCCancelBatch`.

### plc-simulator

5. **`internal/engine/ipc_client.go`** — `PreparePrint` / `IPCPreparePrint`
   gain an optional `bcid` (resume) sent in the payload.
6. **`internal/engine/engine.go`** — `PreparePrint(..., bcid)` threads it
   through; `labelsTotal` still comes from server print replies, so resume gets
   the original total automatically. No print-chain/feed changes needed.
7. **`internal/hmi/server.go`** — `preparePrint` action reads optional `bcid`.
8. **`web/static/js/app.js`** — M1 PREPARE PRINT form gains an optional
   "Resume BCID" input; `m1PreparePrint()` includes it in the action payload.
   Bump cache `?v=29` in `index.html`.

### ipc-server dashboard

9. **`internal/webui/static/app.js`** — status column: `In Progress` /
   `Partial` / `Verified` / `Closed` / `Cancelled` from `batch.status` +
   verified/total. "Confirm & Close" enabled only when `verified == total`;
   incomplete open batches get a "Cancel Batch" button → confirm dialog →
   `POST /ipc/IPCCancelBatch` → reload.

## Tests

- PrintRequest: reprint-serving of the first unverified seq; outstanding not
  double-served; `complete` only when all verified.
- CompleteBatch: partial rejected (no `closed.json`, dir kept); full accepted
  (`status: "closed"`, dir kept).
- CancelBatch: `status: "cancelled"`, dir kept.
- PreparePrint resume: no `JnJGenerateLabels` forward, tracking preserved,
  manifest reused.
- PrepareVerify merge: previously-verified flag survives re-prepare.
- Engine resume flow: extend `simIPC` (ipc_fake_test.go) to reprint +
  complete-on-verified; run full execute to `verified == total`.

## Verify commands

```bash
GOTOOLCHAIN=local go vet ./... && GOTOOLCHAIN=local go test ./...  # ipc-server
GOTOOLCHAIN=local go vet ./... && GOTOOLCHAIN=local go test ./...  # plc-simulator
node --check ipc-server/internal/webui/static/app.js
node --check plc-simulator/web/static/js/app.js
GOTOOLCHAIN=local go build -o bin/plcserver ./plc-simulator/cmd/server
```

## Out of scope

- Partial close / partial sync of verified-only labels (explicitly not allowed).
- `os.RemoveAll` on close or cancel (dirs are kept as audit trail).
- PNG label previews (`renderer.ToPNGFile`).
- Explicit `SEQ` from the PLC (kept server-authoritative).
