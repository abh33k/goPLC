package engine

import (
	"fmt"
	"log"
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
	mu                   sync.RWMutex
	engineType           EngineType
	sm                   *workflow.StateMachine
	state                types.PLCState
	io                   types.DigitalIO
	analog               types.AnalogIO
	stopChan             chan struct{}
	cycleTicker          *time.Ticker
	updateRate           time.Duration
	listeners            []func(state string, data map[string]interface{})
	cycleActive          bool
	cycleEnd             time.Time
	mirrorCycle          bool
	m2Engine             *Engine
	faultType            string
	verificationCallback func(boxID int, passed bool)
	acknowledgeCallback  func()

	cell    *cell.Cell
	cellCfg cell.Config
	execute *executeController
	stats   executeStats

	// executeAutoFeed enables engine-driven box feeding during execute cycles.
	// Off by default (manual Feed Box); tests turn it on to run unattended.
	executeAutoFeed bool

	// feedIntervalMs persists across cycles for engine-driven auto-feed timing.
	// Default 3000ms. Updated at runtime via the animation controls.
	feedIntervalMs int

	// printSpeedMs persists across cycles for printer timing. Default 1500ms
	// (large label) or 900ms (small label). Updated at runtime via controls.
	printSpeedMs int

	// activeFaults holds the current device fault states keyed by device ID.
	activeFaults map[string]types.FaultState
	ipcConnected bool

	ipcTasks   chan ipcTask
	ipcReplies chan ipcReply

	// ipcProvider is the per-engine IPC provider. When set it wins over the
	// global ipc provider; Manager wires the OPC UA mailbox provider here for M1.
	ipcProvider IPCProvider

	// resumeActive marks a batch re-entered by BCID (IPCResumeBatch). The
	// resumed cycle prints only the unverified labels; cleared by
	// RunSameOBD/RunNewOBD/logout/acknowledge.
	resumeActive bool

	// incompleteBatches caches the continue-batch candidates fetched from the
	// IPC server when the line is cleared, so the HMI can offer the operator
	// a pick list. Refreshed on every ClearLine; nil when none are on file.
	incompleteBatches []types.IncompleteBatch
	// incompleteBatchesChecked is true once the post-ClearLine scan has
	// completed, so the HMI can show a placeholder while it is in flight
	// instead of rendering the wrong screen.
	incompleteBatchesChecked bool
	selectedResumeBatch      *types.IncompleteBatch
}

// executeController drives the per-label print/apply/verify chains while the
// cell advances on the engine scan tick.
type executeController struct {
	active           bool
	fault            bool
	faultType        string
	firstPrint       bool
	pendingPrint     bool
	pendingScan      bool
	currentSeq       int32
	currentLabelCode string
	labelsTotal      int32
	printDone        bool

	plateEmptyEdge  bool
	prevPlateEmpty  bool
	prevPickFailed  bool
	prevAtScanner   bool
	prevPasteDone   bool
	prevPasteFailed bool
	needsVerify     bool
	gateOn          bool
	gatePass        bool

	dispenseOn  bool
	releaseOn   bool
	pickOn      bool
	pasteOn     bool
	reprint     bool
	needReprint bool

	feedIntervalMs          int
	feedTimer               int
	feedTarget              int
	boxesFed                int32
	autoFeed                bool
	awaitingAcknowledgement bool

	lastApplied  int32
	lastScanned  int32
	lastPassed   int32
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
	kind  int
	plcID string
	flag  int
	code  string
	boxID int
}

// ipcReply carries the dispatcher result back to the scan tick.
type ipcReply struct {
	kind  int
	res   IPCResult
	boxID int
}

const (
	ipcTaskPrint  = iota + 1
	ipcTaskVerify = iota + 1
	ipcTaskApply  = iota + 1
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
		stopChan:     make(chan struct{}),
		updateRate:   time.Duration(updateRateMs) * time.Millisecond,
		execute:      &executeController{},
		activeFaults: make(map[string]types.FaultState),
		ipcTasks:     make(chan ipcTask, 16),
		ipcReplies:   make(chan ipcReply, 16),
	}
	if engineType == EngineTypePLC1 {
		e.cellCfg = cfg
		e.cell = cell.New(&e.io, cfg)
		if cfg.LabelType == "small" {
			e.printSpeedMs = cfg.PrintSmallMs
		} else {
			e.printSpeedMs = cfg.PrintLargeMs
		}
	}
	e.feedIntervalMs = 3000
	return e
}

func (e *Engine) SetM2Engine(m2 *Engine) {
	e.mu.Lock()
	e.m2Engine = m2
	e.mu.Unlock()
	if m2 != nil {
		m2.SetVerificationCallback(e.ApplyVerificationResult)
		m2.SetAcknowledgeCallback(e.CompletePendingCycle)
	}
}

func (e *Engine) GetM2Engine() *Engine {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.m2Engine
}

// ApplyVerificationResult records an M2 result against the moving box in M1.
func (e *Engine) ApplyVerificationResult(boxID int, passed bool) {
	if e.cell != nil {
		e.cell.SetVerification(boxID, passed)
	}
	log.Printf("PLC SYNC → verifyCallback boxID=%d passed=%v", boxID, passed)
}

// InjectFault sets or clears a device fault by code.
func (e *Engine) InjectFault(device string, code string) {
	e.mu.Lock()

	if code == "" {
		log.Printf("PLC FAULT → InjectFault: empty code for %s (ignored)", device)
		e.mu.Unlock()
		return
	}

	deviceID := types.DeviceID(device)
	def := types.FindFaultDef(deviceID, types.FaultCode(code))
	if def == nil {
		delete(e.activeFaults, device)
		e.mu.Unlock()
		if e.cell != nil {
			e.cell.ClearFaultOverrides(deviceID)
		}
		e.notifyUpdate()
		return
	}
	e.activeFaults[device] = types.FaultState{
		Device:      def.Device,
		Code:        def.Code,
		Description: def.Description,
		Active:      true,
	}
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if e.cell != nil {
		deviceID := types.DeviceID(device)
		e.cell.ApplyFaultOverrides(deviceID, types.FaultCode(code))
	}
	e.notifyUpdate()
}

// ClearFault removes the active fault for the named device.
func (e *Engine) ClearFault(device string) {
	e.mu.Lock()
	delete(e.activeFaults, device)

	// If the cleared device matches the engine's active fault type, also clear
	// the engine fault so the cycle can resume without a separate Reset Error.
	deviceID := types.DeviceID(device)
	switch deviceID {
	case types.DeviceRobot:
		if e.faultType == "pick" || e.faultType == "paste" {
			e.faultType = ""
			if e.execute != nil {
				e.execute.fault = false
				e.execute.plateEmptyEdge = false
				e.execute.needReprint = true
			}
		}
	case types.DevicePrinter51, types.DevicePrinter52:
		if e.faultType == "print" {
			e.faultType = ""
			if e.execute != nil {
				e.execute.fault = false
				e.execute.plateEmptyEdge = false
				e.execute.needReprint = true
			}
		}
	}

	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if e.cell != nil {
		e.cell.ClearFaultOverrides(deviceID)
	}
	e.notifyUpdate()
}

// ClearAllFaults clears every active device fault and resets the engine fault
// state so the cycle can resume.
func (e *Engine) ClearAllFaults() {
	e.mu.Lock()
	e.activeFaults = make(map[string]types.FaultState)
	e.faultType = ""
	if e.execute != nil {
		e.execute.fault = false
		e.execute.plateEmptyEdge = false
		e.execute.needReprint = true
	}
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	if e.cell != nil {
		e.cell.ClearAllFaultOverrides()
	}
	e.notifyUpdate()
}

// GetActiveFaults returns all currently active device faults.
func (e *Engine) GetActiveFaults() []types.FaultState {
	e.mu.RLock()
	defer e.mu.RUnlock()
	result := make([]types.FaultState, 0, len(e.activeFaults))
	for _, fs := range e.activeFaults {
		result = append(result, fs)
	}
	return result
}

// hasActiveFault checks whether any fault from the given set of device IDs is
// currently active. Used by IPC and PLC connection fault checks.
func (e *Engine) hasActiveFault(deviceIDs ...types.DeviceID) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, id := range deviceIDs {
		if fs, ok := e.activeFaults[string(id)]; ok && fs.Active {
			return true
		}
	}
	return false
}

// SetAcknowledgeCallback connects M2 acknowledgement to M1 completion.
func (e *Engine) SetAcknowledgeCallback(fn func()) {
	e.mu.Lock()
	e.acknowledgeCallback = fn
	e.mu.Unlock()
}

// CompletePendingCycle completes M1 after the M2 operator acknowledges the
// verification cycle.
func (e *Engine) CompletePendingCycle() {
	e.mu.Lock()
	ex := e.execute
	if ex == nil || !ex.awaitingAcknowledgement {
		e.mu.Unlock()
		return
	}
	ex.awaitingAcknowledgement = false
	ex.complete = true
	e.state.Prepared = false
	e.state.Running = false
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	log.Printf("PLC CYCLE → M1Complete %s", e.state.PLCID)
	if err := e.sm.Transition(types.EventCycleComplete); err == nil {
		e.notifyUpdate()
	}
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
				res = e.provider().PrintRequest(t.plcID, t.flag)
			case ipcTaskVerify:
				res = e.provider().VerifyLabel(t.plcID, t.code)
			case ipcTaskApply:
				res = e.provider().LabelApplied(t.plcID, t.code)
			}
			select {
			case e.ipcReplies <- ipcReply{kind: t.kind, res: res, boxID: t.boxID}:
			case <-e.stopChan:
				return
			}
		case <-e.stopChan:
			return
		}
	}
}

func (e *Engine) postPrint(flag int) {
	select {
	case e.ipcTasks <- ipcTask{kind: ipcTaskPrint, plcID: e.ipcID(), flag: flag}:
		log.Printf("PLC ASYNC → postPrint FLAG=%d %s", flag, e.state.PLCID)
	default:
	}
}

func (e *Engine) postVerify(code string) {
	e.postVerifyForBox(0, code)
}

func (e *Engine) postVerifyForBox(boxID int, code string) {
	select {
	case e.ipcTasks <- ipcTask{kind: ipcTaskVerify, plcID: e.ipcID(), code: code, boxID: boxID}:
		if boxID != 0 {
			log.Printf("PLC ASYNC → postVerify boxID=%d code=%s", boxID, code)
		}
	default:
	}
}

func (e *Engine) postApply(labelCode string) {
	select {
	case e.ipcTasks <- ipcTask{kind: ipcTaskApply, plcID: e.ipcID(), code: labelCode}:
		log.Printf("PLC ASYNC → postApply code=%s %s", labelCode, e.state.PLCID)
	default:
	}
}

// SetVerificationCallback connects M2's asynchronous verification results to
// the M1 cell that owns the physical conveyor model.
func (e *Engine) SetVerificationCallback(fn func(boxID int, passed bool)) {
	e.mu.Lock()
	e.verificationCallback = fn
	e.mu.Unlock()
}

// VerifyScannedBox makes M2 responsible for every box that crosses its
// scanner while keeping the IPC request asynchronous. The verification IPC
// call is attributed to M2's own PLC session.
func (e *Engine) VerifyScannedBox(scan cell.ScanEvent) {
	code := scan.BC2D
	if !scan.ReadOK {
		code = ""
	}
	e.postVerifyForBox(scan.BoxID, code)
}

func (e *Engine) scanCycle() {
	// Skip the entire scan tick when a PLC connection fault is active,
	// simulating an offline/disconnected engine.
	if e.cell != nil && e.hasActiveFault(types.DevicePLCM1) {
		return
	}
	if e.cell == nil && e.hasActiveFault(types.DevicePLCM2) {
		return
	}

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
	if r.kind == ipcTaskVerify && r.boxID != 0 {
		callback := e.verificationCallback
		e.mu.Unlock()
		log.Printf("PLC ASYNC → verifyReply boxID=%d result=%v", r.boxID, r.res.Success)
		if callback != nil {
			callback(r.boxID, r.res.Success)
		}
		return
	}

	ex := e.execute
	if ex == nil || !ex.active {
		e.mu.Unlock()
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
			e.mu.Unlock()
			return
		}
		if seq := intFromData(r.res.Data, "seq"); seq > 0 {
			ex.currentSeq = int32(seq)
		}
		if labelCode, ok := r.res.Data["labelCode"].(string); ok && labelCode != "" {
			ex.currentLabelCode = labelCode
			e.cell.SetPendingLabelCode(labelCode)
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
		log.Printf("PLC ASYNC → printReply seq=%d labelCode=%s labelsPrinted=%d complete=%v",
			ex.currentSeq, ex.currentLabelCode, e.state.Batch.LabelsPrinted, ex.printDone)
	case ipcTaskVerify:
		ex.pendingScan = false
		ex.gateOn = true
		ex.gatePass = r.res.Success
		ex.notify = true
		e.state.LastUpdate = time.Now()
		log.Printf("PLC ASYNC → verifyReply gatePass=%v", r.res.Success)
	case ipcTaskApply:
		e.state.LastUpdate = time.Now()
		log.Printf("PLC ASYNC → applyReply success=%v", r.res.Success)
	}
	e.mu.Unlock()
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
	e.state.ElapsedTimeMs++

	// Apply pending printer and robot outputs decided from the previous tick.
	if ex.dispenseOn {
		c.SetOutput(types.OutPrinterDispense, true)
		ex.dispenseOn = false
	} else {
		c.SetOutput(types.OutPrinterDispense, false)
	}
	c.SetOutput(types.OutConveyorRelease, false)
	c.SetOutput(types.OutSorterPass, false)
	c.SetOutput(types.OutSorterReject, false)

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
	if ex.autoFeed && !ex.fault && !ex.complete {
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

	scanEvents := c.Advance(time.Millisecond)

	for _, applied := range c.DrainAppliedEvents() {
		e.postApply(applied.LabelCode)
	}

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
		log.Printf("PLC CELL → pickFault labelRemovedFromPlate")
	}
	ex.prevPickFailed = pickFailed

	pasteFailed := c.Input(types.InRobotPasteFailed)
	if pasteFailed && !ex.prevPasteFailed {
		ex.fault = true
		ex.faultType = "paste"
		e.faultType = "paste"
		notify = true
		log.Printf("PLC CELL → pasteFault")
	}
	ex.prevPasteFailed = pasteFailed

	if c.Input(types.InPrinterFault) && !ex.fault {
		ex.fault = true
		ex.faultType = "print"
		e.faultType = "print"
		notify = true
		log.Printf("PLC CELL → printerFault")
	}

	// Printing chain.
	if !ex.fault && !ex.printDone && !ex.pendingPrint {
		switch {
		case ex.firstPrint:
			ex.firstPrint = false
			ex.pendingPrint = true
			e.postPrint(1)
		case ex.plateEmptyEdge:
			ex.plateEmptyEdge = false
			ex.pendingPrint = true
			e.postPrint(1)
		case ex.needReprint:
			ex.needReprint = false
			ex.reprint = true
			ex.pendingPrint = true
			e.postPrint(0)
		}
	}

	// Live counters: QuantityCompleted counts labels that passed verification.
	applied := c.Applied()
	scanned := c.Scanned()
	passed := c.Passed()
	rejected := c.Rejected()
	e.state.QuantityCompleted = int32(passed)
	if int32(applied) != ex.lastApplied || int32(scanned) != ex.lastScanned ||
		int32(passed) != ex.lastPassed || int32(rejected) != ex.lastRejected {
		ex.lastApplied = int32(applied)
		ex.lastScanned = int32(scanned)
		ex.lastPassed = int32(passed)
		ex.lastRejected = int32(rejected)
		notify = true
	}
	e.stats.labelsApplied = int32(applied)
	e.stats.labelsScanned = int32(scanned)
	e.stats.labelsPassed = int32(passed)
	e.stats.labelsRejected = int32(rejected)

	// Cycle complete: print chain done, apply chain drained, belt empty.
	pendingAcknowledgement := false
	if !ex.fault && !ex.complete && !ex.awaitingAcknowledgement && ex.boxesFed >= ex.labelsTotal && ex.printDone && !ex.pendingPrint &&
		!ex.reprint && !c.HoldingLabel() && c.BoxCount() == 0 {
		ex.awaitingAcknowledgement = true
		ex.active = false
		e.state.QuantityCompleted = int32(passed)
		e.state.ElapsedTimeMs = e.state.CycleTimeMs
		pendingAcknowledgement = true
		notify = true
		log.Printf("PLC CYCLE → beltDrained awaitingM2 applied=%d scanned=%d passed=%d rejected=%d",
			applied, scanned, passed, rejected)
	}

	e.state.LastUpdate = time.Now()
	complete := ex.complete
	appliedCopy := int32(applied)
	scannedCopy := int32(scanned)
	passedCopy := int32(passed)
	rejectedCopy := int32(rejected)
	e.mu.Unlock()

	if m2 := e.GetM2Engine(); m2 != nil {
		for _, scan := range scanEvents {
			log.Printf("PLC CELL → scan boxID=%d code=%s readOK=%v", scan.BoxID, scan.BC2D, scan.ReadOK)
			m2.VerifyScannedBox(scan)
		}
	}
	if notify {
		e.notifyUpdate()
		if m2 := e.GetM2Engine(); m2 != nil {
			m2.SyncExecuteStats(appliedCopy, scannedCopy, passedCopy, rejectedCopy)
		}
	}
	if pendingAcknowledgement {
		if m2 := e.GetM2Engine(); m2 != nil {
			m2.MirrorComplete()
		} else {
			e.CompletePendingCycle()
		}
	}
	if complete {
		e.notifyUpdate()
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
	data := e.panelSnapshot()
	if e.cell != nil {
		data["cell"] = e.cell.Snapshot()
	}
	return data
}

// GetPanelSnapshot returns the operator-panel state without the cell animation
// data. Used by the HMI server for the low-frequency panel refresh.
func (e *Engine) GetPanelSnapshot() map[string]interface{} {
	return e.panelSnapshot()
}

// GetCellSnapshot returns the conveyor animation snapshot, or nil when the
// engine has no cell. Used by the HMI server for the high-frequency frames.
func (e *Engine) GetCellSnapshot() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.cell == nil {
		return nil
	}
	return e.cell.Snapshot()
}

func (e *Engine) panelSnapshot() map[string]interface{} {
	e.mu.RLock()
	defer e.mu.RUnlock()

	data := map[string]interface{}{
		"plcID":                    e.state.PLCID,
		"engineType":               string(e.engineType),
		"operator":                 e.state.Operator.Username,
		"isLoggedIn":               e.state.Operator.IsLoggedIn,
		"obd":                      e.state.Batch.OBD,
		"workstation":              e.state.Batch.Workstation,
		"samplePrinted":            e.state.Batch.SamplePrinted,
		"lineCleared":              e.state.Batch.LineCleared,
		"mat":                      e.state.Batch.Mat,
		"lot":                      e.state.Batch.Lot,
		"quantity":                 e.state.Batch.Quantity,
		"quantityOriginal":         e.state.Batch.QuantityOriginal,
		"resumed":                  e.resumeActive,
		"incompleteBatches":        e.incompleteBatches,
		"incompleteBatchesChecked": e.incompleteBatchesChecked,
		"selectedResumeBatch":      e.selectedResumeBatch,
		"bcid":                     e.state.Batch.BCID,
		"clearID":                  e.state.Batch.ClearID,
		"labelsPrinted":            e.state.Batch.LabelsPrinted,
		"labelsTotal":              e.state.Batch.LabelsTotal,
		"quantityCompleted":        e.state.QuantityCompleted,
		"prepared":                 e.state.Prepared,
		"running":                  e.state.Running,
		"cycleTimeMs":              e.state.CycleTimeMs,
		"elapsedTimeMs":            e.state.ElapsedTimeMs,
		"fault":                    e.faultType != "",
		"faultType":                e.faultType,
		"ipcConnected":             e.ipcConnected,
		"labelsApplied":            e.stats.labelsApplied,
		"labelsScanned":            e.stats.labelsScanned,
		"labelsPassed":             e.stats.labelsPassed,
		"labelsRejected":           e.stats.labelsRejected,
		"autoFeed":                 e.executeAutoFeed,
		"feedIntervalMs":           e.feedIntervalMs,
		"printSpeedMs":             e.printSpeedMs,
		"digitalInputs":            e.io.Inputs,
		"digitalOutputs":           e.io.Outputs,
		"analogInputs":             e.analog.Inputs,
		"lastUpdate":               e.state.LastUpdate,
		"activeFaults":             e.activeFaults,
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

	log.Printf("PLC STATE → Login operator=%s", username)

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

	if !e.IPCSelectOBD(obd, workstation) {
		e.sm.Reset()
		return &PLCError{Code: 1006, Message: "IPC rejected OBD selection"}
	}

	log.Printf("PLC STATE → SelectOBD OBD=%s WKST=%s", obd, workstation)

	e.mu.Lock()
	e.state.Batch.OBD = obd
	e.state.Batch.Workstation = workstation
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if err := e.sm.Transition(types.EventSelectOBD); err != nil {
		return err
	}

	e.notifyUpdate()
	return nil
}

// ResumeBatch continues an existing incomplete batch by its batch card ID.
// Called from LINE_CLEARED after the operator picked a candidate from the
// continue-batch list: the IPC server validates the BCID against the session's
// selected OBD and returns the remaining counts; the engine loads the batch,
// marks itself prepared and transitions straight to PREPARED so the cycle can
// start. The line-clear gate has already been passed at this point.
func (e *Engine) ResumeBatch(bcid string) error {
	if bcid == "" {
		e.mu.RLock()
		if e.selectedResumeBatch != nil {
			bcid = e.selectedResumeBatch.BCID
		}
		e.mu.RUnlock()
	}
	if bcid == "" {
		return &PLCError{Code: 1025, Message: "Batch card ID is required"}
	}

	e.mu.RLock()
	m2 := e.m2Engine
	e.mu.RUnlock()
	if m2 != nil {
		if !m2.IsLoggedIn() || m2.sm.CurrentState() != types.LOGGED_IN || !m2.sm.CanTransition(types.EventPrepareVerify) {
			return &PLCError{Code: 1017, Message: "M2 must be ready before resuming a batch"}
		}
	}

	result := e.IPCResumeBatch(bcid)
	if !result.Success {
		msg := "IPC rejected batch resume"
		if result.Message != "" {
			msg = result.Message
		}
		return &PLCError{Code: 1026, Message: msg}
	}

	mat, _ := result.Data["mat"].(string)
	lot, _ := result.Data["lot"].(string)
	remaining := int32(intFromData(result.Data, "quantity"))
	total := int32(intFromData(result.Data, "labelsTotal"))
	verified := int32(intFromData(result.Data, "labelsVerified"))
	if remaining < 1 || total < 1 {
		return &PLCError{Code: 1026, Message: "IPC resume response missing batch data"}
	}

	log.Printf("PLC STATE → ResumeBatch BCID=%s remaining=%d/%d", bcid, remaining, total)

	e.mu.Lock()
	e.state.Batch.BCID = bcid
	e.state.Batch.Mat = mat
	e.state.Batch.Lot = lot
	e.state.Batch.Quantity = remaining
	e.state.Batch.QuantityOriginal = total
	e.state.Batch.LabelsTotal = total
	e.state.Batch.LabelsPrinted = verified
	e.state.Prepared = true
	e.state.LastUpdate = time.Now()
	e.resumeActive = true
	e.incompleteBatches = nil
	e.selectedResumeBatch = nil
	e.mu.Unlock()

	if m2 != nil {
		e.mu.RLock()
		batch := e.state.Batch
		e.mu.RUnlock()
		m2.SyncBatch(batch)
		if err := m2.PrepareVerify(); err != nil {
			return fmt.Errorf("failed to prepare M2 verify for resumed batch: %w", err)
		}
	}

	if err := e.sm.Transition(types.EventResumeBatch); err != nil {
		return err
	}

	e.notifyUpdate()
	return nil
}

// SelectResumeBatch validates and loads one batch's ledger details for the
// selector UI. It does not change machine state; ResumeBatch performs the
// actual preparation after the operator presses Prepare Print.
func (e *Engine) SelectResumeBatch(bcid string) error {
	if bcid == "" {
		return &PLCError{Code: 1025, Message: "Batch card ID is required"}
	}
	list := e.IPCIncompleteBatches(bcid)
	if len(list) != 1 {
		return &PLCError{Code: 1026, Message: "Incomplete batch not found"}
	}
	b := list[0]
	e.mu.Lock()
	e.selectedResumeBatch = &b
	e.mu.Unlock()
	e.notifyUpdate()
	return nil
}

func (e *Engine) PrintSample() error {
	if !e.IPCPrintSample() {
		return &PLCError{Code: 1007, Message: "IPC rejected print sample"}
	}
	log.Printf("PLC STATE → PrintSample")
	return nil
}

func (e *Engine) ConfirmSample() error {
	if !e.IPCConfirmSample() {
		return &PLCError{Code: 1011, Message: "IPC rejected confirm sample"}
	}

	log.Printf("PLC STATE → ConfirmSample")

	e.mu.Lock()
	e.state.Batch.SamplePrinted = true
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if err := e.sm.Transition(types.EventConfirmSample); err != nil {
		return err
	}

	e.notifyUpdate()
	return nil
}

func (e *Engine) ClearLine() error {
	result := e.IPCLineClear()
	if !result.Success {
		return &PLCError{Code: 1012, Message: "IPC rejected line clear"}
	}

	log.Printf("PLC STATE → ClearLine")

	e.mu.Lock()
	e.state.Batch.LineCleared = true
	if clearID, ok := result.Data["clear_id"].(string); ok && clearID != "" {
		e.state.Batch.ClearID = clearID
	}
	e.state.LastUpdate = time.Now()
	e.selectedResumeBatch = nil
	e.mu.Unlock()

	if err := e.sm.Transition(types.EventClearLine); err != nil {
		return err
	}

	// The operator now chooses continue-vs-new batch; fetch the candidates
	// for the selected OBD so the HMI can render the pick list. Mark the scan
	// as in-flight so the HMI shows a placeholder until it completes.
	e.mu.Lock()
	e.incompleteBatchesChecked = false
	e.mu.Unlock()
	e.refreshIncompleteBatches()

	e.notifyUpdate()
	return nil
}

// refreshIncompleteBatches queries the IPC server for incomplete batches under
// the session's selected OBD and caches the result for the panel snapshot.
// Best-effort: failures leave the list empty so the HMI hides the section.
func (e *Engine) refreshIncompleteBatches() {
	list := e.IPCListIncompleteBatches()
	e.mu.Lock()
	e.incompleteBatches = list
	e.incompleteBatchesChecked = true
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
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

	result := e.IPCPreparePrint(mat, lot, quantity)
	if !result.Success {
		return &PLCError{Code: 1010, Message: "IPC rejected prepare print"}
	}

	log.Printf("PLC STATE → PreparePrint qty=%d", quantity)

	var bcid string
	if b, ok := result.Data["bcid"].(string); ok {
		bcid = b
	}

	if m2 != nil {
		e.mu.RLock()
		provisional := e.state.Batch
		provisional.Mat = mat
		provisional.Lot = lot
		provisional.Quantity = quantity
		if bcid != "" {
			provisional.BCID = bcid
		}
		e.mu.RUnlock()
		m2.SyncBatch(provisional)
		if err := m2.PrepareVerify(); err != nil {
			return fmt.Errorf("failed to prepare M2 verify through IPC: %w", err)
		}
	}

	e.mu.Lock()
	e.state.Prepared = true
	e.state.Batch.Mat = mat
	e.state.Batch.Lot = lot
	e.state.Batch.Quantity = quantity
	if bcid != "" {
		e.state.Batch.BCID = bcid
	}
	e.state.QuantityCompleted = 0
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if err := e.sm.Transition(types.EventPreparePrint); err != nil {
		return err
	}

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
	log.Printf("PLC STATE → PrepareVerify")
	return e.prepareVerifyLocal()
}

func (e *Engine) VerifyLabel(bc2d string) error {
	if bc2d == "" {
		return &PLCError{Code: 1019, Message: "BC2D is required"}
	}
	if !e.IPCVerifyLabel(bc2d) {
		return &PLCError{Code: 1020, Message: "IPC rejected label verification"}
	}
	log.Printf("PLC STATE → VerifyLabel BC2D=%s", bc2d)
	return nil
}

// SyncBatch copies batch parameters from M1 so M2 can verify against the same batch.
func (e *Engine) SyncBatch(batch types.Batch) {
	e.mu.Lock()
	e.state.Batch = batch
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	log.Printf("PLC SYNC → SyncBatch OBD=%s BCID=%s QTY=%d", batch.OBD, batch.BCID, batch.Quantity)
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
	log.Printf("PLC SYNC → SyncStats applied=%d scanned=%d passed=%d rejected=%d", applied, scanned, passed, rejected)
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

// SetIPCConnected records whether the IPC OPC-UA client has an active mailbox
// connection to this PLC. Repeated values do not generate redundant updates.
func (e *Engine) SetIPCConnected(connected bool) {
	e.mu.Lock()
	if e.ipcConnected == connected {
		e.mu.Unlock()
		return
	}
	e.ipcConnected = connected
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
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
	e.execute.plateEmptyEdge = false // suppress auto-advance FLAG=1; use reprint FLAG=0
	e.execute.printDone = false      // allow reprint chain to run
	e.faultType = ""
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	log.Printf("PLC FAULT → ResetError %s", e.state.PLCID)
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
		for _, applied := range e.cell.DrainAppliedEvents() {
			e.postApply(applied.LabelCode)
		}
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
	e.activeFaults = make(map[string]types.FaultState)
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()

	if e.cell != nil {
		e.cell.ClearAllFaultOverrides()
	}

	if err := e.sm.Transition(types.EventEmergencyStop); err != nil {
		return err
	}
	e.notifyUpdate()
	log.Printf("PLC STATE → EmergencyStop %s", e.state.PLCID)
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
		e.cell.ClearAllFaultOverrides()
		e.cell.SetAutoFeed(true)
		for i := range e.io.Outputs {
			e.io.Outputs[i] = false
		}
	}
	e.cycleActive = false
	e.mirrorCycle = false
	e.activeFaults = make(map[string]types.FaultState)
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
	log.Printf("PLC STATE → ResetSystem %s", e.state.PLCID)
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

// SetExecuteAutoFeed toggles engine-driven box feeding immediately when a
// cycle is active and also controls the next cycle. Off by default so the
// operator can start the line without automatic feeding.
func (e *Engine) SetExecuteAutoFeed(enabled bool) {
	e.mu.Lock()
	e.executeAutoFeed = enabled
	if e.execute != nil {
		e.execute.autoFeed = enabled
		if enabled && e.execute.feedTimer <= 0 {
			e.execute.feedTimer = e.execute.feedIntervalMs
		}
	}
	e.mu.Unlock()
}

func (e *Engine) SetFeedSpeed(ms int) {
	e.mu.Lock()
	e.feedIntervalMs = ms
	if e.execute != nil {
		e.execute.feedIntervalMs = ms
	}
	e.mu.Unlock()
}

func (e *Engine) SetPrintSpeed(ms int) {
	e.mu.Lock()
	e.printSpeedMs = ms
	if e.cell != nil {
		e.cell.SetPrintSpeed(ms)
	}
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

	log.Printf("PLC CYCLE → M2Complete %s", e.state.PLCID)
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
	feedInterval := e.feedIntervalMs
	if e.cellCfg.BoxSpawnMs < 1000 && e.cellCfg.BoxSpawnMs < feedInterval {
		feedInterval = e.cellCfg.BoxSpawnMs
	}
	if feedInterval < 100 {
		feedInterval = 100
	}
	ex := e.execute
	*ex = executeController{
		active:         true,
		firstPrint:     true,
		labelsTotal:    quantity,
		feedIntervalMs: feedInterval,
		feedTimer:      feedInterval,
		feedTarget:     int(quantity),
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
	log.Printf("PLC STATE → StartCycle qty=%d labelsTotal=%d", quantity, ex.labelsTotal)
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
	e.resumeActive = false
	e.incompleteBatches = nil
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	log.Printf("PLC STATE → RunSameOBD OBD=%s", obd)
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
	e.resumeActive = false
	e.incompleteBatches = nil
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	log.Printf("PLC STATE → RunNewOBD")
	return nil
}

func (e *Engine) AcknowledgeCompletion() error {
	if e.engineType == EngineTypePLC2 {
		if !e.ipcAllowed() {
			return fmt.Errorf("IPC acknowledgement unavailable")
		}
		res := e.provider().AcknowledgeCompletion(e.ipcID())
		if !res.Success {
			if res.Message == "" {
				return fmt.Errorf("IPC acknowledgement failed")
			}
			return fmt.Errorf("IPC acknowledgement failed: %s", res.Message)
		}
	}
	if err := e.sm.Transition(types.EventAcknowledgeCompletion); err != nil {
		return err
	}

	e.mu.RLock()
	callback := e.acknowledgeCallback
	e.mu.RUnlock()
	e.mu.Lock()
	e.state.Prepared = false
	e.state.Running = false
	e.state.Batch = types.Batch{}
	e.state.QuantityCompleted = 0
	e.state.ElapsedTimeMs = 0
	e.resumeActive = false
	e.incompleteBatches = nil
	e.state.LastUpdate = time.Now()
	e.mu.Unlock()
	e.notifyUpdate()
	log.Printf("PLC STATE → AcknowledgeCompletion")
	if callback != nil {
		callback()
	}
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
	e.resumeActive = false
	e.incompleteBatches = nil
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
