package engine

import (
	"fmt"
	"os"
	"sync"
	"testing"
)

// simIPC is the Phase 1 simulated IPC behavior, used by the test suite so
// engine tests run without a live ipc-server. It tracks print sequences per
// operator so the Execute controller sees realistic seq/complete responses.
type simIPC struct {
	mu       sync.Mutex
	seq      map[string]int
	total    map[string]int
	flags    map[string][]int
	verifies map[string][]string
	prepares map[string][]string
	applies  map[string][]string
}

var sim = &simIPC{}

// reset clears per-operator print state between tests.
func (s *simIPC) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq = map[string]int{}
	s.total = map[string]int{}
	s.flags = map[string][]int{}
	s.verifies = map[string][]string{}
	s.prepares = map[string][]string{}
	s.applies = map[string][]string{}
}

func (s *simIPC) setTotal(operator string, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total[operator] = total
}

// flagsFor returns the FLAG values posted for the operator's print requests.
func (s *simIPC) flagsFor(operator string) []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]int, len(s.flags[operator]))
	copy(result, s.flags[operator])
	return result
}

func (s *simIPC) verifiesFor(operator string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]string, len(s.verifies[operator]))
	copy(result, s.verifies[operator])
	return result
}

func (s *simIPC) preparesFor(operator string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]string, len(s.prepares[operator]))
	copy(result, s.prepares[operator])
	return result
}

func (s *simIPC) appliesFor(operator string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]string, len(s.applies[operator]))
	copy(result, s.applies[operator])
	return result
}

func (s *simIPC) Login(username, password string) IPCResult {
	return IPCResult{Success: true, Message: "login ok"}
}

func (s *simIPC) Logout(username string) IPCResult {
	return IPCResult{Success: true, Message: "logout ok"}
}

func (s *simIPC) SelectOBD(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "obd selected"}
}

func (s *simIPC) PrintSample(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "sample printed"}
}

func (s *simIPC) ConfirmSample(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "sample confirmed"}
}

func (s *simIPC) LineClear(operator, obd, workstation string) IPCResult {
	return IPCResult{Success: true, Message: "line cleared", Data: map[string]interface{}{"clear_id": "SIM-CLEAR"}}
}

func (s *simIPC) PreparePrint(operator, obd, workstation, mat, lot string, quantity int32) IPCResult {
	return IPCResult{Success: true, Message: "print prepared", Data: map[string]interface{}{"bcid": "SIM-BCID"}}
}

func (s *simIPC) PrepareVerify(operator, obd, bcid, mat, lot string) IPCResult {
	s.mu.Lock()
	if s.prepares == nil {
		s.prepares = map[string][]string{}
	}
	s.prepares[operator] = append(s.prepares[operator], bcid)
	s.mu.Unlock()
	return IPCResult{Success: true, Message: "verify prepared"}
}

func (s *simIPC) VerifyLabel(operator, bc2d string) IPCResult {
	s.mu.Lock()
	if s.verifies == nil {
		s.verifies = map[string][]string{}
	}
	s.verifies[operator] = append(s.verifies[operator], bc2d)
	s.mu.Unlock()
	if bc2d == "" {
		return IPCResult{Success: false, Message: "no label code read"}
	}
	return IPCResult{Success: true, Message: "label verified"}
}

func (s *simIPC) PrintRequest(operator string, flag int) IPCResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.seq == nil {
		s.seq = map[string]int{}
		s.total = map[string]int{}
		s.flags = map[string][]int{}
	}
	seq := s.seq[operator]
	if flag >= 1 {
		seq++
	}
	total := s.total[operator]
	if total == 0 {
		total = 2
	}
	s.seq[operator] = seq
	s.flags[operator] = append(s.flags[operator], flag)

	return IPCResult{Success: true, Message: "print requested", Data: map[string]interface{}{
		"seq":           seq,
		"labelCode":     fmt.Sprintf("SIM-BC2D-%04d", seq),
		"labelsPrinted": seq,
		"labelsTotal":   total,
		"complete":      seq >= total,
	}}
}

func (s *simIPC) LabelApplied(operator, labelCode string) IPCResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applies == nil {
		s.applies = map[string][]string{}
	}
	s.applies[operator] = append(s.applies[operator], labelCode)
	return IPCResult{Success: true, Message: "apply recorded"}
}

func TestMain(m *testing.M) {
	ipc = sim
	os.Exit(m.Run())
}
