package engine

import (
	"testing"
	"time"
)

func prepareM1(t *testing.T, engine *Engine) {
	t.Helper()
	if err := engine.Login("admin", "pass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := engine.SelectOBD("BATCH-001", "51"); err != nil {
		t.Fatalf("SelectOBD failed: %v", err)
	}
	if err := engine.PrintSample(); err != nil {
		t.Fatalf("PrintSample failed: %v", err)
	}
	if err := engine.ConfirmSample(); err != nil {
		t.Fatalf("ConfirmSample failed: %v", err)
	}
	if err := engine.ClearLine(); err != nil {
		t.Fatalf("ClearLine failed: %v", err)
	}
}

func TestM1Workflow(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()

	prepareM1(t, engine)
	if engine.GetCurrentState() != "LINE_CLEARED" {
		t.Fatalf("Expected LINE_CLEARED, got %s", engine.GetCurrentState())
	}

	state := engine.GetState()
	if state.Batch.Workstation != "51" {
		t.Errorf("Expected workstation 51, got %s", state.Batch.Workstation)
	}
	if !state.Batch.SamplePrinted {
		t.Error("Expected samplePrinted to be true")
	}
	if !state.Batch.LineCleared {
		t.Error("Expected lineCleared to be true")
	}
}

func TestM2Workflow(t *testing.T) {
	engine := NewEngine("PLC2", EngineTypePLC2, 100)
	engine.Start()
	defer engine.Stop()

	if err := engine.Login("op2", "pass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := engine.PrepareVerify(); err != nil {
		t.Fatalf("PrepareVerify failed: %v", err)
	}
	if engine.GetCurrentState() != "PREPARED" {
		t.Errorf("Expected PREPARED, got %s", engine.GetCurrentState())
	}
}

func TestVerifyLabel(t *testing.T) {
	engine := NewEngine("PLC2", EngineTypePLC2, 100)
	engine.Start()
	defer engine.Stop()

	if err := engine.Login("op2", "pass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := engine.VerifyLabel("LABEL-001"); err != nil {
		t.Fatalf("VerifyLabel failed: %v", err)
	}
	if err := engine.VerifyLabel(""); err == nil {
		t.Fatal("expected empty BC2D to fail")
	}
}

func TestInterlocking(t *testing.T) {
	m1 := NewEngine("PLC1", EngineTypePLC1, 100)
	m2 := NewEngine("PLC2", EngineTypePLC2, 100)
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	defer m1.Stop()
	defer m2.Stop()

	prepareM1(t, m1)
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err == nil {
		t.Fatal("Expected error when M2 is not logged in")
	}

	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	if m1.GetCurrentState() != "PREPARED" || m2.GetCurrentState() != "PREPARED" {
		t.Fatalf("Expected both machines PREPARED, got M1=%s M2=%s", m1.GetCurrentState(), m2.GetCurrentState())
	}
	if m1.GetState().Batch.Mat != "MAT01" || m1.GetState().Batch.Lot != "LOT01" {
		t.Errorf("Expected MAT01/LOT01 on M1, got mat=%q lot=%q", m1.GetState().Batch.Mat, m1.GetState().Batch.Lot)
	}
	if m2.GetState().Batch.OBD != "BATCH-001" || m2.GetState().Batch.Mat != "MAT01" ||
		m2.GetState().Batch.Lot != "LOT01" || m2.GetState().Batch.Quantity != 2 {
		t.Errorf("Expected M2 batch synced from M1, got obd=%q mat=%q lot=%q qty=%d",
			m2.GetState().Batch.OBD, m2.GetState().Batch.Mat, m2.GetState().Batch.Lot, m2.GetState().Batch.Quantity)
	}
}

func TestBothMachinesRunThroughQuantity(t *testing.T) {
	m1 := NewEngine("PLC1", EngineTypePLC1, 100)
	m2 := NewEngine("PLC2", EngineTypePLC2, 100)
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	defer m1.Stop()
	defer m2.Stop()

	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	if err := m1.StartCycle(30000); err != nil {
		t.Fatalf("M1 StartCycle failed: %v", err)
	}
	if err := m2.StartCycle(m1.GetState().CycleTimeMs); err != nil {
		t.Fatalf("M2 StartCycle failed: %v", err)
	}

	time.Sleep(700 * time.Millisecond)
	if m1.GetCurrentState() != "CYCLE_COMPLETED" || m2.GetCurrentState() != "CYCLE_COMPLETED" {
		t.Fatalf("Expected cycle completed, got M1=%s M2=%s", m1.GetCurrentState(), m2.GetCurrentState())
	}
	if got := m1.GetState().QuantityCompleted; got != 2 {
		t.Errorf("Expected 2 completed labels, got %d", got)
	}

	if err := m1.RunSameOBD(); err != nil {
		t.Fatalf("M1 RunSameOBD failed: %v", err)
	}
	if err := m2.AcknowledgeCompletion(); err != nil {
		t.Fatalf("M2 AcknowledgeCompletion failed: %v", err)
	}
	if m1.GetCurrentState() != "SAMPLE_CONFIRMED" || m2.GetCurrentState() != "LOGGED_IN" {
		t.Fatalf("Expected M1 SAMPLE_CONFIRMED/M2 LOGGED_IN, got M1=%s M2=%s", m1.GetCurrentState(), m2.GetCurrentState())
	}
	if m1.GetState().Batch.OBD != "BATCH-001" {
		t.Errorf("Expected OBD preserved after RunSameOBD, got %q", m1.GetState().Batch.OBD)
	}
	if m1.GetState().Batch.LineCleared {
		t.Error("Expected lineCleared reset to false after RunSameOBD")
	}
	if m2.GetState().Batch.OBD != "" || m2.GetState().Batch.Mat != "" {
		t.Error("Expected M2 batch cleared after AcknowledgeCompletion")
	}
	if !m1.IsLoggedIn() {
		t.Error("Expected operator to stay logged in after RunSameOBD")
	}
}

func TestRunNewOBD(t *testing.T) {
	m1 := NewEngine("PLC1", EngineTypePLC1, 100)
	m2 := NewEngine("PLC2", EngineTypePLC2, 100)
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	defer m1.Stop()
	defer m2.Stop()
	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 1); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	if err := m1.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if err := m2.StartCycle(m1.GetState().CycleTimeMs); err != nil {
		t.Fatalf("M2 StartCycle failed: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := m1.RunNewOBD(); err != nil {
		t.Fatalf("RunNewOBD failed: %v", err)
	}
	if m1.GetCurrentState() != "LOGGED_IN" || m1.GetState().Batch.OBD != "" {
		t.Fatalf("Expected LOGGED_IN with cleared batch, got state=%s obd=%q", m1.GetCurrentState(), m1.GetState().Batch.OBD)
	}
	if !m1.IsLoggedIn() {
		t.Error("Expected operator to stay logged in after RunNewOBD")
	}
}

func TestSampleConfirmationFlow(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()

	if err := engine.Login("admin", "pass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := engine.SelectOBD("BATCH-001", "51"); err != nil {
		t.Fatalf("SelectOBD failed: %v", err)
	}
	if err := engine.PrintSample(); err != nil {
		t.Fatalf("PrintSample failed: %v", err)
	}
	if engine.GetCurrentState() != "OBD_SELECTED" {
		t.Fatalf("Expected OBD_SELECTED after PrintSample, got %s", engine.GetCurrentState())
	}

	if err := engine.ConfirmSample(); err != nil {
		t.Fatalf("ConfirmSample failed: %v", err)
	}
	if engine.GetCurrentState() != "SAMPLE_CONFIRMED" {
		t.Fatalf("Expected SAMPLE_CONFIRMED after ConfirmSample, got %s", engine.GetCurrentState())
	}
	if !engine.GetState().Batch.SamplePrinted {
		t.Error("Expected samplePrinted to be true after ConfirmSample")
	}
	if engine.GetState().Batch.LineCleared {
		t.Error("Expected lineCleared to still be false after ConfirmSample")
	}

	if err := engine.ClearLine(); err != nil {
		t.Fatalf("ClearLine failed: %v", err)
	}
	if engine.GetCurrentState() != "LINE_CLEARED" {
		t.Fatalf("Expected LINE_CLEARED after ClearLine, got %s", engine.GetCurrentState())
	}
	if !engine.GetState().Batch.LineCleared {
		t.Error("Expected lineCleared to be true after ClearLine")
	}
	if engine.GetState().Batch.ClearID != "SIM-CLEAR" {
		t.Errorf("Expected ClearID to be SIM-CLEAR, got %q", engine.GetState().Batch.ClearID)
	}
}

func TestM2AcknowledgeCompletion(t *testing.T) {
	engine := NewEngine("PLC2", EngineTypePLC2, 100)
	engine.Start()
	defer engine.Stop()

	if err := engine.Login("op2", "pass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := engine.PrepareVerify(); err != nil {
		t.Fatalf("PrepareVerify failed: %v", err)
	}
	if err := engine.StartCycle(200); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if engine.GetCurrentState() != "CYCLE_COMPLETED" {
		t.Fatalf("Expected CYCLE_COMPLETED, got %s", engine.GetCurrentState())
	}

	if err := engine.AcknowledgeCompletion(); err != nil {
		t.Fatalf("AcknowledgeCompletion failed: %v", err)
	}
	if engine.GetCurrentState() != "LOGGED_IN" {
		t.Fatalf("Expected LOGGED_IN after acknowledge, got %s", engine.GetCurrentState())
	}
	if !engine.IsLoggedIn() {
		t.Error("Expected operator to stay logged in after acknowledge")
	}
}

func TestLogout(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()
	if err := engine.Login("admin", "pass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if err := engine.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if engine.GetCurrentState() != "IDLE" || engine.IsLoggedIn() {
		t.Fatalf("Expected logged-out IDLE state, got state=%s loggedIn=%v", engine.GetCurrentState(), engine.IsLoggedIn())
	}
}

func TestInvalidTransitions(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()

	if err := engine.SelectOBD("TEST", "51"); err == nil {
		t.Error("Expected error when selecting OBD without login")
	}
	if err := engine.ConfirmSample(); err == nil {
		t.Error("Expected error when confirming print without OBD")
	}
	if err := engine.StartCycle(0); err == nil {
		t.Error("Expected error when starting cycle without quantity")
	}
}

func TestOBDValidation(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()
	engine.Login("admin", "pass")

	if err := engine.SelectOBD("", "51"); err == nil {
		t.Error("Expected error for empty OBD")
	}
	longOBD := "ABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890123456789012345"
	if err := engine.SelectOBD(longOBD, "51"); err == nil {
		t.Error("Expected error for OBD > 50 chars")
	}
	if err := engine.SelectOBD("TEST", "99"); err == nil {
		t.Error("Expected error for invalid workstation")
	}
}

func TestWorkstationSelection(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()
	engine.Login("admin", "pass")

	if err := engine.SelectOBD("BATCH-001", "51"); err != nil {
		t.Fatalf("SelectOBD with 51 failed: %v", err)
	}
	if engine.GetState().Batch.Workstation != "51" {
		t.Errorf("Expected workstation 51, got %s", engine.GetState().Batch.Workstation)
	}
}
