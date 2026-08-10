package engine

import "testing"

func TestIPCConnectionStatusIsExposedInSnapshot(t *testing.T) {
	e := NewEngine("PLC1", EngineTypePLC1, 1)
	if connected, ok := e.GetPanelSnapshot()["ipcConnected"].(bool); !ok || connected {
		t.Fatalf("initial IPC status = %v, want false", e.GetPanelSnapshot()["ipcConnected"])
	}
	e.SetIPCConnected(true)
	if connected := e.GetPanelSnapshot()["ipcConnected"]; connected != true {
		t.Fatalf("connected IPC status = %v", connected)
	}
	e.SetIPCConnected(false)
	if connected := e.GetPanelSnapshot()["ipcConnected"]; connected != false {
		t.Fatalf("disconnected IPC status = %v", connected)
	}
}
