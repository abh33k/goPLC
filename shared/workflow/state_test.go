package workflow

import (
	"testing"
	"time"

	"github.com/abheek/goPLC/shared/types"
)

func TestM1WorkflowTransitions(t *testing.T) {
	sm := NewStateMachine()
	flow := []types.Event{
		types.EventLogin, types.EventSelectOBD, types.EventConfirmSample,
		types.EventClearLine, types.EventPreparePrint, types.EventStartCycle,
		types.EventCycleComplete, types.EventRunSameOBD,
	}
	for _, event := range flow {
		if err := sm.Transition(event); err != nil {
			t.Fatalf("transition %s: %v", event, err)
		}
	}
	if got := sm.CurrentState(); got != types.SAMPLE_CONFIRMED {
		t.Fatalf("state = %s, want SAMPLE_CONFIRMED", got)
	}
	if got := sm.History(); len(got) != len(flow) {
		t.Fatalf("history length = %d, want %d", len(got), len(flow))
	}
}

func TestM2WorkflowTransitions(t *testing.T) {
	sm := NewPLC2StateMachine()
	for _, event := range []types.Event{
		types.EventLogin, types.EventPrepareVerify, types.EventStartCycle,
		types.EventCycleComplete, types.EventAcknowledgeCompletion,
	} {
		if err := sm.Transition(event); err != nil {
			t.Fatal(err)
		}
	}
	if got := sm.CurrentState(); got != types.LOGGED_IN {
		t.Fatalf("state = %s, want LOGGED_IN", got)
	}
}

func TestInvalidTransitionDoesNotChangeState(t *testing.T) {
	sm := NewStateMachine()
	if sm.CanTransition(types.EventStartCycle) {
		t.Fatal("IDLE should not start a cycle")
	}
	if err := sm.Transition(types.EventStartCycle); err == nil {
		t.Fatal("expected invalid transition")
	}
	if got := sm.CurrentState(); got != types.IDLE {
		t.Fatalf("state changed to %s", got)
	}
}

func TestTransitionListenerAndReset(t *testing.T) {
	sm := NewStateMachine()
	changed := make(chan struct{}, 1)
	sm.OnTransition(func(from, to types.State, event types.Event) {
		if from == types.IDLE && to == types.LOGGED_IN && event == types.EventLogin {
			changed <- struct{}{}
		}
	})
	if err := sm.Transition(types.EventLogin); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Fatal("transition listener was not notified")
	}
	sm.Reset()
	if got := sm.CurrentState(); got != types.IDLE {
		t.Fatalf("state = %s after reset", got)
	}
}
