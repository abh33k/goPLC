# OPC UA Integration — History and Lessons

## Goal

Enable real PLCs to communicate with the goPLC IPC server via OPC UA, alongside the existing HTTP REST API.

## Architecture

```
PLC ──OPC UA──→ IPC Server (port 4842) ──HTTP──→ Loftware
Browser ──HTTP REST (port 18500)─────────┘
```

- IPC server exposes OPC UA on port 4842, configured in `config/ipc.yaml` (`opcua.port`)
- Uses `gopcua v0.7` `MapNamespace` with a **cmd/resp variable pattern** (OPC UA methods are not supported by the library — `MethodService.Call()` returns `serviceUnsupported`)
- PLC writes to `cmd/type`, `cmd/args` (JSON), `cmd/req_id`; polls `resp/req_id` for reply
- HTTP REST (port 18500) remains for the dashboard, debugging, and contract tests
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

The IPC server's HTTP REST API (port 18500) is fully working, tested by 9 test suites, and used by the operational dashboard.

## Current Status (Aug 2026)

- OPC UA server on the IPC side is **built and starts** but not production-ready
- IPC server **HTTP REST API is the stable, tested IPC interface**
- Real PLCs can use HTTP REST (many modern PLCs support it)
- gopcua is vendored in `ipc-server/vendor/` with the session timeout patch

## Way Forward

### Short term — Use HTTP REST

The HTTP REST API on port 18500 is the reliable IPC interface. All 12 IPC operations (login, selectOBD, printRequest, verifyLabel, labelApplied, completeBatch, etc.) work over HTTP. The dashboard, Go simulator, and contract tests all use this path.

The OPC UA server code remains in the repo but is not started by default in production configurations.

### Medium term — Upgrade Go + gopcua

When Go 1.23+ is available:

1. Remove `vendor/` directory
2. Update `go.mod`: `github.com/gopcua/opcua v0.9.0`
3. Re-enable OPC UA server startup in `ipc-server/cmd/ipc/main.go`
4. Verify with `scripts/test_opcua.py` and UaExpert
5. Test the `opcuaIPC` client (flip `&httpIPC{}` → `&opcuaIPC{}` in `ipc_client.go`)

### Long term — Evaluate if OPC UA is critical

If OPC UA compatibility with a broad range of real PLCs is a hard requirement, consider replacing the gopcua transport layer with a more mature implementation:

- **Rust** with the `opcua` crate — production-grade, broad PLC compatibility
- **C/C++** with the official OPC UA SDK — most reliable, standard in industrial automation
- These would front the existing Go IPC business logic via a thin IPC bridge (subprocess or cgo)

## To re-enable OPC UA quickly

```bash
# 1. Remove vendored gopcua
rm -rf ipc-server/vendor/
# 2. Update to gopcua v0.9+
cd ipc-server && go get github.com/gopcua/opcua@v0.9.0
# 3. Build
go build -o ../bin/ipcserver ./cmd/ipc
# 4. Verify
python3 scripts/test_opcua.py
```
