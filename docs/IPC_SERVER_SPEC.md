# goPLC IPC Server — Detailed Specification and User Requirements

| | |
|---|---|
| **Document** | IPC Server Specification & User Requirements |
| **Version** | 1.0 |
| **Status** | Draft for review |
| **Module** | `ipc-server/` (Go, module `github.com/abheek/goPLC/ipc-server`) |
| **Audience** | Developers, integrators, QA, and AI-assisted tooling (e.g., CoPilot) generating Word/PDF deliverables |
| **Source of truth** | Current source code (`cmd/ipc`, `internal/*`, `shared/mailbox`, `shared/config`) as of this document |

---

## Table of Contents

1. [Document Control](#1-document-control)
2. [System Overview](#2-system-overview)
3. [User Requirements](#3-user-requirements)
4. [System Structure](#4-system-structure)
5. [Communication Mechanisms](#5-communication-mechanisms)
6. [User Interface (Dashboard)](#6-user-interface-dashboard)
7. [Data Stores](#7-data-stores)
8. [Logging and Observability](#8-logging-and-observability)
9. [Appendices](#9-appendices)

---

## 1. Document Control

### 1.1 Purpose

This document captures the detailed specification and user requirements of the **IPC server** component of the goPLC PLC/HMI simulator. It covers the full system structure, communication mechanisms, and the embedded operational dashboard user interface, and is written so that other agents can produce Word/PDF documents from it without access to the codebase.

### 1.2 Scope

In scope:

- The `ipc-server/` module only (HTTP REST IPC API, OPC UA client, bridge to Loftware, data stores, dashboard).
- The shared contracts it depends on: `shared/mailbox` (OPC UA tag contract) and `shared/config`.

Out of scope:

- The PLC simulator engine, HMI, and state machines (`plc-simulator/`), referenced only where they interact with the IPC server.
- The remote "Loftware" server (described only as an outbound REST dependency).
- The `shared/types`, `shared/workflow`, `shared/logging` packages, referenced only where relevant.

### 1.3 Terminology

| Term | Meaning |
|---|---|
| **PLC / PLCID** | A simulated machine endpoint. `plc.M1` (Label Print & Apply) and `plc.M2` (Label Verification). |
| **IPC op** | One logical business operation (login, select OBD, prepare print, verify label, …), exposed over both HTTP and OPC UA mailbox. |
| **Mailbox** | The set of OPC UA variables (`Req_*`, `Resp_*`, `St_*`) shared between PLC and IPC server. |
| **Strobe** | `Req_Strobe` boolean; the rising edge signals "a request is waiting". |
| **Loftware** | The external label-management REST server the IPC server proxies for. |
| **OBD** | Order / job identifier. |
| **BCID** | Batch card identifier returned by Loftware for a generated batch. |
| **BC2D** | The 2D barcode content read from a label during verification. |
| **WS/WKST** | Workstation identifier (maps to a printer). |
| **LEDGER / verify ledger** | Per-label verification record (`<BCID>.labels.json`). |

### 1.4 Related Documents

- `README.md` — repository architecture overview.
- `CLAUDE.md` — project conventions, state machines, run instructions.
- `DESIGN.md` — HMI visual design guide.
- `OPCUA.md` — OPC UA architecture history and mailbox overview.
- `plans/OPC_UA_Implementation_Plan.md` — mailbox protocol design rationale.
- `plans/Execute_Flow_Implementation_Plan.md` — per-label print/verify flow design.

---

## 2. System Overview

### 2.1 Role in the System

The IPC server is the **control-plane bridge** of the goPLC simulator. It:

1. Receives IPC operations from the two simulated PLCs over **two transports**: HTTP REST (`/ipc/*`) and **OPC UA mailbox tags** (UA-TCP from the PLC servers, or in-process).
2. Validates them against per-PLC sessions and the current active batch.
3. Proxies Loftware-facing operations to the remote server (`JnJLogin`, `JnJSearchOBD`, `JnJGetSampleLabel`, `JnJConfirmClearance`, `JnJGenerateLabels`, `JnJConfirmCompletion`).
4. Downloads label files, writes batch manifests, and prepares label-verification ledgers.
5. Hosts an embedded operational **dashboard** (login, system status, batch management, audit log) on the same HTTP port.
6. Records a **hash-chained audit trail** of every request/response pair.

### 2.2 Topology

```mermaid
flowchart LR
    subgraph PLC1["PLC Simulator"]
        E1["Engine M1 (plc.M1)"] -->|MailboxIPC in-process| S1["OPC UA Server :4840"]
    end
    subgraph PLC2["PLC Simulator"]
        E2["Engine M2 (plc.M2)"] -->|MailboxIPC in-process| S2["OPC UA Server :4841"]
    end

    subgraph IPC["IPC Server :8082"]
        MUX["HTTP mux (newMux)"]
        CORE["ipccore.Core (process-wide singleton)"]
        OC["opcuaclient.Manager"]
        BRIDGE["bridge.Forward"]
        DL["downloader"]
        VER["verification"]
        AUDIT["audit (SQLite hash chain)"]
        WEB["webui dashboard"]
    end

    E1 -. HTTP /ipc/* .-> MUX
    S1 <-- UA-TCP opc.tcp://localhost:4840 --> OC
    S2 <-- UA-TCP opc.tcp://localhost:4841 --> OC
    MUX --> CORE
    OC --> CORE
    CORE --> BRIDGE -->|REST| LW["Loftware :8090"]
    CORE --> DL -->|LabelDL files| FS["LabelDL/"]
    CORE --> VER
    CORE --> AUDIT
    WEB --> CORE
    WEB --> AUDIT
```

```text
                              +----------------------------+
                              |          LOFTWARE          |
                              |   http://localhost:8090/api |
                              +-------------^--------------+
                                            | REST (JnJ* endpoints)
        PLC M1 :4840                          |           PLC M2 :4841
   +------------------+                  +------------------+
   | OPC UA Server    |<---UA-TCP------->| OPC UA Server    |
   | (mailbox tags)   |                  | (mailbox tags)   |
   +--------^---------+                  +--------^---------+
            | in-process SetTag/GetTag             |
   +--------+---------+                  +--------+---------+
   | Engine M1        |                  | Engine M2        |
   | (MailboxIPC prov)|                  | (MailboxIPC prov)|
   +------------------+                  +------------------+

                         +-------------------------+
                         |        IPC SERVER       |
                         |  HTTP :8082             |
                         |  /ipc/*  + /api/*  + UI |
                         |  opcuaclient (UA client)|
                         |  ipccore.Core           |
                         |  bridge -> Loftware     |
                         |  downloader -> LabelDL  |
                         |  audit -> SQLite        |
                         +-------------------------+
```

### 2.3 Ports and Addresses

| Port | Service | Direction | Source |
|---|---|---|---|
| **8082** | IPC server HTTP (REST + dashboard) | inbound | `config/ipc.yaml` `port: 8082`, `-port` flag override, fallback 8082 |
| **4840** | OPC UA server — PLC M1 (mailbox tags) | outbound client | `config/ipc.yaml` `plcs[].endpoint` |
| **4841** | OPC UA server — PLC M2 (mailbox tags) | outbound client | `config/ipc.yaml` `plcs[].endpoint` |
| **4842** | Legacy IPC-hosted OPC UA server | inbound | `config/ipc.yaml` `opcua.port` — compiled only with build tag `legacy_ipc_opcua_server` |
| **8090** | Remote Loftware API (outbound) | outbound | `config/ipc.yaml` `remoteServer.url` |

> Note: The HMI (PLC simulator web UI) uses port 8081 and WebSockets; it is a different application and out of scope.

### 2.4 Two Transports, One Contract

Every IPC operation is expressed once in `ipccore.Core` and reachable through:

1. **HTTP** — `POST /ipc/IPC*` JSON handlers (`internal/handlers/http.go`).
2. **OPC UA mailbox** — the `opcuaclient.Manager` monitors each PLC's `Req_Strobe`/`Req_Seq` tags, snapshots the `Req_*` tags, and dispatches to the same `Core` (`internal/opcuaclient/dispatch.go`).

Both paths write responses: HTTP via `{"success":bool,...}` JSON; mailbox via `Resp_*` tags. This is the "same contract, two transports" design (see `OPCUA.md`).

---

## 3. User Requirements

### 3.1 Actors

| Actor | Description |
|---|---|
| **Operator** | Runs the print-and-apply line; drives PLC M1 and M2 panels through the workflow. |
| **Dashboard user / Supervisor** | Logs into the IPC dashboard to monitor system status, manage batches, and review the audit log. |
| **Loftware (remote server)** | External label-management service; the IPC server's upstream dependency. |
| **Simulated PLC engines** | M1/M2 engines that issue IPC operations through the IPC provider. |
| **IPC server process** | Executes the operations, maintains sessions, and records the audit trail. |

### 3.2 User Stories

| ID | Story |
|---|---|
| US-1 | As an operator, I log in at the PLC so the IPC server opens a session for my machine. |
| US-2 | As an operator, I select an OBD and workstation so subsequent print operations reference the correct order. |
| US-3 | As an operator, I print and confirm a sample label before running the line. |
| US-4 | As an operator, I clear the line so Loftware returns a clearance ID. |
| US-5 | As an operator, I prepare print with material/lot/quantity so label files are downloaded and verification data is prepared. |
| US-6 | As the production line, each box crossing the scanner causes a print request and later a label verification against the prepared ledger. |
| US-7 | As a supervisor, I log into the dashboard to see system status, download/manage batches, and export the audit log. |
| US-8 | As a supervisor, I confirm and close a fully verified batch so completion is synced to Loftware. |

### 3.3 End-to-End Workflows

#### W1 — M1 print-and-apply cycle

```text
Login -> SelectOBD(WKST) -> PrintSample -> ConfirmSample -> ClearLine
      -> PreparePrint(MAT,LOT,QTY) -> (per box) PrintRequest -> LabelApplied
      -> (cycle end) -> M2 verifies -> ... -> CompleteBatch (dashboard)
```

#### W2 — M2 verification cycle

```text
Login -> PrepareVerify (invoked by M1 PreparePrint) -> per box VerifyLabel(BC2D)
      -> AcknowledgeCompletion -> done
```

#### W3 — Batch close

```text
Dashboard user opens Batch Management -> selects a fully verified batch
      -> Confirm & Close -> IPC forwards JnJConfirmCompletion -> batch directory removed
```

### 3.4 Functional Requirements

Each requirement is marked with a unique ID (FR-n). Acceptance criteria are phrased so they can be executed against the running system.

#### 3.4.1 Authentication and Sessions

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-1 | The server shall accept login from a PLC with `PLCID`, `USER`, and `PSWD`. | `POST /ipc/IPCLogin` with a valid Loftware user creates a session for that PLCID and returns `success:true`. |
| FR-2 | A user without `@its.jnj.com` suffix shall be normalized by appending it for the Loftware call, and the stored operator shall be the uppercased, suffix-stripped name. | Log in with `bob` → Loftware receives `bob@its.jnj.com`; session operator is `BOB`. |
| FR-3 | Operations that require a session shall be rejected with HTTP 401 if no session exists for the PLCID. | `POST /ipc/IPCSelectOBD` before login returns `{"success":false,"message":"login required"}` and HTTP 401. |
| FR-4 | Logout shall delete the PLC session and perform no remote call. | `POST /ipc/IPCLogout` returns `success:true`; a subsequent operation returns 401. |
| FR-5 | Only `plc.M2` may acknowledge completion; other PLCIDs shall be rejected with HTTP 403. | `POST /ipc/IPCAcknowledgeCompletion` with `PLCID:"plc.M1"` returns 403; with `plc.M2` (logged in) returns 200. |

#### 3.4.2 OBD and Sample Workflow

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-6 | Selecting an OBD shall validate against Loftware (`JnJSearchOBD`) and store OBD and optional WKST on the session. | `POST /ipc/IPCSelectOBD` with OBD returns `success:true`; session now holds OBD/WKST. |
| FR-7 | An empty OBD shall be rejected with HTTP 400. | `IPCSelectOBD` without OBD returns 400 `"OBD required"`. |
| FR-8 | Sample printing shall require WKST and OBD on the session, call `JnJGetSampleLabel`, and send the returned `printstream` to the configured printer. | `POST /ipc/IPCPrintSample` after OBD selection returns `"sample label printed"`. Without WKST/OBD it returns 400. |
| FR-9 | Confirm sample shall mark the session `SampleConfirmed` and require no remote call. | `POST /ipc/IPCConfirmSample` returns `{"success":true,"sample_confirmed":true}`. |
| FR-10 | Clearing the line shall call `JnJConfirmClearance` and store the returned `clear_id`. | `POST /ipc/IPCClearLine` returns `success:true` with `clear_id` in the response data; session `ClearID` is set. |

#### 3.4.3 Print Preparation and Label Download

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-11 | Preparing print shall call `JnJGenerateLabels` with `{OPERATOR, WKST, OBD, MAT, LOT, QTY}`. | `POST /ipc/IPCPreparePrint` with MAT/LOT/QTY returns `success:true` with `bcid`. |
| FR-12 | The print response must contain a BCID and a download URL; otherwise preparation shall fail with HTTP 502. | A remote response missing `bcid` or `download_url` returns 502 `"print response missing BCID or download URL"`. |
| FR-13 | The server shall download label files into `LabelDL/<OBD>/<BCID>/` and write a `batch.json` manifest. | After successful prepare, `LabelDL/<OBD>/<BCID>/batch.json` exists with `obd`, `bcid`, `mat`, `lot`, `quantity`, `downloaded_at`, `downloaded_files`. |
| FR-14 | Preparing print shall automatically prepare verification data for the batch (internal `PrepareVerify`). | After prepare, `LabelDL/<OBD>/<BCID>/<BCID>.labels.json` exists and is populated from `<BCID>.lbl`. |
| FR-15 | On any preparation failure, the partially downloaded batch directory shall be removed. | Force a download failure and confirm the batch directory does not remain. |
| FR-16 | The prepared batch becomes the **active batch** (single source of truth for verification), visible to both M1 and M2 regardless of transport. | After M1 prepares, M2 `VerifyLabel` can verify against the batch without its own prepare. |
| FR-17 | Prepare print shall update the M1 session's `BCID`, `MAT`, `LOT`, `QTY`. | Session state reflects the new batch values after prepare. |
| FR-18 | PrepareVerify shall require OBD and BCID, read `<BCID>.lbl` from `LabelDL/<OBD>/<BCID>/`, and build the verification ledger. | `POST /ipc/IPCPrepareVerify` (or internal invocation) returns `"prepared N label codes for verification"`. Missing file returns 404 `"label code file not found"`. |

#### 3.4.4 Per-Label Print Requests

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-19 | A print request shall return the next label code, its sequence number, printed/total counts, and a `complete` flag. | `POST /ipc/IPCPrintRequest` returns `{seq, labelCode, labelsPrinted, labelsTotal, complete}`. |
| FR-20 | Printing is sequential: sequence advances by one per request; `FLAG >= 1` forces a reprint of the current sequence. | Two requests return `seq` 1 then 2; a request with `FLAG:1` repeats the current sequence. |
| FR-21 | Requesting a sequence past the label total shall return `complete:true` with the total and no code (batch already complete). | After the last label is printed, the next request returns `"batch already complete"` and `complete:true`. |
| FR-22 | Print requests shall require an active OBD and BCID on the session; otherwise HTTP 400. | `IPCPrintRequest` before prepare returns 400 `"OBD and BCID required (prepare print first)"`. |
| FR-23 | If the label file `label-<seq>.prn` exists it shall be sent to the configured printer; if missing, a simulated print is logged and the operation succeeds. | Remove a `label-*.prn` and confirm the request still succeeds with a `simulated print` warning log. |

#### 3.4.5 Label Applied Tracking

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-24 | Recording a label apply shall return the next applied label code (earliest printed-but-not-applied). | `POST /ipc/IPCLabelApplied` returns `{"labelCode":...}` and increments the applied count in the ledger. |
| FR-25 | Label apply shall require OBD and BCID on the session. | Without them, HTTP 400. |
| FR-26 | If no label is waiting to be applied, the operation returns the reason with HTTP 200. | `ApplyNext` returns no-code result with message; operation reports `success:false` but HTTP 200. |

#### 3.4.6 Label Verification

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-27 | Every verification request shall be logged as `IPCVerifyCalled {"BC2D":...,"OPERATOR":...}` — including blank scans. | Trigger a blank `VerifyLabel` and confirm the log line appears. |
| FR-28 | Verification shall require an active batch; otherwise HTTP 400 `"no active batch (prepare print first)"`. | `VerifyLabel` before any prepare returns 400. |
| FR-29 | An empty BC2D shall be rejected with HTTP 400 `"no label code read"`. | Blank scan returns 400. |
| FR-30 | Verification against the active batch ledger shall accept a matching code and reject unknown or already-verified codes. | Matching code → `"label verification accepted"`; unknown → `"BC2D <x> not found"`; repeated → `"BC2D <x> already verified"`. |

#### 3.4.7 Batch Completion and Sync

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-31 | Completing a batch shall forward the list of verified codes to `JnJConfirmCompletion`. | Dashboard Confirm & Close sends `{OBD, BCID, completions:[...]}` to Loftware. |
| FR-32 | On remote success, the batch directory shall be deleted and `{synced, total}` returned. | After successful sync, `LabelDL/<OBD>/<BCID>/` no longer exists. |
| FR-33 | If no labels are verified, the operation shall return success with `synced:0, total:0` and perform no remote call. | Confirm & Close on a batch with zero verified labels returns `"no verified labels to sync"`. |
| FR-34 | On remote failure, the operation shall return `success:false` with `server_response` containing the remote body. | Confirm & Close on a failing remote returns `"sync failed, try again"` with `server_response`. |
| FR-35 | Batch completion is a dashboard-only mutation protected by session and CSRF. | `POST /ipc/IPCCompleteBatch` without a valid session or CSRF token is rejected (401/403). |

#### 3.4.8 M2 Acknowledgement

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-36 | M2 shall acknowledge completion to confirm the handshake; the PLC simulator owns the state transition. | `IPCAcknowledgeCompletion` from `plc.M2` returns 200 `"M2 completion acknowledgement accepted"` and is audited as `M2_ACK_COMPLETION`. |

#### 3.4.9 Dashboard

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| FR-37 | The dashboard shall expose a login page and accept `admin`/configured local credentials or any valid Loftware user. | Logging in with default `admin`/`password` succeeds without contacting Loftware. |
| FR-38 | The dashboard shall display system status: server state, PLC M1 and M2 connectivity, and configured refresh interval. | `/api/status` returns `{status, started_at, batch_refresh_sec, plcs[]}`. |
| FR-39 | The Batch Management tab shall list downloaded batches with progress counts. | `/api/batches` returns summaries; UI renders table with OBD, BCID, MAT, LOT, QTY, files, printed, applied, verified/total, status badge. |
| FR-40 | Batch detail (per-label) shall be expandable in the UI. | `/api/batches/detail?obd&bcid` returns details; UI shows seq, code, print/apply/verify timestamps. |
| FR-41 | The Audit Log tab shall filter by date, event type, and target, paginate 500 rows, expand rows to full detail, and export a text `.alog` file. | `/api/audit` returns `{entries, has_more, next_before_id}`; export downloads `ipc_audit_<date>.alog`. |
| FR-42 | The frontend shall poll `/api/status` every 5 s and `/api/batches` every `batch_refresh_sec` (default 5 s) while the tab is active and the user is logged in. | Network tab shows periodic polling requests. |

### 3.5 Non-Functional Requirements

| ID | Requirement | Acceptance Criteria |
|---|---|---|
| NFR-1 | **Performance — mailbox latency:** a mailbox round-trip shall complete within 5 s. | Engine mailbox client polls every 25 ms and times out at 5 s. |
| NFR-2 | **Performance — OPC UA poll rate:** the IPC client shall detect a strobe within one publish interval (default 200 ms per PLC). | Strobes are processed at the configured `pollRate` (default 200 ms). |
| NFR-3 | **Performance — dashboard:** status refresh every 5 s; batch refresh configurable (`dashboard.batchRefreshSec`, non-positive falls back to 5 s). | UI polling matches config. |
| NFR-4 | **Security — secrets in logs:** passwords must never appear in logs, audit data, or dashboard payloads. | `PSWD`, `password`, `authorization` keys are redacted to `[REDACTED]` in audit records; bridge logs mask the password field. |
| NFR-5 | **Security — dashboard session cookie:** `goplc_dashboard_session` cookie must be `HttpOnly`, `SameSite=Lax`, and `Secure` when `DASHBOARD_COOKIE_SECURE=1`; TTL 8 h. | Inspect cookie attributes after login. |
| NFR-6 | **Security — constant-time comparisons:** dashboard password and CSRF checks use constant-time comparison. | Code review. |
| NFR-7 | **Security — CSRF on mutations:** `IPCCompleteBatch` and dashboard logout require the `X-CSRF-Token` header. | Mutations without the token return 403. |
| NFR-8 | **Reliability — reconnection:** the OPC UA client shall reconnect with exponential backoff from 1 s doubling to 30 s. | Kill a PLC server and confirm reconnection without operator action. |
| NFR-9 | **Reliability — heartbeat:** the client shall write `St_IPCConnected=true` and increment `St_HB` at 1 Hz; PLCs treat a stalled heartbeat as IPC offline. | Observe `St_HB` incrementing; stop the IPC server and observe `St_IPCConnected=false`. |
| NFR-10 | **Auditability — hash chain:** audit entries shall be chained via SHA-256 over previous hash. | Each audit entry carries `previous_hash` and `entry_hash`; the chain is verifiable. |
| NFR-11 | **Auditability — WAL persistence:** the audit database uses SQLite WAL with `busy_timeout=5000` and `SetMaxOpenConns(1)`. | `data/ipc-audit.db` and `-wal` file exist after activity. |
| NFR-12 | **Logging — daily rotation:** logs write to `applogs/YYYY-MM-DD.ipc.log`, rotated on calendar date change. | Run across a date boundary or set the clock; a new file appears. |
| NFR-13 | **Logging — ring buffer:** the dashboard log buffer retains the last 500 entries. | `/logs` returns ≤ 500 entries. |
| NFR-14 | **Configuration — no rebuild:** remote server URL, printers, label root, audit DB/timezone, dashboard refresh, and PLC endpoints are configurable via YAML. | Edit `config/ipc.yaml` and restart; behavior changes without code changes. |
| NFR-15 | **Maintainability — single contract:** the mailbox tag table lives once in `shared/mailbox` and both sides consume it. | Both `plc-simulator` and `ipc-server` import `shared/mailbox`. |
| NFR-16 | **Compatibility — HTTP field aliases:** HTTP handlers tolerate common key spellings (`PLCID`/`plcId`/`plc_id`/`plcid`, `BC2D`/`bc2d`, `PSWD`/`pswd`/`password`, etc.). | Send any accepted alias and confirm the operation succeeds. |

---

## 4. System Structure

### 4.1 Module Map

```
ipc-server/
├── cmd/ipc/
│   ├── main.go                 # flags, config load, wiring, startup
│   ├── routes.go               # newMux() route table
│   ├── audit_middleware.go     # auditIPC() request/response audit wrapper
│   ├── legacy_opcua.go         # legacy OPC UA server (build tag legacy_ipc_opcua_server)
│   └── legacy_opcua_stub.go    # no-op stub (default build)
├── internal/
│   ├── ipccore/
│   │   ├── types.go            # Request, Result, NormalizeOperator
│   │   └── core.go             # Core: all IPC operations (process-wide singleton)
│   ├── handlers/
│   │   ├── http.go             # HTTP IPC handlers (Login … CompleteBatch)
│   │   ├── result.go           # writeResult, asString helpers
│   │   ├── status.go           # /api/status + server state globals
│   │   ├── opcua_server.go     # legacy OPC UA server (build-tagged)
│   │   ├── opcua_dispatch.go   # legacy command dispatch
│   │   ├── result_legacy_opcua.go
│   │   └── opcua_dispatch.go
│   ├── opcuaclient/
│   │   ├── manager.go          # Manager: per-PLC connections, handoffToM2
│   │   ├── connection.go       # UA client, subscriptions, strobe loop, heartbeat
│   │   ├── dispatch.go         # mailbox request → Core mapping, response writing
│   │   └── values.go           # tag value coercion
│   ├── bridge/bridge.go        # Loftware REST forwarding + printer lookup
│   ├── session/session.go      # per-PLC session store (in-memory)
│   ├── batches/store.go        # batch manifest/summary/detail (LabelDL)
│   ├── verification/
│   │   ├── lbl.go              # ParseLBL (.lbl → label codes)
│   │   └── store.go            # verification ledger store
│   ├── downloader/downloader.go# label file downloader
│   ├── audit/
│   │   ├── audit.go            # facade (Record, PLC(), Export)
│   │   └── store.go            # SQLite hash-chained store
│   ├── printer/printer.go      # printer client (currently log-only stub)
│   ├── webui/
│   │   ├── webui.go            # dashboard page, static, /logs, /logs/stream (SSE)
│   │   ├── auth.go             # dashboard login/session/CSRF
│   │   ├── audit.go            # /api/audit + export handlers
│   │   └── static/
│   │       ├── index.html      # dashboard shell
│   │       ├── app.js          # frontend logic
│   │       └── style.css       # dashboard theme
│   └── logx/logx.go            # structured log facade over shared/logging
├── config/                      # (config lives at repo root: config/ipc.yaml)
├── applogs/                    # daily log files
└── bin/ipcserver               # built binary
```

### 4.2 Dependency Graph

```mermaid
flowchart TD
    MAIN["cmd/ipc main.go"] --> BRIDGE["internal/bridge"]
    MAIN --> AUDIT["internal/audit"]
    MAIN --> WEBUI["internal/webui"]
    MAIN --> OC["internal/opcuaclient"]
    MAIN --> MUX["routes.go"]
    MUX --> HANDLERS["internal/handlers"]
    MUX --> WEBUI
    HANDLERS --> CORE["internal/ipccore.Core"]
    OC --> CORE
    CORE --> BRIDGE
    CORE --> DL["internal/downloader"]
    CORE --> BAT["internal/batches"]
    CORE --> VER["internal/verification"]
    CORE --> SESS["internal/session"]
    CORE --> PRT["internal/printer"]
    CORE --> LOGX["internal/logx"]
    BRIDGE --> CFG["shared/config"]
    OC --> MB["shared/mailbox"]
    WEBUI --> AUDIT
    WEBUI --> LOGX
    LOGX --> LOGGING["shared/logging"]
```

### 4.3 Configuration

#### 4.3.1 Command-line flags (`cmd/ipc/main.go`)

| Flag | Default | Purpose |
|---|---|---|
| `-config` | `config/ipc.yaml` | YAML config path |
| `-port` | `0` (no override) | HTTP port; effective = flag if non-zero → `cfg.Port` → `8082` |
| `-log-dir` | `applogs` | Daily log directory (both IPC and PLC servers) |

#### 4.3.2 YAML config (`config/ipc.yaml`, struct `IPCConfig` in `shared/config`)

```yaml
port: 8082
opcua:
  port: 4842                    # legacy IPC OPC UA server (build-tag only)
  namespace: "urn:goplc:plc"    # mailbox namespace URI; empty → shared/mailbox default
plcs:
  - id: plc.M1
    endpoint: "opc.tcp://localhost:4840"
    name: "Production Line 1"
    pollRate: 200               # ms; OPC UA publish interval / strobe poll
    enabled: true
  - id: plc.M2
    endpoint: "opc.tcp://localhost:4841"
    name: "Production Line 2"
    pollRate: 200
    enabled: true
remoteServer:
  url: "http://localhost:8090/api"
  auth:
    username: ""                # optional Basic auth forwarded to Loftware
    password: ""
printers:                       # workstation → printer address
  "51": "192.168.1.51:9100"
  "52": "192.168.1.52:9100"
labels:
  root: "LabelDL"               # label file + manifest root
audit:
  database: "data/ipc-audit.db" # SQLite path
  timezone: "Asia/Singapore"    # audit timestamp timezone
  adminUser: ""                 # dashboard admin; default "admin"
  adminPassword: ""             # default "password"
dashboard:
  batchRefreshSec: 5            # Batch Management polling interval
```

#### 4.3.3 Environment variables

| Variable | Effect |
|---|---|
| `IPC_BASE_URL` | Base URL used by the *PLC client* (`httpIPC`) to reach the IPC server (default `http://localhost:8082`). Read by `plc-simulator`, not the IPC server. |
| `DASHBOARD_COOKIE_SECURE` | When `"1"`, dashboard session cookies get the `Secure` flag. |

### 4.4 Startup Sequence (`cmd/ipc/main.go`)

1. Parse flags; create daily log writer (`logging.NewDailyFileWriter(logDir, "ipc")`); route both `log` and `logx` to `io.MultiWriter(os.Stdout, dailyLog)`.
2. Load `IPCConfig` via `config.LoadIPCConfig`.
3. `bridge.Configure(cfg)` — store process-wide config.
4. `audit.Configure(cfg.Audit)` — open SQLite audit store.
5. `webui.ConfigureAdmin(cfg.Audit.AdminUser, cfg.Audit.AdminPassword)`.
6. `startLegacyOPCUAServer(cfg)` — no-op unless build-tagged.
7. `opcuaclient.NewManager(cfg)` → `Start()` (one goroutine per enabled PLC); `handlers.SetPLCStatusProvider(oc)`; `handlers.SetDashboardRefresh(...)`.
8. Resolve port, `net.Listen`, `handlers.SetServerState("running")`, `http.Serve(ln, newMux())`.

---

## 5. Communication Mechanisms

### 5.1 HTTP REST IPC API

#### 5.1.1 Route table (`cmd/ipc/routes.go`)

| Method | Path | Handler | Auth | Audit |
|---|---|---|---|---|
| GET | `/health` | `handlers.Health` | public | — |
| GET | `/api/status` | `handlers.Status` | public | — |
| POST | `/ipc/IPCLogin` | `handlers.Login` | public | `auditIPC` |
| POST | `/ipc/IPCLogout` | `handlers.Logout` | public | `auditIPC` |
| POST | `/ipc/IPCAcknowledgeCompletion` | `handlers.AcknowledgeCompletion` | public | `auditIPC` (event `M2_ACK_COMPLETION`) |
| POST | `/ipc/IPCSelectOBD` | `handlers.SelectOBD` | public | `auditIPC` |
| POST | `/ipc/IPCPrintSample` | `handlers.PrintSample` | public | `auditIPC` |
| POST | `/ipc/IPCConfirmSample` | `handlers.ConfirmSample` | public | `auditIPC` |
| POST | `/ipc/IPCClearLine` | `handlers.ClearLine` | public | `auditIPC` |
| POST | `/ipc/IPCPreparePrint` | `handlers.PreparePrint` | public | `auditIPC` |
| POST | `/ipc/IPCVerifyLabel` | `handlers.VerifyLabel` | public | `auditIPC` |
| POST | `/ipc/IPCLabelApplied` | `handlers.LabelApplied` | public | `auditIPC` |
| POST | `/ipc/IPCPrintRequest` | `handlers.PrintRequest` | public | `auditIPC` |
| POST | `/ipc/IPCCompleteBatch` | `handlers.CompleteBatch` | session + CSRF (`RequireMutation`) | `auditIPC` |
| GET | `/api/batches` | `handlers.Batches` | session (`RequireAuth`) | — |
| GET | `/api/batches/detail` | `handlers.BatchDetail` | session | — |
| GET | `/api/audit` | `webui.Audit` | session | — |
| GET | `/api/audit/export` | `webui.AuditExport` | session | records `EXPORT` |
| POST | `/api/auth/login` | `webui.DashboardLogin` | public | records `LOGIN` |
| GET | `/api/auth/me` | `webui.DashboardMe` | cookie (no wrapper) | — |
| POST | `/api/auth/logout` | `webui.DashboardLogout` | cookie + CSRF | records `LOGOUT` |
| GET | `/` | `webui.Dashboard` | public | — |
| GET | `/static/` | `webui.Static` | public | — |
| GET | `/logs` | `webui.Logs` | session | — |
| GET | `/logs/stream` | `webui.LogsStream` | session (SSE) | — |

#### 5.1.2 Response envelope

All `/ipc/*` responses use the shape below (`writeResult`, `internal/handlers/result.go`), with HTTP status from `Result.HTTPStatus` (default 200):

```json
{ "success": true, "message": "...", ...operation data }
```

#### 5.1.3 Accepted request fields and behavior per operation

Field lookup is case/alias tolerant (e.g., `asString(payload, "PLCID", "plcId", "plc_id", "plcid")`).

| Operation | Accepted fields | Behavior | Response data |
|---|---|---|---|
| `IPCLogin` | `USER`, `PSWD`, `PLCID` | 400 if missing. Appends `@its.jnj.com` if absent. Forwards `JnJLogin`. On success creates session (operator = uppercased, suffix-stripped). | — |
| `IPCLogout` | `PLCID` | Deletes session; no remote call. | — |
| `IPCAcknowledgeCompletion` | `PLCID` | 403 unless `PLCID == "plc.M2"`; requires session. | — |
| `IPCSelectOBD` | `PLCID`, `OBD`, `WKST` | 400 if OBD empty. Forwards `JnJSearchOBD` `{OPERATOR, OBD, WKST?}`; stores on session. | — |
| `IPCPrintSample` | `PLCID` | Requires WKST+OBD. Forwards `JnJGetSampleLabel`; sends `printstream` to printer. Returns `"sample label printed"` (or `"sample label print failed"` with 200). | — |
| `IPCConfirmSample` | `PLCID` | Sets `SampleConfirmed=true`; local only. | `{"sample_confirmed": true}` |
| `IPCClearLine` | `PLCID` | Requires OBD. Forwards `JnJConfirmClearance`; stores `ClearID`. | `{"clear_id": ...}` |
| `IPCPreparePrint` | `PLCID`, `MAT`, `LOT`, `QTY` | Forwards `JnJGenerateLabels`; downloads labels; writes manifest; runs internal `PrepareVerify`; sets active batch + session. | `{"bcid": ...}` |
| `IPCPrepareVerify` | `PLCID`, `OBD`, `BCID`, `MAT`, `LOT` | Reads `<BCID>.lbl`, builds `<BCID>.labels.json`. (No HTTP route; invoked internally by PreparePrint and over mailbox `OpPreparePrint`.) | — |
| `IPCPrintRequest` | `PLCID`, `FLAG` (int) | Sends `label-<seq>.prn` to printer; tracks print; updates session counters. | `{"seq", "labelCode", "labelsPrinted", "labelsTotal", "complete"}` |
| `IPCLabelApplied` | `PLCID` | Records apply via `ApplyNext`. | `{"labelCode": ...}` |
| `IPCVerifyLabel` | `PLCID`, `BC2D` | Requires active batch. Logs `IPCVerifyCalled`. Verifies against ledger. | — |
| `IPCCompleteBatch` | `OBD`, `BCID` | Requires dashboard auth + CSRF. Forwards `JnJConfirmCompletion`; deletes batch dir on success. | `{"synced", "total"}` |

### 5.2 OPC UA Mailbox Protocol

#### 5.2.1 Namespace and node layout

- Namespace URI: `urn:goplc:plc` (`shared/mailbox` `NamespaceURI`). The client discovers its index from the server's namespace array at connect time.
- The PLC-side OPC UA servers (`plc-simulator/internal/opcua/server.go`) expose an object node `Machine` (string NodeID `nsIndex:"Machine"`) under the Objects folder (`i=85`); every mailbox tag is a VariableNode with string NodeID `nsIndex:"<TagName>"`.
- Endpoints: M1 `opc.tcp://localhost:4840`, M2 `opc.tcp://localhost:4841`.

#### 5.2.2 Tag registry (`shared/mailbox/mailbox.go`)

Data types: `bool`, `uint16`, `uint32`, `int16`, `int32`, `string`. String tags carry a `MaxBytes` limit; the client truncates on write.

**Request tags — PLC writes, IPC client reads:**

| Tag | Type | MaxBytes | Purpose |
|---|---|---|---|
| `Req_Strobe` | bool | — | Request pending (rising edge triggers execution) |
| `Req_Code` | uint16 | — | Command/operation code |
| `Req_Seq` | uint32 | — | Request sequence number |
| `Req_PlcID` | string | 8 | `plc.M1` / `plc.M2` |
| `Req_User` | string | 32 | Operator |
| `Req_Password` | string | 32 | Password (never logged) |
| `Req_OBD` | string | 32 | Order |
| `Req_Wkst` | string | 8 | Workstation |
| `Req_MAT` | string | 16 | Material |
| `Req_LOT` | string | 16 | Lot |
| `Req_Qty` | int32 | — | Quantity |
| `Req_Flag` | int16 | — | Reprint flag (PrintRequest) |
| `Req_BC2D` | string | 64 | Barcode content (VerifyLabel) |
| `Req_BCID` | string | 32 | Batch card ID |

**Response tags — IPC client writes, PLC reads:**

| Tag | Type | Purpose |
|---|---|---|
| `Resp_Seq` | uint32 | Echoes request sequence (correlation) |
| `Resp_Success` | bool | Operation result |
| `Resp_Code` | uint16 | Error code |
| `Resp_Message` | string (128) | Result message |
| `Resp_BCID` | string (32) | PreparePrint result |
| `Resp_ClearID` | string (32) | ClearLine result |
| `Resp_LabelCode` | string (64) | PrintRequest result code |
| `Resp_SeqNo` | uint16 | PrintRequest sequence |
| `Resp_LabelsPrinted` | uint32 | PrintRequest count |
| `Resp_LabelsTotal` | uint32 | PrintRequest total |
| `Resp_Complete` | bool | Batch complete flag |

**IPC-owned state tags — IPC client writes, PLC reads:**

`St_Operator` (32), `St_Workstation` (8), `St_OBD` (32), `St_BCID` (32), `St_MAT` (16), `St_LOT` (16), `St_Qty` (int32), `St_LabelsPrinted` (int32), `St_LabelsTotal` (int32), `St_ClearID` (32), `St_SampleConfirmed` (bool), `St_HB` (uint32, 1 Hz heartbeat), `St_IPCConnected` (bool).

**PLC-owned state tags — PLC writes, IPC client reads:**

`St_State` (string 32), `St_Running` (bool), `St_Robot` (string 16), `St_BoxCount` (int32), `St_Applied` (int32), `St_Scanned` (int32), `St_Passed` (int32), `St_Rejected` (int32), `St_PrinterLabelReady` (bool), `St_Fault` (string 32).

#### 5.2.3 Command codes (`Req_Code`)

| Code | Name | Maps to |
|---|---|---|
| 1 | `OpLogin` | Core.Login |
| 2 | `OpLogout` | Core.Logout |
| 3 | `OpSelectOBD` | Core.SelectOBD |
| 4 | `OpPrintSample` | Core.PrintSample |
| 5 | `OpConfirmSample` | Core.ConfirmSample |
| 6 | `OpClearLine` | Core.LineClear |
| 7 | `OpPreparePrint` | Core.PreparePrint (+ `handoffToM2`) |
| 8 | `OpPrintRequest` | Core.PrintRequest |
| 9 | `OpLabelApplied` | Core.LabelApplied |
| 10 | `OpVerifyLabel` | Core.VerifyLabel |
| 11 | `OpCompleteBatch` | Core.CompleteBatch |
| 12 | `OpAcknowledgeCompletion` | Core.AcknowledgeCompletion |

#### 5.2.4 Error codes (`Resp_Code`)

| Code | Meaning |
|---|---|
| 0 | Success (`ErrSuccess`) |
| 400 | Invalid request (`ErrInvalid`) |
| 401 | Login required / failed (`ErrLogin`) |
| 403 | Not permitted (`ErrNotPermitted`) |
| 404 | Not found (`ErrNotFound`) |
| 409 | Conflict (`ErrConflict`) |
| 502 | Upstream / remote failure (`ErrUpstream`) |

#### 5.2.5 Mailbox handshake (sequence)

```mermaid
sequenceDiagram
    participant Engine as PLC Engine (MailboxIPC)
    participant Tags as OPC UA Server (mailbox tags)
    participant IPC as IPC Server (opcuaclient)

    Engine->>Tags: write Req_* args + Req_Code + Req_Seq=N
    Engine->>Tags: raise Req_Strobe = true
    IPC->>Tags: monitor Req_Strobe / Req_Seq (200 ms publish)
    IPC->>IPC: rising edge detected → snapshot Req_* tags
    IPC->>IPC: buildRequest → ipccore.Core.<Op>
    IPC->>Tags: write Resp_Seq=N, Resp_Success, Resp_Code, Resp_Message, data tags
    loop until Resp_Seq == N
        Engine->>Tags: poll Resp_Seq (every 25 ms, 5 s timeout)
    end
    Engine->>Tags: clear Req_Strobe = false
    Engine->>Engine: read Resp_* → IPCResult.Data
```

**Timing constants:**

| Parameter | Value | Where |
|---|---|---|
| IPC publish/poll interval | PLC `pollRate` ms (default 200) | `opcuaclient` |
| PLC response poll | 25 ms (`mailPollInterval`) | `plc-simulator/internal/opcua/mailbox.go` |
| Mailbox timeout | 5 s (`mailTimeout`) | same |
| Heartbeat | 1 Hz (`St_HB`), 1 s | `opcuaclient/connection.go` |

**One-in-flight invariant:** the engine's `MailboxIPC` holds a mutex — at most one outstanding request per PLC.

**Strobe semantics / pacing constraint:** execution triggers on the **rising edge** of `Req_Strobe`. If the engine clears and re-raises the strobe within one publish interval (~200 ms), the edge can be coalesced away and the op times out. Automated drivers must pace like an operator (~700 ms between ops) so the falling edge is observed before the next raise.

#### 5.2.6 OPC UA client internals (`internal/opcuaclient`)

- **Manager** (`manager.go`): created per config; `Start()` spawns one goroutine per enabled PLC with non-empty endpoint; `Stop()` cancels the context. `handoffToM2()` (after M1 `OpPreparePrint` success) reads the M1 session and writes `St_OBD`, `St_BCID`, `St_MAT`, `St_LOT`, `St_Qty` to M2's connection (3 s timeout) — the M1→M2 batch mirror. `Status()` returns `[]PLCStatus{ID, Name, Endpoint, Connected}`.
- **Connection** (`connection.go`): client with application name `goplc-ipc`, session `goplc-ipc-<plcID>`, connect timeout 5000 ms, insecure skip verify. On connect: discover namespace index → build node map for all `mailbox.TagsByName` → create subscription (publish interval = max(pollRate, 50 ms), keep-alive 30, lifetime 90) → monitored items on `Req_Strobe` (handle 1001) and `Req_Seq` (handle 1002), sampling 100 ms, queue 1, DiscardOldest → initialize edges (a stale high strobe never re-executes) → write `St_IPCConnected=true` → spawn heartbeat (1 Hz `St_HB`) and worker. Reconnect with exponential backoff 1 s → 30 s.
- **Dispatch** (`dispatch.go`): `buildRequest` maps the Req_* snapshot to `ipccore.Request` (warns on `Req_PlcID` mismatch); `dispatch` wraps the core call with `PLC_REQUEST`/`PLC_RESPONSE` audit events; `respCode` maps HTTP status → mailbox error code; `writeResponse` writes `Resp_*` tags (data key mapping: `bcid→Resp_BCID`, `clear_id→Resp_ClearID`, `labelCode→Resp_LabelCode`, `seq→Resp_SeqNo`, `labelsPrinted→Resp_LabelsPrinted`, `labelsTotal→Resp_LabelsTotal`, `complete→Resp_Complete`); `addSessionState` refreshes the IPC-owned `St_*` tags from the session store.
- **Values** (`values.go`): string tags trimmed of trailing whitespace/NUL; numeric coercion across all int/uint/float widths; `coerce` converts to declared type and truncates strings to `MaxBytes`.

### 5.3 Bridge to Loftware (`internal/bridge/bridge.go`)

- `Forward(endpoint, body)` POSTs to `strings.TrimRight(cfg.RemoteServer.URL, "/") + "/" + endpoint` with `Content-Type: application/json`, Basic auth when configured, 10 s client timeout. Logs `BRIDGE -> POST <url>`, `BRIDGE payload: <MaskSensitive>`, `BRIDGE <- <status> <body>`.
- Records `LOFTWARE_REQUEST` / `LOFTWARE_RESPONSE` audit events (success = 2xx or JSON `success:true`).
- Loftware endpoints used: `JnJLogin`, `JnJSearchOBD`, `JnJGetSampleLabel`, `JnJConfirmClearance`, `JnJGenerateLabels`, `JnJConfirmCompletion`.
- `LabelRoot()`: `cfg.Labels.Root` or `"LabelDL"`.
- `PrinterAddress(workstation)`: lookup in the `printers` map.
- `MaskSensitive(body)`: masks the `PSWD` field, keeping the first and last 2 characters.

### 5.4 Dashboard API and Authentication

#### 5.4.1 Authentication model (`internal/webui/auth.go`)

- Credentials: default `admin` / `password`; overridable via `audit.adminUser` / `audit.adminPassword` in `config/ipc.yaml`.
- Login flow (`POST /api/auth/login`, body `{"USER","PSWD"}`):
  1. Local admin fast-path — constant-time compare; success without any remote call.
  2. Otherwise forward to Loftware `JnJLogin` (appending `@its.jnj.com` when absent). Remote failure → 502 `"failed to reach Loftware"`; bad JSON → 502 `"invalid Loftware response"`; `success != true` → HTTP 401 (or remote 4xx) with remote message.
  3. On success, create a session token + CSRF token (32 random bytes, base64url); store keyed by token with operator = uppercased, suffix-stripped username.
  4. Set cookie `goplc_dashboard_session`: `HttpOnly`, `SameSite=Lax`, `Secure` iff `DASHBOARD_COOKIE_SECURE=1`, `MaxAge=28800` (8 h).
- `GET /api/auth/me` returns `{"success":true,"operator":...,"csrf_token":...}` or 401.
- `POST /api/auth/logout` (CSRF-protected) deletes the session, clears the cookie, records `LOGOUT`.
- `RequireAuth` wraps read endpoints → 401 `{"success":false,"message":"login required"}`.
- `RequireMutation` (session + `X-CSRF-Token` constant-time match) wraps `IPCCompleteBatch` and logout → 403 on mismatch.

#### 5.4.2 Log streaming endpoints (`internal/webui/webui.go`)

- `GET /logs` → JSON array of buffered log entries (max 500).
- `GET /logs/stream` → Server-Sent Events: `event: init` with the full buffer, then `event: log` per new entry; requires an `http.Flusher`; loop ends on client disconnect.
- Entry shape: `{"timestamp": RFC3339, "level": "INFO"|"ERROR"|"DEBUG"|"WARN", "message": ..., "source": ...(omitempty)}`.
- **Note:** these endpoints exist and are auth-protected but are currently **not consumed by the dashboard frontend** (no Logs/Sessions tab).

### 5.5 Audit Pipeline

- Middleware `auditIPC` (`cmd/ipc/audit_middleware.go`) buffers the request body and response, generates a correlation ID `ipc-<timestamp>`, records `PLC_REQUEST` (source from `PLCID`: `PLC M1`/`PLC M2`/`PLC`), calls the handler, then records `PLC_RESPONSE` (source `IPC`) with body, HTTP status, and success (JSON `success` field takes precedence).
- `IPCAcknowledgeCompletion` is audited as event `M2_ACK_COMPLETION`, source `PLC M2`.
- Bridge calls record `LOFTWARE_REQUEST` / `LOFTWARE_RESPONSE`.
- Dashboard auth records `LOGIN`, `LOGOUT`, and exports record `EXPORT`.
- Hash chain: each entry's `entry_hash` is SHA-256 over `timestamp|event_type|source|target|operator|endpoint|correlation_id|data|http_status|success|details|previous_hash`; `previous_hash` is the previous row's hash. Missing correlation auto-generated as `audit-<unixnano>`.
- Secrets are redacted: JSON keys `password`/`pswd`/`authorization` (case-insensitive) replaced with `[REDACTED]`.

---

## 6. User Interface (Dashboard)

### 6.1 General

The dashboard is an embedded single-page UI served at `/` on the IPC server port. Static assets (`index.html`, `style.css`, `app.js`) are embedded via `//go:embed static`. The header shows a red-dot title **IPC Server** and a hard-coded port label **Port 8082** (currently fixed regardless of the configured/overridden port).

Frontend cache-busting convention: every `app.js` change must bump `/static/app.js?v=N` in `index.html` (current: `?v=8`; CSS: `/static/style.css?v=7`).

### 6.2 Layout and Theme

The dashboard uses an Airbnb-style light theme (distinct from the PLC HMI's cream/monospace theme):

| CSS variable | Value |
|---|---|
| `--primary` | `#ff385c` |
| `--primary-active` | `#e00b41` |
| `--primary-disabled` | `#ffd1da` |
| `--ink` / `--body` | `#222222` / `#3f3f3f` |
| `--muted` / `--muted-soft` | `#6a6a6a` / `#929292` |
| `--hairline` / `--hairline-soft` | `#dddddd` / `#ebebeb` |
| `--surface-soft` / `--surface-strong` | `#f7f7f7` / `#f2f2f2` |
| `--canvas` | `#ffffff` |
| `--error` | `#c13515` |
| `--success` / `--success-bg` | `#067647` / `#ecfdf3` |
| `--warn` / `--warn-bg` | `#b45309` / `#fffbeb` |
| `--font` | `'Airbnb Cereal VF', Circular, -apple-system, system-ui, Roboto, 'Helvetica Neue', sans-serif` |
| `--mono` | `'SF Mono', ui-monospace, Menlo, Consolas, monospace` |
| `--shadow` | `rgba(0,0,0,0.02) 0 0 0 1px, rgba(0,0,0,0.04) 0 2px 6px, rgba(0,0,0,0.1) 0 4px 8px` |

- Layout: flex column, `height: 100vh`; header with hairline bottom border; 24px margins.
- Panels: white, 1px hairline border, `border-radius: 14px`, soft shadow.
- Responsive: ≤900px landing stacks vertically; ≤700px audit container shrinks with horizontal-scroll table (`min-width: 900px`).

### 6.3 Tabs

| Tab | data-tab | Visible before login | After login |
|---|---|---|---|
| Landing Page | `landing` | Yes (active) | Yes |
| Batch Management | `batches` | No | Yes |
| Audit Log | `audit` | No | Yes |

Tab bar: 16px/600 labels; `.active` gets ink color and a 2px primary-red bottom border; `.disabled` hairline.

### 6.4 Landing Page (`#tab-landing`)

Two panels side by side (`.landing-container`, gap 16px):

**System Status** (`.status-panel`, flex 1) — three `.status-item` rows, each with a `.status-dot` (10px circle; green with success ring when `data-state="on"`, gray when `off`) and `.status-value`:

| Element | Label | Value source |
|---|---|---|
| `#status-server` | Server Status | `status` from `/api/status`: `Running` / `Starting` / raw / `Unreachable` on fetch failure |
| `#status-m1` | PLC M1 | `Connected · <name>` or `Disconnected` |
| `#status-m2` | PLC M2 | `Connected · <name>` or `Disconnected` |

**Login** (`.login-panel`, fixed `width: 340px`):
- `#loginUser` (text input, placeholder `abheek`), `#loginPass` (password input), `#loginBtn` (primary red, full width), `#loginError`.
- On success the bar is replaced by `.logged-in` "Logged in as **OPERATOR**" + `#logoutBtn`.

Status JSON (`/api/status`): `{"status": "starting"|"running", "started_at": RFC3339, "batch_refresh_sec": int, "plcs": [{"id","name","endpoint","connected"}]}`. Polled every 5000 ms.

### 6.5 Batch Management (`#tab-batches`)

Container mirrors panel styling. Header "Batch Cards" + `#batch-count` ("N found"). A generated `table.batches-table` with:

| Column | Source |
|---|---|
| (expand) | `+`/`-` toggle button, `data-key="OBD\|BCID"` |
| OBD | `batch.obd` |
| BCID | `batch.bcid` (class `bcid` — red, 600, mono) |
| MAT | `batch.mat` |
| LOT | `batch.lot` |
| QTY | `batch.quantity` |
| Files | `batch.downloaded_files` |
| Printed | `batch.labels_printed` (class `num` — green mono) |
| Applied | `batch.labels_applied` or 0 (class `num`) |
| Verified | `batch.labels_verified + '/' + batch.labels_total` (class `num`) |
| Status | Badge `Verified` (`.badge-complete`) when `labels_total>0 && labels_verified>=labels_total`, else `In Progress` (`.badge-progress`) |
| Close | `Confirm & Close` button, disabled when `labels_verified === 0` |

**Expandable detail:** each row can expand (via `+`) into a `.batch-detail-row` with a nested `table.batch-detail-table`:

| Column | Source |
|---|---|
| Seq | `detail.seq` |
| BC2D | `detail.label_code` |
| Prints | `detail.prints` |
| Print Times | `detail.print_timestamps` (joined, `formatTs`) or `---` |
| Applied | `detail.applied` |
| Applied At | `detail.applied_at` (joined) or `---` |
| Verified | `detail.verified` → badge Yes/No |
| Verified At | `detail.verified_at` (`formatTs`) or `---` |

Detail is fetched lazily from `/api/batches/detail?obd=...&bcid=...`; previously-expanded rows are refetched on list refresh.

**Confirm & Close:** posts `/ipc/IPCCompleteBatch` with `{OBD, BCID}` + `X-CSRF-Token`. On success reloads the list. On failure a modal overlay `#confirm-dialog-overlay` (z-index 1000, click-outside closes) shows title "✖ Confirm & Close Failed", the server message, and a details block enumerating every key of `server_response` (excluding `success`/`message`). Network failure shows `'Network error, try again'`.

### 6.6 Audit Log (`#tab-audit`)

**Toolbar** (`.audit-toolbar`):
- `#audit-from`, `#audit-to` (date inputs, default today)
- `#audit-event` (select): `All events`, `LOGIN`, `LOGOUT`, `PLC_REQUEST`, `PLC_RESPONSE`, `LOFTWARE_REQUEST`, `LOFTWARE_RESPONSE`, `M2_ACK_COMPLETION`
- `#audit-target` (select): `All targets`, `PLC M1`, `PLC M2`, `IPC`, `LOFTWARE`
- `#audit-filter` (Filter button)
- `#audit-export` (Export .alog, `.btn-success` green)

**Table** `table.audit-table` columns:

`ID | Timestamp | Event | Source | Target | Operator | Endpoint | Data | HTTP | Success | Details`

- Timestamp cell class `audit-ts` (mono, muted).
- Data cell class `audit-data`, truncated to 80 chars.
- Status pill via `auditStatus(e)`: `PLC_REQUEST` → `RECEIVED`, `LOFTWARE_REQUEST` → `SENT`, responses → `PASS`/`FAIL` from `e.success`.
- HTTP column shows `e.http_status` or `—`.
- **Row click** toggles a hidden `.audit-detail` row (colspan 11) showing `Correlation: e.correlation_id`, full `Data` in `<code>` (mono, `word-break: break-all`), and `Hash: e.entry_hash`.
- Footer: `#audit-count` ("N loaded" / "Failed to load"), `#audit-empty` ("No audit entries"), `#audit-more` ("Load 500 more", shown only while `has_more`).

**Pagination:** server returns 500 rows per page via `before_id` cursor. "Load 500 more" appends the next page.

**Export:** navigates to `/api/audit/export?from&to[&event_type&target]` (pagination stripped). Server responds with `text/plain`, `Content-Disposition: attachment; filename="ipc_audit_YYYY-MM-DD.alog"`, header `IPC AUDIT LOG / Timezone: ... / From: ... / To: ...`, and lines formatted as:

```text
<timestamp> | <event_type> | <source> -> <target> | OPERATOR=<op> | ENDPOINT=<ep> | SUCCESS=<bool> | CORRELATION=<id>
  data=<payload>
  details=<details>
```

Successful export records an `EXPORT` audit event.

### 6.7 Frontend Data Flow (`static/app.js`)

| Purpose | Endpoint | Method | Frequency |
|---|---|---|---|
| Login | `/api/auth/login` | POST `{USER, PSWD}` | on click |
| Session check | `/api/auth/me` | GET | on load / after login |
| Logout | `/api/auth/logout` | POST + CSRF | on click |
| Landing status | `/api/status` | GET | immediate + every 5000 ms |
| Batch list | `/api/batches` | GET | on tab switch + `batchRefreshSec` (default 5 s), only when logged in and tab active |
| Batch detail | `/api/batches/detail?obd&bcid` | GET | on expand |
| Confirm & Close | `/ipc/IPCCompleteBatch` | POST `{OBD, BCID}` + CSRF | on click |
| Audit list | `/api/audit?...` | GET | tab switch / filter / load-more |
| Audit export | `/api/audit/export?...` | GET (navigation) | on click |

No WebSocket and no SSE are used by the dashboard frontend (the `/logs/stream` SSE endpoint is orphaned). Polling timers are cleared on logout.

### 6.8 Known UI Quirks

- Header port label is hard-coded to `Port 8082` (`index.html`), even if the effective port differs.
- Cache-busting versions must be bumped on every asset change; the automated test `auth_test.go` currently asserts an older `?v=5` and is stale relative to `?v=8`.
- The `/logs` and `/logs/stream` endpoints are registered and auth-protected but unused by the UI.

---

## 7. Data Stores

### 7.1 Sessions (`internal/session/session.go`) — in-memory

Map keyed by PLCID (`plc.M1`, `plc.M2`), mutex-protected.

`Session`: `Operator, OBD, WKST, BCID, ClearID, MAT, LOT, QTY string; SampleConfirmed bool; LabelsPrinted int; BatchComplete bool; LoginAt, LastSeen time.Time`.

- `Reset(plcID, s)` — fresh session (login).
- `Update(plcID, fn)` — mutate under lock, refresh `LastSeen`.
- `Delete`, `Keys`, `Sessions()` (deep copy).

### 7.2 Batches (`internal/batches/store.go`) — filesystem `LabelDL/<OBD>/<BCID>/`

Files:

- `batch.json` — `Manifest`: `{"obd","bcid","mat","lot","quantity","downloaded_at","downloaded_files":[]string}`. Written atomically (temp + rename) after path-segment validation (rejects `.`/`..`/absolute/backslash).
- `<BCID>.labels.json` — read-only view of the verification ledger.

API:

- `List(root) ([]Summary, error)` — sorted by `DownloadedAt`. `Summary`: `obd, bcid, mat, lot, quantity, downloaded_at, downloaded_files` (count), `labels_total, labels_printed, labels_applied, labels_verified, print_tracking` (always true).
- `Details(root, obd, bcid) ([]Detail, error)` — `Detail`: `seq, label_code, prints, print_timestamps[], applied, applied_at[], verified, verified_at(omitempty), verify_attempts[]`.
- `Remove(root, obd, bcid)` — delete the batch directory (used by `CompleteBatch` and prepare-rollback).

### 7.3 Verification ledger (`internal/verification`) — filesystem

- `.lbl` files: `ParseLBL(path)` reads lines, trims whitespace, keeps non-empty lines as label codes.
- `<BCID>.labels.json` — `Ledger{BCID, OBD, MAT, LOT, Labels[]LabelRecord}`. `LabelRecord{Seq, LabelCode, Prints[]time.Time, Applied[]time.Time, Verified[]VerifyAttempt}` with `HasPassed()` / `VerifiedAt()`.
- `Prepare(bcid, obd, mat, lot, codes)` — build ledger, atomic write.
- `Verify(bcid, obd, bc2d)` — match label code; already-passed → failed attempt `Reason:"already-verified"`; no match → `"BC2D %s not found"`; missing ledger → `"no verification data for BCID %s"`.
- `TrackPrint(bcid, obd, seq)` — append print timestamp.
- `ApplyNext(bcid, obd)` — first label printed-but-not-applied; returns its `LabelCode`.
- `CurrentSeq(bcid)` — max printed sequence (glob across OBD dirs).
- `VerifiedCodes(bcid, obd)` — all passed codes (feeds `completions`).
- `ResetPrintTracking(obd, bcid)` — delete ledger file.
- A package-level mutex serializes all ledger I/O.

### 7.4 Audit (`internal/audit`) — SQLite

- File: `data/ipc-audit.db` (configurable via `audit.database`); timezone `Asia/Singapore` (configurable); `PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`; `SetMaxOpenConns(1)`.
- Table `audit_entries`: `id` (PK AUTOINCREMENT), `timestamp`, `event_type`, `source`, `target`, `operator`, `endpoint`, `correlation_id`, `data`, `http_status`, `success`, `details`, `previous_hash`, `entry_hash`, `created_at`; indexes on `(timestamp,id)`, `event_type`, `target`.
- `List(beforeID, limit, from, to, eventType, target)` — limit clamped 1..500; `id < beforeID`; date bounds inclusive to the second; `ORDER BY id DESC`; returns `(entries, more, err)`.
- `Export(...)` — pages of 500.
- Legacy migration rebuilds the table from the old `request_data` schema and recomputes the hash chain.

### 7.5 Audit event types

| Event type | Produced by |
|---|---|
| `PLC_REQUEST` / `PLC_RESPONSE` | `auditIPC` middleware (all `/ipc/*`) |
| `M2_ACK_COMPLETION` | `IPCAcknowledgeCompletion` / legacy completebatch |
| `LOFTWARE_REQUEST` / `LOFTWARE_RESPONSE` | `bridge.Forward` |
| `LOGIN` / `LOGOUT` / `EXPORT` | dashboard auth / export |

Sources/targets: `PLC M1`, `PLC M2`, `PLC`, `IPC`, `LOFTWARE`, `DASHBOARD`.

---

## 8. Logging and Observability

### 8.1 Log sinks

- `internal/logx` wraps `shared/logging` — a ring buffer of the last **500** `Entry{Timestamp, Level, Message, Source}` records; levels `INFO/ERROR/DEBUG/WARN`.
- Both the standard `log` package and `logx` write to `io.MultiWriter(os.Stdout, dailyLog)`.
- Daily files: `applogs/YYYY-MM-DD.ipc.log` (`logging.NewDailyFileWriter`), recreated when the calendar date changes, `O_APPEND|O_CREATE|O_WRONLY` mode 0644.
- Console format: `[HH:MM:SS] LEVEL: message`.

### 8.2 Notable log lines

| Log line | Meaning |
|---|---|
| `LOGIN: appended @its.jnj.com to USER -> ...` | domain normalization |
| `LOGIN: session created key=... Operator=...` | session created |
| `SelectOBD: OBD=... WKST=... plcID=... operator=...` | OBD selection |
| `ClearLine: clear_id=... plcID=... operator=...` | line clearance |
| `PreparePrint: downloaded N files to ...` | label download |
| `PrepareVerify: loaded N label codes for BCID=... OBD=...` | ledger built |
| `PrintRequest: BCID=... seq=N/M labelCode=...` | per-label print |
| `IPCVerifyCalled {"BC2D":...,"OPERATOR":...}` | every verification request |
| `CompleteBatch: -> SERVER JnJConfirmCompletion: ...` | completion sync |
| `BRIDGE -> POST <url>` / `BRIDGE payload: ...` / `BRIDGE <- <status> <body>` | Loftware traffic (password masked) |
| `opcuaclient <id>: connected to <endpoint> (ns=N)` / `disconnected ... (retry in ...)` | UA client lifecycle |
| `opcuaclient: M2 batch handoff ok (obd=... bcid=...)` | M1→M2 mirror |

### 8.3 PLC-side visibility

The PLC-side OPC UA server logs `IPC [<id>] UA-TCP WRITE: <tag> = <value>` for every incoming IPC write except `St_HB`, and `St_IPCConnected` updates the engine's `ipcConnected` flag; a stalled `St_HB` (no change for 3 s) flips the flag to offline. (PLC-simulator behavior; referenced for observability.)

---

## 9. Appendices

### Appendix A — Full REST API Reference

#### A.1 IPC operations (`POST /ipc/*`)

All return `{success, message, ...data}`. Aliases accepted for keys (case-insensitive lookups over a key list).

**`/ipc/IPCLogin`**

```json
{"PLCID":"plc.M1","USER":"bob","PSWD":"secret"}
```

200 → `{"success":true,"message":"login successful"}`.

**`/ipc/IPCLogout`** — `{"PLCID":"plc.M1"}` → `{"success":true,"message":"logged out"}`.

**`/ipc/IPCAcknowledgeCompletion`** — `{"PLCID":"plc.M2"}` → `{"success":true,"message":"M2 completion acknowledgement accepted"}`. 403 for non-M2.

**`/ipc/IPCSelectOBD`** — `{"PLCID","OBD","WKST"?}` → `{"success":true,"message":"OBD selected"}`.

**`/ipc/IPCPrintSample`** — `{"PLCID"}` → `{"success":true,"message":"sample label printed"}` (or `"sample label print failed"`, HTTP 200).

**`/ipc/IPCConfirmSample`** — `{"PLCID"}` → `{"success":true,"message":"sample print confirmed","sample_confirmed":true}`.

**`/ipc/IPCClearLine`** — `{"PLCID"}` → `{"success":true,"message":"line cleared","clear_id":"..."}`.

**`/ipc/IPCPreparePrint`** — `{"PLCID","MAT","LOT","QTY"}` → `{"success":true,"message":"print prepared","bcid":"..."}`.

**`/ipc/IPCPrintRequest`** — `{"PLCID","FLAG"}` → `{"success":true,"message":"print job sent to WS <wkst>","seq":N,"labelCode":"...","labelsPrinted":N,"labelsTotal":N,"complete":bool}`.

**`/ipc/IPCLabelApplied`** — `{"PLCID"}` → `{"success":true,"message":"label apply recorded","labelCode":"..."}`.

**`/ipc/IPCVerifyLabel`** — `{"PLCID","BC2D"}` → `{"success":true,"message":"label verification accepted"}`. Empty BC2D → 400 `"no label code read"`.

**`/ipc/IPCCompleteBatch`** — `{"OBD","BCID"}` (+ CSRF) → `{"success":true,"message":"all verified labels synced","synced":N,"total":N}`; failure → `{"success":false,"message":"sync failed, try again","synced":0,"total":N,"server_response":{...}}`.

#### A.2 Status and health

- `GET /health` → `{"status":"ok"}`.
- `GET /api/status` → `{"status":"starting"|"running","started_at":"<RFC3339>","batch_refresh_sec":N,"plcs":[{"id","name","endpoint","connected"}]}`.

#### A.3 Dashboard API

- `POST /api/auth/login` `{"USER","PSWD"}` → `{"success":true,"message":"login successful"}` + `Set-Cookie: goplc_dashboard_session=...`.
- `GET /api/auth/me` → `{"success":true,"operator":"...","csrf_token":"..."}`.
- `POST /api/auth/logout` (CSRF) → `{"success":true,"message":"logged out"}`.
- `GET /api/batches` → `{"batches":[Summary...]}`.
- `GET /api/batches/detail?obd=&bcid=` → `{"obd","bcid","details":[Detail...]}`.
- `GET /api/audit?before_id&from&to&event_type&target` → `{"entries":[...],"has_more":bool,"next_before_id":int64}`.
- `GET /api/audit/export?from&to&event_type&target` → `text/plain` `.alog`.
- `GET /logs` → `[Entry...]`; `GET /logs/stream` → SSE.

### Appendix B — Mailbox Tag Tables

See [§5.2.2](#522-tag-registry-sharedmailboxmailboxgo) for the full registry. String limits: `Req_PlcID` 8, `Req_User` 32, `Req_Password` 32, `Req_OBD` 32, `Req_Wkst` 8, `Req_MAT` 16, `Req_LOT` 16, `Req_BC2D` 64, `Req_BCID` 32; `Resp_Message` 128, `Resp_BCID` 32, `Resp_ClearID` 32, `Resp_LabelCode` 64; `St_Operator` 32, `St_Workstation` 8, `St_OBD` 32, `St_BCID` 32, `St_MAT` 16, `St_LOT` 16, `St_ClearID` 32, `St_State` 32, `St_Robot` 16, `St_Fault` 32.

### Appendix C — Audit Export Format

```text
IPC AUDIT LOG
Timezone: Asia/Singapore
From: 2026-08-12
To: 2026-08-12

2026-08-12 10:00:00.000 | PLC_REQUEST | PLC M1 -> IPC | OPERATOR=BOB | ENDPOINT=IPCLogin | SUCCESS=true | CORRELATION=ipc-...
  data=<payload>
  details=<details>
```

### Appendix D — Source File Index

| Area | File |
|---|---|
| Entry point | `ipc-server/cmd/ipc/main.go` |
| Routes | `ipc-server/cmd/ipc/routes.go` |
| Audit middleware | `ipc-server/cmd/ipc/audit_middleware.go` |
| Core ops | `ipc-server/internal/ipccore/core.go`, `types.go` |
| HTTP handlers | `ipc-server/internal/handlers/http.go`, `result.go`, `status.go` |
| Legacy OPC UA server | `ipc-server/internal/handlers/opcua_server.go`, `opcua_dispatch.go` (build-tag) |
| OPC UA client | `ipc-server/internal/opcuaclient/{manager,connection,dispatch,values}.go` |
| Loftware bridge | `ipc-server/internal/bridge/bridge.go` |
| Sessions | `ipc-server/internal/session/session.go` |
| Batches | `ipc-server/internal/batches/store.go` |
| Verification | `ipc-server/internal/verification/{lbl,store}.go` |
| Downloader | `ipc-server/internal/downloader/downloader.go` |
| Audit | `ipc-server/internal/audit/{audit,store}.go` |
| Printer | `ipc-server/internal/printer/printer.go` |
| Dashboard backend | `ipc-server/internal/webui/{webui,auth,audit}.go` |
| Dashboard frontend | `ipc-server/internal/webui/static/{index.html,app.js,style.css}` |
| Log facade | `ipc-server/internal/logx/logx.go` |
| Mailbox contract | `shared/mailbox/mailbox.go` |
| Config | `shared/config/config.go`, `config/ipc.yaml` |
| Logging | `shared/logging/{logger,daily}.go` |

---

*End of document.*
