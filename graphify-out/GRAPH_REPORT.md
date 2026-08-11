# Graph Report - .  (2026-08-11)

## Corpus Check
- 78 files · ~56,153 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 1035 nodes · 1632 edges · 111 communities (56 shown, 55 thin omitted)
- Extraction: 86% EXTRACTED · 14% INFERRED · 0% AMBIGUOUS · INFERRED: 225 edges (avg confidence: 0.81)
- Token cost: 0 input · 0 output

## Community Hubs (Navigation)
- [[_COMMUNITY_Engine & HMI Core|Engine & HMI Core]]
- [[_COMMUNITY_Cell & Scanner Logic|Cell & Scanner Logic]]
- [[_COMMUNITY_Logging & HTTP Server|Logging & HTTP Server]]
- [[_COMMUNITY_Printer & Label Bridge|Printer & Label Bridge]]
- [[_COMMUNITY_Engine IPC Operations|Engine IPC Operations]]
- [[_COMMUNITY_OPC-UA Connection|OPC-UA Connection]]
- [[_COMMUNITY_Frontend Animation|Frontend Animation]]
- [[_COMMUNITY_Snapshot & State Access|Snapshot & State Access]]
- [[_COMMUNITY_Dashboard Frontend|Dashboard Frontend]]
- [[_COMMUNITY_Design & Packaging Docs|Design & Packaging Docs]]
- [[_COMMUNITY_WebSocket Server|WebSocket Server]]
- [[_COMMUNITY_Design Rationale|Design Rationale]]
- [[_COMMUNITY_IPC REST Handlers|IPC REST Handlers]]
- [[_COMMUNITY_Mailbox Dispatch|Mailbox Dispatch]]
- [[_COMMUNITY_HMI M1 Handlers|HMI M1 Handlers]]
- [[_COMMUNITY_Engine Config|Engine Config]]
- [[_COMMUNITY_State Machines & Types|State Machines & Types]]
- [[_COMMUNITY_OPC-UA Server|OPC-UA Server]]
- [[_COMMUNITY_Config Loading|Config Loading]]
- [[_COMMUNITY_PLC Manager & Interlock|PLC Manager & Interlock]]
- [[_COMMUNITY_Conveyor & Box Model|Conveyor & Box Model]]
- [[_COMMUNITY_Frontend Presets & Render|Frontend Presets & Render]]
- [[_COMMUNITY_Label Downloader|Label Downloader]]
- [[_COMMUNITY_IPC Dispatcher|IPC Dispatcher]]
- [[_COMMUNITY_Logging Library|Logging Library]]
- [[_COMMUNITY_OPC-UA Types|OPC-UA Types]]
- [[_COMMUNITY_Manifest & Ledger|Manifest & Ledger]]
- [[_COMMUNITY_Config & Tests|Config & Tests]]
- [[_COMMUNITY_Audit & Login|Audit & Login]]
- [[_COMMUNITY_Print Tracking|Print Tracking]]
- [[_COMMUNITY_Frontend Status & Controls|Frontend Status & Controls]]
- [[_COMMUNITY_Session Store|Session Store]]
- [[_COMMUNITY_OPC-UA Mailbox Design|OPC-UA Mailbox Design]]
- [[_COMMUNITY_Engine IPC Replies|Engine IPC Replies]]
- [[_COMMUNITY_Fault Definitions|Fault Definitions]]
- [[_COMMUNITY_Dashboard Auth & CSRF|Dashboard Auth & CSRF]]
- [[_COMMUNITY_Prepare Print & Verify|Prepare Print & Verify]]
- [[_COMMUNITY_Session Store (tests)|Session Store (tests)]]
- [[_COMMUNITY_SCARA Animation|SCARA Animation]]
- [[_COMMUNITY_Community 41|Community 41]]
- [[_COMMUNITY_Community 42|Community 42]]
- [[_COMMUNITY_Community 43|Community 43]]
- [[_COMMUNITY_Community 44|Community 44]]
- [[_COMMUNITY_Community 45|Community 45]]
- [[_COMMUNITY_Community 46|Community 46]]
- [[_COMMUNITY_Community 47|Community 47]]
- [[_COMMUNITY_Community 48|Community 48]]
- [[_COMMUNITY_Community 49|Community 49]]
- [[_COMMUNITY_Community 51|Community 51]]
- [[_COMMUNITY_Community 52|Community 52]]
- [[_COMMUNITY_Community 53|Community 53]]
- [[_COMMUNITY_Community 54|Community 54]]
- [[_COMMUNITY_Community 55|Community 55]]
- [[_COMMUNITY_Community 56|Community 56]]
- [[_COMMUNITY_Community 57|Community 57]]
- [[_COMMUNITY_Community 58|Community 58]]
- [[_COMMUNITY_Community 59|Community 59]]
- [[_COMMUNITY_Community 60|Community 60]]
- [[_COMMUNITY_Community 61|Community 61]]
- [[_COMMUNITY_Community 62|Community 62]]
- [[_COMMUNITY_Community 63|Community 63]]
- [[_COMMUNITY_Community 64|Community 64]]
- [[_COMMUNITY_Community 66|Community 66]]
- [[_COMMUNITY_Community 67|Community 67]]
- [[_COMMUNITY_Community 68|Community 68]]
- [[_COMMUNITY_Community 69|Community 69]]
- [[_COMMUNITY_Community 70|Community 70]]
- [[_COMMUNITY_Community 71|Community 71]]
- [[_COMMUNITY_Community 72|Community 72]]
- [[_COMMUNITY_Community 74|Community 74]]
- [[_COMMUNITY_Community 75|Community 75]]
- [[_COMMUNITY_Community 78|Community 78]]
- [[_COMMUNITY_Community 79|Community 79]]
- [[_COMMUNITY_Community 80|Community 80]]
- [[_COMMUNITY_Community 81|Community 81]]
- [[_COMMUNITY_Community 82|Community 82]]
- [[_COMMUNITY_Community 83|Community 83]]
- [[_COMMUNITY_Community 84|Community 84]]
- [[_COMMUNITY_Community 85|Community 85]]
- [[_COMMUNITY_Community 86|Community 86]]
- [[_COMMUNITY_Community 87|Community 87]]
- [[_COMMUNITY_Community 88|Community 88]]
- [[_COMMUNITY_Community 89|Community 89]]
- [[_COMMUNITY_Community 90|Community 90]]
- [[_COMMUNITY_Community 91|Community 91]]
- [[_COMMUNITY_Community 92|Community 92]]
- [[_COMMUNITY_Community 93|Community 93]]
- [[_COMMUNITY_Community 94|Community 94]]
- [[_COMMUNITY_Community 95|Community 95]]
- [[_COMMUNITY_Community 96|Community 96]]
- [[_COMMUNITY_Community 97|Community 97]]
- [[_COMMUNITY_Community 98|Community 98]]
- [[_COMMUNITY_Community 99|Community 99]]
- [[_COMMUNITY_Community 100|Community 100]]
- [[_COMMUNITY_Community 101|Community 101]]
- [[_COMMUNITY_Community 102|Community 102]]
- [[_COMMUNITY_Community 103|Community 103]]
- [[_COMMUNITY_Community 104|Community 104]]
- [[_COMMUNITY_Community 105|Community 105]]
- [[_COMMUNITY_Community 106|Community 106]]
- [[_COMMUNITY_Community 107|Community 107]]
- [[_COMMUNITY_Community 108|Community 108]]
- [[_COMMUNITY_Community 109|Community 109]]
- [[_COMMUNITY_Community 110|Community 110]]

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
- `Store` --semantically_similar_to--> `dashboardSessions`  [INFERRED] [semantically similar]
  shared/session/session.go → ipc-server/internal/webui/auth.go
- `PLC Server Launcher` --conceptually_related_to--> `PLC HMI`  [INFERRED]
  scripts/run-server.sh → plc-simulator/web/static/index.html
- `All Services Startup` --conceptually_related_to--> `HMI Port 8081`  [INFERRED]
  scripts/run-all.sh → config/plc.yaml
- `NewDailyFileWriter()` --calls--> `Errorf()`  [INFERRED]
  shared/logging/daily.go → ipc-server/internal/logx/logx.go
- `main()` --calls--> `NewDailyFileWriter()`  [INFERRED]
  ipc-server/cmd/ipc/main.go → shared/logging/daily.go

## Hyperedges (group relationships)
- **Dashboard Authentication Flow (login, cookie session, protected routes, CSRF)** — auth_test_setupauth, auth_test_testdashboardlogincreatescookiebackedsession, auth_test_testdashboardfailedloginandprotectedroutes, auth_test_testdashboardmutationrequirescsrf, auth_dashboardlogin, auth_requireauth, auth_requiremutation [EXTRACTED 0.95]
- **Batch Preparation and Verification Flow** — core_prepareprint, downloader_download, batches_writemanifest, core_prepareverify, verification_parselbl, verification_prepare, core_verifylabel, verification_verify [EXTRACTED 1.00]
- **OPC UA Mailbox Tag Type Coercion** — values_coerce, mailbox_tagsbyname, mailbox_typebool, mailbox_typestring, mailbox_typeuint32 [EXTRACTED 0.95]
- **Shared Audit Channels** — middleware_auditipc, dispatch_dispatch, bridge_forward, auth_dashboardlogin, audit_auditrecord, audit_store_record [EXTRACTED 1.00]
- **Linux Deployment Artifacts** — build_linux_linux_export, build_linux_service_bundle, build_linux_run_script, build_linux_docker_image [EXTRACTED 1.00]
- **M1/M2 Completion Acknowledgement Flow** — engine_execute_tick, engine_completependingcycle, engine_mirrorcomplete, engine_acknowledgecompletion, opcua_mailboxipc_acknowledgecompletion, app_m2acknowledge [EXTRACTED 1.00]
- **Mailbox Request/Response Round Trip** — opcua_roundtrip, mailbox_reqtags, mailbox_resptags, opcua_server_settag, opcua_server_gettag [EXTRACTED 1.00]
- **Cell Simulation Fault Injection** — cell_config_config, cell_faultoverrides, faults_faultregistry, faults_deviceid [INFERRED 0.85]
- **Incomplete Batch Completion Controls** — batchcompletion_verified_equals_total, batchcompletion_resume_or_cancel, batchcompletion_outstanding_reprint, batchcompletion_atomic_audit_directory [EXTRACTED 1.00]
- **PLC-Owned OPC UA Mailbox Topology** — opcua_v3_inverted_roles, opcplan_nx102_server_constraint, opcplan_per_connection_workers, opcplan_sequence_primary_handshake [EXTRACTED 1.00]
- **Print Apply Verify Execute Flow** — execute_three_subflows, execute_async_ipc_dispatch, execute_cycle_completion, readme_verification_pipeline [EXTRACTED 1.00]
- **PLC HMI Operational Surface** — index_plc_dual_machine_layout, index_plc_live_animation, index_plc_system_controls, index_plc_device_status [EXTRACTED 1.00]
- **Graphify plugin activation flow** — _opencode_opencode_json_config, plugins_graphify_graphifyplugin, plugins_graphify_tool_execute_before, plugins_graphify_graph_json [INFERRED 0.95]

## Communities (111 total, 55 thin omitted)

### Community 0 - "Engine & HMI Core"
Cohesion: 0.06
Nodes (36): HMI m2Acknowledge, HMI startBothCycles, Engine.AcknowledgeCompletion, Engine.CompletePendingCycle, Engine, Engine.executeTick, Engine.handleIPCReply, Engine.ipcDispatcher (+28 more)

### Community 1 - "Cell & Scanner Logic"
Cohesion: 0.05
Nodes (16): AppliedEvent, Cell, New(), Cell Config, FaultOverrides, DeviceID, FaultCode, FaultDef (+8 more)

### Community 2 - "Logging & HTTP Server"
Cohesion: 0.08
Nodes (32): Export(), StoreInstance(), LoadIPCConfig(), auditIPC(), auditRequestIdentity(), responseSuccess(), auditResponseWriter, main() (+24 more)

### Community 3 - "Printer & Label Bridge"
Cohesion: 0.16
Nodes (18): Forward(), LabelRoot(), MaskSensitive(), batchContext, Core, mustJSON(), New(), pickString() (+10 more)

### Community 4 - "Engine IPC Operations"
Cohesion: 0.14
Nodes (5): httpIPC, ipcBaseURL(), IPCProvider, IPCResult, Engine

### Community 5 - "OPC-UA Connection"
Cohesion: 0.10
Nodes (6): connection, Default(), Warnf(), newConnection(), Manager, NewManager()

### Community 6 - "Frontend Animation"
Cohesion: 0.09
Nodes (27): applyTimestamps, BOX_COLORS, boxes, canvas, ctx, deviceFaultCodes, deviceFaults, draw() (+19 more)

### Community 8 - "Dashboard Frontend"
Cohesion: 0.13
Nodes (26): appendLog(), auditContent, auditQuery(), auditStatus(), auditTab, batchCount, batchesContent, batchesTab (+18 more)

### Community 9 - "Design & Packaging Docs"
Cohesion: 0.08
Nodes (26): Linux Docker Image, Linux Export Package, Packaged Run Script, Linux Service Bundle, Emergency Stop Icon, Audit Log Tab, Batch Cards Tab, IPC Server Dashboard (+18 more)

### Community 10 - "WebSocket Server"
Cohesion: 0.14
Nodes (6): connWriter, HMIMessage, PLCResponse, Server, faultSignature(), UpdateMessage

### Community 12 - "Design Rationale"
Cohesion: 0.09
Nodes (22): Retained Atomic Batch Audit Directory, Outstanding Reprint Set, Complete-or-Cancel Batch Actions, Verified-Equals-Total Completeness, Batch Fields Before State Notification, Continuous Conveyor Model, Dual-PLC Label Line Workflow, Pending-to-Held Label Code Propagation (+14 more)

### Community 13 - "IPC REST Handlers"
Cohesion: 0.23
Nodes (19): AcknowledgeCompletion(), BatchDetail(), Batches(), ClearLine(), CompleteBatch(), ConfirmSample(), errResp(), Health() (+11 more)

### Community 14 - "Mailbox Dispatch"
Cohesion: 0.17
Nodes (14): connection, mailboxEndpoint(), respCode(), asInt(), asInt16(), asInt32(), asString(), asUint16() (+6 more)

### Community 15 - "HMI M1 Handlers"
Cohesion: 0.12
Nodes (21): handleActionResponse(), m1ClearLine(), m1ConfirmSample(), m1FeedBox(), m1Login(), m1Logout(), m1PreparePrint(), m1PrintSample() (+13 more)

### Community 16 - "Engine Config"
Cohesion: 0.11
Nodes (10): Config, DefaultConfig(), FastConfig(), NewEngine(), NewEngineWithConfig(), TestIPCConnectionStatusIsExposedInSnapshot(), NewPLC2StateMachine(), NewStateMachine() (+2 more)

### Community 17 - "State Machines & Types"
Cohesion: 0.12
Nodes (16): Engine.PreparePrint, Engine.StartMirrorCycle, Manager.HandleCycleStart, NewPLC2StateMachine (M2), NewStateMachine (M1), StateMachine.Transition, AnalogIO, Batch (+8 more)

### Community 18 - "OPC-UA Server"
Cohesion: 0.17
Nodes (6): getDefaultStateVal(), NewOPCUAServer(), operatorForPLC(), OPCUAConfig, startLegacyOPCUAServer(), Server

### Community 19 - "Config Loading"
Cohesion: 0.10
Nodes (14): AuditConfig, Auth, Config, HMIServerConfig, IPCConfig, LabelConfig, OpcUAConfig, PLCConfig (+6 more)

### Community 21 - "Conveyor & Box Model"
Cohesion: 0.15
Nodes (6): Box, BoxEvent, BoxPhase, Conveyor, clamp01(), ScanEvent

### Community 22 - "Frontend Presets & Render"
Cohesion: 0.23
Nodes (16): applyPresetToM1(), applyPresetToM2(), handlePLCUpdate(), loadPreset(), parseINI(), renderDefaultScreens(), renderM1Screen(), renderM1Variables() (+8 more)

### Community 23 - "Label Downloader"
Cohesion: 0.23
Nodes (7): Downloader, filesWithExtension(), ResolveURL(), validFileName(), validSegment(), Manifest, Errorf()

### Community 24 - "IPC Dispatcher"
Cohesion: 0.28
Nodes (3): argString(), buildResult(), Server

### Community 25 - "Logging Library"
Cohesion: 0.17
Nodes (3): Entry, Level, Logger

### Community 26 - "OPC-UA Types"
Cohesion: 0.15
Nodes (15): TagsByName, TypeBool, TypeInt16, TypeInt32, TypeString, TypeUint16, TypeUint32, asInt16 (+7 more)

### Community 27 - "Manifest & Ledger"
Cohesion: 0.22
Nodes (13): Detail, ledgerFile, Manifest, Details(), List(), readLedger(), readManifest(), readSummary() (+5 more)

### Community 28 - "Config & Tests"
Cohesion: 0.14
Nodes (14): setupAuthTest, Configure (bridge), startLegacyOPCUAServer, startLegacyOPCUAServer (stub), AuditConfig, Config (top-level), IPCConfig, LoadConfig (+6 more)

### Community 29 - "Audit & Login"
Cohesion: 0.17
Nodes (12): AuditExport, Audit Record API, Core Login, HTTP Login Handler, Legacy OPC-UA Login Dispatch, Legacy OPC-UA Execute Command, IPC Audit Middleware, Write IPC Result (+4 more)

### Community 32 - "Frontend Status & Controls"
Cohesion: 0.18
Nodes (12): handleCellUpdate(), handleFaultEvent(), handleRestart(), renderAllDeviceFaults(), renderDeviceFaults(), restartSystem(), seedDeviceFaults(), showSystemStatus() (+4 more)

### Community 33 - "Session Store"
Cohesion: 0.24
Nodes (3): toUpperCase(), Store, Session

### Community 34 - "OPC-UA Mailbox Design"
Cohesion: 0.18
Nodes (11): MailboxIPC Provider, IPC PLC Connections and Remote Server, NX102 OPC UA Server Constraint, One-In-Flight Mailbox Rule, Per-PLC OPC UA Workers, Sequence-Correlated Mailbox Handshake, OPC UA v3 Inverted Roles, PLC and HMI Endpoint Configuration (+3 more)

### Community 35 - "Engine IPC Replies"
Cohesion: 0.18
Nodes (7): intFromData(), EngineType, executeController, executeStats, ipcReply, ipcTask, PLCError

### Community 36 - "Fault Definitions"
Cohesion: 0.24
Nodes (5): DeviceID, FaultCode, FaultDef, FindFaultDef(), FaultState

### Community 37 - "Dashboard Auth & CSRF"
Cohesion: 0.28
Nodes (9): Frontend Login Flow, dashboardCookie, DashboardLogin, DashboardMe, dashboardSessions, RequireMutation, TestDashboardFrontendUsesServerSession, TestDashboardLoginCreatesCookieBackedSession (+1 more)

### Community 38 - "Prepare Print & Verify"
Cohesion: 0.25
Nodes (8): Write Batch Manifest, Core PreparePrint, Core PrepareVerify, Download Label Batch, HTTP PreparePrint Handler, Update PLC Session, Parse LBL Codes, Prepare Verification Ledger

### Community 40 - "SCARA Animation"
Cohesion: 0.32
Nodes (8): advanceBoxes(), computeEndEffector(), el(), frame(), lerp(), reconcileBoxes(), updateAnimStats(), updateScara()

### Community 41 - "Community 41"
Cohesion: 0.33
Nodes (4): Frontend Audit Loading, Audit API, AuditDelete, Store

### Community 42 - "Community 42"
Cohesion: 0.33
Nodes (6): Configure(), Entry, Input, marshalRedacted(), Open(), redact()

### Community 43 - "Community 43"
Cohesion: 0.29
Nodes (7): RequireAuth, TestDashboardFailedLoginAndProtectedRoutes, IPC Server Main, newMux, TestConfirmCloseRequiresAuthenticationAndCSRF, TestDashboardAuthRoutesArePublic, TestDashboardDataRoutesRequireAuthentication

### Community 44 - "Community 44"
Cohesion: 0.29
Nodes (7): OPC-UA Execute, OPC-UA Publish Loop, IPC Core, Build Mailbox Request, OPC-UA Audited Dispatch, OPC-UA Dispatch Core, M1 to M2 Batch Handoff

### Community 45 - "Community 45"
Cohesion: 0.33
Nodes (3): Robot, robotEvents, RobotState

### Community 46 - "Community 46"
Cohesion: 0.33
Nodes (6): DailyFileWriter, ensureFileLocked, Logger, SetOutput, WriteToFile, SetOutput

### Community 47 - "Community 47"
Cohesion: 0.47
Nodes (5): OpenCode Configuration (opencode.json), graphify-out/graph.json, GraphifyPlugin(), Graphify knowledge graph reminder mechanism, tool.execute.before hook

### Community 49 - "Community 49"
Cohesion: 0.33
Nodes (3): LabelRecord, Ledger, VerifyAttempt

### Community 51 - "Community 51"
Cohesion: 0.40
Nodes (5): AllDeviceIDs, DeviceIPC, DevicePLCM1, DevicePrinter51, DeviceRobot

### Community 54 - "Community 54"
Cohesion: 0.50
Nodes (4): Log, Errorf, Infof, Warnf

### Community 56 - "Community 56"
Cohesion: 0.67
Nodes (3): Core VerifyLabel, HTTP VerifyLabel Handler, Verify Label Code

### Community 60 - "Community 60"
Cohesion: 0.67
Nodes (3): InPrinterPlateEmpty, OutPrinterDispense, Printer

### Community 63 - "Community 63"
Cohesion: 0.67
Nodes (3): OutSorterPass, OutSorterReject, Sorter

### Community 64 - "Community 64"
Cohesion: 0.67
Nodes (3): Frontend Confirm Close, Core CompleteBatch, HTTP CompleteBatch Handler

## Ambiguous Edges - Review These
- `OpenCode Plugin Dependency` → `All Services Startup`  [AMBIGUOUS]
  .opencode/package.json · relation: conceptually_related_to

## Knowledge Gaps
- **210 isolated node(s):** `dashboardSession`, `logsDiv`, `countSpan`, `batchList`, `batchCount` (+205 more)
  These have ≤1 connection - possible missing edges or undocumented components.
- **55 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **What is the exact relationship between `OpenCode Plugin Dependency` and `All Services Startup`?**
  _Edge tagged AMBIGUOUS (relation: conceptually_related_to) - confidence is low._
- **Why does `Errorf()` connect `Label Downloader` to `Engine & HMI Core`, `Logging & HTTP Server`, `Printer & Label Bridge`, `OPC-UA Connection`, `Community 41`, `Community 42`, `Engine Actions`, `IPC REST Handlers`, `Community 48`, `Engine Config`, `OPC-UA Server`, `PLC Manager & Interlock`, `Manifest & Ledger`, `Print Tracking`?**
  _High betweenness centrality (0.343) - this node is a cross-community bridge._
- **Why does `parseInt()` connect `HMI M1 Handlers` to `Logging & HTTP Server`, `OPC-UA Connection`, `Mailbox Dispatch`?**
  _High betweenness centrality (0.106) - this node is a cross-community bridge._
- **Why does `Manager` connect `PLC Manager & Interlock` to `Community 43`, `Community 44`, `Label Downloader`?**
  _High betweenness centrality (0.071) - this node is a cross-community bridge._
- **Are the 50 inferred relationships involving `Errorf()` (e.g. with `randomToken()` and `.PrintSample()`) actually correct?**
  _`Errorf()` has 50 INFERRED edges - model-reasoned connections that need verification._
- **What connects `dashboardSession`, `logsDiv`, `countSpan` to the rest of the system?**
  _235 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `Engine & HMI Core` be split into smaller, more focused modules?**
  _Cohesion score 0.06120218579234973 - nodes in this community are weakly interconnected._