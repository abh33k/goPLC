# OPC UA Implementation Plan

## Overview: automated label printing cycle
## Key sections: IPC handlers, PLC integration, UI updates, testing steps

## 1. IPC Handlers (Engine Side)
- **PreparePrintJob**: Takes OBD, MAT, LOT, Qty → returns BCID, LabelsTotal. Updates Batch.
- **StartCycle**: Initiates cycle. PLC writes CycleStart=1 → IPC immediately prints Label 1. Sets PrinterState=Printing.
- **LabelCleared**: PLC writes this when robot picks label. IPC increments LabelsPrinted, prints next label, resets LabelCleared=0.
- **PasteFailed**: PLC writes this when paste fails (sensor). IPC skips paste step for current label, prints next label immediately, resets PasteFailed=0.
- **PrintComplete**: IPC sets true when LabelsPrinted == LabelsTotal. PLC reads to trigger CYCLE_COMPLETED.

## 2. PLC Integration
- **CycleStart**: PLC writes to IPC (boolean). Triggers immediate print of first label.
- **LabelCleared**: PLC reads robot pick sensor → writes LabelCleared=1 to IPC. Resets to 0 after IPC processes.
- **PasteFailed**: PLC reads paste sensor → if failed, writes PasteFailed=1 to IPC. Resets to 0 after IPC processes.
- **PrintComplete**: PLC reads IPC signal → transitions to CYCLE_COMPLETED state.

## 3. UI Updates (Web Frontend)
- **PrinterState**: Real-time status (Idle, Printing, LabelReady, CycleComplete).
- **LabelsPrinted**: Counter updated on each print.
- **PrintComplete**: Toast notification on cycle completion.
- **PasteFailed**: Show "Paste Failed — skipping label" toast + indicator in `panel-message` zone.
- **Error Handling**: Show "Pick Failed" error if robot signal invalid (future phase).

## 4. Testing Steps
- **Unit Tests**: Mock IPC handlers for PreparePrintJob, StartCycle, LabelCleared, PasteFailed.
- **Integration Tests**: Simulate robot pick signal → verify next label prints. Simulate paste failure → verify next label prints without waiting.
- **End-to-End**: Cycle start → all labels printed → PrintComplete signal received. Cycle with paste failures → skipped labels → cycle completes.

## 5. Future Enhancements
- Pick Failed error handling (robot signal timeout).
- Label count reset for new cycle.
- UI progress bar for label printing.
- Retry logic for failed paste (reprint skipped label).