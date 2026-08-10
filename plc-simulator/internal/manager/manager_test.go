package manager

import (
	"testing"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
)

func TestManagerRegistersAndInterlocksPLCs(t *testing.T) {
	m := NewManager()
	m1 := m.AddPLC("PLC1", engine.EngineTypePLC1, 0)
	m2 := m.AddPLC("PLC2", engine.EngineTypePLC2, 0)
	m.SetupInterlocking()
	if m.GetM1() != m1 || m.GetM2() != m2 || m.GetEngine("PLC1") != m1 || len(m.GetAllEngines()) != 2 {
		t.Fatal("manager did not register both engines")
	}
	if m1.GetM2Engine() != m2 {
		t.Fatal("M1/M2 interlock was not wired")
	}
}

func TestManagerUnknownEngineAndEmptyRestart(t *testing.T) {
	m := NewManager()
	if m.GetEngine("missing") != nil || m.RestartAll() == nil {
		t.Fatal("unexpected empty-manager behavior")
	}
}
