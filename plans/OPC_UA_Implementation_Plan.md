# OPC UA Implementation Plan

> Status: **v3 — Inverted roles.** The PLC is the OPC UA **server** and the IPC
> process is the OPC UA **client**. This supersedes every earlier plan that placed
> an OPC UA server inside the IPC process (the port 4842 v2 tag mailbox and the
> boolean handshake) and any plan treating the IPC as an OPC UA server. Those
> designs are **deleted** from this document.

## 0. Overview

- **Real target**: two OMRON **NX102** controllers (one per machine, M1/M2). The
  NX102 supports only the OPC UA **Server** function (no OPC UA client FB in
  Sysmac), so the roles are fixed: NX102 = server, IPC = client.
- **IPC** (label print-and-apply front-end to Loftware) is the OPC UA **client**.
  It opens one session per PLC, subscribes to the PLC's request tags, executes the
  requested operation against the shared IPC core, and writes results back.
- **PlcSim** provides **two OPC UA servers** (M1:4840, M2:4841) that stand in for
  the NX102s during development so the full loop can run without hardware.
- The command/status **mailbox** is a flat, typed tag set that lives in the PLC's
  address space (Sysmac global variables with `Network Publish = Input/Output`),
  not in the IPC process.

## 1. Roles & topology

```
 NX102-A (M1)          NX102-B (M2)          IPC (PC)
 opc.tcp://M1:4840     opc.tcp://M2:4840     OPC UA CLIENT
 OPC UA SERVER         OPC UA SERVER              │
 mailbox tags          mailbox tags          → shared core
 (Req_*/Resp_*/St_*)   (Req_*/Resp_*/St_*)   → Loftware bridge
          ▲                 ▲                → HMI dashboard
          │                 │
          └── UA-TCP ───────┘ (one session per PLC, per-connection goroutines)

 Dev/no-hardware: PlcSim exposes the same mailbox as two OPC UA servers on
 localhost:4840 (M1) and localhost:4841 (M2); IPC connects exactly as it would
 to the real NX102s.
```

- The **mailbox contract is identical** for the real NX102 and the PlcSim
  stand-ins; only the endpoint address differs.
- Every command is **PLC-initiated**: the PLC program writes its request tags,
  the IPC client executes, the PLC correlates the response.

## 2. Implementation 1 — OPC UA Client in IPC (M1 + M2)

New client module in `ipc-server` (use the already-vendored `awcullen/opcua`
`client` package — it supports `Read/Write/Browse/CreateSubscription/
CreateMonitoredItems/Publish`).

- **Two independent connections**, one per PLC:
  - `opc.tcp://<m1>:4840` → PLCID `plc.M1`
  - `opc.tcp://<m2>:4840` → PLCID `plc.M2`
  - Dev defaults: `localhost:4840`, `localhost:4841` (PlcSim).
- **Per-connection goroutines** (the key invariant): each PLC gets its own
  subscription + publish loop and its own request-execution worker. M1 requests
  and M2 requests are never serialized onto one shared queue, so a slow M1 print
  can never block M2's verify.
- **Request path**: `CreateSubscription` + `CreateMonitoredItems` on the PLC's
  `Req_Strobe`/`Req_Seq` tags. On a data-change notification, detect the rising
  edge of `Req_Strobe` (or a new `Req_Seq`), snapshot the `Req_*` tags, and run
  the command on a worker goroutine (never on the publish loop).
- **Dispatch**: typed switch on `Req_Code` → build `ipccore.Request` →
  call the shared core method → map the `Result` into the `Resp_*` and IPC-owned
  `St_*` tags and write them back. No JSON, no `map[string]interface{}` on the
  wire. (Replaces `opcua_dispatch.go` with typed handlers.)
- **Write-backs**: every completion writes `Resp_Seq` (echo), `Resp_Success`,
  `Resp_Code`, `Resp_Message`, data tags, and refreshed `St_*` session tags.
- **Batch handoff (M1 → M2)**: after M1's PreparePrint succeeds, the M1
  connection mirrors the batch identity into M2's IPC-owned `St_BCID`/
  `St_OBD`/`St_MAT`/`St_LOT`/`St_Qty` tags (a distributed replacement for the
  in-process `Engine.SyncBatch`). M2's VerifyLabel then has the shared batch it
  needs with no separate prepare command.
- **Heartbeat**: a per-connection ticker writes `St_HB` (~1 Hz) so the PLC can
  detect "IPC online/offline".
- **Reconnect**: on connection loss, exponential backoff, re-create
  session + subscription, re-register monitored items.
- **Security**: SecurityPolicy None + Anonymous in dev; Basic256Sha256
  SignAndEncrypt + client-cert trust + username/password in production (NX102
  Anonymous is disabled by default).
- The IPC no longer exposes an OPC UA server (port 4842 and its server code are
  removed from the architecture).

## 3. Implementation 2 — Two OPC UA Servers in PlcSim (M1 + M2)

Replace the legacy JSON-over-TCP servers in `plc-simulator` (`internal/opcua`,
ports 4840/4841) with two real OPC UA servers (same `awcullen/opcua` server
library already used in the repo).

- **Two server instances**: M1 on `localhost:4840`, M2 on `localhost:4841`.
  Each exposes the same mailbox tag set (`Req_*`, `Resp_*`, `St_*`) that the
  real NX102 exposes, so the IPC client code is exercised identically.
- **Tag database** is backed by the simulated PLC's state, mirroring Sysmac
  `Network Publish` variables.
- **Simulated PLC program = the engine.** The engine (state machine) is the
  "ladder/ST" that decides when to issue commands. Its current HTTP IPC calls
  (`ipc_client.go`) are redirected to drive the local mailbox through an internal
  adapter in the same process:
  1. Engine decides "login/selectOBD/preparePrint/printRequest/..." → writes
     `Req_Code`, params, `Req_Seq`, sets `Req_Strobe` rising edge.
  2. IPC client (separate process) reads it over UA-TCP, executes, writes
     `Resp_*` + `St_*`.
  3. Engine polls `Resp_Seq == Req_Seq`, consumes the result, clears
     `Req_Strobe`, advances its state machine.
- **PLC-owned state tags** (`St_State`, `St_Robot`, `St_BoxCount`, applied/
  scanned/passed/rejected, printer label-ready) are written by the engine from
  cell/robot/scanner/sorter state and read by the IPC client (feeds the IPC
  dashboard / cross-machine coordination).
- **Printer feedback**: in the simulator, after the IPC client writes a print
  result, the server synthesizes the printer label-ready sensor signal so the
  same print→pick→paste→verify pipeline runs as it would on the real line.
- M1-first completion / M2 acknowledge sequencing is preserved by the engine's
  existing mirror-cycle logic.

## 4. Tag mailbox contract (shared)

Mailbox tags live in the PLC's address space. Directions are from the **PLC's
point of view** (who owns / writes the tag). Names are Sysmac-style global
variables.

| Group | Owner (writes) | Reader | Purpose |
|---|---|---|---|
| `Req_*` | PLC | IPC client | Command request |
| `Resp_*` | IPC client | PLC | Command response |
| `St_*` (PLC-owned) | PLC | IPC client | Machine state |
| `St_*` (IPC-owned) | IPC client | PLC | Session/business state, heartbeat |

### 4.1 Request tags — PLC writes, IPC client reads

| Tag | Type | Max bytes | Meaning |
|---|---|---|---|
| `Req_Strobe` | BOOL | – | Rising edge (FALSE→TRUE) executes command; PLC clears after correlating `Resp_Seq` |
| `Req_Code` | UINT | – | Operation code per §4.5 |
| `Req_Seq` | UDINT | – | PLC request sequence; echoed in `Resp_Seq` |
| `Req_PlcID` | STRING | 8 | `plc.M1` or `plc.M2` |
| `Req_User` | STRING | 32 | Operator login |
| `Req_Password` | STRING | 32 | Operator password |
| `Req_OBD` | STRING | 32 | OBD number |
| `Req_Wkst` | STRING | 8 | Workstation |
| `Req_MAT` | STRING | 16 | Material |
| `Req_LOT` | STRING | 16 | Lot |
| `Req_Qty` | DINT | – | Quantity |
| `Req_Flag` | INT | – | 0 = reprint, 1 = new print |
| `Req_BC2D` | STRING | 64 | Scanned BC2D for verify |
| `Req_BCID` | STRING | 32 | Batch card ID (CompleteBatch only) |

### 4.2 Response tags — IPC client writes, PLC reads

| Tag | Type | Max bytes | Meaning |
|---|---|---|---|
| `Resp_Seq` | UDINT | – | Echoes the executed `Req_Seq` |
| `Resp_Success` | BOOL | – | Overall result |
| `Resp_Code` | UINT | – | Error code (§4.6); 0 = success |
| `Resp_Message` | STRING | 128 | Human-readable detail |
| `Resp_BCID` | STRING | 32 | Batch card ID |
| `Resp_ClearID` | STRING | 32 | Line-clear ID |
| `Resp_LabelCode` | STRING | 64 | Printed label code |
| `Resp_SeqNo` | UINT | – | Print sequence number |
| `Resp_LabelsPrinted` | UINT | – | Printed count |
| `Resp_LabelsTotal` | UINT | – | Total count |
| `Resp_Complete` | BOOL | – | Cycle/batch complete flag |

### 4.3 State tags

IPC-owned (IPC client writes, PLC reads): `St_Operator`, `St_Workstation`,
`St_OBD`, `St_BCID`, `St_MAT`, `St_LOT`, `St_Qty` (DINT),
`St_LabelsPrinted` (DINT), `St_LabelsTotal` (DINT), `St_ClearID`,
`St_SampleConfirmed` (BOOL), `St_HB` (UDINT heartbeat).

M2's IPC-owned batch tags (`St_BCID`, `St_OBD`, `St_MAT`, `St_LOT`, `St_Qty`)
are written by the **M1 connection** as part of the batch handoff (§2) — M2 has
no prepare command to populate them itself.

PLC-owned (PLC writes, IPC client reads): `St_State` (STRING — IDLE/LOGGED_IN/
.../RUNNING/CYCLE_COMPLETED), `St_Running` (BOOL), `St_Robot`, `St_BoxCount`
(DINT), `St_Applied`/`St_Scanned`/`St_Passed`/`St_Rejected` (DINT),
`St_PrinterLabelReady` (BOOL), `St_Fault` (STRING).

### 4.4 One-in-flight rule

Within a single PLC mailbox, only **one request is in flight at a time**; the
PLC waits for `Resp_Seq == Req_Seq` before the next strobe. Cross-PLC requests
(M1 and M2) are independent and run in parallel (per-connection goroutines).

### 4.5 Command codes (`Req_Code`)

| Code | Operation | Arg tags used | Notes |
|---|---|---|---|
| 1 | Login | PlcID, User, Password | Open session for plcID |
| 2 | Logout | PlcID | Close session |
| 3 | SelectOBD | PlcID, OBD, Wkst | |
| 4 | PrintSample | PlcID | |
| 5 | ConfirmSample | PlcID | |
| 6 | ClearLine | PlcID | |
| 7 | PreparePrint | PlcID, MAT, LOT, Qty | Downloads label files, creates manifest + ledger, sets activeBatch |
| 8 | PrintRequest | PlcID, Flag | flag: 0 = reprint, 1 = new |
| 9 | LabelApplied | PlcID | Robot-paste confirmation |
| 10 | VerifyLabel | PlcID, BC2D | Scanner event; M2 session; uses shared activeBatch |
| 11 | CompleteBatch | OBD, BCID | No session required |

Opcode 11 (**CompleteBatch**) is **reserved for the IPC web UI** — the engine
never issues it. It is triggered from the dashboard Batches tab as an HTTP call
(`/ipc/IPCCompleteBatch` → `core.CompleteBatch`) which forwards the verified
codes to `JnJConfirmCompletion`; the mailbox dispatch handles it if a real PLC
ever drives it, but `MailboxIPC` has no engine caller for it.

There is **no M2 prepare command**. M2 needs no IPC round-trip to get ready:
`core.PreparePrint` already builds the ledger internally under M1's session, and
M2's engine-level `PrepareVerify` is a local state-machine flip with zero IPC
calls. M2 readiness is therefore implied by sequencing (see §4.3 batch handoff),
and the M2 interlock is enforced by M1's program observing M2's published
`St_State`.

### 4.6 Error codes (`Resp_Code`)

| Code | Meaning |
|---|---|
| 0 | Success |
| 400 | Invalid / malformed command args |
| 401 | Login required / bad credentials |
| 403 | Action not permitted in current state |
| 404 | Unknown command code / PLCID / label files |
| 409 | Conflict (e.g. interlock) |
| 502 | IPC / Loftware failure upstream |

### 4.7 String conventions

- All strings are UTF-8, **fixed maximum byte length** as listed above.
- The IPC client trims trailing whitespace/NUL on read and truncates on write if
  a value exceeds the maximum. PLCs may pad fields; the client tolerates it.
- `Req_Qty` is DINT; the core expects a quantity string internally — convert
  exactly once at the client boundary (pin this in the contract).
- Treat tags as volatile: always re-write parameters before a strobe.

## 5. Handshake / execution protocol

1. PLC writes the `Req_*` parameter tags it needs, bumps `Req_Seq`, then sets
   `Req_Strobe = TRUE` (rising edge).
2. IPC client's subscription fires → snapshots `Req_*` → executes the command
   on a worker goroutine against the shared core.
3. IPC client writes `Resp_Seq = Req_Seq`, `Resp_Success`, `Resp_Code`,
   `Resp_Message`, data tags, and refreshed IPC-owned `St_*` tags.
4. PLC's scan sees `Resp_Seq == Req_Seq` → consumes the result, clears
   `Req_Strobe`, advances its state machine.
5. A rising edge is required: repeated `TRUE` writes do **not** re-execute.
6. `Req_Seq` correlation is the primary handshake; `Req_Strobe` is only a
   "new request" edge hint. Never trust `Resp_*` values until `Resp_Seq` matches.
7. **Edge-coalescing gotcha:** if the PLC clears and re-raises the strobe within
   one publish interval (~200 ms), the OPC UA client may coalesce the
   TRUE→FALSE→TRUE transitions and miss the edge, timing the op out. In the
   simulator the mailbox polls `Resp_Seq` and re-raises only after the response
   lands, so a human-paced driver (≥ ~700 ms between ops) always observes the
   falling edge first.

## 6. Concurrency model

- **Per-connection goroutines (invariant).** One subscription/publish loop and
  one worker per PLC. M1 and M2 requests never share a serialized queue.
- **Atomic ledger read-modify-write (invariant).** The verification ledger store
  holds its global mutex across the full read → modify → atomic-rename write.
  Do not split the lock scope (read lock, unlock, write lock) or concurrent
  PrintRequest/VerifyLabel would start losing updates.
- **Concurrent PrintRequest (M1) + VerifyLabel (M2) is safe by design:**
  - They touch **disjoint fields** of the ledger: `TrackPrint` writes only
    `Labels[i].Prints`; `Verify` writes only `Labels[i].Verified`.
  - `Verify` matches on `LabelCode` membership, not on print ordering, so
    verify-before-print of a code and verify-of-N-while-print-of-N+1 are both
    valid (this is the intended print/apply/verify pipeline).
  - Both operations are short and local (no Loftware HTTP in either path).
- **No `activeBatch` gate is needed.** PreparePrint always completes before the
  print/verify cycle by sequencing (the cycle never starts until prepare
  succeeds), so VerifyLabel always reads a settled `activeBatch`.
- **Latent, pre-existing (not a blocker):** some handlers read session fields
  (e.g. `sess.Operator`) after `session.Get` releases the store lock — a benign
  data race present in the HTTP path today. Fix opportunistically; not part of
  this work.

## 7. Sysmac / PLC vendor setup (real NX102)

- Enable the **OPC UA Server** on the built-in EtherNet/IP port 1 (default
  endpoint `opc.tcp://<IP>:4840/`; NX102 unit version ≥ 1.30 required).
- Declare the mailbox as **global variables** and set
  **Network Publish = Input/Output** so the IPC client can read/write them.
- Add the **IPC client certificate** to the Trusted Certificate List and
  configure username/password (or keep Anonymous only for dev; it is disabled by
  default on the NX102).
- If the PLC's IP changes, regenerate + re-export the server certificate.
- Budget: one IPC session per PLC (limit 5), ~60 monitored tags (limit 2000),
  publish interval ~50–100 ms. OPC UA is **not** for tight cyclic I/O — belt/
  robot handshakes stay on EtherNet/IP. Do not issue `Req_Code=8` in a tight
  scan loop; sequence it behind the printer sensor.

## 8. Testing steps

- **Unit:** typed dispatch (opcode → `ipccore.Request`) for all 11 codes;
  rising-edge detection; string width trim/truncate; FLAG reprint vs advance.
- **Integration:** PlcSim M1:4840 + M2:4841 servers up → IPC client connects to
  both → drive login/selectOBD/preparePrint via the M1 mailbox → assert
  `Resp_*` write-backs and `St_*` session tags.
- **End-to-end:** full M1 cycle (login → selectOBD → sample → clear → prepare →
  start → print/pick/paste → drain) with M2 verify gating the sorter; concurrent
  M1 PrintRequest + M2 VerifyLabel hammered to confirm no lost ledger updates;
  reprint (FLAG=0) and "batch already complete" paths.
- **Failure:** IPC client disconnect → reconnect + resubscribe; PLC observes
  `St_HB` freeze → re-login after IPC restart.
- Verify with `GOTOOLCHAIN=local go build ./... && go vet ./...` (do not run
  `scripts/` tests unless asked).

## 9. Server ports & legacy backup

### 9.1 IPC server HTTP port (config-driven)

The IPC process hosts the web UI/dashboard. Default listen port is **8082**
(`config/ipc.yaml` → `port: 8082`). It is fully YAML-configurable via
`LoadIPCConfig` + the `-config` flag; the `-port` flag overrides for ad-hoc
runs, and the in-code fallback default in `ipc-server/cmd/ipc/main.go` matches
the YAML default.

The plc-simulator HMI keeps port **8081** (`config/plc.yaml` → `hmi.port`).
8082 for IPC and 8081 for the HMI coexist on the same host.

### 9.2 Legacy IPC OPC UA server (4842) — build-tag backup

The v2-era OPC UA **server** code inside `ipc-server` (the 4842 tag mailbox) is
not built into the binary but is preserved for future reuse. Mechanism:

- `internal/handlers/opcua_server.go` and `internal/handlers/opcua_dispatch.go`
  carry `//go:build legacy_ipc_opcua_server`; they compile **only** when that
  tag is passed. The default binary excludes them.
- The OPC-UA-only helpers `buildResult`/`argString` were split out of the shared
  `result.go` into a tagged `result_legacy_opcua.go`; the HTTP handlers keep
  `writeResult`/`asString`.
- The startup block that lived in `cmd/ipc/main.go` moved to a tagged
  `legacy_opcua.go` (real implementation) with a `!legacy_ipc_opcua_server`
  no-op stub, so the wiring point stays in `main.go` but is inert by default.
- `config.OpcUAConfig` and the `opcua:` block in `config/ipc.yaml` remain so
  restoring the server "just works".

Restore when needed:

```bash
GOTOOLCHAIN=local go build -tags legacy_ipc_opcua_server ./...
```

The `awcullen/opcua` server dependency stays in the module graph regardless —
PlcSim's M1/M2 OPC UA servers (§3) use the same library.

## Requirements checklist

**IPC OPC UA client (M1 + M2)**
- [x] Connects to two endpoints (`opc.tcp://<m1>:4840`, `opc.tcp://<m2>:4840`)
      keyed to PLCID `plc.M1` / `plc.M2`; dev defaults `localhost:4840/4841`
      (`ipc-server/internal/opcuaclient`, wired in `cmd/ipc/main.go`).
- [x] **Per-connection goroutines** — separate subscription/publish loop and
      worker per PLC; M1 and M2 requests never share a serialized queue.
- [x] Subscription + monitored items on `Req_Strobe`/`Req_Seq`; rising-edge
      detection triggers exactly one execution per strobe.
- [x] Typed dispatch for all 11 codes (§4.5) reaching the shared IPC core;
      no JSON / no command-name strings on the wire.
- [x] Every completion writes `Resp_Seq` echo + `Resp_Success`/`Resp_Code`/
      `Resp_Message` + data tags + refreshed IPC-owned `St_*` tags.
- [x] Per-connection heartbeat `St_HB` (~1 Hz); reconnect + resubscribe on drop
      (backoff 1s→30s).
- [~] Security: None/Anonymous (dev) done via `WithInsecureSkipVerify`; prod
      Basic256Sha256 SignAndEncrypt + client cert + user auth remains open.
- [x] IPC's OPC UA **server** (port 4842) removed from the architecture
      (preserved under the `legacy_ipc_opcua_server` build tag, §9.2).
- [x] Batch handoff: M1 connection mirrors batch identity into M2's IPC-owned
      `St_BCID`/`St_OBD`/`St_MAT`/`St_LOT`/`St_Qty` after PreparePrint success
      (`Manager.handoffToM2`);
      M2 interlock enforced via M2's published `St_State`.

**PlcSim OPC UA servers (M1 + M2)**
- [x] Two real OPC UA servers replace the legacy JSON-over-TCP servers:
      M1 on `localhost:4840`, M2 on `localhost:4841`
      (`plc-simulator/internal/opcua/server.go`).
- [x] Each server exposes the full mailbox (`Req_*`, `Resp_*`, `St_*`) with the
      specified types (§4), mirroring NX102 global variables
      (`shared/mailbox` tag contract).
- [x] Engine drives the mailbox via an in-process adapter (`MailboxIPC` in
      `plc-simulator/internal/opcua/mailbox.go` — writes `Req_*`, polls
      `Resp_Seq`), replacing the HTTP `ipc_client.go` path for manager-wired
      engines; `httpIPC` remains as the global default for tests.
- [ ] PLC-owned `St_*` tags reflect cell/robot/scanner/sorter state; printer
      label-ready is synthesized from IPC print write-backs.

**Contract & concurrency**
- [x] One-in-flight per PLC mailbox; cross-PLC requests run in parallel
      (buffered strobe channel + per-connection worker goroutines).
- [x] Ledger store keeps its global mutex across the full read-modify-write.
- [x] String widths enforced (trim on read, truncate on write); `Req_Qty`
      DINT↔string converted exactly once at the client boundary.
- [x] Error codes follow §4.6 (0 success; 4xx/5xx per category).
- [ ] Sysmac checklist (§7) delivered to the PLC vendor before integration.
- [x] IPC web server port configurable (`config/ipc.yaml`), default 8082
      (§9.1); plc-simulator HMI stays on 8081.
- [x] Legacy IPC OPC UA server preserved under `legacy_ipc_opcua_server` build
      tag, excluded from default builds (§9.2).
- [x] Verified with `GOTOOLCHAIN=local go build ./... && go vet ./...` in both
      `ipc-server/` and `plc-simulator/` (plus `shared/`).
