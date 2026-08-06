# GoPLC - PLC and HMI Simulator

A Go-based dual-PLC simulator with a unified HMI web interface, modeled after the OMRON NX102. Implements two production workflows — **Label Print & Apply (M1)** and **Label Verification (M2)** — with interlocking via an IPC server.

## Architecture

```
┌──────────────────────────────────────────────┐
│              Web Browser (HMI)               │
│         http://localhost:8081                 │
│   ┌──────────────────┬──────────────────┐    │
│   │  M1: Print/Apply │ M2: Verification │    │
│   │  (PLC1)          │ (PLC2)           │    │
│   └──────────────────┴──────────────────┘    │
└─────────────────────┬────────────────────────┘
                      │ WebSocket
┌─────────────────────┴────────────────────────┐
│            PLC + HMI Server                  │
│       plc-simulator/cmd/server               │
│  ┌──────────────┐    ┌──────────────┐        │
│  │  PLC1 Engine │    │  PLC2 Engine │        │
│  │  TCP :4840   │    │  TCP :4841   │        │
│  └──────────────┘    └──────────────┘        │
│         │                    │               │
│         └────────┬───────────┘               │
│                  │ Interlocking              │
│                  ▼                           │
│         ┌──────────────┐                     │
│         │ IPC Server   │ REST bridge + HMI   │
│         └──────────────┘                     │
└──────────────────────┬───────────────────────┘
                       │ OPC UA / REST API
                       ▼
              ┌────────────────┐
              │ Remote Server  │
              │ (Loftware SLH) │
              └────────────────┘
```

## Project Structure

```
goPLC/
├── go.work                          # Go workspace (shared, plc-simulator, ipc-server)
├── shared/                          # Shared libraries
│   ├── types/types.go               # States, events, PLCState, InterlockData
│   ├── workflow/state.go            # State machines (M1 8-state, M2 4-state)
│   ├── config/config.go             # YAML config structs
│   ├── session/                     # Session management
│   └── logging/                     # Structured logging
├── plc-simulator/                   # PLC + HMI application
│   ├── cmd/server/main.go           # Unified entry point
│   ├── internal/
│   │   ├── engine/engine.go         # PLC scan cycle engine (PLC1 & PLC2 types)
│   │   ├── engine/ipc_client.go     # HTTP client for the IPC server
│   │   ├── manager/manager.go       # Multi-PLC manager with interlocking
│   │   └── hmi/server.go            # HTTP + WebSocket server
│   └── web/static/
│       ├── index.html               # Side-by-side HMI layout
│       └── js/app.js                # WebSocket client, state-based UI
├── ipc-server/                      # IPC REST bridge and dashboard
│   ├── cmd/ipc/main.go              # IPC server entry point and routes
│   └── internal/
│       ├── bridge/                  # Loftware REST forwarding
│       ├── handlers/                # IPC endpoint handlers and contracts
│       ├── downloader/              # Authenticated label downloads
│       ├── session/                 # Operator session state
│       ├── verification/            # LBL parsing and verification state
│       └── webui/                   # Embedded Logs/Sessions dashboard
├── config/
│   ├── plc.yaml                     # PLC1 (:4840) + PLC2 (:4841) config
│   └── ipc.yaml                     # IPC config
└── scripts/
    ├── run-server.sh                # Build, stop, and run PLC server
    ├── run-ipc.sh                   # Build, stop, and run IPC server
    └── run-all.sh                   # Run all services
```

## Quick Start

### Prerequisites

- Go 1.22+

### Build and Run

```bash
# Run the unified PLC + HMI server
./scripts/run-server.sh

# Run the IPC bridge and dashboard
./scripts/run-ipc.sh

# Or manually
GOTOOLCHAIN=local go build -o bin/server ./plc-simulator/cmd/server
./bin/server --port 8081 --m1-port 4840 --m2-port 4841 --web-root .
```

### Access

- **HMI**: http://localhost:8081
- **PLC1 TCP**: localhost:4840
- **PLC2 TCP**: localhost:4841
- **IPC dashboard**: http://localhost:18500

## Workflows

### M1 — Label Print & Apply (PLC1)

```
IDLE → LOGGED_IN → OBD_SELECTED → SAMPLE_CONFIRMED → LINE_CLEARED → PREPARED → RUNNING → CYCLE_COMPLETED
                                                                                                               ├─ Run same OBD → SAMPLE_CONFIRMED
                                                                                                               └─ Run new OBD → LOGGED_IN
```

### M2 — Label Verification (PLC2)

```
IDLE → LOGGED_IN → PREPARED → RUNNING → CYCLE_COMPLETED → (Acknowledge Completion) → LOGGED_IN
```

### Interlocking Rules

- **PreparePrint** requires M2 operator to be logged in AND IPC success
- On successful PreparePrint, M2's batch is synced and M2 transitions locally to PREPARED
- Both machines run together for the prepared quantity, at 200ms per label
- M1 and M2 are independent after CYCLE_COMPLETED: M1 picks Run Same/New OBD, M2 operator acknowledges completion
- Logout is available in every non-running state, including CYCLE_COMPLETED
- OBD and Workstation (51/52) are passed to IPC

### Action IPC Matrix (M1)

| State | Action | IPC |
|-------|--------|-----|
| LOGGED_IN | Select OBD | Yes |
| OBD_SELECTED | Print Sample / Confirm Sample | Yes |
| SAMPLE_CONFIRMED | Clear Line | Yes |
| LINE_CLEARED | Prepare Print | Yes |
| PREPARED | Start Cycle | Yes |
| CYCLE_COMPLETED | Run Same OBD / Run New OBD | No |
| any non-RUNNING | Logout | No |

(M2: prepareVerify/startCycle use IPC; acknowledgeCompletion and logout do not.)

## Configuration

### PLC Config (`config/plc.yaml`)

```yaml
plcs:
  - id: PLC1
    endpoint: "0.0.0.0"
    port: 4840
    name: "Label Print & Apply"
    updateRate: 100
  - id: PLC2
    endpoint: "0.0.0.0"
    port: 4841
    name: "Label Verification"
    updateRate: 100

hmi:
  port: 8081

workflow:
  cycleTimeMs: 30000
```

## HMI Features

- **Side-by-side panels** — M1 (left), M2 (right)
- **State-based screens** — Login, OBD selection, print/confirm, line clearance, prepare, running, and cycle completed
- **Key variables** — Only relevant variables shown per state
- **Status bars** — Per-panel IPC and validation messages without popup dialogs
- **Color-coded states** — Each state has a distinct color
- **Live quantity progress** — Labels completed versus prepared quantity
- **WebSocket** — Real-time updates at 500ms intervals, initial state on connect

## Tests

```bash
GOTOOLCHAIN=local go test ./plc-simulator/internal/engine/...
```

Engine tests cover M1/M2 workflows, interlocking, quantity-based simultaneous cycling, same/new OBD runs, logout, invalid transitions, OBD validation, and workstation selection.

## What's Done

- [x] Shared types: 8 states, 12 events, PLCState, Batch quantity, InterlockData
- [x] State machines: M1/M2 cycle-completed flow with same/new OBD, acknowledge completion, and logout transitions
- [x] Engine: PLC1/PLC2 actions including quantity-based cycles, same/new OBD runs, line clear, acknowledge, and logout
- [x] IPC REST client/server integration with Loftware forwarding
- [x] IPC sessions, ClearID/BCID propagation, and embedded dashboard
- [x] IPC client, handler, bridge, and cross-process workflow contract tests
- [x] Authenticated transactional label downloading during PreparePrint
- [x] Persistent LBL verification and BC2D verification action
- [x] Read-only IPC Batch dashboard with batch detail APIs
- [x] Manager: Multi-PLC lifecycle, interlocking setup, HandleCycleStart
- [x] HMI server: WebSocket with connWriter mutex, initial state on connect, state-based actions
- [x] Web frontend: Side-by-side layout, state-driven rendering, conditional re-render (no input wiping), progress bars
- [x] Unified binary: Single entry point with CLI flags
- [x] Configuration: YAML config for both PLCs
- [x] Tests: engine, IPC client, handler, bridge, and end-to-end workflow tests

## Next Stage

### Label Lifecycle and Batch Tracking
- [ ] Port print tracking
- [ ] Port print tracking and ZPL preview generation
- [ ] Add batch detail and Confirm & Close APIs
- [ ] Add Confirm & Close behavior to the IPC dashboard

### Production Hardening
- [ ] Add IPC status monitoring to the HMI
- [ ] Add metrics and readiness endpoints
- [ ] Add graceful shutdown and deployment configuration
- [ ] Complete real-Loftware smoke-test procedures
