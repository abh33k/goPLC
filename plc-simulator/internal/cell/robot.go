package cell

import "math/rand"

// Robot models the SCARA apply arm. It is a slave to the PLC: a rising edge
// on PickRequest (with a label ready) picks a label from the printer; a rising
// edge on PasteRequest (with a box in position) applies it to the box.
type Robot struct {
	state         RobotState
	elapsedMs     int
	holdingLabel  bool
	pickPending   bool
	pickFailRate  float64
	pasteFailRate float64
	targetBoxID   int
	prevPickReq   bool
	prevPasteReq  bool
	cfg           Config
}

type RobotState string

const (
	RobotIdle     RobotState = "idle"
	RobotPicking  RobotState = "picking"
	RobotWaiting  RobotState = "waiting"
	RobotTracking RobotState = "tracking"
	RobotPasting  RobotState = "pasting"
)

func (r *Robot) reset(cfg Config) {
	r.state = RobotIdle
	r.elapsedMs = 0
	r.holdingLabel = false
	r.pickPending = false
	r.pickFailRate = cfg.PickFailRate
	r.pasteFailRate = cfg.PasteFailRate
	r.targetBoxID = 0
	r.prevPickReq = false
	r.prevPasteReq = false
	r.cfg = cfg
}

type robotEvents struct {
	pickComplete  bool
	pickFailed    bool
	pasteComplete bool
	pasteFailed   bool
	pickTaken     bool
	appliedBoxID  int
}

func (r *Robot) advance(dtMs int, pickRequest, pasteRequest, labelReady bool, inPositionBoxID int, rng *rand.Rand, overrides FaultOverrides) robotEvents {
	var ev robotEvents

	if overrides.RobotFault {
		r.prevPickReq = pickRequest
		r.prevPasteReq = pasteRequest
		return ev
	}

	r.elapsedMs += dtMs

	switch r.state {
	case RobotIdle:
		if pickRequest && !r.prevPickReq {
			r.pickPending = true
		}
		if r.pickPending && labelReady {
			r.pickPending = false
			r.state = RobotPicking
			r.elapsedMs = 0
		}
	case RobotPicking:
		if r.elapsedMs >= r.cfg.RobotReachMs+r.cfg.RobotPickMs {
			if overrides.RobotPickFail || rng.Float64() < r.pickFailRate {
				r.state = RobotIdle
				ev.pickFailed = true
			} else {
				r.holdingLabel = true
				r.state = RobotWaiting
				ev.pickComplete = true
				ev.pickTaken = true
			}
			r.elapsedMs = 0
		}
	case RobotWaiting:
		if r.elapsedMs >= r.cfg.RobotWaitMs && pasteRequest && !r.prevPasteReq && inPositionBoxID != 0 {
			r.targetBoxID = inPositionBoxID
			r.state = RobotTracking
			r.elapsedMs = 0
		}
	case RobotTracking:
		if r.elapsedMs >= r.cfg.RobotTrackMs {
			r.state = RobotPasting
			r.elapsedMs = 0
		}
	case RobotPasting:
		if r.elapsedMs >= r.cfg.RobotApplyMs {
			if overrides.RobotPasteFail || rng.Float64() < r.pasteFailRate {
				r.state = RobotWaiting
				ev.pasteFailed = true
				ev.appliedBoxID = r.targetBoxID
			} else {
				r.holdingLabel = false
				r.state = RobotIdle
				ev.pasteComplete = true
				ev.appliedBoxID = r.targetBoxID
			}
			r.targetBoxID = 0
			r.elapsedMs = 0
		}
	}

	r.prevPickReq = pickRequest
	r.prevPasteReq = pasteRequest
	return ev
}
