# OPC UA Integration — History and Lessons

> **v3 (Aug 2026): roles inverted — this is now the shipped design.**
> The **PLC is the OPC UA server** and the **IPC process is the OPC UA client**.
> The mailbox is a flat, typed tag set (`Req_*` / `Resp_*` / `St_*`) living in the
> PLC's address space. The authoritative spec is `plans/OPC_UA_Implementation_Plan.md`;
> the content below is the v1/v2 history that led to it. The v1/v2-era OPC UA
> **server** code inside the IPC process (port 4842, gopcua v0.7) is preserved
> under the `legacy_ipc_opcua_server` build tag and excluded from default builds.

## v3 Architecture (current)

```
 M1:4840 (OPC UA SERVER)   M2:4841 (OPC UA SERVER)   IPC process (OPC UA CLIENT)
 mailbox tags              mailbox tags                     │
 (Req_*/Resp_*/St_*)       (Req_*/Resp_*/St_*)     one session per PLC → shared core
      ▲                         ▲                  subscriptions → Loftware bridge → dashboard
      └──────── UA-TCP ─────────┘
   PlcSim (dev) or real OMRON NX102 (prod) — identical mailbox contract
```

- **Mailbox contract** (`shared/mailbox`): flat typed tags owned by the PLC
  (`Req_*` request params, `Resp_*` results, `St_*` session/heartbeat). Only one
  request in flight per PLC; `Req_Seq`/`Resp_Seq` correlation is the handshake
  (`Req_Strobe` is a rising-edge hint).
- **IPC client** (`ipc-server/internal/opcuaclient`): per-connection
  subscription + publish loop + worker (M1/M2 never share a queue), rising-edge
  strobe detection, typed dispatch of all 11 opcodes to the shared
  `ipccore.Default()`, `St_HB` heartbeat, reconnect with backoff.
- **PlcSim** (`plc-simulator/internal/opcua`): two real OPC UA servers standing
  in for the NX102s. Each engine drives its own mailbox in-process via
  `MailboxIPC` (`internal/opcua/mailbox.go`), so the full login→…→label-applied
  loop runs against the real UA-TCP client without hardware.
- **CompleteBatch (opcode 11)** is reserved: the engine never issues it. It is a
  web-UI HTTP call on the IPC server (`/ipc/IPCCompleteBatch`, Batches tab).

## v1/v2 History (superseded)

## Goal

Enable real PLCs to communicate with the goPLC IPC server via OPC UA, alongside the existing HTTP REST API.

## Architecture

```
PLC ──OPC UA──→ IPC Server (port 4842) ──HTTP──→ Loftware
Browser ──HTTP REST (port 8082)─────────┘
```

- IPC server exposes OPC UA on port 4842, configured in `config/ipc.yaml` (`opcua.port`)
- Uses `gopcua v0.7` `MapNamespace` with a **cmd/resp variable pattern** (OPC UA methods are not supported by the library — `MethodService.Call()` returns `serviceUnsupported`)
- PLC writes to `cmd/type`, `cmd/args` (JSON), `cmd/req_id`; polls `resp/req_id` for reply
- HTTP REST (port 8082) remains for the dashboard, debugging, and contract tests
- Go PLC simulator uses HTTP REST by default (`httpIPC`); OPC UA client (`opcuaIPC`) is implemented but disabled

## What was built

| File | Purpose |
|------|---------|
| `ipc-server/internal/opcua/server.go` | OPC UA server: `MapNamespace`, command loop, 12 command handlers |
| `ipc-server/internal/opcua/generate_cert.go` | Self-signed RSA certificate generator (required by gopcua even for SecurityModeNone) |
| `plc-simulator/internal/engine/ipc_client.go` | `opcuaIPC` struct implementing `IPCProvider` via OPC UA variable writes |
| `scripts/test_opcua.py` | Python integration test using `asyncua` library |
| `ipc-server/vendor/github.com/gopcua/opcua/server/session_service.go` | Vendored gopcua with session timeout bugfix |

### Command flow (cmd/resp variable pattern)

```
PLC                        IPC Server
 │                           │
 ├── Write cmd/type ────────►│
 ├── Write cmd/args ────────►│
 ├── Write cmd/req_id ──────►│
 │                           ├── commandLoop picks up Notification
 │                           ├── Executes handler (login, preparePrint, etc.)
 │                           ├── Write resp/req_id
 │                           ├── Write resp/success
 │                           └── Write resp/message
 │                           │
 ├── Read resp/req_id ──────►│  (polls until match)
 ├── Read resp/success ─────►│
 └── Read resp/message ─────►│
```

## What was tried and failed

### Go client (`opcuaIPC` using gopcua v0.7)

| Aspect | Detail |
|--------|--------|
| **Result** | Panic on first `Write()` call — nil pointer dereference at `addr=0x58` in the uasc secure channel |
| **Root cause** | gopcua v0.7 client library bug in the secure channel write path |
| **Status** | Unresolved. The `opcuaIPC` struct is in `ipc_client.go` but disabled (default is `httpIPC`). |
| **Workaround** | None without forking gopcua or upgrading to v0.9+. |

### Python client (`asyncua`)

| Aspect | Detail |
|--------|--------|
| **Result** | Connects successfully. Session timeout returned as 0ms — session expires immediately. |
| **Root cause** | gopcua v0.7 server session timeout constants are raw `int` milliseconds, but assigned to `time.Duration` (nanoseconds) without conversion. `sessionTimeoutDefault = 60000` becomes 60000ns = 0.06ms. |
| **Fix** | Vendored gopcua and patched `server/session_service.go` — wrapped constants with `time.Duration(...) * time.Millisecond`. |
| **Status** | Working against the vendored build. Run with `scripts/test_opcua.py`. |

### UaExpert (standard OPC UA test client)

| Aspect | Detail |
|--------|--------|
| **Result** | `BadEncodingLimitsExceeded` on connection attempt |
| **Root cause** | gopcua v0.7 server message chunk/encoding handling incompatibility with UaExpert's connection parameters |
| **Status** | Unresolved. Requires gopcua v0.9+ and Go 1.23+. |

## Key Lesson

Every issue encountered is in **gopcua v0.7**, not in Go itself or in the IPC server's business logic. The library is pre-production:

- `MethodService.Call()` is a stub returning `serviceUnsupported`
- Session timeout constants have a unit mismatch (ns vs ms)
- Secure channel write path panics on nil pointer
- Server message encoding has limits that break standard clients like UaExpert
- `MapNamespace` virtual nodes lack `DataType` attributes, causing "n was nil!" log noise

The IPC server's HTTP REST API (port 8082) is fully working, tested by 9 test suites, and used by the operational dashboard.

## Current Status (Aug 2026)

- **v3 is the shipped transport**: PlcSim exposes the mailbox as two OPC UA
  servers (M1:4840, M2:4841); the IPC process subscribes as a client and
  executes every engine op over UA-TCP (`opcuaclient` + `MailboxIPC`).
- The IPC process **no longer runs an OPC UA server by default**. The v2-era
  gopcua v0.7 server (port 4842) is preserved under the
  `legacy_ipc_opcua_server` build tag only.
- IPC server **HTTP REST API (port 8082) remains** for the dashboard, the
  web-UI actions (e.g. `IPCCompleteBatch`), debugging, and contract tests.
- gopcua v0.7 was replaced by `awcullen/opcua` (client + server), which both
  PlcSim servers and the IPC client now use.

## Way Forward

### Short term — v3 mailbox is the interface

The OPC UA mailbox (PLC = server, IPC = client) is the reliable IPC interface
for PlcSim and the OMRON NX102 target. The dashboard, simulator, and contract
tests all exercise this path. Remaining production items live in
`plans/OPC_UA_Implementation_Plan.md`: security policy (Basic256Sha256
SignAndEncrypt), PLC-owned `St_*` machine-state tags, and the Sysmac vendor
checklist.

### Medium term — Upgrade Go + gopcua

When Go 1.23+ is available:

1. Remove `vendor/` directory
2. Update `go.mod`: `github.com/gopcua/opcua v0.9.0`
3. Re-enable OPC UA server startup in `ipc-server/cmd/ipc/main.go`
4. Verify with `scripts/test_opcua.py` and UaExpert
5. Test the `opcuaIPC` client (flip `&httpIPC{}` → `&opcuaIPC{}` in `ipc_client.go`)

### Long term — Evaluate if OPC UA is critical

If OPC UA compatibility with a broad range of real PLCs is a hard requirement, consider replacing the awcullen transport layer with a more mature implementation:

- **Rust** with the `opcua` crate — production-grade, broad PLC compatibility
- **C/C++** with the official OPC UA SDK — most reliable, standard in industrial automation
- These would front the existing Go IPC business logic via a thin IPC bridge (subprocess or cgo)

## To re-enable the legacy v1/v2 IPC OPC UA server

```bash
GOTOOLCHAIN=local go build -tags legacy_ipc_opcua_server ./...
```
