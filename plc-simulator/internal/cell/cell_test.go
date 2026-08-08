package cell

import (
	"testing"
	"time"

	"github.com/abheek/goPLC/shared/types"
)

// fastConfig shrinks every duration so tests run in a few hundred ticks.
func fastConfig() Config {
	return FastConfig()
}

func newTestCell(cfg Config) (*Cell, *types.DigitalIO) {
	io := &types.DigitalIO{}
	return New(io, cfg), io
}

func step(c *Cell, ms int) {
	for i := 0; i < ms; i++ {
		c.Advance(time.Millisecond)
	}
}

// makeLabelReady prints a label and advances to the ready state.
func makeLabelReady(c *Cell, io *types.DigitalIO) {
	io.Outputs[types.OutPrinterDispense] = true
	step(c, 1)
	io.Outputs[types.OutPrinterDispense] = false
	step(c, 200)
}

func TestPrinterFlow(t *testing.T) {
	c, io := newTestCell(fastConfig())
	step(c, 1)

	if c.printer.state != PrinterIdle || !io.Inputs[types.InPrinterIdle] {
		t.Fatalf("expected idle, got %s", c.printer.state)
	}

	io.Outputs[types.OutPrinterDispense] = true
	step(c, 1)
	if c.printer.state != PrinterPrinting || !io.Inputs[types.InPrinterPrinting] {
		t.Fatalf("expected printing, got %s", c.printer.state)
	}

	step(c, 99)
	if c.printer.state != PrinterReady || !io.Inputs[types.InPrinterLabelReady] {
		t.Fatalf("expected ready, got %s", c.printer.state)
	}
	if io.Inputs[types.InPrinterIdle] || io.Inputs[types.InPrinterPrinting] {
		t.Error("idle/printing inputs should be low while ready")
	}

	// Dispense while ready (not idle/plate_empty) is a jam.
	io.Outputs[types.OutPrinterDispense] = false
	step(c, 1)
	io.Outputs[types.OutPrinterDispense] = true
	step(c, 1)
	if !io.Inputs[types.InPrinterFault] {
		t.Error("expected printer fault on dispense while ready")
	}
}

func TestPrinterReprintAfterPick(t *testing.T) {
	c, io := newTestCell(fastConfig())
	makeLabelReady(c, io)

	// Pick the label: robot goes idle → reaching → picking → holding.
	io.Outputs[types.OutRobotPickRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	step(c, 21)

	if c.printer.state != PrinterPlateEmpty || !io.Inputs[types.InPrinterPlateEmpty] {
		t.Fatalf("expected plate empty after pick, got %s", c.printer.state)
	}
	if !io.Inputs[types.InRobotPickComplete] {
		t.Error("expected pick complete pulse")
	}
	if !io.Inputs[types.InRobotHoldingLabel] {
		t.Error("expected robot holding label")
	}

	// Reprint the next label: pulse dispense again from plate_empty.
	io.Outputs[types.OutPrinterDispense] = true
	step(c, 1)
	io.Outputs[types.OutPrinterDispense] = false
	step(c, 200)
	if c.printer.state != PrinterReady {
		t.Fatalf("expected ready after reprint, got %s", c.printer.state)
	}
}

func TestPickFailureKeepsLabel(t *testing.T) {
	cfg := fastConfig()
	cfg.PickFailRate = 1
	c, io := newTestCell(cfg)
	makeLabelReady(c, io)

	io.Outputs[types.OutRobotPickRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	step(c, 21)

	if !io.Inputs[types.InRobotPickFailed] {
		t.Error("expected pick failed pulse")
	}
	if c.robot.state != RobotIdle {
		t.Errorf("expected robot idle after pick failure, got %s", c.robot.state)
	}
	if c.printer.state != PrinterPlateEmpty {
		t.Errorf("expected printer plate empty after label consumed on pick failure, got %s", c.printer.state)
	}
}

func TestFullApplyFlow(t *testing.T) {
	c, io := newTestCell(fastConfig())

	// Label 1 printed and picked.
	makeLabelReady(c, io)
	io.Outputs[types.OutRobotPickRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	step(c, 60)

	if c.robot.state != RobotWaiting {
		t.Fatalf("expected waiting, got %s", c.robot.state)
	}
	if !c.robot.holdingLabel {
		t.Fatal("expected robot holding label")
	}

	// Feed a box and convey it to the robot position.
	c.FeedBox()
	step(c, 60)
	if c.conv.applyBox() == nil || !io.Inputs[types.InBoxInPosition] {
		t.Fatal("expected box in apply zone")
	}

	// Paste onto the box.
	io.Outputs[types.OutRobotPasteRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPasteRequest] = false
	step(c, 40)
	if c.robot.state != RobotIdle {
		t.Fatalf("expected robot idle after apply, got %s", c.robot.state)
	}
	b := c.conv.boxByID(1)
	if b == nil || !b.HasLabel || b.Code == "" {
		t.Fatalf("expected box with label, got hasLabel=%v code=%q", b != nil && b.HasLabel, b.Code)
	}
	if io.Inputs[types.InRobotHoldingLabel] {
		t.Error("robot should not hold a label after successful apply")
	}

	// The box keeps moving through the scanner.
	step(c, 110)
	if c.labelsScanned != 1 {
		t.Fatalf("expected one scanned box, got %d", c.labelsScanned)
	}
	if got := c.Snapshot()["lastScannedCode"]; got != b.Code {
		t.Errorf("expected last scanned code %q, got %v", b.Code, got)
	}
	if !c.SetVerification(1, true) {
		t.Fatal("expected verification target")
	}

	// The verified box continues through the sorter.
	step(c, 220)
	if c.labelsApplied != 1 {
		t.Errorf("expected 1 label applied, got %d", c.labelsApplied)
	}
	if c.labelsScanned != 1 || c.labelsPassed != 1 {
		t.Errorf("expected 1 scanned / 1 passed, got %d/%d", c.labelsScanned, c.labelsPassed)
	}
	if c.labelsRejected != 0 {
		t.Errorf("expected 0 rejected, got %d", c.labelsRejected)
	}
	if len(c.conv.boxes) != 0 {
		t.Errorf("expected empty belt, got %d boxes", len(c.conv.boxes))
	}
}

func TestHeldLabelKeepsPrintCode(t *testing.T) {
	c, io := newTestCell(fastConfig())
	makeLabelReady(c, io)
	c.SetPendingLabelCode("CODE-1")

	io.Outputs[types.OutRobotPickRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	step(c, 21)
	if !c.robot.holdingLabel {
		t.Fatal("expected robot to hold the first label")
	}

	// The next print can complete before the first held label is pasted.
	c.SetPendingLabelCode("CODE-2")
	c.FeedBox()
	step(c, 60)
	io.Outputs[types.OutRobotPasteRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPasteRequest] = false
	step(c, 40)

	box := c.conv.boxByID(1)
	if box == nil || box.Code != "CODE-1" {
		t.Fatalf("expected first box to receive CODE-1, got %+v", box)
	}
}

func TestPasteFailureKeepsLabelAndRejectsBox(t *testing.T) {
	cfg := fastConfig()
	cfg.PasteFailRate = 1
	c, io := newTestCell(cfg)

	makeLabelReady(c, io)
	io.Outputs[types.OutRobotPickRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	step(c, 60)

	c.FeedBox()
	step(c, 60)

	io.Outputs[types.OutRobotPasteRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPasteRequest] = false
	step(c, 21)

	if !io.Inputs[types.InRobotPasteFailed] {
		t.Error("expected paste failed pulse")
	}
	if !c.robot.holdingLabel {
		t.Error("robot must keep the label after a paste failure")
	}
	if c.robot.state != RobotWaiting {
		t.Errorf("expected robot waiting for next box, got %s", c.robot.state)
	}
	if b := c.conv.boxByID(1); b == nil || b.HasLabel {
		t.Error("expected box to remain unlabeled after paste failure")
	}

	// Unlabeled box continues through a blank scan and is rejected.
	step(c, 210)
	if c.labelsScanned != 1 {
		t.Errorf("expected blank box to be scanned, got %d", c.labelsScanned)
	}
	if !c.SetVerification(1, false) {
		t.Fatal("expected verification target")
	}
	step(c, 220)
	if c.labelsRejected != 1 {
		t.Errorf("expected 1 rejected, got %d", c.labelsRejected)
	}
}

func TestScanFailureRejectsLabeledBox(t *testing.T) {
	cfg := fastConfig()
	cfg.ScanFailRate = 1
	c, io := newTestCell(cfg)

	makeLabelReady(c, io)
	io.Outputs[types.OutRobotPickRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	step(c, 60)
	c.FeedBox()
	step(c, 60)
	io.Outputs[types.OutRobotPasteRequest] = true
	step(c, 1)
	io.Outputs[types.OutRobotPasteRequest] = false
	step(c, 40)
	step(c, 210)

	if io.Inputs[types.InScannerReadOK] {
		t.Error("expected scan to fail")
	}
	if !c.SetVerification(1, false) {
		t.Fatal("expected verification target")
	}
	step(c, 220)
	if c.labelsRejected != 1 {
		t.Errorf("expected 1 rejected, got %d", c.labelsRejected)
	}
}

func TestFeedBox(t *testing.T) {
	c, _ := newTestCell(fastConfig())
	if got := c.Snapshot()["boxCount"]; got != 0 {
		t.Errorf("expected 0 boxes, got %v", got)
	}
	c.FeedBox()
	if got := c.Snapshot()["boxCount"]; got != 1 {
		t.Errorf("expected 1 box after FeedBox, got %v", got)
	}
	if got := c.BoxesIn(); got != 1 {
		t.Errorf("expected 1 box in after FeedBox, got %v", got)
	}
	if got := c.Snapshot()["boxesIn"]; got != 1 {
		t.Errorf("expected boxesIn snapshot of 1, got %v", got)
	}
}

func TestAutoSpawn(t *testing.T) {
	cfg := fastConfig()
	cfg.BoxSpawnMs = 50
	c, _ := newTestCell(cfg)
	step(c, 60)
	if got := c.Snapshot()["boxCount"]; got != 1 {
		t.Errorf("expected 1 auto-spawned box after first interval, got %v", got)
	}

	// The min-gap check must throttle spawning: with a 10ms interval but a
	// 25ms required gap, fewer than one box per 25ms can enter the belt.
	cfg = fastConfig()
	cfg.BoxSpawnMs = 10
	c, _ = newTestCell(cfg)
	step(c, 100)
	if got := c.Snapshot()["boxCount"]; got != 4 {
		t.Errorf("expected gap-limited ~4 boxes, got %v", got)
	}
}

func TestReset(t *testing.T) {
	c, io := newTestCell(fastConfig())
	makeLabelReady(c, io)
	c.FeedBox()
	step(c, 20)

	c.Reset()
	for i := range io.Inputs {
		if io.Inputs[i] {
			t.Errorf("expected input %d low after reset", i)
		}
	}
	snap := c.Snapshot()
	if snap["boxCount"] != 0 || snap["boxesIn"] != 0 || snap["labelsApplied"] != 0 || snap["labelsRejected"] != 0 || snap["lastScannedCode"] != "" {
		t.Errorf("expected empty cell after reset, got %v", snap)
	}
	if c.BoxesIn() != 0 {
		t.Errorf("expected boxesIn reset to 0, got %d", c.BoxesIn())
	}
	if c.printer.state != PrinterIdle || c.robot.state != RobotIdle {
		t.Error("expected devices idle after reset")
	}
}

func TestSpeedMultiplier(t *testing.T) {
	cfg := fastConfig()
	cfg.SpeedMultiplier = 2
	c, io := newTestCell(cfg)

	io.Outputs[types.OutPrinterDispense] = true
	step(c, 1)
	io.Outputs[types.OutPrinterDispense] = false
	step(c, 50)
	if c.printer.state != PrinterReady {
		t.Errorf("expected ready at 2x speed after 50 ticks, got %s", c.printer.state)
	}
}
