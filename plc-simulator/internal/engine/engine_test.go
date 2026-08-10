package engine

import (
	"testing"

	"github.com/abheek/goPLC/plc-simulator/internal/cell"
	"github.com/abheek/goPLC/shared/types"
)

func newTestEngine(t *testing.T, kind EngineType) (*Engine, *recordingIPC) {
	t.Helper()
	ipc := newRecordingIPC()
	cfg := cell.FastConfig()
	e := NewEngineWithConfig("PLC1", kind, 1, cfg)
	e.SetIPCProvider(ipc)
	t.Cleanup(e.Stop)
	return e, ipc
}

func driveM1To(t *testing.T, e *Engine, m2 *Engine) {
	t.Helper()
	if err := e.Login("operator", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectOBD("OBD-1", "51"); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmSample(); err != nil {
		t.Fatal(err)
	}
	if err := e.ClearLine(); err != nil {
		t.Fatal(err)
	}
	if m2 != nil {
		if err := m2.Login("checker", "secret"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEngineWorkflowAndBatchFields(t *testing.T) {
	e, ipc := newTestEngine(t, EngineTypePLC1)
	if err := e.Login("operator", "secret"); err != nil {
		t.Fatal(err)
	}
	if e.GetCurrentState() != types.LOGGED_IN.String() || !ipc.called("login") {
		t.Fatal("login was not applied")
	}
	if err := e.SelectOBD("OBD-1", "51"); err != nil {
		t.Fatal(err)
	}
	if err := e.PrintSample(); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmSample(); err != nil {
		t.Fatal(err)
	}
	if err := e.ClearLine(); err != nil {
		t.Fatal(err)
	}
	if got := e.GetState().Batch.ClearID; got != "CLEAR-TEST" {
		t.Fatalf("clear ID = %q", got)
	}
	if err := e.PreparePrint("MAT-1", "LOT-1", 2); err != nil {
		t.Fatal(err)
	}
	state := e.GetState()
	if e.GetCurrentState() != types.PREPARED.String() || !state.Prepared || state.Batch.BCID != "BCID-TEST" || state.Batch.Quantity != 2 {
		t.Fatalf("unexpected prepared state: %+v", state)
	}
}

func TestPreparePrintRequiresM2Login(t *testing.T) {
	m1, _ := newTestEngine(t, EngineTypePLC1)
	m2, _ := newTestEngine(t, EngineTypePLC2)
	m1.SetM2Engine(m2)
	driveM1To(t, m1, nil)
	if err := m1.PreparePrint("MAT", "LOT", 1); err == nil {
		t.Fatal("expected M2 login interlock")
	}
}

func TestEngineBatchSyncAndStats(t *testing.T) {
	m1, _ := newTestEngine(t, EngineTypePLC1)
	m2, _ := newTestEngine(t, EngineTypePLC2)
	batch := types.Batch{OBD: "OBD", BCID: "BCID", Quantity: 4}
	m2.SyncBatch(batch)
	m2.SyncExecuteStats(1, 2, 3, 4)
	if got := m2.GetState().Batch; got != batch {
		t.Fatalf("batch = %+v", got)
	}
	if a, s, p, r := m2.GetExecuteStats(); a != 1 || s != 2 || p != 3 || r != 4 {
		t.Fatalf("stats = %d/%d/%d/%d", a, s, p, r)
	}
	if m1.GetM2Engine() != nil {
		t.Fatal("unexpected M2 link")
	}
}

func TestEngineFaultLifecycle(t *testing.T) {
	e, _ := newTestEngine(t, EngineTypePLC1)
	if err := e.Login("operator", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectOBD("OBD", "51"); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmSample(); err != nil {
		t.Fatal(err)
	}
	if err := e.ClearLine(); err != nil {
		t.Fatal(err)
	}
	if err := e.PreparePrint("MAT", "LOT", 1); err != nil {
		t.Fatal(err)
	}
	if err := e.EmergencyStop(); err != nil {
		t.Fatal(err)
	}
	if e.GetCurrentState() != types.FAULTED.String() {
		t.Fatalf("state = %s", e.GetCurrentState())
	}
	e.InjectFault(string(types.DeviceRobot), "F101")
	if len(e.GetActiveFaults()) != 1 {
		t.Fatal("fault was not recorded")
	}
	e.ClearFault(string(types.DeviceRobot))
	if len(e.GetActiveFaults()) != 0 {
		t.Fatal("fault was not cleared")
	}
	if err := e.ResetSystem(); err != nil {
		t.Fatal(err)
	}
	if e.GetCurrentState() != types.PREPARED.String() {
		t.Fatalf("state after reset = %s", e.GetCurrentState())
	}
}

func TestEngineSnapshotsAndProviderOverride(t *testing.T) {
	e, ipc := newTestEngine(t, EngineTypePLC1)
	panel := e.GetPanelSnapshot()
	if panel["plcID"] != "PLC1" || panel["engineType"] != "PLC1" {
		t.Fatalf("panel = %+v", panel)
	}
	if e.GetCellSnapshot() == nil || e.GetSnapshot()["cell"] == nil {
		t.Fatal("cell snapshot missing")
	}
	if e.GetEngineType() != EngineTypePLC1 {
		t.Fatal("unexpected engine type")
	}
	if err := e.Login("op", "pw"); err != nil {
		t.Fatal(err)
	}
	if !ipc.called("login") {
		t.Fatal("provider override was not used")
	}
}

func TestEngineIPCConnectionFault(t *testing.T) {
	e, _ := newTestEngine(t, EngineTypePLC1)
	e.InjectFault(string(types.DeviceIPC), "F301")
	if err := e.Login("operator", "secret"); err == nil {
		t.Fatal("login should fail while IPC is faulted")
	}
	e.ClearFault(string(types.DeviceIPC))
	if err := e.Login("operator", "secret"); err != nil {
		t.Fatal(err)
	}
}
