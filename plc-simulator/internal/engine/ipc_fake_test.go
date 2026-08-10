package engine

import (
	"fmt"
	"sync"
)

type recordingIPC struct {
	mu      sync.Mutex
	calls   []string
	results map[string]IPCResult
	seq     int
}

func newRecordingIPC() *recordingIPC {
	return &recordingIPC{results: map[string]IPCResult{}}
}

func (f *recordingIPC) record(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
}

func (f *recordingIPC) result(name string) IPCResult {
	f.record(name)
	f.mu.Lock()
	defer f.mu.Unlock()
	if result, ok := f.results[name]; ok {
		return result
	}
	return IPCResult{Success: true, Message: name}
}

func (f *recordingIPC) Login(string, string, string) IPCResult     { return f.result("login") }
func (f *recordingIPC) Logout(string) IPCResult                    { return f.result("logout") }
func (f *recordingIPC) SelectOBD(string, string, string) IPCResult { return f.result("select") }
func (f *recordingIPC) PrintSample(string) IPCResult               { return f.result("sample") }
func (f *recordingIPC) ConfirmSample(string) IPCResult             { return f.result("confirm") }
func (f *recordingIPC) LineClear(string) IPCResult {
	result := f.result("clear")
	if result.Data == nil {
		result.Data = map[string]interface{}{"clear_id": "CLEAR-TEST"}
	}
	return result
}
func (f *recordingIPC) PreparePrint(string, string, string, int32) IPCResult {
	result := f.result("prepare")
	if result.Data == nil {
		result.Data = map[string]interface{}{"bcid": "BCID-TEST"}
	}
	return result
}
func (f *recordingIPC) VerifyLabel(string, string) IPCResult { return f.result("verify") }
func (f *recordingIPC) PrintRequest(string, int) IPCResult {
	f.record("print")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	return IPCResult{Success: true, Data: map[string]interface{}{"seq": f.seq, "labelCode": fmt.Sprintf("CODE-%d", f.seq), "labelsPrinted": f.seq, "labelsTotal": 1, "complete": true}}
}
func (f *recordingIPC) LabelApplied(string) IPCResult { return f.result("apply") }

func (f *recordingIPC) called(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, call := range f.calls {
		if call == name {
			return true
		}
	}
	return false
}
