# Graph Report - .  (2026-08-11)

## Corpus Check
- 76 files · ~56,035 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 942 nodes · 1575 edges · 77 communities (45 shown, 32 thin omitted)
- Extraction: 86% EXTRACTED · 13% INFERRED · 0% AMBIGUOUS · INFERRED: 212 edges (avg confidence: 0.8)
- Token cost: 0 input · 0 output

## Community Hubs (Navigation)
- [[_COMMUNITY_IPC Mailbox Flow 0|IPC Mailbox Flow 0]]
- [[_COMMUNITY_Audit Logging 1|Audit Logging 1]]
- [[_COMMUNITY_Audit Logging 2|Audit Logging 2]]
- [[_COMMUNITY_Authentication Sessions 3|Authentication Sessions 3]]
- [[_COMMUNITY_Conveyor Cell 4|Conveyor Cell 4]]
- [[_COMMUNITY_IPC Mailbox Flow 5|IPC Mailbox Flow 5]]
- [[_COMMUNITY_Configuration Scripts 6|Configuration Scripts 6]]
- [[_COMMUNITY_Dashboard UI 7|Dashboard UI 7]]
- [[_COMMUNITY_Authentication Sessions 8|Authentication Sessions 8]]
- [[_COMMUNITY_Conveyor Cell 9|Conveyor Cell 9]]
- [[_COMMUNITY_Audit Logging 10|Audit Logging 10]]
- [[_COMMUNITY_PLC Workflow Engine 11|PLC Workflow Engine 11]]
- [[_COMMUNITY_Audit Logging 12|Audit Logging 12]]
- [[_COMMUNITY_Audit Logging 13|Audit Logging 13]]
- [[_COMMUNITY_Authentication Sessions 14|Authentication Sessions 14]]
- [[_COMMUNITY_IPC Mailbox Flow 15|IPC Mailbox Flow 15]]
- [[_COMMUNITY_Authentication Sessions 16|Authentication Sessions 16]]
- [[_COMMUNITY_Audit Logging 17|Audit Logging 17]]
- [[_COMMUNITY_PLC Workflow Engine 18|PLC Workflow Engine 18]]
- [[_COMMUNITY_PLC Workflow Engine 19|PLC Workflow Engine 19]]
- [[_COMMUNITY_IPC Mailbox Flow 20|IPC Mailbox Flow 20]]
- [[_COMMUNITY_Conveyor Cell 22|Conveyor Cell 22]]
- [[_COMMUNITY_Dashboard UI 23|Dashboard UI 23]]
- [[_COMMUNITY_Audit Logging 24|Audit Logging 24]]
- [[_COMMUNITY_Label Verification 25|Label Verification 25]]
- [[_COMMUNITY_Authentication Sessions 26|Authentication Sessions 26]]
- [[_COMMUNITY_IPC Mailbox Flow 27|IPC Mailbox Flow 27]]
- [[_COMMUNITY_Application Logging 28|Application Logging 28]]
- [[_COMMUNITY_Label Verification 29|Label Verification 29]]
- [[_COMMUNITY_Dashboard UI 30|Dashboard UI 30]]
- [[_COMMUNITY_Runtime Components 31|Runtime Components 31]]
- [[_COMMUNITY_IPC Mailbox Flow 32|IPC Mailbox Flow 32]]
- [[_COMMUNITY_Authentication Sessions 33|Authentication Sessions 33]]
- [[_COMMUNITY_PLC Workflow Engine 35|PLC Workflow Engine 35]]
- [[_COMMUNITY_Authentication Sessions 36|Authentication Sessions 36]]
- [[_COMMUNITY_Dashboard UI 37|Dashboard UI 37]]
- [[_COMMUNITY_PLC Workflow Engine 38|PLC Workflow Engine 38]]
- [[_COMMUNITY_Conveyor Cell 39|Conveyor Cell 39]]
- [[_COMMUNITY_Label Verification 41|Label Verification 41]]
- [[_COMMUNITY_Application Logging 42|Application Logging 42]]
- [[_COMMUNITY_Conveyor Cell 43|Conveyor Cell 43]]
- [[_COMMUNITY_IPC Mailbox Flow 44|IPC Mailbox Flow 44]]
- [[_COMMUNITY_Conveyor Cell 45|Conveyor Cell 45]]
- [[_COMMUNITY_Conveyor Cell 47|Conveyor Cell 47]]
- [[_COMMUNITY_Conveyor Cell 48|Conveyor Cell 48]]
- [[_COMMUNITY_Label Verification 49|Label Verification 49]]
- [[_COMMUNITY_Configuration Scripts 50|Configuration Scripts 50]]
- [[_COMMUNITY_Configuration Scripts 51|Configuration Scripts 51]]
- [[_COMMUNITY_Runtime Components 52|Runtime Components 52]]
- [[_COMMUNITY_Runtime Components 53|Runtime Components 53]]
- [[_COMMUNITY_Configuration Scripts 54|Configuration Scripts 54]]
- [[_COMMUNITY_Runtime Components 56|Runtime Components 56]]
- [[_COMMUNITY_Runtime Components 58|Runtime Components 58]]
- [[_COMMUNITY_Configuration Scripts 59|Configuration Scripts 59]]
- [[_COMMUNITY_IPC Mailbox Flow 60|IPC Mailbox Flow 60]]
- [[_COMMUNITY_Dashboard UI 63|Dashboard UI 63]]
- [[_COMMUNITY_Dashboard UI 64|Dashboard UI 64]]
- [[_COMMUNITY_Runtime Components 65|Runtime Components 65]]
- [[_COMMUNITY_Runtime Components 66|Runtime Components 66]]
- [[_COMMUNITY_Runtime Components 67|Runtime Components 67]]
- [[_COMMUNITY_Label Verification 68|Label Verification 68]]
- [[_COMMUNITY_Runtime Components 69|Runtime Components 69]]
- [[_COMMUNITY_PLC Workflow Engine 70|PLC Workflow Engine 70]]
- [[_COMMUNITY_Runtime Components 71|Runtime Components 71]]
- [[_COMMUNITY_PLC Workflow Engine 72|PLC Workflow Engine 72]]
- [[_COMMUNITY_Conveyor Cell 73|Conveyor Cell 73]]
- [[_COMMUNITY_Runtime Components 74|Runtime Components 74]]
- [[_COMMUNITY_IPC Mailbox Flow 75|IPC Mailbox Flow 75]]
- [[_COMMUNITY_PLC Workflow Engine 76|PLC Workflow Engine 76]]

## God Nodes (most connected - your core abstractions)
1. `Engine` - 72 edges
2. `Errorf()` - 51 edges
3. `Cell` - 33 edges
4. `sendAction()` - 22 edges
5. `Manager` - 20 edges
6. `Server` - 18 edges
7. `connection` - 17 edges
8. `MailboxIPC` - 17 edges
9. `Infof()` - 16 edges
10. `Core` - 14 edges

## Surprising Connections (you probably didn't know these)
- `PLC Server Launcher` --conceptually_related_to--> `PLC HMI`  [INFERRED]
  scripts/run-server.sh → plc-simulator/web/static/index.html
- `All Services Startup` --conceptually_related_to--> `HMI Port 8081`  [INFERRED]
  scripts/run-all.sh → config/plc.yaml
- `NewDailyFileWriter()` --calls--> `Errorf()`  [INFERRED]
  shared/logging/daily.go → ipc-server/internal/logx/logx.go
- `main()` --calls--> `NewDailyFileWriter()`  [INFERRED]
  ipc-server/cmd/ipc/main.go → shared/logging/daily.go
- `main()` --calls--> `LoadIPCConfig()`  [INFERRED]
  ipc-server/cmd/ipc/main.go → shared/config/config.go

## Hyperedges (group relationships)
- **Authenticated Dashboard Audit Flow** — app_bindlogin, auth_dashboardlogin, auth_dashboardme, auth_requireauth, app_loadaudit, audit_audit [EXTRACTED 1.00]
- **Batch Preparation and Verification Flow** — core_prepareprint, downloader_download, batches_writemanifest, core_prepareverify, verification_parselbl, verification_prepare, core_verifylabel, verification_verify [EXTRACTED 1.00]
- **Shared Audit Channels** — middleware_auditipc, dispatch_dispatch, bridge_forward, auth_dashboardlogin, audit_auditrecord, audit_store_record [EXTRACTED 1.00]
- **Mailbox Request/Response Round Trip** — opcua_roundtrip, mailbox_reqtags, mailbox_resptags, opcua_server_settag, opcua_server_gettag [EXTRACTED 1.00]
- **M1/M2 Completion Acknowledgement Flow** — engine_execute_tick, engine_completependingcycle, engine_mirrorcomplete, engine_acknowledgecompletion, opcua_mailboxipc_acknowledgecompletion, app_m2acknowledge [EXTRACTED 1.00]
- **Label Apply and Verification Chain** — cell_applypaste, cell_advancescanner, engine_verifyscannedbox, cell_setverification, conveyor_advance, engine_handleipcreply [EXTRACTED 1.00]
- **PLC-Owned OPC UA Mailbox Topology** — opcua_v3_inverted_roles, opcplan_nx102_server_constraint, opcplan_per_connection_workers, opcplan_sequence_primary_handshake [EXTRACTED 1.00]
- **Print Apply Verify Execute Flow** — execute_three_subflows, execute_async_ipc_dispatch, execute_cycle_completion, readme_verification_pipeline [EXTRACTED 1.00]
- **Incomplete Batch Completion Controls** — batchcompletion_verified_equals_total, batchcompletion_resume_or_cancel, batchcompletion_outstanding_reprint, batchcompletion_atomic_audit_directory [EXTRACTED 1.00]
- **PLC HMI Operational Surface** — index_plc_dual_machine_layout, index_plc_live_animation, index_plc_system_controls, index_plc_device_status [EXTRACTED 1.00]
- **Linux Deployment Artifacts** — build_linux_linux_export, build_linux_service_bundle, build_linux_run_script, build_linux_docker_image [EXTRACTED 1.00]

## Communities (77 total, 32 thin omitted)

### Community 0 - "IPC Mailbox Flow 0"
Cohesion: 0.08
Nodes (32): HMI m2Acknowledge, HMI startBothCycles, Engine.AcknowledgeCompletion, Engine.CompletePendingCycle, Engine, Engine.executeTick, Engine.handleIPCReply, Engine.ipcDispatcher (+24 more)

### Community 1 - "Audit Logging 1"
Cohesion: 0.08
Nodes (32): Export(), StoreInstance(), LoadIPCConfig(), auditIPC(), auditRequestIdentity(), responseSuccess(), auditResponseWriter, main() (+24 more)

### Community 2 - "Audit Logging 2"
Cohesion: 0.06
Nodes (41): Frontend Login Flow, Frontend Confirm Close, AuditExport, Audit Record API, Dashboard Auth Session Store, DashboardLogin, DashboardLogout, DashboardMe (+33 more)

### Community 3 - "Authentication Sessions 3"
Cohesion: 0.16
Nodes (18): Forward(), LabelRoot(), MaskSensitive(), batchContext, Core, mustJSON(), New(), pickString() (+10 more)

### Community 4 - "Conveyor Cell 4"
Cohesion: 0.07
Nodes (4): AppliedEvent, Cell, New(), FaultOverrides

### Community 5 - "IPC Mailbox Flow 5"
Cohesion: 0.14
Nodes (5): httpIPC, ipcBaseURL(), IPCProvider, IPCResult, Engine

### Community 6 - "Configuration Scripts 6"
Cohesion: 0.10
Nodes (6): connection, Default(), Warnf(), newConnection(), Manager, NewManager()

### Community 7 - "Dashboard UI 7"
Cohesion: 0.09
Nodes (27): applyTimestamps, BOX_COLORS, boxes, canvas, ctx, deviceFaultCodes, deviceFaults, draw() (+19 more)

### Community 9 - "Conveyor Cell 9"
Cohesion: 0.08
Nodes (16): Config, DefaultConfig(), FastConfig(), NewEngine(), NewEngineWithConfig(), EngineType, executeController, executeStats (+8 more)

### Community 10 - "Audit Logging 10"
Cohesion: 0.13
Nodes (26): appendLog(), auditContent, auditQuery(), auditStatus(), auditTab, batchCount, batchesContent, batchesTab (+18 more)

### Community 11 - "PLC Workflow Engine 11"
Cohesion: 0.14
Nodes (6): connWriter, HMIMessage, PLCResponse, Server, faultSignature(), UpdateMessage

### Community 12 - "Audit Logging 12"
Cohesion: 0.08
Nodes (26): Linux Docker Image, Linux Export Package, Packaged Run Script, Linux Service Bundle, Emergency Stop Icon, Audit Log Tab, Batch Cards Tab, IPC Server Dashboard (+18 more)

### Community 13 - "Audit Logging 13"
Cohesion: 0.09
Nodes (22): Retained Atomic Batch Audit Directory, Outstanding Reprint Set, Complete-or-Cancel Batch Actions, Verified-Equals-Total Completeness, Batch Fields Before State Notification, Continuous Conveyor Model, Dual-PLC Label Line Workflow, Pending-to-Held Label Code Propagation (+14 more)

### Community 14 - "Authentication Sessions 14"
Cohesion: 0.23
Nodes (19): AcknowledgeCompletion(), BatchDetail(), Batches(), ClearLine(), CompleteBatch(), ConfirmSample(), errResp(), Health() (+11 more)

### Community 15 - "IPC Mailbox Flow 15"
Cohesion: 0.17
Nodes (14): connection, mailboxEndpoint(), respCode(), asInt(), asInt16(), asInt32(), asString(), asUint16() (+6 more)

### Community 16 - "Authentication Sessions 16"
Cohesion: 0.12
Nodes (21): handleActionResponse(), m1ClearLine(), m1ConfirmSample(), m1FeedBox(), m1Login(), m1Logout(), m1PreparePrint(), m1PrintSample() (+13 more)

### Community 17 - "Audit Logging 17"
Cohesion: 0.10
Nodes (14): AuditConfig, Auth, Config, HMIServerConfig, IPCConfig, LabelConfig, OpcUAConfig, PLCConfig (+6 more)

### Community 18 - "PLC Workflow Engine 18"
Cohesion: 0.17
Nodes (6): getDefaultStateVal(), NewOPCUAServer(), operatorForPLC(), OPCUAConfig, startLegacyOPCUAServer(), Server

### Community 19 - "PLC Workflow Engine 19"
Cohesion: 0.12
Nodes (16): Engine.PreparePrint, Engine.StartMirrorCycle, Manager.HandleCycleStart, NewPLC2StateMachine (M2), NewStateMachine (M1), StateMachine.Transition, AnalogIO, Batch (+8 more)

### Community 22 - "Conveyor Cell 22"
Cohesion: 0.15
Nodes (6): Box, BoxEvent, BoxPhase, Conveyor, clamp01(), ScanEvent

### Community 23 - "Dashboard UI 23"
Cohesion: 0.23
Nodes (16): applyPresetToM1(), applyPresetToM2(), handlePLCUpdate(), loadPreset(), parseINI(), renderDefaultScreens(), renderM1Screen(), renderM1Variables() (+8 more)

### Community 24 - "Audit Logging 24"
Cohesion: 0.17
Nodes (10): Frontend Audit Loading, Audit API, Configure(), AuditDelete, Entry, Input, Store, marshalRedacted() (+2 more)

### Community 25 - "Label Verification 25"
Cohesion: 0.22
Nodes (13): Detail, ledgerFile, Manifest, Details(), List(), readLedger(), readManifest(), readSummary() (+5 more)

### Community 26 - "Authentication Sessions 26"
Cohesion: 0.28
Nodes (3): argString(), buildResult(), Server

### Community 27 - "IPC Mailbox Flow 27"
Cohesion: 0.20
Nodes (5): OPC UA Mailbox Contract, IPC Connection Tag Contract Test, Config, Server, dataTypeAndDefault()

### Community 28 - "Application Logging 28"
Cohesion: 0.17
Nodes (3): Entry, Level, Logger

### Community 30 - "Dashboard UI 30"
Cohesion: 0.18
Nodes (12): handleCellUpdate(), handleFaultEvent(), handleRestart(), renderAllDeviceFaults(), renderDeviceFaults(), restartSystem(), seedDeviceFaults(), showSystemStatus() (+4 more)

### Community 31 - "Runtime Components 31"
Cohesion: 0.27
Nodes (6): Downloader, filesWithExtension(), ResolveURL(), validFileName(), validSegment(), Manifest

### Community 32 - "IPC Mailbox Flow 32"
Cohesion: 0.18
Nodes (11): MailboxIPC Provider, IPC PLC Connections and Remote Server, NX102 OPC UA Server Constraint, One-In-Flight Mailbox Rule, Per-PLC OPC UA Workers, Sequence-Correlated Mailbox Handshake, OPC UA v3 Inverted Roles, PLC and HMI Endpoint Configuration (+3 more)

### Community 33 - "Authentication Sessions 33"
Cohesion: 0.24
Nodes (3): toUpperCase(), Store, Session

### Community 35 - "PLC Workflow Engine 35"
Cohesion: 0.24
Nodes (5): DeviceID, FaultCode, FaultDef, FindFaultDef(), FaultState

### Community 37 - "Dashboard UI 37"
Cohesion: 0.32
Nodes (8): advanceBoxes(), computeEndEffector(), el(), frame(), lerp(), reconcileBoxes(), updateAnimStats(), updateScara()

### Community 39 - "Conveyor Cell 39"
Cohesion: 0.29
Nodes (7): Cell.Advance, Cell.advanceScanner, Cell.applyPaste, Cell.SetVerification, Conveyor.advance, SCARA Robot, Scanner.decode

### Community 41 - "Label Verification 41"
Cohesion: 0.33
Nodes (3): LabelRecord, Ledger, VerifyAttempt

### Community 43 - "Conveyor Cell 43"
Cohesion: 0.33
Nodes (3): Robot, robotEvents, RobotState

### Community 44 - "IPC Mailbox Flow 44"
Cohesion: 0.50
Nodes (4): Mailbox Request Tags, Mailbox Response Tags, responseData, MailboxIPC.roundTrip

### Community 49 - "Label Verification 49"
Cohesion: 0.67
Nodes (3): Core VerifyLabel, HTTP VerifyLabel Handler, Verify Label Code

## Ambiguous Edges - Review These
- `All Services Startup` → `OpenCode Plugin Dependency`  [AMBIGUOUS]
  .opencode/package.json · relation: conceptually_related_to

## Knowledge Gaps
- **142 isolated node(s):** `dashboardSession`, `logsDiv`, `countSpan`, `batchList`, `batchCount` (+137 more)
  These have ≤1 connection - possible missing edges or undocumented components.
- **32 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **What is the exact relationship between `All Services Startup` and `OpenCode Plugin Dependency`?**
  _Edge tagged AMBIGUOUS (relation: conceptually_related_to) - confidence is low._
- **Why does `Errorf()` connect `IPC Mailbox Flow 20` to `IPC Mailbox Flow 0`, `Audit Logging 1`, `Authentication Sessions 3`, `Configuration Scripts 6`, `Conveyor Cell 9`, `Application Logging 42`, `Authentication Sessions 14`, `Label Verification 46`, `PLC Workflow Engine 18`, `Authentication Sessions 21`, `Audit Logging 24`, `Label Verification 25`, `IPC Mailbox Flow 27`, `Label Verification 29`, `Runtime Components 31`?**
  _High betweenness centrality (0.371) - this node is a cross-community bridge._
- **Why does `parseInt()` connect `Authentication Sessions 16` to `Audit Logging 1`, `Configuration Scripts 6`, `IPC Mailbox Flow 15`?**
  _High betweenness centrality (0.119) - this node is a cross-community bridge._
- **Why does `Engine` connect `Authentication Sessions 8` to `Label Verification 34`, `PLC Workflow Engine 35`, `PLC Workflow Engine 38`, `Conveyor Cell 9`, `Label Verification 46`, `Authentication Sessions 21`?**
  _High betweenness centrality (0.089) - this node is a cross-community bridge._
- **Are the 50 inferred relationships involving `Errorf()` (e.g. with `randomToken()` and `.PrintSample()`) actually correct?**
  _`Errorf()` has 50 INFERRED edges - model-reasoned connections that need verification._
- **What connects `dashboardSession`, `logsDiv`, `countSpan` to the rest of the system?**
  _167 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `IPC Mailbox Flow 0` be split into smaller, more focused modules?**
  _Cohesion score 0.0821256038647343 - nodes in this community are weakly interconnected._