package types

// Named slots for the PLC cell simulator's digital I/O arrays.
// DigitalIO.Outputs are driven by the PLC (engine) toward devices;
// DigitalIO.Inputs are device signals read back by the PLC.
const (
	OutPrinterPrintRequest = 0
	OutPrinterDispense     = 1
	OutRobotPickRequest    = 2
	OutRobotPasteRequest   = 3
	OutConveyorRelease     = 4
	OutSorterReject        = 5
	OutSorterPass          = 6
	OutEStopLamp           = 7
)

const (
	InPrinterIdle        = 0
	InPrinterPrinting    = 1
	InPrinterLabelReady  = 2
	InPrinterPlateEmpty  = 3
	InPrinterFault       = 4
	InRobotPickComplete  = 5
	InRobotPickFailed    = 6
	InRobotHoldingLabel  = 7
	InRobotPasteComplete = 8
	InRobotPasteFailed   = 9
	InBoxInPosition      = 10
	InBoxAtScanner       = 11
	InScannerReadOK      = 12
	InRejectConfirmed    = 13
)
