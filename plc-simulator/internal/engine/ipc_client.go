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

// IPCProvider is satisfied by both the real HTTP client and test fakes.
type IPCProvider interface {
	Login(username, password string) IPCResult
	Logout(username string) IPCResult
	SelectOBD(operator, obd, workstation string) IPCResult
	PrintSample(operator, obd, workstation string) IPCResult
	ConfirmSample(operator, obd, workstation string) IPCResult
	LineClear(operator, obd, workstation string) IPCResult
	PreparePrint(operator, obd, workstation, mat, lot string, quantity int32) IPCResult
	PrepareVerify(operator, obd, bcid, mat, lot string) IPCResult
	VerifyLabel(operator, bc2d string) IPCResult
	PrintRequest(operator string, flag int) IPCResult
	LabelApplied(operator, labelCode string) IPCResult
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

func ipcBaseURL() string {
	if v := os.Getenv("IPC_BASE_URL"); v != "" {
		return v
	}
	return "http://localhost:18500"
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

func (c *httpIPC) Login(username, password string) IPCResult {
	return c.call("/ipc/IPCLogin", map[string]interface{}{"USER": username, "PSWD": password})
}

func (c *httpIPC) Logout(username string) IPCResult {
	return c.call("/ipc/IPCLogout", map[string]interface{}{"OPERATOR": username})
}

func (c *httpIPC) SelectOBD(operator, obd, workstation string) IPCResult {
	return c.call("/ipc/IPCSelectOBD", map[string]interface{}{"OPERATOR": operator, "OBD": obd, "WKST": workstation})
}

func (c *httpIPC) PrintSample(operator, obd, workstation string) IPCResult {
	return c.call("/ipc/IPCPrintSample", map[string]interface{}{"OPERATOR": operator, "OBD": obd, "WKST": workstation})
}

func (c *httpIPC) ConfirmSample(operator, obd, workstation string) IPCResult {
	return c.call("/ipc/IPCConfirmSample", map[string]interface{}{"OPERATOR": operator, "OBD": obd, "WKST": workstation})
}

func (c *httpIPC) LineClear(operator, obd, workstation string) IPCResult {
	return c.call("/ipc/IPCClearLine", map[string]interface{}{"OPERATOR": operator, "OBD": obd, "WKST": workstation})
}

func (c *httpIPC) PreparePrint(operator, obd, workstation, mat, lot string, quantity int32) IPCResult {
	return c.call("/ipc/IPCPreparePrint", map[string]interface{}{
		"OPERATOR": operator,
		"OBD":      obd,
		"WKST":     workstation,
		"MAT":      mat,
		"LOT":      lot,
		"QTY":      fmt.Sprintf("%d", quantity),
	})
}

func (c *httpIPC) PrepareVerify(operator, obd, bcid, mat, lot string) IPCResult {
	payload := map[string]interface{}{"OPERATOR": operator, "OBD": obd}
	if bcid != "" {
		payload["BCID"] = bcid
	}
	if mat != "" {
		payload["MAT"] = mat
	}
	if lot != "" {
		payload["LOT"] = lot
	}
	return c.call("/ipc/IPCPrepareVerify", payload)
}

func (c *httpIPC) VerifyLabel(operator, bc2d string) IPCResult {
	return c.call("/ipc/IPCVerifyLabel", map[string]interface{}{"OPERATOR": operator, "BC2D": bc2d})
}

func (c *httpIPC) PrintRequest(operator string, flag int) IPCResult {
	return c.call("/ipc/IPCPrintRequest", map[string]interface{}{"OPERATOR": operator, "FLAG": flag})
}

func (c *httpIPC) LabelApplied(operator, labelCode string) IPCResult {
	return c.call("/ipc/IPCLabelApplied", map[string]interface{}{"OPERATOR": operator, "LABEL_CODE": labelCode})
}

// --- Engine wrappers (replaced ipc_sim.go) ---

// ipcAllowed returns false when an IPC connection fault is active, causing all
// IPC calls to behave as if the remote server is unreachable.
func (e *Engine) ipcAllowed() bool {
	return !e.hasActiveFault(types.DeviceIPC)
}

func (e *Engine) IPCLogin(username, password string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return ipc.Login(username, password).Success
}

func (e *Engine) IPCLogout(username string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return ipc.Logout(username).Success
}

func (e *Engine) IPCSelectOBD(obd, workstation string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return ipc.SelectOBD(e.operatorName(), obd, workstation).Success
}

func (e *Engine) IPCPrintSample(obd, workstation string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return ipc.PrintSample(e.operatorName(), obd, workstation).Success
}

func (e *Engine) IPCConfirmSample(obd, workstation string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return ipc.ConfirmSample(e.operatorName(), obd, workstation).Success
}

func (e *Engine) IPCLineClear(obd, workstation string) IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return ipc.LineClear(e.operatorName(), obd, workstation)
}

func (e *Engine) IPCPreparePrint(obd, workstation, mat, lot string, quantity int32) IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return ipc.PreparePrint(e.operatorName(), obd, workstation, mat, lot, quantity)
}

func (e *Engine) IPCPrepareVerify(obd string) bool {
	if !e.ipcAllowed() {
		return false
	}
	e.mu.RLock()
	batch := e.state.Batch
	e.mu.RUnlock()
	return ipc.PrepareVerify(e.operatorName(), obd, batch.BCID, batch.Mat, batch.Lot).Success
}

func (e *Engine) IPCVerifyLabel(bc2d string) bool {
	if !e.ipcAllowed() {
		return false
	}
	return ipc.VerifyLabel(e.operatorName(), bc2d).Success
}

func (e *Engine) IPCPrintRequest(flag int) IPCResult {
	if !e.ipcAllowed() {
		return IPCResult{Success: false, Message: "IPC connection fault"}
	}
	return ipc.PrintRequest(e.operatorName(), flag)
}

func (e *Engine) operatorName() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.state.Operator.Username
}
