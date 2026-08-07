package workflow

import (
	"testing"

	"github.com/abheek/goPLC/shared/types"
)

func driveM1ToRunning(t *testing.T, sm *StateMachine) {
	t.Helper()
	events := []types.Event{
		types.EventLogin,
		types.EventSelectOBD,
		types.EventConfirmSample,
		types.EventClearLine,
		types.EventPreparePrint,
		types.EventStartCycle,
	}
	for _, ev := range events {
		if err := sm.Transition(ev); err != nil {
			t.Fatalf("transition %s failed: %v", ev, err)
		}
	}
	if sm.CurrentState() != types.RUNNING {
		t.Fatalf("expected RUNNING, got %s", sm.CurrentState())
	}
}

func TestM1EmergencyStopRoundTrip(t *testing.T) {
	sm := NewStateMachine()
	driveM1ToRunning(t, sm)

	if err := sm.Transition(types.EventEmergencyStop); err != nil {
		t.Fatalf("estop from RUNNING failed: %v", err)
	}
	if sm.CurrentState() != types.FAULTED {
		t.Fatalf("expected FAULTED, got %s", sm.CurrentState())
	}
	if err := sm.Transition(types.EventResetSystem); err != nil {
		t.Fatalf("reset from FAULTED failed: %v", err)
	}
	if sm.CurrentState() != types.PREPARED {
		t.Fatalf("expected PREPARED after reset, got %s", sm.CurrentState())
	}
}

// TestM1EmergencyStopFromCompleted ensures E-Stop also latches a completed M1
// so the manager can always halt both engines atomically.
func TestM1EmergencyStopFromCompleted(t *testing.T) {
	sm := NewStateMachine()
	driveM1ToRunning(t, sm)
	if err := sm.Transition(types.EventCycleComplete); err != nil {
		t.Fatalf("cycle complete failed: %v", err)
	}
	if err := sm.Transition(types.EventEmergencyStop); err != nil {
		t.Fatalf("estop from CYCLE_COMPLETED failed: %v", err)
	}
	if sm.CurrentState() != types.FAULTED {
		t.Fatalf("expected FAULTED, got %s", sm.CurrentState())
	}
	if err := sm.Transition(types.EventResetSystem); err != nil {
		t.Fatalf("reset from FAULTED failed: %v", err)
	}
	if sm.CurrentState() != types.PREPARED {
		t.Fatalf("expected PREPARED after reset, got %s", sm.CurrentState())
	}
}

func TestLogoutBlockedFromFaulted(t *testing.T) {
	sm := NewStateMachine()
	driveM1ToRunning(t, sm)
	if err := sm.Transition(types.EventEmergencyStop); err != nil {
		t.Fatalf("estop failed: %v", err)
	}
	if sm.CanTransition(types.EventLogout) {
		t.Fatal("expected logout to be blocked from FAULTED")
	}
}

func TestResetSystemRequiresFault(t *testing.T) {
	sm := NewStateMachine()
	if err := sm.Transition(types.EventResetSystem); err == nil {
		t.Fatal("expected ResetSystem from IDLE to fail")
	}
}

func TestM2EmergencyStopRoundTrip(t *testing.T) {
	sm := NewPLC2StateMachine()
	events := []types.Event{
		types.EventLogin,
		types.EventPrepareVerify,
		types.EventStartCycle,
	}
	for _, ev := range events {
		if err := sm.Transition(ev); err != nil {
			t.Fatalf("transition %s failed: %v", ev, err)
		}
	}
	if err := sm.Transition(types.EventEmergencyStop); err != nil {
		t.Fatalf("estop from RUNNING failed: %v", err)
	}
	if sm.CurrentState() != types.FAULTED {
		t.Fatalf("expected FAULTED, got %s", sm.CurrentState())
	}
	if err := sm.Transition(types.EventResetSystem); err != nil {
		t.Fatalf("reset from FAULTED failed: %v", err)
	}
	if sm.CurrentState() != types.PREPARED {
		t.Fatalf("expected PREPARED after reset, got %s", sm.CurrentState())
	}
}

// TestM2EmergencyStopFromCompleted ensures an M2 that already finished its
// countdown still latches to FAULTED on E-Stop.
func TestM2EmergencyStopFromCompleted(t *testing.T) {
	sm := NewPLC2StateMachine()
	for _, ev := range []types.Event{types.EventLogin, types.EventPrepareVerify, types.EventStartCycle} {
		if err := sm.Transition(ev); err != nil {
			t.Fatalf("transition %s failed: %v", ev, err)
		}
	}
	if err := sm.Transition(types.EventCycleComplete); err != nil {
		t.Fatalf("cycle complete failed: %v", err)
	}
	if err := sm.Transition(types.EventEmergencyStop); err != nil {
		t.Fatalf("estop from CYCLE_COMPLETED failed: %v", err)
	}
	if sm.CurrentState() != types.FAULTED {
		t.Fatalf("expected FAULTED, got %s", sm.CurrentState())
	}
}
