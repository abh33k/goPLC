package types

import "time"

// State represents the PLC workflow state
type State int

const (
	IDLE             State = 0
	LOGGED_IN        State = 1
	OBD_SELECTED     State = 2
	SAMPLE_CONFIRMED State = 3
	LINE_CLEARED     State = 4
	PREPARED         State = 5
	RUNNING          State = 6
	CYCLE_COMPLETED  State = 7
	FAULTED          State = 8
)

var StateNames = map[State]string{
	IDLE:             "IDLE",
	LOGGED_IN:        "LOGGED_IN",
	OBD_SELECTED:     "OBD_SELECTED",
	SAMPLE_CONFIRMED: "SAMPLE_CONFIRMED",
	LINE_CLEARED:     "LINE_CLEARED",
	PREPARED:         "PREPARED",
	RUNNING:          "RUNNING",
	CYCLE_COMPLETED:  "CYCLE_COMPLETED",
	FAULTED:          "FAULTED",
}

func (s State) String() string {
	if name, ok := StateNames[s]; ok {
		return name
	}
	return "UNKNOWN"
}

// Event represents a workflow trigger
type Event int

const (
	EventLogin                 Event = 0
	EventSelectOBD             Event = 1
	EventConfirmSample         Event = 2
	EventPreparePrint          Event = 3
	EventPrepareVerify         Event = 4
	EventStartCycle            Event = 5
	EventCycleComplete         Event = 6
	EventRunSameOBD            Event = 7
	EventRunNewOBD             Event = 8
	EventLogout                Event = 9
	EventClearLine             Event = 10
	EventAcknowledgeCompletion Event = 11
	EventEmergencyStop         Event = 12
	EventResetSystem           Event = 13
	EventResumeBatch           Event = 14
)

var EventNames = map[Event]string{
	EventLogin:                 "Login",
	EventSelectOBD:             "SelectOBD",
	EventConfirmSample:         "ConfirmSample",
	EventPreparePrint:          "PreparePrint",
	EventPrepareVerify:         "PrepareVerify",
	EventStartCycle:            "StartCycle",
	EventCycleComplete:         "CycleComplete",
	EventRunSameOBD:            "RunSameOBD",
	EventRunNewOBD:             "RunNewOBD",
	EventLogout:                "Logout",
	EventClearLine:             "ClearLine",
	EventAcknowledgeCompletion: "AcknowledgeCompletion",
	EventEmergencyStop:         "EmergencyStop",
	EventResetSystem:           "ResetSystem",
	EventResumeBatch:           "ResumeBatch",
}

func (e Event) String() string {
	if name, ok := EventNames[e]; ok {
		return name
	}
	return "UNKNOWN"
}

// Operator represents an authenticated operator
type Operator struct {
	Username   string    `json:"username"`
	IsLoggedIn bool      `json:"isLoggedIn"`
	LoginTime  time.Time `json:"loginTime"`
}

// Batch represents batch/order information
type Batch struct {
	OBD           string `json:"obd"`
	Workstation   string `json:"workstation"`
	SamplePrinted bool   `json:"samplePrinted"`
	LineCleared   bool   `json:"lineCleared"`
	Mat           string `json:"mat"`
	Lot           string `json:"lot"`
	Quantity      int32  `json:"quantity"`
	BCID          string `json:"bcid"`
	ClearID       string `json:"clearID"`
	LabelsPrinted int32  `json:"labelsPrinted"`
	LabelsTotal   int32  `json:"labelsTotal"`
	// QuantityOriginal is the manifest total for a resumed batch; zero for
	// fresh batches. Display only — the cycle target stays Quantity.
	QuantityOriginal int32 `json:"quantityOriginal,omitempty"`
}

// IncompleteBatch summarizes an on-disk batch that still has unverified
// labels, offered to the operator as a continue-batch candidate after line
// clearance. Remaining is what a resumed cycle will actually print: the
// earliest-unverified labels, including reprints of printed-but-unverified
// leftovers.
type IncompleteBatch struct {
	BCID      string `json:"bcid"`
	MAT       string `json:"mat"`
	LOT       string `json:"lot"`
	Total     int    `json:"total"`
	Printed   int    `json:"printed"`
	Applied   int    `json:"applied"`
	Verified  int    `json:"verified"`
	Remaining int    `json:"remaining"`
}

// PLCState represents the complete state of a PLC
type PLCState struct {
	PLCID             string    `json:"plcID"`
	Operator          Operator  `json:"operator"`
	Batch             Batch     `json:"batch"`
	Prepared          bool      `json:"prepared"`
	Running           bool      `json:"running"`
	QuantityCompleted int32     `json:"quantityCompleted"`
	CycleTimeMs       int32     `json:"cycleTimeMs"`
	ElapsedTimeMs     int32     `json:"elapsedTimeMs"`
	LastUpdate        time.Time `json:"lastUpdate"`
}

// DigitalIO represents digital I/O points
type DigitalIO struct {
	Inputs  [16]bool `json:"inputs"`
	Outputs [16]bool `json:"outputs"`
}

// AnalogIO represents analog I/O points
type AnalogIO struct {
	Inputs [4]float64 `json:"inputs"`
}

// PLCData represents all PLC data including I/O
type PLCData struct {
	State  PLCState  `json:"state"`
	IO     DigitalIO `json:"io"`
	Analog AnalogIO  `json:"analog"`
}

// TransitionLog records a state change
type TransitionLog struct {
	From      State     `json:"from"`
	To        State     `json:"to"`
	Event     Event     `json:"event"`
	Timestamp time.Time `json:"timestamp"`
}

// GetSnapshot returns a map representation of the PLC state
func (s *PLCState) GetSnapshot() map[string]interface{} {
	return map[string]interface{}{
		"plcID":             s.PLCID,
		"operator":          s.Operator.Username,
		"isLoggedIn":        s.Operator.IsLoggedIn,
		"obd":               s.Batch.OBD,
		"workstation":       s.Batch.Workstation,
		"samplePrinted":     s.Batch.SamplePrinted,
		"lineCleared":       s.Batch.LineCleared,
		"mat":               s.Batch.Mat,
		"lot":               s.Batch.Lot,
		"quantity":          s.Batch.Quantity,
		"bcid":              s.Batch.BCID,
		"clearID":           s.Batch.ClearID,
		"labelsPrinted":     s.Batch.LabelsPrinted,
		"labelsTotal":       s.Batch.LabelsTotal,
		"quantityOriginal":  s.Batch.QuantityOriginal,
		"quantityCompleted": s.QuantityCompleted,
		"prepared":          s.Prepared,
		"running":           s.Running,
		"cycleTimeMs":       s.CycleTimeMs,
		"elapsedTimeMs":     s.ElapsedTimeMs,
		"lastUpdate":        s.LastUpdate,
	}
}

// InterlockData represents shared variables for PLC1-PLC2 interlocking
type InterlockData struct {
	LabelReady           bool   `json:"labelReady"`
	OBD                  string `json:"obd"`
	Workstation          string `json:"workstation"`
	StartVerification    bool   `json:"startVerification"`
	VerificationRequest  bool   `json:"verificationRequest"`
	VerificationComplete bool   `json:"verificationComplete"`
	VerificationPass     bool   `json:"verificationPass"`
	ContinueCycle        bool   `json:"continueCycle"`
}
