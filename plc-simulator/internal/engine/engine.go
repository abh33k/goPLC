package engine

import (
	"fmt"
	"sync"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/cell"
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
	mirrorCycle bool
	m2Engine    *Engine
	faultType   string

	cell    *cell.Cell
	cellCfg cell.Config
	execute *executeController
	stats   executeStats

	// executeAutoFeed enables engine-driven box feeding during execute cycles.
	// Off by default (manual Feed Box); tests turn it on to run unattended.
	executeAutoFeed bool

	ipcTasks   chan ipcTask
	ipcReplies chan ipcReply
}

// executeController drives the per-label print/apply/verify chains while the
// cell advances on the engine scan tick.
type executeController struct {
	active       bool
	fault        bool
	faultType    string
	firstPrint   bool
	pendingPrint bool
	pendingScan  bool
	currentSeq   int32
	labelsTotal  int32
	printDone    bool

	plateEmptyEdge bool
	prevPlateEmpty bool
	prevPickFailed bool
	prevAtScanner  bool
	prevPasteDone  bool
	needsVerify    bool
	gateOn         bool
	gatePass       bool

	dispenseOn  bool
	releaseOn   bool
	pickOn      bool
	pasteOn     bool
	reprint     bool
	needReprint bool

	feedIntervalMs int
	feedTimer      int
	feedTarget     int
	boxesFed       int32
	autoFeed       bool

	lastApplied  int32
	lastRejected int32
	complete     bool

	notify bool
}

// executeStats is the live verification outcome of the current run. M1 fills it
// from the cell; M2 receives it via SyncExecuteStats.
type executeStats struct {
	labelsApplied  int32
	labelsScanned  int32
	labelsPassed   int32
	labelsRejected int32
}

// ipcTask is an asynchronous IPC call posted by the Execute controller. The
// dispatcher goroutine runs it so a slow HTTP call never stalls the cell.
type ipcTask struct {
	kind     int
	operator string
	flag     int
	code     string
}

// ipcReply carries the dispatcher result back to the scan tick.
type ipcReply struct {
	kind int
	res  IPCResult
}

const (
	ipcTaskPrint  = iota + 1
	ipcTaskVerify = iota + 1
)

func NewEngine(plcID string, engineType EngineType, updateRateMs int) *Engine {
	return NewEngineWithConfig(plcID, engineType, updateRateMs, cell.DefaultConfig())
}

// NewEngineWithConfig creates an engine with an explicit cell timing config.
// Only PLC1 owns a cell; PLC2 keeps its countdown cycle.
func NewEngineWithConfig(plcID string, engineType EngineType, updateRateMs int, cfg cell.Config) *Engine {
	var sm *workflow.StateMachine
	if engineType == EngineTypePLC2 {
		sm = workflow.NewPLC2StateMachine()
	} else {
		sm = workflow.NewStateMachine()
	}

	e := &Engine{
		engineType: engineType,
		sm:         sm,
		state: types.PLCState{
			PLCID: plcID,
		},
		stopChan:   make(chan struct{}),
		updateRate: time.Duration(updateRateMs) * time.Millisecond,
		execute:    &executeController{},
		ipcTasks:   make(chan ipcTask, 16),
		ipcReplies: make(chan ipcReply, 16),
	}
	if engineType == EngineTypePLC1 {
		e.cellCfg = cfg
		e.cell = cell.New(&e.io, cfg)
	}
	return e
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

	go e.ipcDispatcher()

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

// ipcDispatcher serializes Execute IPC calls on a background goroutine. The
// scan tick never blocks on HTTP; results are polled from ipcReplies.
func (e *Engine) ipcDispatcher() {
	for {
		select {
		case t := <-e.ipcTasks:
			var res IPCResult
			switch t.kind {
			case ipcTaskPrint:
				res = ipc.PrintRequest(t.operator, t.flag)
			case ipcTaskVerify:
				res = ipc.VerifyLabel(t.operator, t.code)
			}
			select {
			case e.ipcReplies <- ipcReply{kind: t.kind, res: res}:
			case <-e.stopChan:
				return
			}
		case <-e.stopChan:
			return
		}
	}
}

func (e *Engine) postPrint(op string, flag int) {
	select {
	case e.ipcTasks <- ipcTask{kind: ipcTaskPrint, operator: op, flag: flag}:
	default:
	}
}

func (e *Engine) postVerify(op, code string) {
	select {
	case e.ipcTasks <- ipcTask{kind: ipcTaskVerify, operator: op, code: code}:
	default:
	}
}

func (e *Engine) scanCycle() {
	e.pollIPCReplies()

	if e.cell != nil {
		if e.sm.CurrentState() == types.RUNNING {
			e.executeTick()
		}
		return
	}

	e.countdownTick()
}

func (e *Engine) pollIPCReplies() {
	for {
		select {
		case r := <-e.ipcReplies:
			e.handleIPCReply(r)
		default:
			return
		}
	}
}

func (e *Engine) handleIPCReply(r ipcReply) {
	e.mu.Lock()
	defer e.mu.Unlock()

	ex := e.execute
	if ex == nil || !ex.active {
		return
	}

	switch r.kind {
	case ipcTaskPrint:
		ex.pendingPrint = false
		if !r.res.Success {
			ex.fault = true
			ex.faultType = "print"
			e.faultType = "print"
			ex.notify = true
			return
		}
		if seq := intFromData(r.res.Data, "seq"); seq > 0 {
			ex.currentSeq = int32(seq)
		}
		if printed := intFromData(r.res.Data, "labelsPrinted"); printed > 0 {
			e.state.Batch.LabelsPrinted = int32(printed)
		}
		if total := intFromData(r.res.Data, "labelsTotal"); total > 0 {
			e.state.Batch.LabelsTotal = int32(total)
			ex.labelsTotal = int32(total)
		}
		if complete, _ := r.res.Data["complete"].(bool); complete {
			ex.printDone = true
		}
		ex.reprint = false
		ex.notify = true
		if !e.cell.Input(types.InPrinterLabelReady) {
			ex.dispenseOn = true
		}
		e.state.LastUpdate = time.Now()
	case ipcTaskVerify:
		ex.pendingScan = false
		ex.gateOn = true
		ex.gatePass = r.res.Success
		ex.notify = true
		e.state.LastUpdate = time.Now()
	}
}

func intFromData(data map[string]interface{}, key string) int {
	switch v := data[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int32:
		return int(v)
	default:
		return 0
	}
}

func (e *Engine) OnUpdate(fn func(state string, data map[string]interface{})) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.listeners = append(e.listeners, fn)
}

// countdownTick preserves the phase-1 time-based cycle for machines without a
// cell (PLC2), which runs its own independent prepare->run->acknowledge cycle.
func (e *Engine) countdownTick() {
	e.mu.Lock()
	if !e.cycleActive {
		e.mu.Unlock()
		return
	}
	if e.mirrorCycle {
		e.mu.Unlock()
		return
	}
	if time.Now().After(e.cycleEnd) {
		e.cycleActive = false
		e.mu.Unlock()
		e.cycleComplete()
		if err := e.sm.Transition(types.EventCycleComplete); err != nil {
			return
		}
		e.notifyUpdate()
		return
	}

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

// executeTick advances the cell by one scan tick and drives the printing and
// apply/verify chains. IPC is async: requests are posted to the dispatcher and
// replies are consumed by pollIPCReplies before this runs.
func (e *Engine) executeTick() {
	ex := e.execute
	c := e.cell
	if ex == nil || c == nil {
		return
	}

	e.mu.Lock()
	if !ex.active {
		e.mu.Unlock()
		return
	}

	notify := ex.notify
	ex.notify = false
	op := e.state.Operator.Username
	e.state.ElapsedTimeMs++

	// Apply pending pulses and gate/arm outputs decided from the previous tick.
	if ex.dispenseOn {
		c.SetOutput(types.OutPrinterDispense, true)
		ex.dispenseOn = false
	} else {
		c.SetOutput(types.OutPrinterDispense, false)
	}
	if ex.releaseOn {
		c.SetOutput(types.OutConveyorRelease, true)
		ex.releaseOn = false
	} else {
		c.SetOutput(types.OutConveyorRelease, false)
	}
	if ex.gateOn {
		if c.Input(types.InBoxAtScanner) {
			if ex.gatePass {
				c.SetOutput(types.OutSorterPass, true)
				c.SetOutput(types.OutSorterReject, false)
			} else {
				c.SetOutput(types.OutSorterReject, true)
				c.SetOutput(types.OutSorterPass, false)
			}
		} else {
			c.SetOutput(types.OutSorterPass, false)
			c.SetOutput(types.OutSorterReject, false)
			ex.gateOn = false
		}
	}

	if !ex.fault && !ex.reprint {
		labelReady := c.Input(types.InPrinterLabelReady)
		holding := c.Input(types.InRobotHoldingLabel)
		boxInPos := c.Input(types.InBoxInPosition)
		if labelReady && c.RobotIdle() && !holding {
			if !ex.pickOn {
				c.SetOutput(types.OutRobotPickRequest, true)
				ex.pickOn = true
			}
		} else if ex.pickOn {
			c.SetOutput(types.OutRobotPickRequest, false)
			ex.pickOn = false
		}
		if holding && boxInPos {
			if !ex.pasteOn {
				c.SetOutput(types.OutRobotPasteRequest, true)
				ex.pasteOn = true
			}
		} else if ex.pasteOn {
			c.SetOutput(types.OutRobotPasteRequest, false)
			ex.pasteOn = false
		}
	} else if ex.fault {
		if ex.pickOn {
			c.SetOutput(types.OutRobotPickRequest, false)
			ex.pickOn = false
		}
		if ex.pasteOn {
			c.SetOutput(types.OutRobotPasteRequest, false)
			ex.pasteOn = false
		}
	}

	// Feed one box per label (exactly labelsTotal boxes). Auto-feed is off by
	// default (manual Feed Box); the feed stops once the last box is on the
	// belt so the belt can drain and the cycle complete.
	if ex.autoFeed && !ex.fault && !ex.complete && ex.boxesFed < ex.labelsTotal {
		ex.feedTimer--
		if ex.feedTimer <= 0 {
			ex.feedTimer = ex.feedIntervalMs
			if c.BoxCount() < ex.feedTarget {
				if c.FeedBox() {
					ex.boxesFed++
				}
			}
		}
	}

	c.Advance(time.Millisecond)

	// Edge detection and fault latches.
	plateEmpty := c.Input(types.InPrinterPlateEmpty)
	if plateEmpty && !ex.prevPlateEmpty {
		ex.plateEmptyEdge = true
	}
	ex.prevPlateEmpty = plateEmpty

	pickFailed := c.Input(types.InRobotPickFailed)
	if pickFailed && !ex.prevPickFailed {
		ex.fault = true
		ex.faultType = "pick"
		e.faultType = "pick"
		notify = true
	}
	ex.prevPickFailed = pickFailed

	if c.Input(types.InPrinterFault) && !ex.fault {
		ex.fault = true
		ex.faultType = "print"
		e.faultType = "print"
		notify = true
	}

	atScanner := c.Input(types.InBoxAtScanner)
	if atScanner && !ex.prevAtScanner {
		ex.needsVerify = true
	}
	ex.prevAtScanner = atScanner

	// Release a box from the robot position after a paste completes or fails.
	if c.Input(types.InRobotPasteComplete) || c.Input(types.InRobotPasteFailed) {
		if !ex.prevPasteDone {
			ex.releaseOn = true
		}
	}
	ex.prevPasteDone = c.Input(types.InRobotPasteComplete) || c.Input(types.InRobotPasteFailed)

	// Verify the box at the scanner.
	if ex.needsVerify && !ex.pendingScan && !ex.fault {
		ex.needsVerify = false
		code := c.ScannerCode()
		if !c.Input(types.InScannerReadOK) {
			code = ""
		}
		ex.pendingScan = true
		e.postVerify(op, code)
	}

	// Printing chain.
	if !ex.fault && !ex.printDone && !ex.pendingPrint {
		switch {
		case ex.firstPrint:
			ex.firstPrint = false
			ex.pendingPrint = true
			e.postPrint(op, 1)
		case ex.plateEmptyEdge:
			ex.plateEmptyEdge = false
			ex.pendingPrint = true
			e.postPrint(op, 1)
		case ex.needReprint:
			ex.needReprint = false
			ex.reprint = true
			ex.pendingPrint = true
			e.postPrint(op, 0)
		}
	}

	// Live counters: QuantityCompleted counts labels that passed verification.
	applied := c.Applied()
	scanned := c.Scanned()
	passed := c.Passed()
	rejected := c.Rejected()
	e.state.QuantityCompleted = int32(passed)
	if int32(applied) != ex.lastApplied || int32(rejected) != ex.lastRejected {
		ex.lastApplied = int32(applied)
		ex.lastRejected = int32(rejected)
		notify = true
	}
	e.stats.labelsApplied = int32(applied)
	e.stats.labelsScanned = int32(scanned)
	e.stats.labelsPassed = int32(passed)
	e.stats.labelsRejected = int32(rejected)

	// Cycle complete: print chain done, apply chain drained, belt empty.
	if !ex.fault && !ex.complete && ex.printDone && !ex.pendingPrint && !ex.pendingScan &&
		!ex.reprint && !c.Input(types.InBoxInPosition) && !c.Input(types.InBoxAtScanner) &&
		!c.HoldingLabel() && c.BoxCount() == 0 {
		ex.complete = true
		ex.active = false
		e.state.Running = false
		e.state.Prepared = false
		e.state.QuantityCompleted = int32(passed)
		e.state.ElapsedTimeMs = e.state.CycleTimeMs
		notify = true
	}

	e.state.LastUpdate = time.Now()
	complete := ex.complete
	appliedCopy := int32(applied)
	scannedCopy := int32(scanned)
	passedCopy := int32(passed)
	rejectedCopy := int32(rejected)
	e.mu.Unlock()

	if notify {
		e.notifyUpdate()
		if m2 := e.GetM2Engine(); m2 != nil {
			m2.SyncExecuteStats(appliedCopy, scannedCopy, passedCopy, rejectedCopy)
		}
	}
	if complete {
		if err := e.sm.Transition(types.EventCycleComplete); err == nil {
			e.notifyUpdate()
			if m2 := e.GetM2Engine(); m2 != nil {
				m2.MirrorComplete()
			}
		}
	}
}

func (e *Engine) notifyUpdate() {
	state := e.sm.CurrentStateName()
	data := e.GetSnapshot()
	for _, listener := range e.listeners {
		go listener(state, data)
	}
}

func (e *Engine) GetSnapshot() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()

	data := map[string]interface{}{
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
		"labelsPrinted":     e.state.Batch.LabelsPrinted,
		"labelsTotal":       e.state.Batch.LabelsTotal,
		"quantityCompleted": e.state.QuantityCompleted,
		"prepared":          e.state.Prepared,
		"running":           e.state.Running,
		"cycleTimeMs":       e.state.CycleTimeMs,
		"elapsedTimeMs":     e.state.ElapsedTimeMs,
		"fault":             e.faultType != "",
		"faultType":         e.faultType,
		"labelsApplied":     e.stats.labelsApplied,
		"labelsScanned":     e.stats.labelsScanned,
		"labelsPassed":      e.stats.labelsPassed,
		"labelsRejected":    e.stats.labelsRejected,
		"digitalInputs":     e.io.Inputs,
		"digitalOutputs":    e.io.Outputs,
		"analogInputs":      e.analog.Inputs,
		"lastUpdate":        e.state.LastUpdate,
	}
	if e.cell != nil {
		data["cell"] = e.cell.Snapshot()
	}
	return data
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
	if bc2d == "" {
		return &PLCError{Code: 1019, Message: "BC2D is required"}
	}
	if !e.IPCVerifyLabel(bc2d) {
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

// SyncExecuteStats copies live verification outcomes from M1 to M2 so its
// screen shows the same applied/scanned/passed/rejected counters.
func (e *Engine) SyncExecuteStats(applied, scanned, passed, rejected int32) {
	e.mu.Lock()
	e.stats.labelsApplied = applied
	e.stats.labelsScanned = scanned
	e.stats.labelsPassed = passed
	e.stats.labelsRejected = rejected
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
}

// GetExecuteStats returns the applied/scanned/passed/rejected counters shown
// on the HMI.
func (e *Engine) GetExecuteStats() (int32, int32, int32, int32) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.stats.labelsApplied, e.stats.labelsScanned, e.stats.labelsPassed, e.stats.labelsRejected
}

// GetFaultType returns the active fault ("", "print", or "pick").
func (e *Engine) GetFaultType() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.faultType
}

// ResetError clears a printing or pick fault and re-issues the current label
// as IPCPrintRequest(FLAG=0). The label stays on its current sequence.
func (e *Engine) ResetError() error {
	e.mu.Lock()
	if e.execute == nil || !e.execute.active {
		e.mu.Unlock()
		return &PLCError{Code: 1021, Message: "No active execute cycle"}
	}
	if !e.execute.fault {
		e.mu.Unlock()
		return nil
	}
	e.execute.fault = false
	e.execute.needReprint = true
	e.faultType = ""
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

// EmergencyStop halts the execute controller and cell and takes the machine
// to FAULTED. It is idempotent: already-FAULTED or idle machines are left as
// they are so the manager can stop both engines atomically.
func (e *Engine) EmergencyStop() error {
	e.mu.Lock()
	if e.sm.CurrentState() == types.FAULTED {
		e.mu.Unlock()
		return nil
	}
	if !e.sm.CanTransition(types.EventEmergencyStop) {
		e.mu.Unlock()
		return nil
	}
	if e.execute != nil {
		e.execute.active = false
	}
	if e.cell != nil {
		e.cell.Reset()
		e.cell.SetAutoFeed(true)
		for i := range e.io.Outputs {
			e.io.Outputs[i] = false
		}
	}
	e.cycleActive = false
	e.mirrorCycle = false
	e.state.Running = false
	e.faultType = "estop"
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if err := e.sm.Transition(types.EventEmergencyStop); err != nil {
		return err
	}
	e.notifyUpdate()
	return nil
}

// ResetSystem validates that the machine is FAULTED and restores it to
// PREPARED. The OBD/Workstation/batch are retained (incomplete batch);
// cycle counters, execute state and the cell are cleared.
func (e *Engine) ResetSystem() error {
	if e.sm.CurrentState() != types.FAULTED {
		return &PLCError{Code: 1022, Message: "No active fault to reset"}
	}

	e.mu.Lock()
	e.faultType = ""
	if e.execute != nil {
		e.execute.active = false
	}
	if e.cell != nil {
		e.cell.Reset()
		e.cell.SetAutoFeed(true)
		for i := range e.io.Outputs {
			e.io.Outputs[i] = false
		}
	}
	e.cycleActive = false
	e.mirrorCycle = false
	e.stats.labelsApplied = 0
	e.stats.labelsScanned = 0
	e.stats.labelsPassed = 0
	e.stats.labelsRejected = 0
	e.state.QuantityCompleted = 0
	e.state.ElapsedTimeMs = 0
	e.state.Running = false
	e.state.Prepared = true
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if err := e.sm.Transition(types.EventResetSystem); err != nil {
		return err
	}
	e.notifyUpdate()
	return nil
}

// FeedBox inserts a box onto the belt during an active execute cycle (manual
// feed override on top of the auto-feed timer).
func (e *Engine) FeedBox() error {
	e.mu.Lock()
	if e.cell == nil || e.execute == nil || !e.execute.active {
		e.mu.Unlock()
		return &PLCError{Code: 1023, Message: "No active execute cycle"}
	}
	if e.cell.FeedBox() && e.execute.boxesFed < e.execute.labelsTotal {
		e.execute.boxesFed++
	}
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

// SetExecuteAutoFeed toggles engine-driven box feeding for the next execute
// cycle. Off by default so the operator feeds boxes manually; tests enable it
// to run cycles unattended.
func (e *Engine) SetExecuteAutoFeed(enabled bool) {
	e.mu.Lock()
	e.executeAutoFeed = enabled
	e.mu.Unlock()
}

// StartCycle arms the Execute controller on PLC1 (per-label cell + async IPC)
// or the time-based countdown on machines without a cell (PLC2).
func (e *Engine) StartCycle(cycleTimeMs int32) error {
	if e.cell != nil {
		return e.startExecute(cycleTimeMs)
	}
	return e.startCountdown(cycleTimeMs)
}

// startCountdown preserves the phase-1 time-based cycle for PLC2.
func (e *Engine) startCountdown(cycleTimeMs int32) error {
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
	e.cycleActive = true
	e.cycleEnd = time.Now().Add(time.Duration(cycleTimeMs) * time.Millisecond)
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.notifyUpdate()
	return nil
}

// StartMirrorCycle starts a cell-less machine (PLC2) in tandem with a cell
// machine. There is no independent timer: the run stays RUNNING until M1
// calls MirrorComplete once its own cycle (last box verified and drained off
// the belt) is done.
func (e *Engine) StartMirrorCycle() error {
	if !e.sm.CanTransition(types.EventStartCycle) {
		return fmt.Errorf("cannot start cycle from state %s", e.GetCurrentState())
	}

	e.mu.RLock()
	quantity := e.state.Batch.Quantity
	e.mu.RUnlock()
	if quantity < 1 {
		return &PLCError{Code: 1016, Message: "No label quantity configured"}
	}

	if err := e.sm.Transition(types.EventStartCycle); err != nil {
		return err
	}

	e.mu.Lock()
	e.cycleActive = true
	e.mirrorCycle = true
	e.state.Running = true
	e.state.CycleTimeMs = quantity * 200
	e.state.ElapsedTimeMs = 0
	e.state.QuantityCompleted = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	e.notifyUpdate()
	return nil
}

// MirrorComplete ends a mirror cycle started by StartMirrorCycle. It is
// idempotent and only acts while the mirror cycle is active.
func (e *Engine) MirrorComplete() error {
	e.mu.Lock()
	if !e.cycleActive || !e.mirrorCycle {
		e.mu.Unlock()
		return nil
	}
	e.cycleActive = false
	e.mirrorCycle = false
	e.mu.Unlock()

	e.cycleComplete()
	if err := e.sm.Transition(types.EventCycleComplete); err != nil {
		return err
	}
	e.notifyUpdate()
	return nil
}

// startExecute arms the cell and execute controller for PLC1. The first
// IPCPrintRequest(FLAG=1, seq=1) is posted on the first scan tick.
func (e *Engine) startExecute(cycleTimeMs int32) error {
	if !e.sm.CanTransition(types.EventStartCycle) {
		return fmt.Errorf("cannot start cycle from state %s", e.GetCurrentState())
	}

	e.mu.RLock()
	quantity := e.state.Batch.Quantity
	e.mu.RUnlock()
	if quantity < 1 {
		return &PLCError{Code: 1016, Message: "No label quantity configured"}
	}

	if err := e.sm.Transition(types.EventStartCycle); err != nil {
		return err
	}

	e.mu.Lock()
	e.cell.Reset()
	e.cell.SetAutoFeed(false)
	for i := range e.io.Outputs {
		e.io.Outputs[i] = false
	}
	ex := e.execute
	*ex = executeController{
		active:         true,
		firstPrint:     true,
		labelsTotal:    quantity,
		feedIntervalMs: e.cellCfg.BoxSpawnMs,
		feedTimer:      e.cellCfg.BoxSpawnMs,
		feedTarget:     2,
		autoFeed:       e.executeAutoFeed,
		notify:         true,
	}
	e.faultType = ""
	e.stats.labelsApplied = 0
	e.stats.labelsScanned = 0
	e.stats.labelsPassed = 0
	e.stats.labelsRejected = 0
	e.state.Prepared = true
	e.state.Running = true
	e.state.CycleTimeMs = quantity * 200
	e.state.ElapsedTimeMs = 0
	e.state.QuantityCompleted = 0
	e.state.Batch.LabelsPrinted = 0
	e.state.Batch.LabelsTotal = quantity
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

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
	state := e.GetCurrentState()
	if state == "RUNNING" {
		return &PLCError{Code: 1018, Message: "Cannot logout while cycle is running"}
	}
	if state == "FAULTED" {
		return &PLCError{Code: 1024, Message: "Cannot logout while fault is active"}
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

func (e *Engine) SetDigitalInput(index int, value bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if index >= 0 && index < 16 {
		e.io.Inputs[index] = value
		e.state.LastUpdate = time.Now()
	}
}

func (e *Engine) GetDigitalOutput(index int) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if index >= 0 && index < 16 {
		return e.io.Outputs[index]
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
