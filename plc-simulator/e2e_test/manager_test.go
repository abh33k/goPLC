package e2e_test

import (
	"testing"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/plc-simulator/internal/manager"
)

func TestManagerWiresBothPLCEngines(t *testing.T) {
	m := manager.NewManager()
	m1 := m.AddPLC("PLC1", engine.EngineTypePLC1, 0)
	m2 := m.AddPLC("PLC2", engine.EngineTypePLC2, 0)
	m.SetupInterlocking()
	if m.GetM1() != m1 || m.GetM2() != m2 || m1.GetM2Engine() != m2 {
		t.Fatal("manager did not wire the PLC pair")
	}
}
