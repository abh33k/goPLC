package engine

import (
	"os"
	"testing"
)

// simIPC is the Phase 1 simulated IPC behavior, used by the test suite so
// engine tests run without a live ipc-server.
type simIPC struct{}

func (simIPC) Login(username, password string) IPCResult {
	return IPCResult{Success: true, Message: "login ok"}
}

func (simIPC) Logout(username string) IPCResult {
	return IPCResult{Success: true, Message: "logout ok"}
}

func (simIPC) SelectOBD(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "obd selected"}
}

func (simIPC) PrintSample(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "sample printed"}
}

func (simIPC) ConfirmSample(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "sample confirmed"}
}

func (simIPC) LineClear(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "line cleared", Data: map[string]interface{}{"clear_id": "SIM-CLEAR"}}
}

func (simIPC) PreparePrint(operator, obd, workstation, mat, lot string, quantity int32) IPCResult {
	return IPCResult{Success: true, Message: "print prepared", Data: map[string]interface{}{"bcid": "SIM-BCID"}}
}

func (simIPC) PrepareVerify(operator, obd, bcid, mat, lot string) IPCResult {
	return IPCResult{Success: true, Message: "verify prepared"}
}

func (simIPC) VerifyLabel(operator, obd, bcid, bc2d string) IPCResult {
	return IPCResult{Success: true, Message: "label verified"}
}

func TestMain(m *testing.M) {
	ipc = simIPC{}
	os.Exit(m.Run())
}
