package cell

// Printer models the label printer plate. It is a slave to the PLC: a rising
// edge on the Dispense output starts a print; when the robot picks the label
// the plate becomes empty (PlateEmpty level input) until the next dispense.
type Printer struct {
	state        PrinterState
	elapsedMs    int
	printMs      int
	fault        bool
	prevDispense bool
}

type PrinterState string

const (
	PrinterIdle       PrinterState = "idle"
	PrinterPrinting   PrinterState = "printing"
	PrinterReady      PrinterState = "ready"
	PrinterPlateEmpty PrinterState = "plate_empty"
)

func (p *Printer) reset(cfg Config) {
	p.state = PrinterIdle
	p.elapsedMs = 0
	p.fault = false
	p.prevDispense = false
	if cfg.LabelType == "small" {
		p.printMs = cfg.PrintSmallMs
	} else {
		p.printMs = cfg.PrintLargeMs
	}
}

// advance steps the printer by dtMs. pickTaken is true when the robot took the
// dispensed label this tick, moving the printer from ready to plate_empty.
func (p *Printer) advance(dtMs int, dispense bool, pickTaken bool, overrides FaultOverrides) {
	started := dispense && !p.prevDispense
	p.prevDispense = dispense

	if p.fault || overrides.PrinterFault {
		return
	}

	if started {
		if overrides.PrinterNoLabel && p.state == PrinterPlateEmpty {
			return
		}
		if p.state == PrinterIdle || p.state == PrinterPlateEmpty {
			p.state = PrinterPrinting
			p.elapsedMs = 0
		} else {
			p.fault = true
			return
		}
	}

	switch p.state {
	case PrinterPrinting:
		p.elapsedMs += dtMs
		if p.elapsedMs >= p.printMs {
			p.state = PrinterReady
			p.elapsedMs = 0
		}
	case PrinterReady:
		if pickTaken {
			p.state = PrinterPlateEmpty
			p.elapsedMs = 0
		}
	}
}
