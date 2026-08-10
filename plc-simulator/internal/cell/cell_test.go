package cell

import (
	"testing"
	"time"

	"github.com/abheek/goPLC/shared/types"
)

func testCell() (*Cell, *types.DigitalIO) {
	io := &types.DigitalIO{}
	return New(io, FastConfig()), io
}

func stepCell(c *Cell, ms int) {
	for i := 0; i < ms; i++ {
		c.Advance(time.Millisecond)
	}
}

func makeReady(c *Cell, io *types.DigitalIO) {
	io.Outputs[types.OutPrinterDispense] = true
	stepCell(c, 1)
	io.Outputs[types.OutPrinterDispense] = false
	stepCell(c, 150)
}

func pickLabel(c *Cell, io *types.DigitalIO) {
	io.Outputs[types.OutRobotPickRequest] = true
	stepCell(c, 1)
	io.Outputs[types.OutRobotPickRequest] = false
	stepCell(c, 80)
}

func TestPrinterLifecycleAndJam(t *testing.T) {
	c, io := testCell()
	stepCell(c, 1)
	if c.printer.state != PrinterIdle || !io.Inputs[types.InPrinterIdle] {
		t.Fatalf("printer did not start idle: %s", c.printer.state)
	}
	io.Outputs[types.OutPrinterDispense] = true
	stepCell(c, 1)
	io.Outputs[types.OutPrinterDispense] = false
	stepCell(c, 100)
	if c.printer.state != PrinterReady || !io.Inputs[types.InPrinterLabelReady] {
		t.Fatalf("printer state = %s, want ready", c.printer.state)
	}
	io.Outputs[types.OutPrinterDispense] = true
	stepCell(c, 1)
	if !io.Inputs[types.InPrinterFault] {
		t.Fatal("dispensing while ready should fault")
	}
}

func TestFullApplyAndSortFlow(t *testing.T) {
	c, io := testCell()
	makeReady(c, io)
	c.SetPendingLabelCode("CODE-1")
	pickLabel(c, io)
	if !c.robot.holdingLabel {
		t.Fatal("robot should hold picked label")
	}
	c.FeedBox()
	stepCell(c, 80)
	io.Outputs[types.OutRobotPasteRequest] = true
	stepCell(c, 1)
	io.Outputs[types.OutRobotPasteRequest] = false
	stepCell(c, 50)
	box := c.conv.boxByID(1)
	if box == nil || !box.HasLabel || box.Code != "CODE-1" {
		t.Fatalf("box after paste = %+v", box)
	}
	stepCell(c, 220)
	if c.labelsScanned != 1 {
		t.Fatalf("scanned = %d, want 1", c.labelsScanned)
	}
	if !c.SetVerification(1, true) {
		t.Fatal("expected verification target")
	}
	stepCell(c, 250)
	if c.labelsPassed != 1 || c.labelsRejected != 0 || len(c.conv.boxes) != 0 {
		t.Fatalf("counters passed=%d rejected=%d boxes=%d", c.labelsPassed, c.labelsRejected, len(c.conv.boxes))
	}
	if c.Snapshot()["lastScannedCode"] != "CODE-1" {
		t.Fatalf("last scanned code = %v", c.Snapshot()["lastScannedCode"])
	}
}

func TestHeldLabelCodeIsNotOverwritten(t *testing.T) {
	c, io := testCell()
	makeReady(c, io)
	c.SetPendingLabelCode("CODE-1")
	pickLabel(c, io)
	c.SetPendingLabelCode("CODE-2")
	c.FeedBox()
	stepCell(c, 80)
	io.Outputs[types.OutRobotPasteRequest] = true
	stepCell(c, 1)
	io.Outputs[types.OutRobotPasteRequest] = false
	stepCell(c, 50)
	if box := c.conv.boxByID(1); box == nil || box.Code != "CODE-1" {
		t.Fatalf("held label was overwritten: %+v", box)
	}
}

func TestFaultOverridesRejectFailures(t *testing.T) {
	cfg := FastConfig()
	cfg.PickFailRate = 1
	io := &types.DigitalIO{}
	c := New(io, cfg)
	makeReady(c, io)
	pickLabel(c, io)
	if c.robot.holdingLabel || c.robot.state != RobotIdle {
		t.Fatal("robot pick failure did not return the arm to idle")
	}
}

func TestFeedAndReset(t *testing.T) {
	c, _ := testCell()
	c.FeedBox()
	if c.BoxesIn() != 1 || c.Snapshot()["boxCount"] != 1 {
		t.Fatal("manual feed did not add a box")
	}
	c.Reset()
	if c.BoxesIn() != 0 || c.Snapshot()["boxCount"] != 0 || c.robot.state != RobotIdle || c.printer.state != PrinterIdle {
		t.Fatalf("cell was not reset: %+v", c.Snapshot())
	}
}

func TestAutoSpawnHonorsInterval(t *testing.T) {
	cfg := FastConfig()
	cfg.BoxSpawnMs = 20
	c, _ := func() (*Cell, *types.DigitalIO) {
		io := &types.DigitalIO{}
		return New(io, cfg), io
	}()
	stepCell(c, 25)
	if c.BoxesIn() != 1 {
		t.Fatalf("auto-spawn boxes = %d, want 1", c.BoxesIn())
	}
}
