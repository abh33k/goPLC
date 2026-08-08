package engine

import (
	"reflect"
	"testing"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/cell"
)

// fastCellConfig returns a fast, deterministic cell config for the execute
// tests. BoxSpawnMs doubles as the engine box-feed interval.
func fastCellConfig() cell.Config {
	cfg := cell.FastConfig()
	cfg.BoxSpawnMs = 250
	return cfg
}

// newFastM1 builds a PLC1 engine running on a 1ms scan tick with the fast
// cell config.
func newFastM1() *Engine {
	return NewEngineWithConfig("PLC1", EngineTypePLC1, 1, fastCellConfig())
}

// newFastM1Pair wires a fast PLC1 to a PLC2 countdown engine.
func newFastM1Pair(t *testing.T) (*Engine, *Engine) {
	t.Helper()
	m1 := newFastM1()
	m2 := NewEngine("PLC2", EngineTypePLC2, 1)
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	t.Cleanup(func() {
		m1.Stop()
		m2.Stop()
	})
	return m1, m2
}

// prepareM1Pair drives M1 through the prepare flow (with M2 logged in) to
// LINE_CLEARED so StartCycle can run.
func prepareM1Pair(t *testing.T, m1, m2 *Engine) {
	t.Helper()
	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
}

// waitForState polls until the engine reaches the given state or times out.
func waitForState(t *testing.T, e *Engine, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.GetCurrentState() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state did not reach %s (got %s) within %v", want, e.GetCurrentState(), timeout)
}

// waitForFault polls until the engine enters the given fault type or times out.
func waitForFault(t *testing.T, e *Engine, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.GetFaultType() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("fault did not become %q (got %q) within %v", want, e.GetFaultType(), timeout)
}

// waitForFlags polls the simIPC flag log until it reaches the wanted length.
func waitForFlags(t *testing.T, operator string, want int, timeout time.Duration) []int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if flags := sim.flagsFor(operator); len(flags) >= want {
			return flags
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("did not observe %d print requests for %q within %v", want, operator, timeout)
	return nil
}

func waitForApplied(t *testing.T, e *Engine, want int32, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		applied, _, _, _ := e.GetExecuteStats()
		if applied >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("did not observe %d applied labels within %v", want, timeout)
}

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
	m1, m2 := newFastM1Pair(t)
	sim.reset()
	prepareM1Pair(t, m1, m2)
	sim.setTotal("admin", 2)
	m1.SetExecuteAutoFeed(true)

	if err := m1.StartCycle(30000); err != nil {
		t.Fatalf("M1 StartCycle failed: %v", err)
	}
	if err := m2.StartMirrorCycle(); err != nil {
		t.Fatalf("M2 StartMirrorCycle failed: %v", err)
	}

	// Keep feeding until both labels are applied, then disable auto-feed so
	// the belt can drain and the cycle complete.
	waitForApplied(t, m1, 2, 5*time.Second)
	m1.SetExecuteAutoFeed(false)

	waitForState(t, m2, "CYCLE_COMPLETED", 5*time.Second)
	if m1.GetCurrentState() != "RUNNING" {
		t.Fatalf("Expected M1 to await M2 acknowledgement, got %s", m1.GetCurrentState())
	}
	if got := m1.GetState().QuantityCompleted; got != 2 {
		t.Errorf("Expected 2 completed labels, got %d", got)
	}
	if got := m1.GetState().Batch.LabelsPrinted; got != 2 {
		t.Errorf("Expected 2 labels printed, got %d", got)
	}
	applied, scanned, passed, rejected := m1.GetExecuteStats()
	if applied != 2 || rejected != 0 {
		t.Errorf("Expected 2 applied / 0 rejected, got %d/%d", applied, rejected)
	}
	if scanned != 2 || passed != 2 {
		t.Errorf("Expected 2 scanned / 2 passed, got %d/%d", scanned, passed)
	}
	if m2Applied, m2Scanned, m2Passed, m2Rejected := m2.GetExecuteStats(); m2Applied != 2 || m2Scanned != 2 || m2Passed != 2 || m2Rejected != 0 {
		t.Errorf("Expected M2 stats synced 2/2/2/0, got %d/%d/%d/%d", m2Applied, m2Scanned, m2Passed, m2Rejected)
	}
	if err := m2.AcknowledgeCompletion(); err != nil {
		t.Fatalf("M2 AcknowledgeCompletion failed: %v", err)
	}
	waitForState(t, m1, "CYCLE_COMPLETED", time.Second)
	if err := m1.RunSameOBD(); err != nil {
		t.Fatalf("M1 RunSameOBD failed: %v", err)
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
	m1, m2 := newFastM1Pair(t)
	sim.reset()
	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 1); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	sim.setTotal("admin", 1)
	m1.SetExecuteAutoFeed(true)
	if err := m1.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if err := m2.StartMirrorCycle(); err != nil {
		t.Fatalf("M2 StartMirrorCycle failed: %v", err)
	}

	waitForApplied(t, m1, 1, 5*time.Second)
	m1.SetExecuteAutoFeed(false)
	waitForState(t, m2, "CYCLE_COMPLETED", 5*time.Second)
	if err := m2.AcknowledgeCompletion(); err != nil {
		t.Fatalf("M2 AcknowledgeCompletion failed: %v", err)
	}
	waitForState(t, m1, "CYCLE_COMPLETED", time.Second)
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

// TestExecuteCycleCompletesQuantity drives a full 2-label run through the cell
// and checks the IPC flag sequence and live counters.
func TestExecuteCycleCompletesQuantity(t *testing.T) {
	m1, m2 := newFastM1Pair(t)
	sim.reset()
	prepareM1Pair(t, m1, m2)
	sim.setTotal("admin", 2)
	m1.SetExecuteAutoFeed(true)

	if err := m1.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if err := m2.StartMirrorCycle(); err != nil {
		t.Fatalf("M2 StartMirrorCycle failed: %v", err)
	}

	waitForApplied(t, m1, 2, 5*time.Second)
	m1.SetExecuteAutoFeed(false)
	waitForState(t, m2, "CYCLE_COMPLETED", 5*time.Second)
	if err := m2.AcknowledgeCompletion(); err != nil {
		t.Fatalf("M2 AcknowledgeCompletion failed: %v", err)
	}
	waitForState(t, m1, "CYCLE_COMPLETED", time.Second)

	if got := m1.GetState().QuantityCompleted; got != 2 {
		t.Errorf("Expected 2 completed labels, got %d", got)
	}
	applied, scanned, passed, rejected := m1.GetExecuteStats()
	if applied != 2 || rejected != 0 {
		t.Errorf("Expected 2 applied / 0 rejected, got %d/%d", applied, rejected)
	}
	if scanned != 2 || passed != 2 {
		t.Errorf("Expected 2 scanned / 2 passed, got %d/%d", scanned, passed)
	}
	if m1.GetState().Running || m1.GetState().Prepared {
		t.Error("Expected Running and Prepared cleared after completion")
	}

	flags := waitForFlags(t, "admin", 2, 2*time.Second)
	if !reflect.DeepEqual(flags, []int{1, 1}) {
		t.Errorf("Expected print flags [1 1], got %v", flags)
	}
	if verifies := sim.verifiesFor("op2"); len(verifies) != 2 {
		t.Errorf("Expected one IPC verification per box under M2's operator, got %d (%v)", len(verifies), verifies)
	}
	if verifies := sim.verifiesFor("admin"); len(verifies) != 0 {
		t.Errorf("Expected no verifications under M1's operator, got %d (%v)", len(verifies), verifies)
	}
	if prepares := sim.preparesFor("op2"); len(prepares) != 1 {
		t.Errorf("Expected PrepareVerify under M2's operator, got %d (%v)", len(prepares), prepares)
	}
	if prepares := sim.preparesFor("admin"); len(prepares) != 0 {
		t.Errorf("Expected no PrepareVerify under M1's operator, got %d (%v)", len(prepares), prepares)
	}
}

// TestM2StatsLiveMidCycle asserts that M2's scanned/passed counters reach
// their final values while the cycle is still running, not only at belt-drain.
// This guards against the counter-notify gap where per-box apply syncs arrive
// a beat before the box scans.
func TestM2StatsLiveMidCycle(t *testing.T) {
	m1, m2 := newFastM1Pair(t)
	sim.reset()
	prepareM1Pair(t, m1, m2)
	sim.setTotal("admin", 2)
	m1.SetExecuteAutoFeed(true)

	if err := m1.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if err := m2.StartMirrorCycle(); err != nil {
		t.Fatalf("M2 StartMirrorCycle failed: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	sawLive := false
	for time.Now().Before(deadline) {
		_, scanned, passed, _ := m2.GetExecuteStats()
		if scanned == 2 && passed == 2 &&
			m2.GetCurrentState() == "RUNNING" && m1.cell.BoxCount() > 0 {
			sawLive = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !sawLive {
		t.Error("M2 did not observe final scanned/passed counters while RUNNING with boxes on the belt (lag-by-1 bug)")
	}

	m1.SetExecuteAutoFeed(false)
	waitForState(t, m2, "CYCLE_COMPLETED", 5*time.Second)
	if err := m2.AcknowledgeCompletion(); err != nil {
		t.Fatalf("M2 AcknowledgeCompletion failed: %v", err)
	}
	waitForState(t, m1, "CYCLE_COMPLETED", time.Second)
}

// TestExecutePickFaultReprint checks that a robot pick error latches a fault
// and that Reset Error re-issues the same label as FLAG=0.
func TestExecutePickFaultReprint(t *testing.T) {
	cfg := fastCellConfig()
	cfg.PickFailRate = 1
	m1 := NewEngineWithConfig("PLC1", EngineTypePLC1, 1, cfg)
	m2 := NewEngine("PLC2", EngineTypePLC2, 1)
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	defer m1.Stop()
	defer m2.Stop()

	sim.reset()
	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	sim.setTotal("admin", 2)
	m1.SetExecuteAutoFeed(true)
	if err := m1.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}

	waitForFault(t, m1, "pick", 5*time.Second)
	if got := m1.GetFaultType(); got != "pick" {
		t.Fatalf("Expected pick fault, got %q", got)
	}

	flags := waitForFlags(t, "admin", 1, 2*time.Second)
	if flags[0] != 1 {
		t.Errorf("Expected first print FLAG=1, got %v", flags)
	}

	if err := m1.ResetError(); err != nil {
		t.Fatalf("ResetError failed: %v", err)
	}
	flags = waitForFlags(t, "admin", 2, 2*time.Second)
	if !reflect.DeepEqual(flags, []int{1, 0}) {
		t.Errorf("Expected flags [1 0] after pick-error reprint, got %v", flags)
	}
}

// TestExecuteScanFailureRejects verifies that a blank scan rejects the box
// while the rest of the cycle completes.
func TestExecuteScanFailureRejects(t *testing.T) {
	cfg := fastCellConfig()
	cfg.ScanFailRate = 1
	m1 := NewEngineWithConfig("PLC1", EngineTypePLC1, 1, cfg)
	m2 := NewEngine("PLC2", EngineTypePLC2, 1)
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	defer m1.Stop()
	defer m2.Stop()

	sim.reset()
	prepareM1(t, m1)
	if err := m2.Login("op2", "pass"); err != nil {
		t.Fatalf("M2 login failed: %v", err)
	}
	if err := m1.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	sim.setTotal("admin", 2)
	m1.SetExecuteAutoFeed(true)
	if err := m1.StartCycle(30000); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if err := m2.StartMirrorCycle(); err != nil {
		t.Fatalf("M2 StartMirrorCycle failed: %v", err)
	}

	waitForApplied(t, m1, 2, 5*time.Second)
	m1.SetExecuteAutoFeed(false)
	waitForState(t, m2, "CYCLE_COMPLETED", 5*time.Second)
	if err := m2.AcknowledgeCompletion(); err != nil {
		t.Fatalf("M2 AcknowledgeCompletion failed: %v", err)
	}
	waitForState(t, m1, "CYCLE_COMPLETED", time.Second)

	applied, scanned, passed, rejected := m1.GetExecuteStats()
	if applied != 2 || scanned != 2 || passed != 0 || rejected != 2 {
		t.Errorf("Expected 2 applied / 2 scanned / 0 passed / 2 rejected, got %d/%d/%d/%d", applied, scanned, passed, rejected)
	}
	if got := m1.GetState().QuantityCompleted; got != 0 {
		t.Errorf("Expected 0 quantity completed on total rejection, got %d", got)
	}
}

// TestEmergencyStopAndResetSystem drives a single M1 to RUNNING, E-stops it
// into FAULTED with the batch retained, and restores it to PREPARED.
func TestEmergencyStopAndResetSystem(t *testing.T) {
	engine := newFastM1()
	engine.Start()
	defer engine.Stop()

	sim.reset()
	prepareM1(t, engine)
	if err := engine.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	sim.setTotal("admin", 2)
	if err := engine.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if engine.GetCurrentState() != "RUNNING" {
		t.Fatalf("Expected RUNNING, got %s", engine.GetCurrentState())
	}

	if err := engine.EmergencyStop(); err != nil {
		t.Fatalf("EmergencyStop failed: %v", err)
	}
	if engine.GetCurrentState() != "FAULTED" {
		t.Fatalf("Expected FAULTED after estop, got %s", engine.GetCurrentState())
	}
	if got := engine.GetFaultType(); got != "estop" {
		t.Errorf("Expected estop fault type, got %q", got)
	}
	if engine.GetState().Running {
		t.Error("Expected Running cleared after estop")
	}
	if obd := engine.GetState().Batch.OBD; obd != "BATCH-001" {
		t.Errorf("Expected OBD retained after estop, got %q", obd)
	}
	if bcid := engine.GetState().Batch.BCID; bcid != "SIM-BCID" {
		t.Errorf("Expected BCID retained after estop, got %q", bcid)
	}
	if err := engine.Logout(); err == nil {
		t.Fatal("Expected logout to be blocked while FAULTED")
	}

	if err := engine.ResetSystem(); err != nil {
		t.Fatalf("ResetSystem failed: %v", err)
	}
	if engine.GetCurrentState() != "PREPARED" {
		t.Fatalf("Expected PREPARED after reset, got %s", engine.GetCurrentState())
	}
	if got := engine.GetFaultType(); got != "" {
		t.Errorf("Expected fault cleared after reset, got %q", got)
	}
	if !engine.GetState().Prepared {
		t.Error("Expected Prepared restored after reset")
	}
	if obd := engine.GetState().Batch.OBD; obd != "BATCH-001" {
		t.Errorf("Expected OBD retained after reset, got %q", obd)
	}
	if err := engine.StartCycle(0); err != nil {
		t.Errorf("Expected StartCycle to succeed after reset, got %v", err)
	}
}

// TestEmergencyStopIdempotentAndResetValidation checks that E-Stop is a no-op
// without an active cycle and idempotent while FAULTED, and that Reset System
// is rejected without an active fault.
func TestEmergencyStopIdempotentAndResetValidation(t *testing.T) {
	engine := NewEngine("PLC1", EngineTypePLC1, 100)
	engine.Start()
	defer engine.Stop()

	if err := engine.EmergencyStop(); err != nil {
		t.Fatalf("EmergencyStop on idle machine failed: %v", err)
	}
	if engine.GetCurrentState() != "IDLE" {
		t.Fatalf("Expected IDLE unchanged, got %s", engine.GetCurrentState())
	}
	if err := engine.ResetSystem(); err == nil {
		t.Fatal("Expected ResetSystem to fail without an active fault")
	}

	sim.reset()
	prepareM1(t, engine)
	if err := engine.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	sim.setTotal("admin", 2)
	if err := engine.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}
	if err := engine.EmergencyStop(); err != nil {
		t.Fatalf("EmergencyStop failed: %v", err)
	}
	if err := engine.EmergencyStop(); err != nil {
		t.Fatalf("Second EmergencyStop failed: %v", err)
	}
	if engine.GetCurrentState() != "FAULTED" {
		t.Fatalf("Expected FAULTED, got %s", engine.GetCurrentState())
	}
	if engine.GetFaultType() != "estop" {
		t.Errorf("Expected estop fault type, got %q", engine.GetFaultType())
	}
}

// TestFeedBox verifies the manual feed override during an active execute cycle
// and that it is rejected when no cycle is running.
func TestFeedBox(t *testing.T) {
	engine := newFastM1()
	engine.Start()
	defer engine.Stop()

	if err := engine.FeedBox(); err == nil {
		t.Fatal("Expected FeedBox to fail without an active execute cycle")
	}

	sim.reset()
	prepareM1(t, engine)
	if err := engine.PreparePrint("MAT01", "LOT01", 2); err != nil {
		t.Fatalf("PreparePrint failed: %v", err)
	}
	sim.setTotal("admin", 2)
	if err := engine.StartCycle(0); err != nil {
		t.Fatalf("StartCycle failed: %v", err)
	}

	if err := engine.FeedBox(); err != nil {
		t.Fatalf("FeedBox failed during RUNNING: %v", err)
	}
	if got := engine.cell.BoxCount(); got != 1 {
		t.Fatalf("Expected one box on the belt after FeedBox, got %d", got)
	}
}
