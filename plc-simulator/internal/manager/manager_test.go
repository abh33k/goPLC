package manager

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
)

// fakeIPC is a minimal IPC fake so manager-level flows run without a live
// ipc-server. The engine package exposes SetIPCForTesting for exactly this.
type fakeIPC struct {
	seq   map[string]int
	total map[string]int
}

func (f *fakeIPC) reset() {
	f.seq = map[string]int{}
	f.total = map[string]int{}
}

func (f *fakeIPC) PrintRequest(operator string, flag int) engine.IPCResult {
	if f.seq == nil {
		f.reset()
	}
	seq := f.seq[operator]
	if flag >= 1 {
		seq++
	}
	total := f.total[operator]
	if total == 0 {
		total = 2
	}
	f.seq[operator] = seq
	return engine.IPCResult{Success: true, Message: "print requested", Data: map[string]interface{}{
		"seq":           seq,
		"labelsPrinted": seq,
		"labelsTotal":   total,
		"complete":      seq >= total,
	}}
}

func (f *fakeIPC) Login(username, password string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) Logout(username string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) SelectOBD(operator, obd, workstation string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) PrintSample(operator, obd, workstation string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) ConfirmSample(operator, obd, workstation string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) LineClear(operator, obd, workstation string) engine.IPCResult {
	return engine.IPCResult{Success: true, Data: map[string]interface{}{"clear_id": "SIM-CLEAR"}}
}

func (f *fakeIPC) PreparePrint(operator, obd, workstation, mat, lot string, quantity int32) engine.IPCResult {
	return engine.IPCResult{Success: true, Data: map[string]interface{}{"bcid": "SIM-BCID"}}
}

func (f *fakeIPC) PrepareVerify(operator, obd, bcid, mat, lot string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) VerifyLabel(operator, bc2d string) engine.IPCResult {
	if bc2d == "" {
		return engine.IPCResult{Success: false}
	}
	return engine.IPCResult{Success: true}
}

func (f *fakeIPC) LabelApplied(operator, labelCode string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}

func prepareM1(t *testing.T, e *engine.Engine) {
	t.Helper()
	if err := e.Login("admin", "pass"); err != nil {
		t.Fatalf("M1 Login failed: %v", err)
	}
	if err := e.SelectOBD("BATCH-001", "51"); err != nil {
		t.Fatalf("M1 SelectOBD failed: %v", err)
	}
	if err := e.PrintSample(); err != nil {
		t.Fatalf("M1 PrintSample failed: %v", err)
	}
	if err := e.ConfirmSample(); err != nil {
		t.Fatalf("M1 ConfirmSample failed: %v", err)
	}
	if err := e.ClearLine(); err != nil {
		t.Fatalf("M1 ClearLine failed: %v", err)
	}
}

// TestManagerEmergencyStopAndResetAtomic verifies the manager halts both
// engines into FAULTED together and restores both to PREPARED, re-syncing the
// retained batch to M2.
func TestManagerEmergencyStopAndResetAtomic(t *testing.T) {
	previous := engine.SetIPCForTesting(&fakeIPC{})
	t.Cleanup(func() { engine.SetIPCForTesting(previous) })

	mgr := NewManager()
	mgr.AddPLC("PLC1", engine.EngineTypePLC1, 0)
	mgr.AddPLC("PLC2", engine.EngineTypePLC2, 0)
	mgr.SetupInterlocking()

	m1 := mgr.GetM1()
	m2 := mgr.GetM2()
	m1.Start()
	m2.Start()
	t.Cleanup(func() {
		m1.Stop()
		m2.Stop()
	})

	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 Login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("M1 PreparePrint failed: %v", err)
	}
	if err := mgr.HandleCycleStart(0); err != nil {
		t.Fatalf("HandleCycleStart failed: %v", err)
	}
	if m1.GetCurrentState() != "RUNNING" {
		t.Fatalf("Expected M1 RUNNING, got %s", m1.GetCurrentState())
	}

	if err := mgr.HandleEmergencyStop(); err != nil {
		t.Fatalf("HandleEmergencyStop failed: %v", err)
	}
	if m1.GetCurrentState() != "FAULTED" || m2.GetCurrentState() != "FAULTED" {
		t.Fatalf("Expected both FAULTED, got M1=%s M2=%s", m1.GetCurrentState(), m2.GetCurrentState())
	}
	if m1.GetState().Running || m2.GetState().Running {
		t.Error("Expected Running cleared on both engines")
	}
	if obd := m1.GetState().Batch.OBD; obd != "BATCH-001" {
		t.Errorf("Expected M1 OBD retained, got %q", obd)
	}

	if err := mgr.HandleResetSystem(); err != nil {
		t.Fatalf("HandleResetSystem failed: %v", err)
	}
	if m1.GetCurrentState() != "PREPARED" || m2.GetCurrentState() != "PREPARED" {
		t.Fatalf("Expected both PREPARED, got M1=%s M2=%s", m1.GetCurrentState(), m2.GetCurrentState())
	}
	if !m1.GetState().Prepared || !m2.GetState().Prepared {
		t.Error("Expected Prepared restored on both engines")
	}
	if got := m1.GetFaultType(); got != "" {
		t.Errorf("Expected M1 fault cleared, got %q", got)
	}
	if got := m2.GetState().Batch.BCID; got != "SIM-BCID" {
		t.Errorf("Expected M2 batch re-synced after reset, got bcid %q", got)
	}
}

func assertListening(t *testing.T, port int) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf(":%d", port), 2*time.Second)
	if err != nil {
		t.Fatalf("expected a TCP listener on :%d, got %v", port, err)
	}
	conn.Close()
}

// TestManagerRestartAll verifies that RestartAll tears down both simulated PLCs
// and boots fresh engine + server instances into IDLE on the same ports.
func TestManagerRestartAll(t *testing.T) {
	previous := engine.SetIPCForTesting(&fakeIPC{})
	t.Cleanup(func() { engine.SetIPCForTesting(previous) })

	const m1Port = 14840
	const m2Port = 14841

	mgr := NewManager()
	mgr.AddPLC("PLC1", engine.EngineTypePLC1, m1Port)
	mgr.AddPLC("PLC2", engine.EngineTypePLC2, m2Port)
	mgr.SetupInterlocking()
	t.Cleanup(mgr.StopAll)

	if err := mgr.StartAll(); err != nil {
		t.Fatalf("StartAll failed: %v", err)
	}
	assertListening(t, m1Port)
	assertListening(t, m2Port)

	m1Before := mgr.GetM1()
	m2Before := mgr.GetM2()
	prepareM1(t, m1Before)
	if m1Before.GetCurrentState() == "IDLE" {
		t.Fatal("M1 should be past IDLE before restart")
	}

	if err := mgr.RestartAll(); err != nil {
		t.Fatalf("RestartAll failed: %v", err)
	}

	m1After := mgr.GetM1()
	m2After := mgr.GetM2()
	if m1After == m1Before || m2After == m2Before {
		t.Fatal("expected new engine instances after restart")
	}
	if m1After.GetCurrentState() != "IDLE" || m2After.GetCurrentState() != "IDLE" {
		t.Fatalf("expected IDLE after restart, got M1=%s M2=%s",
			m1After.GetCurrentState(), m2After.GetCurrentState())
	}
	if obd := m1After.GetState().Batch.OBD; obd != "" {
		t.Errorf("expected batch discarded after restart, got OBD %q", obd)
	}
	if got := m1After.GetFaultType(); got != "" {
		t.Errorf("expected fault cleared after restart, got %q", got)
	}

	assertListening(t, m1Port)
	assertListening(t, m2Port)

	if err := mgr.RestartAll(); err != nil {
		t.Fatalf("second RestartAll failed: %v", err)
	}
}
