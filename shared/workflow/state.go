package workflow

import (
	"fmt"
	"sync"
	"time"

	"github.com/abheek/goPLC/shared/types"
)

// Transition defines a state change rule
type Transition struct {
	From  types.State
	To    types.State
	Event types.Event
}

// StateMachine manages PLC workflow states
type StateMachine struct {
	mu          sync.RWMutex
	current     types.State
	transitions []Transition
	history     []types.TransitionLog
	maxHistory  int
	listeners   []func(from, to types.State, event types.Event)
}

// NewStateMachine creates a new state machine for PLC1 (Label Print & Apply)
func NewStateMachine() *StateMachine {
	return &StateMachine{
		current:    types.IDLE,
		maxHistory: 100,
		transitions: []Transition{
			{From: types.IDLE, To: types.LOGGED_IN, Event: types.EventLogin},
			{From: types.LOGGED_IN, To: types.OBD_SELECTED, Event: types.EventSelectOBD},
			// Completing an incomplete batch skips sample print/confirm (the
			// batch was already prepared once) but keeps the line-clear gate:
			// the operator chooses continue-vs-new after clearing the line,
			// and a resumed batch carries its own prepare step.
			{From: types.LINE_CLEARED, To: types.PREPARED, Event: types.EventResumeBatch},
			{From: types.OBD_SELECTED, To: types.SAMPLE_CONFIRMED, Event: types.EventConfirmSample},
			{From: types.SAMPLE_CONFIRMED, To: types.LINE_CLEARED, Event: types.EventClearLine},
			{From: types.LINE_CLEARED, To: types.PREPARED, Event: types.EventPreparePrint},
			{From: types.PREPARED, To: types.RUNNING, Event: types.EventStartCycle},
			{From: types.RUNNING, To: types.CYCLE_COMPLETED, Event: types.EventCycleComplete},
			{From: types.CYCLE_COMPLETED, To: types.SAMPLE_CONFIRMED, Event: types.EventRunSameOBD},
			{From: types.CYCLE_COMPLETED, To: types.LOGGED_IN, Event: types.EventRunNewOBD},
			// Emergency stop halts an active/prepared/completed line into
			// FAULTED so both engines always land in the same state; reset
			// restores the retained batch back to PREPARED.
			{From: types.RUNNING, To: types.FAULTED, Event: types.EventEmergencyStop},
			{From: types.PREPARED, To: types.FAULTED, Event: types.EventEmergencyStop},
			{From: types.CYCLE_COMPLETED, To: types.FAULTED, Event: types.EventEmergencyStop},
			{From: types.FAULTED, To: types.PREPARED, Event: types.EventResetSystem},
			// Logout from any non-RUNNING, non-FAULTED state
			{From: types.LOGGED_IN, To: types.IDLE, Event: types.EventLogout},
			{From: types.OBD_SELECTED, To: types.IDLE, Event: types.EventLogout},
			{From: types.SAMPLE_CONFIRMED, To: types.IDLE, Event: types.EventLogout},
			{From: types.LINE_CLEARED, To: types.IDLE, Event: types.EventLogout},
			{From: types.PREPARED, To: types.IDLE, Event: types.EventLogout},
			{From: types.CYCLE_COMPLETED, To: types.IDLE, Event: types.EventLogout},
		},
	}
}

// CurrentState returns the current state
func (sm *StateMachine) CurrentState() types.State {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.current
}

// CurrentStateName returns the current state name
func (sm *StateMachine) CurrentStateName() string {
	return sm.CurrentState().String()
}

// CanTransition checks if an event can be triggered from current state
func (sm *StateMachine) CanTransition(event types.Event) bool {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	for _, t := range sm.transitions {
		if t.From == sm.current && t.Event == event {
			return true
		}
	}
	return false
}

// Transition attempts to change state based on event
func (sm *StateMachine) Transition(event types.Event) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	for _, t := range sm.transitions {
		if t.From == sm.current && t.Event == event {
			old := sm.current
			sm.current = t.To

			// Log transition
			sm.history = append(sm.history, types.TransitionLog{
				From:      old,
				To:        sm.current,
				Event:     event,
				Timestamp: time.Now(),
			})
			if len(sm.history) > sm.maxHistory {
				sm.history = sm.history[1:]
			}

			// Notify listeners
			for _, listener := range sm.listeners {
				go listener(old, sm.current, event)
			}

			return nil
		}
	}
	return fmt.Errorf("invalid transition: state=%s event=%s", sm.current, event)
}

// OnTransition registers a listener for state changes
func (sm *StateMachine) OnTransition(fn func(from, to types.State, event types.Event)) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.listeners = append(sm.listeners, fn)
}

// History returns the transition history
func (sm *StateMachine) History() []types.TransitionLog {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	result := make([]types.TransitionLog, len(sm.history))
	copy(result, sm.history)
	return result
}

// Reset returns the state machine to IDLE
func (sm *StateMachine) Reset() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.current = types.IDLE
}

// NewPLC2StateMachine creates a new state machine for PLC2 (Label Verification)
func NewPLC2StateMachine() *StateMachine {
	return &StateMachine{
		current:    types.IDLE,
		maxHistory: 100,
		transitions: []Transition{
			{From: types.IDLE, To: types.LOGGED_IN, Event: types.EventLogin},
			{From: types.LOGGED_IN, To: types.PREPARED, Event: types.EventPrepareVerify},
			{From: types.PREPARED, To: types.RUNNING, Event: types.EventStartCycle},
			{From: types.RUNNING, To: types.CYCLE_COMPLETED, Event: types.EventCycleComplete},
			{From: types.CYCLE_COMPLETED, To: types.LOGGED_IN, Event: types.EventAcknowledgeCompletion},
			// Emergency stop halts an active/prepared/completed line into FAULTED
			// so both engines always land in the same state; reset restores to
			// PREPARED with the retained batch.
			{From: types.RUNNING, To: types.FAULTED, Event: types.EventEmergencyStop},
			{From: types.PREPARED, To: types.FAULTED, Event: types.EventEmergencyStop},
			{From: types.CYCLE_COMPLETED, To: types.FAULTED, Event: types.EventEmergencyStop},
			{From: types.FAULTED, To: types.PREPARED, Event: types.EventResetSystem},
			// Logout from any non-RUNNING, non-FAULTED state
			{From: types.LOGGED_IN, To: types.IDLE, Event: types.EventLogout},
			{From: types.PREPARED, To: types.IDLE, Event: types.EventLogout},
			{From: types.CYCLE_COMPLETED, To: types.IDLE, Event: types.EventLogout},
		},
	}
}
