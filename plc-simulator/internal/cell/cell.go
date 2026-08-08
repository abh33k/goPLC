// Package cell provides a deterministic device model for the label
// print-and-apply cell: printer, SCARA robot, conveyor, scanner and sorter.
// The PLC (engine) is master and drives the devices through the shared
// DigitalIO array; the cell advances on the engine scan tick and reports
// device signals back as digital inputs.
package cell

import (
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/abheek/goPLC/shared/types"
)

// AppliedEvent is emitted by the cell when the robot pastes a real IPC label
// onto a box. The engine drains these and forwards them to the IPC server.
type AppliedEvent struct {
	LabelCode string
	At        time.Time
}

// FaultOverrides allows the engine to inject device-level faults that the
// cell simulation honors during Advance. Zero value = no overrides.
type FaultOverrides struct {
	PrinterFault   bool // printer stays in fault, never prints
	PrinterNoLabel bool // printer stuck in plate_empty after pick
	RobotFault     bool // robot stays idle
	RobotPickFail  bool // every pick attempt fails
	RobotPasteFail bool // every paste attempt fails
	ScannerFault   bool // decode always returns false
	ScannerNoRead  bool // readOK forced false
}

// Cell is the container for all cell devices. It owns no goroutine: the
// caller invokes Advance on each scan tick.
type Cell struct {
	mu  sync.Mutex
	io  *types.DigitalIO
	cfg Config
	rng *rand.Rand

	printer Printer
	robot   Robot
	conv    Conveyor
	scanner Scanner
	sorter  Sorter

	pulses           map[int]int
	nextCode         int
	pendingLabelCode string
	heldLabelCode    string
	lastScannedCode  string
	appliedEvents    []AppliedEvent
	labelsApplied    int
	labelsScanned    int
	labelsPassed     int
	labelsRejected   int

	overrides FaultOverrides
}

// New creates a Cell operating on the given DigitalIO array (nil allocates
// one). The caller owns the array and its outputs; the cell drives inputs.
func New(io *types.DigitalIO, cfg Config) *Cell {
	if io == nil {
		io = &types.DigitalIO{}
	}
	cfg = cfg.withDefaults()
	c := &Cell{
		io:     io,
		cfg:    cfg,
		rng:    rand.New(rand.NewSource(time.Now().UnixNano())),
		pulses: make(map[int]int),
	}
	c.printer.reset(cfg)
	c.robot.reset(cfg)
	c.conv.reset(cfg)
	c.scanner.reset(cfg)
	c.sorter.reset(cfg)
	return c
}

// SetOutput writes a PLC output toward the devices.
func (c *Cell) SetOutput(index int, value bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= 0 && index < len(c.io.Outputs) {
		c.io.Outputs[index] = value
	}
}

// Output reads a PLC output toward the devices.
func (c *Cell) Output(index int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= 0 && index < len(c.io.Outputs) {
		return c.io.Outputs[index]
	}
	return false
}

// Input reads a device signal back to the PLC.
func (c *Cell) Input(index int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if index >= 0 && index < len(c.io.Inputs) {
		return c.io.Inputs[index]
	}
	return false
}

// Advance steps all devices by dt. Signals that are edge-triggered (pick
// complete, paste complete, reject confirmed, ...) are held high for PulseMs.
func (c *Cell) Advance(dt time.Duration) []ScanEvent {
	if dt <= 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	dtMs := int(float64(dt/time.Millisecond) * c.cfg.SpeedMultiplier)
	if dtMs < 1 {
		dtMs = 1
	}

	c.expirePulses(dtMs)

	done := c.conv.advance(dtMs)

	labelReady := c.printer.state == PrinterReady
	boxID := 0
	if applyBox := c.conv.applyBox(); applyBox != nil {
		boxID = applyBox.ID
	}
	ev := c.robot.advance(dtMs,
		c.io.Outputs[types.OutRobotPickRequest],
		c.io.Outputs[types.OutRobotPasteRequest],
		labelReady, boxID, c.rng, c.overrides)

	c.printer.advance(dtMs, c.io.Outputs[types.OutPrinterDispense], ev.pickTaken, c.overrides)
	if ev.pickTaken {
		// Bind the IPC code to the physical label at pick time. A later print
		// response may prepare the next label while this one is being applied.
		c.heldLabelCode = c.pendingLabelCode
		c.pendingLabelCode = ""
	}
	c.applyPaste(ev.pasteComplete, ev.appliedBoxID)
	scan := c.advanceScanner()
	c.advanceSorter()

	for _, d := range done {
		if d.Routed == "reject" {
			c.labelsRejected++
			c.setPulse(types.InRejectConfirmed)
		} else {
			c.labelsPassed++
		}
	}

	if ev.pickComplete {
		c.setPulse(types.InRobotPickComplete)
	}
	if ev.pickFailed {
		c.printer.state = PrinterPlateEmpty
		c.printer.elapsedMs = 0
		c.setPulse(types.InRobotPickFailed)
	}
	if ev.pasteComplete {
		c.setPulse(types.InRobotPasteComplete)
	}
	if ev.pasteFailed {
		c.setPulse(types.InRobotPasteFailed)
	}

	c.applyLevelInputs()
	if scan == nil {
		return nil
	}
	return []ScanEvent{*scan}
}

// ApplyBoxID returns the next unlabeled box in the robot's moving apply zone.
func (c *Cell) ApplyBoxID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.conv.applyBox(); b != nil {
		return b.ID
	}
	return 0
}

// SetVerification attaches an asynchronous M2 verification result to a box.
func (c *Cell) SetVerification(boxID int, passed bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.conv.boxByID(boxID); b != nil {
		b.Verified = true
		b.VerifyOK = passed
		return true
	}
	return false
}

// ApplyFaultOverrides sets the fault overrides for a given device and code.
func (c *Cell) ApplyFaultOverrides(deviceID types.DeviceID, code types.FaultCode) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch deviceID {
	case types.DevicePrinter51, types.DevicePrinter52:
		c.overrides.PrinterFault = false
		c.overrides.PrinterNoLabel = false
		switch code {
		case "F001", "F002", "F003":
			c.overrides.PrinterFault = true
		case "F004":
			c.overrides.PrinterNoLabel = true
		}
	case types.DeviceRobot:
		c.overrides.RobotFault = false
		c.overrides.RobotPickFail = false
		c.overrides.RobotPasteFail = false
		switch code {
		case "F101":
			c.overrides.RobotFault = true
		case "F102":
			c.overrides.RobotPickFail = true
		case "F103":
			c.overrides.RobotPasteFail = true
		}
	case types.DeviceM2Scanner:
		c.overrides.ScannerFault = false
		c.overrides.ScannerNoRead = false
		switch code {
		case "F201":
			c.overrides.ScannerFault = true
		case "F202":
			c.overrides.ScannerNoRead = true
		}
	}
}

// ClearFaultOverrides clears all overrides for the given device.
func (c *Cell) ClearFaultOverrides(deviceID types.DeviceID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch deviceID {
	case types.DevicePrinter51, types.DevicePrinter52:
		c.overrides.PrinterFault = false
		c.overrides.PrinterNoLabel = false
	case types.DeviceRobot:
		c.overrides.RobotFault = false
		c.overrides.RobotPickFail = false
		c.overrides.RobotPasteFail = false
	case types.DeviceM2Scanner:
		c.overrides.ScannerFault = false
		c.overrides.ScannerNoRead = false
	}
}

// ClearAllFaultOverrides clears all device fault overrides.
func (c *Cell) ClearAllFaultOverrides() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.overrides = FaultOverrides{}
}

// SetPendingLabelCode supplies the exact code returned by IPCPrintRequest for
// the label currently held by the robot.
func (c *Cell) SetPendingLabelCode(code string) {
	c.mu.Lock()
	c.pendingLabelCode = code
	c.mu.Unlock()
}

// RobotIdle reports whether the SCARA arm is back at its home position.
func (c *Cell) RobotIdle() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.robot.state == RobotIdle
}

// HoldingLabel reports whether the robot currently holds a label.
func (c *Cell) HoldingLabel() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.robot.holdingLabel
}

// BoxCount returns the number of boxes currently on the belt.
func (c *Cell) BoxCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.conv.boxes)
}

// BoxesIn returns the cumulative number of boxes that entered the belt this
// cycle, including those that have already cleared the line.
func (c *Cell) BoxesIn() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conv.boxesIn
}

// ScannerCode returns the code of the box currently at the scanner station,
// or "" when no box is there.
func (c *Cell) ScannerCode() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.conv.atScannerBox(); b != nil {
		return b.Code
	}
	return ""
}

// Applied returns the number of labels pasted onto boxes at the robot.
func (c *Cell) Applied() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.labelsApplied
}

func (c *Cell) DrainAppliedEvents() []AppliedEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	events := c.appliedEvents
	c.appliedEvents = nil
	return events
}

// Scanned returns the number of boxes that were scanned at the scanner.
func (c *Cell) Scanned() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.labelsScanned
}

// Passed returns the number of boxes that cleared the sorter on the pass chute.
func (c *Cell) Passed() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.labelsPassed
}

// Rejected returns the number of boxes that cleared the sorter on the reject chute.
func (c *Cell) Rejected() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.labelsRejected
}

// FeedBox manually inserts a box at the start of the belt, respecting the
// minimum gap so rapid clicks cannot overlap boxes.
func (c *Cell) FeedBox() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.conv.canSpawn() {
		return false
	}
	c.conv.spawn()
	c.conv.spawnTimer = c.cfg.BoxSpawnMs
	return true
}

func (c *Cell) SetPrintSpeed(ms int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ms < 50 {
		ms = 50
	}
	c.printer.printMs = ms
}

// SetAutoFeed enables or disables the conveyor's internal box auto-feed. The
// PLC turns it off during an execute cycle and feeds boxes itself so the belt
// can drain for cycle completion.
func (c *Cell) SetAutoFeed(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.conv.autoFeed = enabled
}

// Reset clears all devices, signals and counters. PLC outputs are untouched.
func (c *Cell) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.printer.reset(c.cfg)
	c.robot.reset(c.cfg)
	c.conv.reset(c.cfg)
	c.scanner.reset(c.cfg)
	c.sorter.reset(c.cfg)
	c.pulses = make(map[int]int)
	c.nextCode = 0
	c.pendingLabelCode = ""
	c.heldLabelCode = ""
	c.lastScannedCode = ""
	c.appliedEvents = nil
	c.labelsApplied = 0
	c.labelsScanned = 0
	c.labelsPassed = 0
	c.labelsRejected = 0
	for i := range c.io.Inputs {
		c.io.Inputs[i] = false
	}
}

// Snapshot returns the cell state for the HMI.
func (c *Cell) Snapshot() map[string]interface{} {
	c.mu.Lock()
	defer c.mu.Unlock()

	inPos := c.conv.applyBox()
	atScan := c.conv.atScannerBox()

	boxes := make([]map[string]interface{}, 0, len(c.conv.boxes))
	for _, b := range c.conv.boxes {
		boxes = append(boxes, map[string]interface{}{
			"id":       b.ID,
			"phase":    string(b.Phase),
			"hasLabel": b.HasLabel,
			"code":     b.Code,
			"routed":   b.Routed,
			"scanned":  b.Scanned,
			"decodeOK": b.DecodeOK,
			"verified": b.Verified,
			"verifyOK": b.VerifyOK,
			"position": c.conv.position(b),
		})
	}

	return map[string]interface{}{
		"printer": map[string]interface{}{
			"state": string(c.printer.state),
			"fault": c.printer.fault,
		},
		"robot": map[string]interface{}{
			"state":        string(c.robot.state),
			"holdingLabel": c.robot.holdingLabel,
			"targetBoxID":  c.robot.targetBoxID,
		},
		"scanner": map[string]interface{}{
			"failRate": c.scanner.failRate,
			"readOK":   atScan != nil && atScan.DecodeOK,
		},
		"sorter": map[string]interface{}{
			"rejectGate": c.io.Outputs[types.OutSorterReject],
			"passGate":   c.io.Outputs[types.OutSorterPass],
		},
		"boxes":           boxes,
		"boxCount":        len(c.conv.boxes),
		"boxesIn":         c.conv.boxesIn,
		"inPosition":      inPos != nil,
		"atScanner":       atScan != nil,
		"labelsApplied":   c.labelsApplied,
		"labelsScanned":   c.labelsScanned,
		"labelsPassed":    c.labelsPassed,
		"labelsRejected":  c.labelsRejected,
		"lastScannedCode": c.lastScannedCode,
		"nextCode":        c.nextCode,
	}
}

// applyPaste stamps the applied label code onto the target box and counts it.
func (c *Cell) applyPaste(pasteComplete bool, boxID int) {
	if !pasteComplete {
		return
	}
	if b := c.conv.boxByID(boxID); b != nil {
		b.HasLabel = true
		c.nextCode++
		if c.heldLabelCode != "" {
			b.Code = c.heldLabelCode
			c.appliedEvents = append(c.appliedEvents, AppliedEvent{LabelCode: c.heldLabelCode, At: time.Now()})
			c.heldLabelCode = ""
		} else {
			// Direct cell tests may not have an IPC print response.
			b.Code = fmt.Sprintf("BC2D-%04d", c.nextCode)
		}
		c.labelsApplied++
	}
}

// advanceScanner decodes the box currently at the scanner station.
func (c *Cell) advanceScanner() *ScanEvent {
	b := c.conv.atScannerBox()
	if b == nil || b.Scanned {
		return nil
	}
	b.Scanned = true
	b.DecodeOK = c.scanner.decode(b.Code, c.rng, c.overrides)
	c.lastScannedCode = b.Code
	c.labelsScanned++
	return &ScanEvent{BoxID: b.ID, BC2D: b.Code, ReadOK: b.DecodeOK}
}

// advanceSorter routes the box at the scanner on a rising gate edge.
func (c *Cell) advanceSorter() {
	reject := c.io.Outputs[types.OutSorterReject]
	pass := c.io.Outputs[types.OutSorterPass]
	if reject && !c.sorter.prevReject {
		c.conv.routeAtScanner("reject")
	}
	if pass && !c.sorter.prevPass {
		c.conv.routeAtScanner("pass")
	}
	c.sorter.prevReject = reject
	c.sorter.prevPass = pass
}

// setPulse raises an edge-triggered input for PulseMs.
func (c *Cell) setPulse(index int) {
	c.io.Inputs[index] = true
	if rem := c.pulses[index]; rem > 0 {
		c.pulses[index] = c.cfg.PulseMs
		return
	}
	c.pulses[index] = c.cfg.PulseMs
}

func (c *Cell) expirePulses(dtMs int) {
	for index, rem := range c.pulses {
		rem -= dtMs
		if rem <= 0 {
			c.io.Inputs[index] = false
			delete(c.pulses, index)
		} else {
			c.pulses[index] = rem
		}
	}
}

// applyLevelInputs reflects device state onto the level (non-pulse) inputs.
func (c *Cell) applyLevelInputs() {
	c.io.Inputs[types.InPrinterIdle] = c.printer.state == PrinterIdle
	c.io.Inputs[types.InPrinterPrinting] = c.printer.state == PrinterPrinting
	c.io.Inputs[types.InPrinterLabelReady] = c.printer.state == PrinterReady
	c.io.Inputs[types.InPrinterPlateEmpty] = c.printer.state == PrinterPlateEmpty
	c.io.Inputs[types.InPrinterFault] = c.printer.fault || c.overrides.PrinterFault

	c.io.Inputs[types.InRobotHoldingLabel] = c.robot.holdingLabel

	c.io.Inputs[types.InBoxInPosition] = c.conv.applyBox() != nil
	atScan := c.conv.atScannerBox()
	c.io.Inputs[types.InBoxAtScanner] = atScan != nil
	c.io.Inputs[types.InScannerReadOK] = atScan != nil && atScan.DecodeOK
}
