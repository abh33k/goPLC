package engine

import (
	"fmt"
	"sync"
	"time"

	"github.com/abheek/goPLC/shared/types"
	"github.com/abheek/goPLC/shared/workflow"
)

type EngineType string

const (
	EngineTypePLC1 EngineType = "PLC1"
	EngineTypePLC2 EngineType = "PLC2"
)

type Engine struct {
	mu          sync.RWMutex
	engineType  EngineType
	sm          *workflow.StateMachine
	state       types.PLCState
	io          types.DigitalIO
	analog      types.AnalogIO
	stopChan    chan struct{}
	cycleTicker *time.Ticker
	updateRate  time.Duration
	listeners   []func(state string, data map[string]interface{})
	cycleActive bool
	cycleEnd    time.Time
	m2Engine    *Engine
}

func NewEngine(plcID string, engineType EngineType, updateRateMs int) *Engine {
	var sm *workflow.StateMachine
	if engineType == EngineTypePLC2 {
		sm = workflow.NewPLC2StateMachine()
	} else {
		sm = workflow.NewStateMachine()
	}

	return &Engine{
		engineType: engineType,
		sm:         sm,
		state: types.PLCState{
			PLCID: plcID,
		},
		stopChan:   make(chan struct{}),
		updateRate: time.Duration(updateRateMs) * time.Millisecond,
	}
}

func (e *Engine) SetM2Engine(m2 *Engine) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.m2Engine = m2
}

func (e *Engine) GetM2Engine() *Engine {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.m2Engine
}

func (e *Engine) Start() {
	e.cycleTicker = time.NewTicker(1 * time.Millisecond)

	go func() {
		for {
			select {
			case <-e.cycleTicker.C:
				e.scanCycle()
			case <-e.stopChan:
				e.cycleTicker.Stop()
				return
			}
		}
	}()
}

func (e *Engine) Stop() {
	close(e.stopChan)
}

func (e *Engine) OnUpdate(fn func(state string, data map[string]interface{})) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.listeners = append(e.listeners, fn)
}

func (e *Engine) scanCycle() {
	if e.cycleActive && time.Now().After(e.cycleEnd) {
		e.cycleActive = false
		e.cycleComplete()
		if err := e.sm.Transition(types.EventCycleComplete); err != nil {
			return
		}
		e.notifyUpdate()
	}

	if e.cycleActive {
		e.mu.Lock()
		e.state.ElapsedTimeMs++
		if e.state.Batch.Quantity > 0 && e.state.CycleTimeMs > 0 {
			completed := int32(float64(e.state.ElapsedTimeMs) / float64(e.state.CycleTimeMs) * float64(e.state.Batch.Quantity))
			if completed > e.state.Batch.Quantity {
				completed = e.state.Batch.Quantity
			}
			e.state.QuantityCompleted = completed
		}
		e.state.LastUpdate = time.Now()
		e.mu.Unlock()
	}
}

func (e *Engine) notifyUpdate() {
	state := e.sm.CurrentStateName()
	data := e.getSnapshot()
	for _, listener := range e.listeners {
		go listener(state, data)
	}
}

func (e *Engine) getSnapshot() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return map[string]interface{}{
		"plcID":             e.state.PLCID,
		"engineType":        string(e.engineType),
		"operator":          e.state.Operator.Username,
		"isLoggedIn":        e.state.Operator.IsLoggedIn,
		"obd":               e.state.Batch.OBD,
		"workstation":       e.state.Batch.Workstation,
		"samplePrinted":     e.state.Batch.SamplePrinted,
		"lineCleared":       e.state.Batch.LineCleared,
		"mat":               e.state.Batch.Mat,
		"lot":               e.state.Batch.Lot,
		"quantity":          e.state.Batch.Quantity,
		"bcid":              e.state.Batch.BCID,
		"clearID":           e.state.Batch.ClearID,
		"quantityCompleted": e.state.QuantityCompleted,
		"prepared":          e.state.Prepared,
		"running":           e.state.Running,
		"cycleTimeMs":       e.state.CycleTimeMs,
		"elapsedTimeMs":     e.state.ElapsedTimeMs,
		"digitalInputs":     e.io.Inputs,
		"digitalOutputs":    e.io.Outputs,
		"analogInputs":      e.analog.Inputs,
		"lastUpdate":        e.state.LastUpdate,
	}
}

func (e *Engine) GetCurrentState() string {
	return e.sm.CurrentStateName()
}

func (e *Engine) GetState() *types.PLCState {
	e.mu.RLock()
	defer e.mu.RUnlock()
	state := e.state
	return &state
}

func (e *Engine) GetStateMachine() *workflow.StateMachine {
	return e.sm
}

func (e *Engine) GetEngineType() EngineType {
	return e.engineType
}

func (e *Engine) Login(username, password string) error {
	if username == "" {
		return ErrInvalidCredentials
	}

	if !e.IPCLogin(username, password) {
		return &PLCError{Code: 1013, Message: "IPC rejected login"}
	}

	if err := e.sm.Transition(types.EventLogin); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Operator.Username = username
	e.state.Operator.IsLoggedIn = true
	e.state.Operator.LoginTime = time.Now()
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.notifyUpdate()
	return nil
}

func (e *Engine) SelectOBD(obd, workstation string) error {
	if obd == "" || len(obd) > 50 {
		return ErrInvalidOBD
	}

	if workstation != "51" && workstation != "52" {
		return &PLCError{Code: 1005, Message: "Invalid workstation. Must be 51 or 52"}
	}

	if err := e.sm.Transition(types.EventSelectOBD); err != nil {
		return err
	}

	if !e.IPCSelectOBD(obd, workstation) {
		e.sm.Reset()
		return &PLCError{Code: 1006, Message: "IPC rejected OBD selection"}
	}

	e.mu.Lock()
	e.state.Batch.OBD = obd
	e.state.Batch.Workstation = workstation
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.notifyUpdate()
	return nil
}

func (e *Engine) PrintSample() error {
	if !e.IPCPrintSample(e.state.Batch.OBD, e.state.Batch.Workstation) {
		return &PLCError{Code: 1007, Message: "IPC rejected print sample"}
	}
	return nil
}

func (e *Engine) ConfirmSample() error {
	if !e.IPCConfirmSample(e.state.Batch.OBD, e.state.Batch.Workstation) {
		return &PLCError{Code: 1011, Message: "IPC rejected confirm sample"}
	}

	if err := e.sm.Transition(types.EventConfirmSample); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Batch.SamplePrinted = true
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.notifyUpdate()
	return nil
}

func (e *Engine) ClearLine() error {
	e.mu.RLock()
	obd := e.state.Batch.OBD
	workstation := e.state.Batch.Workstation
	e.mu.RUnlock()

	result := e.IPCLineClear(obd, workstation)
	if !result.Success {
		return &PLCError{Code: 1012, Message: "IPC rejected line clear"}
	}

	if err := e.sm.Transition(types.EventClearLine); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Batch.LineCleared = true
	if clearID, ok := result.Data["clear_id"].(string); ok && clearID != "" {
		e.state.Batch.ClearID = clearID
	}
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.notifyUpdate()
	return nil
}

func (e *Engine) PreparePrint(mat, lot string, quantity int32) error {
	if quantity < 1 {
		return &PLCError{Code: 1015, Message: "Quantity must be greater than zero"}
	}

	e.mu.RLock()
	m2 := e.m2Engine
	e.mu.RUnlock()
	if !e.sm.CanTransition(types.EventPreparePrint) {
		return fmt.Errorf("cannot prepare print from state %s", e.GetCurrentState())
	}
	if m2 != nil {
		if !m2.IsLoggedIn() || m2.sm.CurrentState() != types.LOGGED_IN || !m2.sm.CanTransition(types.EventPrepareVerify) {
			return &PLCError{Code: 1017, Message: "M2 must be ready before preparing print"}
		}
	}

	result := e.IPCPreparePrint(e.state.Batch.OBD, e.state.Batch.Workstation, mat, lot, quantity)
	if !result.Success {
		return &PLCError{Code: 1010, Message: "IPC rejected prepare print"}
	}

	if m2 != nil {
		e.mu.RLock()
		provisional := e.state.Batch
		provisional.Mat = mat
		provisional.Lot = lot
		provisional.Quantity = quantity
		if bcid, ok := result.Data["bcid"].(string); ok {
			provisional.BCID = bcid
		}
		e.mu.RUnlock()
		m2.SyncBatch(provisional)
		if err := m2.prepareVerifyLocal(); err != nil {
			return fmt.Errorf("failed to prepare M2 verify: %w", err)
		}
	}

	if err := e.sm.Transition(types.EventPreparePrint); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Prepared = true
	e.state.Batch.Mat = mat
	e.state.Batch.Lot = lot
	e.state.Batch.Quantity = quantity
	if bcid, ok := result.Data["bcid"].(string); ok && bcid != "" {
		e.state.Batch.BCID = bcid
	}
	e.state.QuantityCompleted = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if m2 != nil {
		e.mu.RLock()
		batch := e.state.Batch
		e.mu.RUnlock()
		m2.SyncBatch(batch)
	}

	e.notifyUpdate()
	return nil
}

func (e *Engine) prepareVerifyLocal() error {
	if err := e.sm.Transition(types.EventPrepareVerify); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Prepared = true
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

func (e *Engine) PrepareVerify() error {
	if !e.IPCPrepareVerify(e.state.Batch.OBD) {
		return &PLCError{Code: 1014, Message: "IPC rejected prepare verify"}
	}
	return e.prepareVerifyLocal()
}

func (e *Engine) VerifyLabel(bc2d string) error {
	e.mu.RLock()
	obd := e.state.Batch.OBD
	e.mu.RUnlock()
	if bc2d == "" {
		return &PLCError{Code: 1019, Message: "BC2D is required"}
	}
	if !e.IPCVerifyLabel(obd, bc2d) {
		return &PLCError{Code: 1020, Message: "IPC rejected label verification"}
	}
	return nil
}

// SyncBatch copies batch parameters from M1 so M2 can verify against the same batch.
func (e *Engine) SyncBatch(batch types.Batch) {
	e.mu.Lock()
	e.state.Batch = batch
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
}

func (e *Engine) StartCycle(cycleTimeMs int32) error {
	e.mu.RLock()
	quantity := e.state.Batch.Quantity
	e.mu.RUnlock()
	if quantity < 1 {
		if cycleTimeMs < 200 {
			return &PLCError{Code: 1016, Message: "No label quantity configured"}
		}
		quantity = cycleTimeMs / 200
		if quantity < 1 {
			quantity = 1
		}
	}

	if err := e.sm.Transition(types.EventStartCycle); err != nil {
		return err
	}

	e.mu.Lock()
	cycleTimeMs = quantity * 200
	e.state.Batch.Quantity = quantity
	e.state.Running = true
	e.state.CycleTimeMs = cycleTimeMs
	e.state.ElapsedTimeMs = 0
	e.state.QuantityCompleted = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.cycleActive = true
	e.cycleEnd = time.Now().Add(time.Duration(cycleTimeMs) * time.Millisecond)

	e.notifyUpdate()
	return nil
}

func (e *Engine) cycleComplete() {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.state.Prepared = false
	e.state.Running = false
	e.state.QuantityCompleted = e.state.Batch.Quantity
	e.state.ElapsedTimeMs = e.state.CycleTimeMs
	e.state.LastUpdate = time.Now()
}

func (e *Engine) RunSameOBD() error {
	if err := e.sm.Transition(types.EventRunSameOBD); err != nil {
		return err
	}

	e.mu.Lock()
	obd := e.state.Batch.OBD
	workstation := e.state.Batch.Workstation
	e.state.Batch = types.Batch{}
	e.state.Batch.OBD = obd
	e.state.Batch.Workstation = workstation
	e.state.Prepared = false
	e.state.Running = false
	e.state.QuantityCompleted = 0
	e.state.ElapsedTimeMs = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

func (e *Engine) RunNewOBD() error {
	if err := e.sm.Transition(types.EventRunNewOBD); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Batch = types.Batch{}
	e.state.Prepared = false
	e.state.Running = false
	e.state.QuantityCompleted = 0
	e.state.CycleTimeMs = 0
	e.state.ElapsedTimeMs = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

func (e *Engine) AcknowledgeCompletion() error {
	if err := e.sm.Transition(types.EventAcknowledgeCompletion); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Prepared = false
	e.state.Running = false
	e.state.Batch = types.Batch{}
	e.state.QuantityCompleted = 0
	e.state.ElapsedTimeMs = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

func (e *Engine) Logout() error {
	if e.GetCurrentState() == "RUNNING" {
		return &PLCError{Code: 1018, Message: "Cannot logout while cycle is running"}
	}

	if err := e.sm.Transition(types.EventLogout); err != nil {
		return err
	}

	e.mu.Lock()
	e.state.Operator = types.Operator{}
	e.state.Batch = types.Batch{}
	e.state.Prepared = false
	e.state.Running = false
	e.state.QuantityCompleted = 0
	e.state.CycleTimeMs = 0
	e.state.ElapsedTimeMs = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

func (e *Engine) IsLoggedIn() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.state.Operator.IsLoggedIn
}

func (e *Engine) SetDigitalOutput(index int, value bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if index >= 0 && index < 16 {
		e.io.Outputs[index] = value
		e.state.LastUpdate = time.Now()
	}
}

func (e *Engine) GetDigitalInput(index int) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if index >= 0 && index < 16 {
		return e.io.Inputs[index]
	}
	return false
}

func (e *Engine) SetAnalogInput(index int, value float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if index >= 0 && index < 4 {
		e.analog.Inputs[index] = value
		e.state.LastUpdate = time.Now()
	}
}

var (
	ErrInvalidCredentials = &PLCError{Code: 1001, Message: "Invalid credentials"}
	ErrInvalidOBD         = &PLCError{Code: 1002, Message: "Invalid OBD code"}
	ErrStateNotAllowed    = &PLCError{Code: 1003, Message: "Action not allowed in current state"}
	ErrCycleInProgress    = &PLCError{Code: 1004, Message: "Cycle already in progress"}
)

type PLCError struct {
	Code    int
	Message string
}

func (e *PLCError) Error() string {
	return e.Message
}
