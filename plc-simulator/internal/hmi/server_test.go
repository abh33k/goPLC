package hmi

import (
	"testing"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/plc-simulator/internal/manager"
)

type hmiIPC struct{}

func (hmiIPC) Login(string, string, string) engine.IPCResult { return engine.IPCResult{Success: true} }
func (hmiIPC) Logout(string) engine.IPCResult                { return engine.IPCResult{Success: true} }
func (hmiIPC) SelectOBD(string, string, string) engine.IPCResult {
	return engine.IPCResult{Success: true}
}
func (hmiIPC) PrintSample(string) engine.IPCResult   { return engine.IPCResult{Success: true} }
func (hmiIPC) ConfirmSample(string) engine.IPCResult { return engine.IPCResult{Success: true} }
func (hmiIPC) LineClear(string) engine.IPCResult {
	return engine.IPCResult{Success: true, Data: map[string]interface{}{"clear_id": "C"}}
}
func (hmiIPC) PreparePrint(string, string, string, int32) engine.IPCResult {
	return engine.IPCResult{Success: true, Data: map[string]interface{}{"bcid": "B"}}
}
func (hmiIPC) VerifyLabel(string, string) engine.IPCResult { return engine.IPCResult{Success: true} }
func (hmiIPC) PrintRequest(string, int) engine.IPCResult   { return engine.IPCResult{Success: true} }
func (hmiIPC) LabelApplied(string) engine.IPCResult        { return engine.IPCResult{Success: true} }

func TestHMIUpdatesAndActionDispatch(t *testing.T) {
	m := manager.NewManager()
	m1 := m.AddPLC("PLC1", engine.EngineTypePLC1, 0)
	m.AddPLC("PLC2", engine.EngineTypePLC2, 0)
	m1.SetIPCProvider(hmiIPC{})
	s := NewServer(m, 0, ".")
	panel := s.getPanelUpdate()
	if panel.Type != "panel" || panel.PLC1 == nil || panel.PLC2 == nil || panel.PLC1.State != "IDLE" {
		t.Fatalf("panel=%+v", panel)
	}
	resp := s.processAction(HMIMessage{PLC: "PLC1", Action: "login", Data: map[string]interface{}{"username": "op", "password": "pw"}})
	if !resp.Success || resp.State != "LOGGED_IN" {
		t.Fatalf("login response=%+v", resp)
	}
	cell := s.getCellUpdate()
	if cell.Type != "cell" || cell.PLC1 == nil || cell.PLC1.Data["cell"] == nil {
		t.Fatalf("cell=%+v", cell)
	}
	unknown := s.processAction(HMIMessage{PLC: "PLC9", Action: "getState"})
	if unknown.Success {
		t.Fatal("unknown PLC action succeeded")
	}
}

func TestHMIUnknownAction(t *testing.T) {
	s := NewServer(manager.NewManager(), 0, ".")
	resp := s.processAction(HMIMessage{PLC: "PLC1", Action: "unknown"})
	if resp.Success || resp.Error == "" {
		t.Fatalf("response=%+v", resp)
	}
}
