# goPLC — PLC & HMI Simulator

A Go-based dual-PLC simulator with a unified HMI web interface and live factory
animation. Implements two production workflows — **Label Print & Apply (M1)**
and **Label Verification (M2)** — with interlocking via an IPC server that
bridges to Loftware SLH over REST.

## Architecture

```
┌────────────────────────────────────────────────────────┐
│                     Web Browser (HMI)                  │
│                  http://localhost:8081                   │
│   ┌──────────────────────┬─────────────────────────┐   │
│   │  M1: Print/Apply     │  M2: Verification       │   │
│   │  (PLC1)              │  (PLC2)                 │   │
│   └──────────────────────┴─────────────────────────┘   │
│   ┌──────────────────────────────────────────────────┐  │
│   │              Live Animation Canvas               │  │
│   │  conveyor · robot · scanner · sorter · boxes     │  │
│   │  AUTO FEED toggle · SCANNED LABELCODE display    │  │
│   └──────────────────────────────────────────────────┘  │
└─────────────────────────┬──────────────────────────────┘
                          │ WebSocket (50ms)
┌─────────────────────────┬──────────────────────────────┐
│              PLC + HMI Server (plc-simulator)          │
│  ┌─────────────┐  ┌─────────────┐  ┌────────────────┐  │
│  │ PLC1 Engine │  │ PLC2 Engine │  │ Cell Simulation │  │
│  │ OPC UA :4840│  │ OPC UA :4841│  │ printer · robot │  │
│  └─────────────┘  └─────────────┘  │ conveyor·scanner│  │
│         │               │          │ sorter          │  │
│         └───────┬───────┘          └────────────────┘  │
│                 │ Interlocking                          │
│                 │ MailboxIPC (in-process, writes        │
│                 │ Req_* tags on its own OPC UA server)   │
└──────────────────────────┬──────────────────────────────┘
                           │ UA-TCP (PLC = server, IPC = client)
                           │ subscribe Req_Strobe/Req_Seq → dispatch
┌──────────────────────────┴──────────────────────────────┐
│              IPC Server (ipc-server)                    │
│  ┌───────────┐  ┌────────────────┐  ┌────────────────┐  │
│  │ opcuaclient│ │ Sessions / Core │  │ Verification  │   │
│  │ (per-PLC   │ │ (ipccore)      │  │ Store (.verify)│   │
│  │  sessions) │ └───────┬────────┘  └────────────────┘   │
│  └───────────┘          │                                  │
│         │               │                                  │
│         └──────┬───────┘                                  │
│                │ Bridge                                   │
│                ▼                                          │
│         ┌──────────────────┐                              │
│         │ Loftware SLH     │  JnJ REST endpoints          │
│         └──────────────────┘                              │
└──────────────────────────────────────────────────────────┘
   HTTP REST :8082 (IPC dashboard + web-UI actions e.g. IPCCompleteBatch)

applogs/
├── YYYY-MM-DD.plc.log       (daily-rotating PLC logs)
└── YYYY-MM-DD.ipc.log       (daily-rotating IPC logs)
```

## Project Structure

```
goPLC/
├── go.work                              # Go workspace
├── shared/                              # Shared libraries
│   ├── types/                           # States, events, PLCState, I/O map
│   ├── workflow/                        # M1/M2 state machines
│   ├── config/                          # YAML config structs
│   ├── mailbox/                         # OPC UA mailbox tag contract (Req_*/Resp_*/St_*)
│   ├── session/                         # Session management
│   └── logging/                         # In-memory buffer + daily file writer
├── plc-simulator/                       # PLC + HMI + cell simulation
│   ├── cmd/server/main.go               # Unified entry point
│   ├── internal/
│   │   ├── engine/                      # Scan cycle, state machine, IPC provider abstraction
│   │   ├── engine/ipc_client.go         # IPCProvider: httpIPC (default/tests) + MailboxIPC wiring
│   │   ├── opcua/                       # MailboxIPC adapter + OPC UA server (M1:4840 / M2:4841)
│   │   ├── cell/                        # Device simulation model
│   │   │   ├── cell.go                  # Container, Advance(), counters
│   │   │   ├── printer.go               # Idle → printing → ready → plate-empty
│   │   │   ├── robot.go                 # Idle → picking → waiting → tracking → pasting
│   │   │   ├── conveyor.go              # Continuous belt with phase positions
│   │   │   ├── scanner.go               # Code decode with configurable fail rate
│   │   │   └── sorter.go                # Pass/reject routing
│   │   ├── manager/                     # Multi-PLC lifecycle, interlocking, M1→M2 handoff
│   │   └── hmi/                         # HTTP + WebSocket server
│   └── web/static/
│       ├── index.html                   # Side-by-side PLC panels + animation pane
│       └── js/app.js                    # WebSocket client, canvas renderer
├── ipc-server/                          # IPC OPC UA client + REST bridge and dashboard
│   ├── cmd/ipc/main.go                  # IPC server entry point
│   └── internal/
│       ├── opcuaclient/                 # OPC UA client: per-PLC connections, dispatch, heartbeat
│       ├── ipccore/                     # Business logic (sessions, prepare, print, verify)
│       ├── bridge/                      # Loftware REST forwarding
│       ├── handlers/                    # HTTP IPC endpoint handlers
│       ├── downloader/                  # Authenticated label downloads
│       ├── session/                     # Operator session state
│       ├── verification/                # LBL parsing, verify.json store
│       ├── printer/                     # TCP print simulation
│       └── webui/                       # Embedded dashboard (Logs/Sessions/Batches)
├── applogs/                             # Daily-rotating log output
├── config/                              # YAML configuration files
└── scripts/                             # run-server.sh, run-ipc.sh, run-all.sh
```

## Quick Start

### Prerequisites

- Go 1.22+
- `GOTOOLCHAIN=local` in your environment

### Build and Run

```bash
# Run the combined IPC server (bridge + dashboard)
./scripts/run-ipc.sh

# Run the PLC + HMI server
./scripts/run-server.sh
```

Or manually:

```bash
cd /home/abheek/projects/goPLC

# Build the binary
GOTOOLCHAIN=local go build -o bin/plcserver ./plc-simulator/cmd/server

# Run with custom ports
./bin/plcserver -web-root . -port 8081 -m1-port 4840 -m2-port 4841

# Run with custom log directory
./bin/plcserver -log-dir /var/log/goplc
```

### Access

| Service | URL |
|---------|-----|
| HMI | http://localhost:8081 |
| IPC dashboard | http://localhost:8082 |
| M1 OPC UA (PLC server) | opc.tcp://localhost:4840 |
| M2 OPC UA (PLC server) | opc.tcp://localhost:4841 |

## Workflows

### M1 — Label Print & Apply (PLC1)

```
IDLE → LOGGED_IN → OBD_SELECTED → SAMPLE_CONFIRMED → LINE_CLEARED → PREPARED
  → RUNNING → (M2 completes first) → CYCLE_COMPLETED
                                        ├─ Run same OBD → SAMPLE_CONFIRMED
                                        └─ Run new OBD → LOGGED_IN
```

### M2 — Label Verification (PLC2)

```
IDLE → LOGGED_IN → PREPARED → RUNNING → CYCLE_COMPLETED
  → (Acknowledge Completion) → LOGGED_IN
```

M2 uses `StartMirrorCycle` — no independent countdown. M1 reaches its
belt-drained state first, transitions M2 to CYCLE_COMPLETED, and stays RUNNING
until the operator acknowledges M2. Only then does M1 finish.

### Cell Simulation

During RUNNING the engine drives a deterministic device model on each 1ms tick:

| Device | Function |
|--------|----------|
| **Printer** | Dispense → print → ready → plate-empty cycle; faults on jam |
| **Robot (SCARA)** | Picks label from printer → waits for a moving box → tracks → pastes |
| **Conveyor** | Continuous belt; boxes move through apply, scanner, and sorter zones without stopping |
| **Scanner** | Reads the pasted label code with configurable fail rate; emits per-box `ScanEvent` |
| **Sorter** | Routes boxes to pass/reject chute based on M2 verification results |

### Auto-Feed Control

An **AUTO FEED** toggle in the animation pane controls box feeding:

- **ON**: feeds one box every 3 seconds during the execute cycle.
- **OFF**: stops future automatic feeds (existing boxes continue normally).

The `autoFeed` field is exposed in the PLC snapshot for UI state tracking.

## IPC Transport (OPC UA mailbox)

The engine ↔ IPC link is an OPC UA **mailbox** in which the PLC is the server
and the IPC process is the client (the OMRON NX102 target is server-only):

- **Mailbox contract** (`shared/mailbox`): flat typed tags `Req_*` (request
  params + `Req_Code`), `Resp_*` (result + data), `St_*` (session/heartbeat).
  Handshake is `Req_Seq`/`Resp_Seq` correlation; `Req_Strobe` is a rising-edge
  hint. One request in flight per PLC.
- **PlcSim side** (`plc-simulator/internal/opcua`): each engine drives its own
  mailbox in-process (`MailboxIPC`), so M1 login through label-applied round-trips
  over real UA-TCP against the IPC client.
- **IPC side** (`ipc-server/internal/opcuaclient`): per-PLC connections, each
  with its own subscription/publish loop + worker (M1 and M2 never share a
  queue), typed dispatch of all 11 opcodes to `ipccore`, `St_HB` heartbeat, and
  reconnect with backoff.
- **CompleteBatch (opcode 11)** is reserved for the IPC web UI: it is triggered
  from the dashboard Batches tab as HTTP (`/ipc/IPCCompleteBatch`), not issued
  by the engine.

## IPC Verification Flow

```
M1 PreparePrint
  → IPCPreparePrint (downloads labels, creates manifest)
  → M2 PrepareVerify → IPCPrepareVerify
      → IPC parses <BCID>.lbl → creates <BCID>.verify.json
      → M2 transitions to PREPARED

Each box crosses the scanner → ScanEvent{BoxID, BC2D}
  → M1 forwards event to M2
  → M2 calls IPCVerifyLabel
  → IPC logs "IPCVerifyCalled {...full payload...}"
  → IPC validates BC2D against .verify.json
  → Result associated with BoxID → sorter routes
```

### Label Code Propagation

1. `IPCPrintRequest` returns `labelCode` (e.g. `CODE-1`).
2. Stored as `pendingLabelCode` on the cell.
3. On robot pick, transfers to `heldLabelCode`.
4. On robot paste, stamped onto the box as its code.
5. Scanner reads the box code → verification payload.

This prevents print responses for later labels from overwriting the code
currently being applied.

## Application Logging

Both servers write daily-rotating log files under `applogs/`:

```
applogs/
├── 2026-08-07.plc.log       # stdout from PLC simulator (engine, HMI, OPC-UA)
└── 2026-08-07.ipc.log       # stdout + structured dashboard logs from IPC server
```

- Files roll over automatically when the calendar date changes.
- Console output is preserved.
- Optional `-log-dir` flag controls the directory (default: `applogs`).

## HMI Features

- **Side-by-side PLC panels** — M1 (left), M2 (right), scaled to fill the column
- **Live animation canvas** — 800×600 factory rendering with continuous boxes,
  robot arm, scanner laser, sorter chutes, all synchronized via WebSocket
- **Auto-feed toggle** — Switch between manual and 3-second automatic box feeding
- **State-based screens** — Each PLC state renders only relevant controls
- **Color-coded states** — Distinct colors per state (IDLE, RUNNING, FAULTED, etc.)
- **Velocity-based interpolation** — Smooth box motion between 50ms snapshots
- **Fault banners** — In-panel error displays with Reset Error button
- **E-Stop and Restart System** — Header controls: E-Stop halts the line; Restart System reboots both simulated PLCs to IDLE

## Tests

```bash
# All modules
GOTOOLCHAIN=local go test ./...

# JavaScript syntax
node --check plc-simulator/web/static/js/app.js
```

Engine and IPC handler tests cover:

- Full M1/M2 prepare-to-complete workflows
- Interlocking and operator session validation
- Print flag sequencing, reprint on pick error
- Scanner blank/reject paths
- IPC client/handler contract and bridge forwarding
- Label downloading and verification store persistence
- Cell device simulation (printer/robot/conveyor/scanner/sorter)
- Daily log writer date rollover and concurrent writes

## Commands Reference

```bash
cd /home/abheek/projects/goPLC

# Build all modules
GOTOOLCHAIN=local go build ./...

# Run tests
GOTOOLCHAIN=local go test ./...
node --check plc-simulator/web/static/js/app.js

# Run the PLC + HMI server
./bin/plcserver -web-root . -port 8081 -m1-port 4840 -m2-port 4841 -log-dir applogs
```

Frontend cache-busting: every `app.js` change must bump
`/static/js/app.js?v=N` in `index.html`.

## Configuration

### IPC Config (`config/ipc.yaml`)

```yaml
remote_server:
  url: "https://api.example.com/api"
  username: "user"
  password: "pass"

label_root: "LabelDL"
```

## What's Done

- [x] Shared types: 8 states, 12 events, PLCState, Batch, I/O map
- [x] State machines: M1/M2 with FAULTED state, EmergencyStop/ResetSystem events
- [x] Cell device simulation: printer, SCARA robot (5 states), continuous conveyor, scanner, sorter
- [x] Execute controller: async IPC dispatcher, per-label print/apply/verify chains, fault handling
- [x] Continuous conveyor: boxes never stop, robot tracks and pastes while moving
- [x] M2-first completion interlock: M1 waits for M2 acknowledgement
- [x] IPC REST client/server with JnJ forwarding (login, OBD, print, clear, verify)
- [x] OPC UA mailbox transport: PLC = server, IPC = client; every engine op
      (login → label applied) round-trips over UA-TCP (`opcuaclient` + `MailboxIPC`)
- [x] CompleteBatch (opcode 11) reserved for the IPC web UI (dashboard Confirm & Close)
- [x] Label downloading during PreparePrint with atomic finalization
- [x] Verification: PrepareVerify owns .lbl parsing, Store.Verify validates BC2D codes
- [x] IPCVerifyCalled logging: every scanner event logged with full JSON payload
- [x] Label code propagation: IPC print response → pendingLabelCode → heldLabelCode → box code
- [x] Manual/auto-feed toggle: 3-second timer in animation pane
- [x] Live animation canvas: velocity-interpolated boxes, robot tracking, scanner, sorter
- [x] Daily-rotating log files: applogs/YYYY-MM-DD.{ipc,plc}.log
- [x] Auto-feed, scan failure, E-Stop, Restart System, Reset Error, fault recovery
- [x] Manager: Multi-PLC lifecycle, interlocking, HandleCycleStart (mirror mode)
- [x] Frontend: state-driven panels, factory animation, velocity interpolation, cache-busting
- [x] IPC dashboard: Logs, Sessions, read-only Batches tabs

## Next Stage

### Label Lifecycle & Batch Tracking
- [ ] Complete print tracking with Confirm & Close behavior
- [ ] Add batch detail API integration to IPC dashboard
- [ ] Port PNG/ZPL preview rendering

### Production Hardening
- [ ] Add IPC status monitoring to HMI
- [ ] Add metrics, readiness, and health endpoints
- [ ] Complete real-Loftware smoke-test procedures
- [ ] Graceful shutdown and deployment configuration

### OPC UA (mailbox transport)
- [ ] PLC-owned `St_*` machine-state tags (cell/robot/scanner/sorter counters)
- [ ] OPC UA security: Basic256Sha256 SignAndEncrypt + client cert (prod NX102)
- [ ] OPC UA contract and interoperability tests
- [ ] Sysmac global-variable checklist delivered to the PLC vendor

### 3D Visualization
- [ ] 3D representation of the print/apply and verification line
- [ ] Synchronized with PLC snapshots, conveyor positions, robot tracking, sorter routing
