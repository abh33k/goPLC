package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/abheek/goPLC/shared/types"
)

// IPCResult is the normalized response from the IPC server.
type IPCResult struct {
	Success bool
	Message string
	Data    map[string]interface{}
}

// IPCProvider is satisfied by both the real HTTP client and test fakes. Every
// call identifies the calling PLC by its IPC-facing ID (plc.M1/plc.M2); the IPC
// server resolves operator and batch context from the session keyed by that ID.
type IPCProvider interface {
	Login(plcID, username, password string) IPCResult
	Logout(plcID string) IPCResult
	SelectOBD(plcID, obd, workstation string) IPCResult
	PrintSample(plcID string) IPCResult
	ConfirmSample(plcID string) IPCResult
	LineClear(plcID string) IPCResult
	PreparePrint(plcID, mat, lot string, quantity int32) IPCResult
	VerifyLabel(plcID, bc2d string) IPCResult
	PrintRequest(plcID string, flag int) IPCResult
	LabelApplied(plcID, labelCode string) IPCResult
	AcknowledgeCompletion(plcID string) IPCResult
	ResumeBatch(plcID, bcid string) IPCResult
	IncompleteBatches(plcID, bcid string) IPCResult
}

var ipc IPCProvider = &httpIPC{}

// SetIPCForTesting swaps the IPC provider used by all engines and returns the
// previous one so callers can restore it. It exists so integration tests (for
// example manager-level flows) can drive engines without a live ipc-server.
func SetIPCForTesting(p IPCProvider) IPCProvider {
	previous := ipc
	ipc = p
	return previous
}

// NewHTTPIPCProvider returns a provider that talks to the real IPC server over
// HTTP. It is the production default and can be wired explicitly to an engine
// with SetIPCProvider.
func NewHTTPIPCProvider() IPCProvider {
	return &httpIPC{}
}

// SetIPCProvider overrides the IPC provider for this engine only. It is used by
// Manager to route M1's IPC over the OPC UA mailbox while other engines keep the
// HTTP provider. A nil provider restores the global default.
func (e *Engine) SetIPCProvider(p IPCProvider) {
	e.mu.Lock()
	e.ipcProvider = p
	e.mu.Unlock()
}

// provider returns the engine-local provider if set, otherwise the global one.
func (e *Engine) provider() IPCProvider {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.ipcProvider != nil {
		return e.ipcProvider
	}
	return ipc
}

func ipcBaseURL() string {
	if v := os.Getenv("IPC_BASE_URL"); v != "" {
		return v
	}
	return "http://localhost:8082"
}

type httpIPC struct {
	client *http.Client
}

func (c *httpIPC) httpClient() *http.Client {
	if c.client != nil {
		return c.client
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (c *httpIPC) call(endpoint string, payload map[string]interface{}) IPCResult {
	body, err := json.Marshal(payload)
	if err != nil {
		return IPCResult{Success: false, Message: fmt.Sprintf("marshal payload: %v", err)}
	}

	resp, err := c.httpClient().Post(ipcBaseURL()+endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return IPCResult{Success: false, Message: fmt.Sprintf("IPC connection failed: %v", err)}
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return IPCResult{Success: false, Message: fmt.Sprintf("read IPC response: %v", err)}
	}

	var result map[string]interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return IPCResult{Success: false, Message: fmt.Sprintf("invalid IPC response: %v", err)}
	}

	success, _ := result["success"].(bool)
	message, _ := result["message"].(string)
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		success = false
		if message == "" {
			message = fmt.Sprintf("IPC request failed with HTTP status %d", resp.StatusCode)
		}
	}
	return IPCResult{Success: success, Message: message, Data: result}
}

func (c *httpIPC) Login(plcID, username, password string) IPCResult {
	return c.call("/ipc/IPCLogin", map[string]interface{}{"PLCID": plcID, "USER": username, "PSWD": password})
}

func (c *httpIPC) Logout(plcID string) IPCResult {
	return c.call("/ipc/IPCLogout", map[string]interface{}{"PLCID": plcID})
}

func (c *httpIPC) SelectOBD(plcID, obd, workstation string) IPCResult {
	return c.call("/ipc/IPCSelectOBD", map[string]interface{}{"PLCID": plcID, "OBD": obd, "WKST": workstation})
}

func (c *httpIPC) PrintSample(plcID string) IPCResult {
	return c.call("/ipc/IPCPrintSample", map[string]interface{}{"PLCID": plcID})
}

func (c *httpIPC) ConfirmSample(plcID string) IPCResult {
	return c.call("/ipc/IPCConfirmSample", map[string]interface{}{"PLCID": plcID})
}

func (c *httpIPC) LineClear(plcID string) IPCResult {
	return c.call("/ipc/IPCClearLine", map[string]interface{}{"PLCID": plcID})
}

func (c *httpIPC) PreparePrint(plcID, mat, lot string, quantity int32) IPCResult {
	return c.call("/ipc/IPCPreparePrint", map[string]interface{}{
		"PLCID": plcID,
		"MAT":   mat,
		"LOT":   lot,
		"QTY":   fmt.Sprintf("%d", quantity),
	})
}

func (c *httpIPC) VerifyLabel(plcID, bc2d string) IPCResult {
	return c.call("/ipc/IPCVerifyLabel", map[string]interface{}{
		"PLCID": plcID,
		"BC2D":  bc2d,
	})
}

func (c *httpIPC) PrintRequest(plcID string, flag int) IPCResult {
	return c.call("/ipc/IPCPrintRequest", map[string]interface{}{
		"PLCID": plcID,
		"FLAG":  flag,
	})
}

func (c *httpIPC) LabelApplied(plcID, labelCode string) IPCResult {
	return c.call("/ipc/IPCLabelApplied", map[string]interface{}{
		"PLCID": plcID, "BC2D": labelCode,
	})
}

func (c *httpIPC) AcknowledgeCompletion(plcID string) IPCResult {
	return c.call("/ipc/IPCAcknowledgeCompletion", map[string]interface{}{"PLCID": plcID})
}

func (c *httpIPC) ResumeBatch(plcID, bcid string) IPCResult {
	return c.call("/ipc/IPCResumeBatch", map[string]interface{}{"PLCID": plcID, "BCID": bcid})
}

func (c *httpIPC) IncompleteBatches(plcID, bcid string) IPCResult {
	return c.call("/ipc/IPCIncompleteBatches", map[string]interface{}{"PLCID": plcID, "BCID": bcid})
}

// --- Engine wrappers (replaced ipc_sim.go) ---

// ipcAllowed returns false when an IPC connection fault is active, causing all
// IPC calls to behave as if the remote server is unreachable.
func (e *Engine) ipcAllowed() bool {
	return !e.hasActiveFault(types.DeviceIPC)
}

// ipcID returns the IPC-facing PLC identifier used by the IPC server's session
// store. Internal state keeps "PLC1"/"PLC2"; only the IPC wire protocol uses
// the plc.M1/plc.M2 names.
func (e *Engine) ipcID() string {
	switch e.engineType {
	case EngineTypePLC1:
		return "plc.M1"
	case EngineTypePLC2:
		return "plc.M2"
	}
	return ""
}

func (e *Engine) IPCLogin(username, password string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().Login(e.ipcID(), username, password).Success
}

func (e *Engine) IPCLogout() bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().Logout(e.ipcID()).Success
}

func (e *Engine) IPCSelectOBD(obd, workstation string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().SelectOBD(e.ipcID(), obd, workstation).Success
}

func (e *Engine) IPCPrintSample() bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().PrintSample(e.ipcID()).Success
}

func (e *Engine) IPCConfirmSample() bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().ConfirmSample(e.ipcID()).Success
}

func (e *Engine) IPCLineClear() IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return e.provider().LineClear(e.ipcID())
}

func (e *Engine) IPCPreparePrint(mat, lot string, quantity int32) IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return e.provider().PreparePrint(e.ipcID(), mat, lot, quantity)
}

func (e *Engine) IPCVerifyLabel(bc2d string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().VerifyLabel(e.ipcID(), bc2d).Success
}

func (e *Engine) IPCLabelApplied(labelCode string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return e.provider().LabelApplied(e.ipcID(), labelCode).Success
}

func (e *Engine) IPCPrintRequest(flag int) IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return e.provider().PrintRequest(e.ipcID(), flag)
}

func (e *Engine) IPCResumeBatch(bcid string) IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return e.provider().ResumeBatch(e.ipcID(), bcid)
}

// IPCListIncompleteBatches fetches the continue-batch candidates for the
// session's selected OBD. Best-effort: an unavailable IPC simply yields an
// empty list so the HMI hides the continue section.
func (e *Engine) IPCListIncompleteBatches() []types.IncompleteBatch {
	return e.IPCIncompleteBatches("")
}

// IPCIncompleteBatches retrieves all candidates when bcid is empty, or one
// selected candidate's ledger details when a BCID is supplied.
func (e *Engine) IPCIncompleteBatches(bcid string) []types.IncompleteBatch {
	if !e.ipcAllowed() {
		return nil
	}
	res := e.provider().IncompleteBatches(e.ipcID(), bcid)
	raw, ok := res.Data["incompleteBatches"]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []types.IncompleteBatch:
		return v
	case string:
		var list []types.IncompleteBatch
		if json.Unmarshal([]byte(v), &list) == nil {
			return list
		}
	}
	return nil
}
