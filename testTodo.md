# Test TODO

This file records manual test scenarios for the current implementation and
future automated test work. New feature work should update this file instead
of adding test code unless automation is explicitly requested.

## Current Pending Manual Tests

### IPC Runtime

- [ ] Start the IPC server with `./scripts/run-ipc.sh` while an older IPC process is running; confirm the old process is killed and port `18500` is reused.
- [ ] Open `http://localhost:18500/` and confirm the Logs and Sessions tabs load.
- [ ] Log in through the IPC dashboard with valid Loftware credentials.
- [ ] Confirm invalid credentials do not create a session.
- [ ] Confirm session data updates after OBD selection, line clearance, and PreparePrint.
- [ ] Confirm passwords never appear unmasked in the dashboard logs.
- [ ] Stop the remote Loftware service and confirm IPC requests return a clear failure message.

### PLC Runtime

- [ ] Start the PLC server with `./scripts/run-server.sh` while an older PLC process is running; confirm ports `8081`, `4840`, and `4841` are reused.
- [ ] Complete the M1 flow: login, select OBD, print sample, confirm sample, clear line, prepare print, and run cycle.
- [ ] Confirm the HMI action is named `Confirm Sample`, not `Confirm Print`.
- [ ] Confirm M1 displays the Loftware-provided `ClearID` after line clearance.
- [ ] Confirm M1 displays the Loftware-provided `BCID` after PreparePrint.
- [ ] Confirm M2 receives the same OBD, BCID, ClearID, MAT, LOT, and quantity as M1.
- [ ] Confirm PreparePrint is blocked when M2 is not logged in.
- [ ] Confirm M2 not ready causes no IPC request and no label download.
- [ ] Confirm successful IPCPreparePrint transitions both M1 and M2 to PREPARED.
- [x] Confirm M2 makes a separate PrepareVerify IPC request during M1 PreparePrint.
- [ ] Confirm logout is blocked while a cycle is running.
- [ ] Confirm Run Same OBD and Run New OBD reset the expected batch fields.

### System Controls

- [ ] Confirm the bottom panel no longer displays the interlock placeholder.
- [ ] Confirm RESET SYSTEM renders as a square green button with a black border.
- [ ] Confirm RESET SYSTEM displays its dummy status message and does not change PLC state.
- [ ] Confirm E-STOP renders as a red circle with a black border and black `E`.
- [ ] Confirm E-STOP toggles its visual state and status message.
- [ ] Confirm E-STOP does not change PLC state or stop a running cycle yet.
- [ ] Confirm both controls remain usable on mobile layout.

### Label Downloading

- [ ] Run PreparePrint against Loftware with a valid `download_url` and confirm `.lbl` and `.prn` files are saved under `LabelDL/<OBD>/<BCID>/`.
- [ ] Verify relative `download_url` values resolve correctly against the configured Loftware URL.
- [ ] Verify absolute `download_url` values resolve correctly.
- [ ] Confirm label downloads use the configured Loftware Basic Auth credentials.
- [ ] Confirm a download response without `bcid` fails PreparePrint.
- [ ] Confirm a download response without `download_url` fails PreparePrint.
- [ ] Confirm a listing without an `.lbl` file fails PreparePrint.
- [ ] Stop the download server partway through a download and confirm no incomplete final batch directory remains.
- [ ] Confirm unsafe OBD, BCID, and filename values cannot write outside the configured label root.
- [ ] Repeat PreparePrint for an existing OBD/BCID and confirm the operation fails without overwriting the existing batch.
- [ ] Confirm downloaded files are finalized atomically and are readable after the IPC process restarts.

### Verification

- [ ] Complete PrepareVerify after a successful PreparePrint.
- [ ] Confirm PrepareVerify reads BC2D codes from `<BCID>.lbl` and creates `<BCID>.verify.json`.
- [ ] Confirm verification data is no longer created during PreparePrint (removed to PrepareVerify).
- [ ] Confirm PrepareVerify fails when no active OBD or BCID exists.
- [ ] Confirm PrepareVerify fails when the `.lbl` file is missing.
- [ ] Verify a valid BC2D code through the HMI/API `verifyLabel` action.
- [ ] Confirm the verified BC2D is recorded in `<BCID>.verify.json` with a timestamp.
- [ ] Confirm an unknown BC2D is rejected.
- [ ] Confirm a duplicate BC2D verification is rejected.
- [ ] Confirm blank scan is logged as `IPCVerifyCalled {"BC2D":"",...}` and returns failure.
- [ ] Restart the IPC server and confirm previous verification state is retained.
- [ ] Verify using separate M1 and M2 operators.
- [ ] Confirm verification state is isolated between different OBD/BCID batches.

### Label Code Flow

- [ ] Confirm each `IPCPrintRequest` returns a unique `labelCode`.
- [ ] Confirm the pasted box code matches the `labelCode` from the print response.
- [ ] Confirm the scanned BC2D matches the IPC verification request payload.
- [ ] Confirm the first box receives CODE-1, not CODE-2 (no overwrite race).
- [ ] Confirm the last box receives the correct final code.
- [ ] Confirm paste failure retains the same label code for retry.

### M2 Completion Interlock

- [ ] Confirm M2 reaches CYCLE_COMPLETED before M1.
- [ ] Confirm M1 stays RUNNING after all boxes drain.
- [ ] Confirm M1 transitions to CYCLE_COMPLETED only after M2 AcknowledgeCompletion.
- [ ] Confirm Run Same/Run New OBD works after M2 acknowledgement.

### Animation Panel

- [ ] Confirm SCANNED LABELCODE shows the last scanned code during a cycle.
- [ ] Confirm SCANNED LABELCODE clears to `--` on new cycle start.
- [ ] Confirm AUTO FEED toggle starts/stops 3-second box feeding.
- [ ] Confirm boxes move continuously (no stop at robot/scanner) in the canvas.
- [ ] Confirm robot tracks and pastes on moving boxes visually.

### Application Logging

- [ ] Start both servers and confirm `applogs/YYYY-MM-DD.ipc.log` and `.plc.log` exist.
- [ ] Confirm standard `log.Printf` output appears in the PLC log file.
- [ ] Confirm structured `IPCVerifyCalled` entries appear in the IPC log file.
- [ ] Confirm log files roll over when the system date changes (or by testing date shift).
- [ ] Confirm console output still works after log file rotation.

### Batch Dashboard

- [ ] Confirm the Batches tab is visible and selectable in the IPC dashboard.
- [ ] Confirm a successfully prepared/downloaded batch appears in the batch table.
- [ ] Confirm OBD, BCID, MAT, LOT, quantity, downloaded file count, and verification count are correct.
- [ ] Expand a batch and confirm all `.lbl` BC2D codes are listed with verification state and timestamp.
- [ ] Confirm verification counts update after a successful BC2D verification.
- [ ] Confirm failed label downloads do not create a batch row.
- [ ] Confirm malformed or incomplete batch directories do not crash the dashboard.
- [ ] Confirm the Batches tab remains usable after restarting the IPC server.
- [ ] Confirm print tracking is shown as unavailable/not tracked rather than reporting fabricated counts.
- [ ] Confirm Confirm & Close is not offered until print tracking and completion behavior are implemented.

### Manual Loftware Smoke Test

- [ ] Against the approved Loftware development environment, run login → select OBD → print sample → confirm sample → clear line → prepare print.
- [ ] Record the actual Loftware response shape for `download_url`, `bcid`, `clear_id`, MAT, and LOT.
- [ ] Confirm the downloaded files match the returned BCID and OBD.
- [ ] Complete PrepareVerify and verify at least one real BC2D label.
- [ ] Record any production-only authentication, URL, filename, or response differences.

## Future Automated Tests

### Downloader

- [ ] Test authenticated listing and file requests.
- [ ] Test relative and absolute URL resolution.
- [ ] Test duplicate links and unsupported file extensions.
- [ ] Test non-200 listing and file responses.
- [ ] Test missing `.lbl` validation.
- [ ] Test temporary-directory cleanup after failure.
- [ ] Test atomic finalization.
- [ ] Test path traversal protection.

### Verification Store

- [ ] Test Prepare and JSON persistence.
- [ ] Test reload after process restart.
- [ ] Test valid verification.
- [ ] Test unknown BC2D.
- [ ] Test duplicate BC2D.
- [ ] Test malformed verification data.
- [ ] Test concurrent verification updates.

### IPC and PLC Integration

- [ ] Test PreparePrint download failure leaves PLC state uncommitted.
- [ ] Test PrepareVerify failure leaves M2 state uncommitted.
- [ ] Test VerifyLabel payload includes BC2D.
- [ ] Test separate M1/M2 operator sessions.
- [ ] Test IPC connection loss during every workflow action.
- [ ] Test recovery after IPC and Loftware restart.

### Deferred Features

- [ ] Port print tracking when label printing is enabled.
- [ ] Port PNG/ZPL preview rendering when required.
- [ ] Restore the IPC dashboard Batches tab.
- [ ] Add batch detail and Confirm & Close tests.
- [ ] Add metrics/OEE tests if metrics are implemented.
- [ ] **OPC UA porting**: expose the current PLC workflow, cell devices, live
      counters, faults, batch state, and control actions through the OPC UA
      interface with contract and interoperability tests.
- [ ] **3D visualization**: add a 3D representation of the print/apply and
      verification line, synchronized with PLC snapshots, conveyor positions,
      robot tracking, scanner results, sorter routing, and fault states.

## Completed Verification

- [x] IPC client contract tests implemented and passing.
- [x] IPC handler contract tests implemented and passing.
- [x] Bridge contract and timeout tests implemented and passing.
- [x] IPC route registration tests implemented and passing.
- [x] Cross-process PLC/IPC workflow tests implemented and passing.
- [x] Build, vet, formatting, and JavaScript syntax checks passing.
