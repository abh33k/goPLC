package hmi

import (
	"testing"

	"github.com/abheek/goPLC/shared/types"
)

func faultData(state string, faultType string, faults map[string]types.FaultState) map[string]interface{} {
	return map[string]interface{}{
		"state":        state,
		"faultType":    faultType,
		"activeFaults": faults,
	}
}

// TestFaultSignatureStateIgnored guards against the event channel firing on
// state transitions: the signature must only react to fault changes, never to
// the panel state, or the browser's event handler swallows the panel diff.
func TestFaultSignatureStateIgnored(t *testing.T) {
	base := faultData("IDLE", "", nil)
	if got := faultSignature(base); got == "" {
		t.Fatal("expected a non-empty signature for an empty fault state")
	}

	for _, state := range []string{"IDLE", "LOGGED_IN", "OBD_SELECTED", "RUNNING", "CYCLE_COMPLETED"} {
		other := faultData(state, "", nil)
		if faultSignature(other) != faultSignature(base) {
			t.Errorf("signature changed with state %q; state must not affect the signature", state)
		}
	}
}

// TestFaultSignatureChangesOnFault guards that injecting and clearing a fault
// changes the signature (and each produces a distinct signature).
func TestFaultSignatureChangesOnFault(t *testing.T) {
	clear := faultData("RUNNING", "", nil)

	faulted := faultData("RUNNING", "pick", map[string]types.FaultState{
		"Robot": {Device: "Robot", Code: "F102", Description: "Pick failed", Active: true},
	})
	if faultSignature(faulted) == faultSignature(clear) {
		t.Fatal("expected injecting a fault to change the signature")
	}

	faultedAgain := faultData("RUNNING", "pick", map[string]types.FaultState{
		"Robot": {Device: "Robot", Code: "F102", Description: "Pick failed", Active: true},
	})
	if faultSignature(faultedAgain) != faultSignature(faulted) {
		t.Fatal("expected identical fault state to produce an identical signature")
	}
}
