package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gopcua/opcua"
	"github.com/gopcua/opcua/ua"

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

func ipcEndpoint() string {
	if v := os.Getenv("IPC_OPCUA_ENDPOINT"); v != "" {
		return v
	}
	return "opc.tcp://localhost:4842"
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

// --- OPC UA client ---

type opcuaIPC struct {
	mu        sync.Mutex
	client    *opcua.Client
	connected bool
	reqID     int32
}

func (c *opcuaIPC) ensureConn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connected && c.client != nil {
		return true
	}
	ctx := context.Background()
	cl, err := opcua.NewClient(ipcEndpoint(), opcua.SecurityMode(ua.MessageSecurityModeNone))
	if err != nil {
		log.Printf("OPC UA client create error: %v", err)
		return false
	}
	if err := cl.Connect(ctx); err != nil {
		log.Printf("OPC UA client connect error: %v", err)
		return false
	}
	c.client = cl
	c.connected = true
	return true
}

func (c *opcuaIPC) nextReqID() int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reqID++
	return c.reqID
}

func (c *opcuaIPC) call(cmdType string, args map[string]interface{}) IPCResult {
	if !c.ensureConn() {
		return IPCResult{Success: false, Message: "OPC UA IPC connection failed"}
	}
	ctx := context.Background()
	reqID := c.nextReqID()
	argsJSON, _ := json.Marshal(args)

	// Write command
	for range 3 { // retry
		_ = c.writeVar(ctx, "cmd/type", cmdType)
		_ = c.writeVar(ctx, "cmd/args", string(argsJSON))
		_ = c.writeVar(ctx, "cmd/req_id", reqID)
		time.Sleep(50 * time.Millisecond)

		// Poll response
		for i := 0; i < 100; i++ {
			respID, _ := c.readVar(ctx, "resp/req_id")
			if rid, ok := respID.(int32); ok && rid == reqID {
				success, _ := c.readVar(ctx, "resp/success")
				message, _ := c.readVar(ctx, "resp/message")
				msg := ""
				if m, ok := message.(string); ok {
					msg = m
				}
				succ := false
				if s, ok := success.(bool); ok {
					succ = s
				}
				// Try to parse message as JSON for Data
				var data map[string]interface{}
				if msg != "" {
					json.Unmarshal([]byte(msg), &data)
				}
				return IPCResult{Success: succ, Message: msg, Data: data}
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	return IPCResult{Success: false, Message: "OPC UA IPC timeout"}
}

func (c *opcuaIPC) writeVar(ctx context.Context, key string, value interface{}) error {
	v, err := ua.NewVariant(value)
	if err != nil {
		return err
	}
	nodeID := ua.NewStringNodeID(2, key)
	req := &ua.WriteRequest{
		NodesToWrite: []*ua.WriteValue{
			{
				NodeID:      nodeID,
				AttributeID: ua.AttributeIDValue,
				Value: &ua.DataValue{
					Value: v,
				},
			},
		},
	}
	_, err = c.client.Write(ctx, req)
	return err
}

func (c *opcuaIPC) readVar(ctx context.Context, key string) (interface{}, error) {
	nodeID := ua.NewStringNodeID(2, key)
	req := &ua.ReadRequest{
		MaxAge: 0,
		NodesToRead: []*ua.ReadValueID{
			{NodeID: nodeID, AttributeID: ua.AttributeIDValue},
		},
	}
	resp, err := c.client.Read(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(resp.Results) > 0 {
		return resp.Results[0].Value.Value(), nil
	}
	return nil, fmt.Errorf("no value for %s", key)
}

func (c *opcuaIPC) Login(username, password string) IPCResult {
	return c.call("login", map[string]interface{}{"user": username, "password": password})
}

func (c *opcuaIPC) Logout(username string) IPCResult {
	return c.call("logout", map[string]interface{}{"operator": username})
}

func (c *opcuaIPC) SelectOBD(operator, obd, workstation string) IPCResult {
	return c.call("selectobd", map[string]interface{}{
		"operator": operator, "obd": obd, "workstation": workstation,
	})
}

func (c *opcuaIPC) PrintSample(operator, obd, workstation string) IPCResult {
	return c.call("printsample", map[string]interface{}{
		"operator": operator, "obd": obd, "workstation": workstation,
	})
}

func (c *opcuaIPC) ConfirmSample(operator, obd, workstation string) IPCResult {
	return c.call("confirmsample", map[string]interface{}{
		"operator": operator, "obd": obd, "workstation": workstation,
	})
}

func (c *opcuaIPC) LineClear(operator, obd, workstation string) IPCResult {
	return c.call("clearline", map[string]interface{}{
		"operator": operator, "obd": obd, "workstation": workstation,
	})
}

func (c *opcuaIPC) PreparePrint(operator, obd, workstation, mat, lot string, quantity int32) IPCResult {
	return c.call("prepareprint", map[string]interface{}{
		"operator": operator, "obd": obd, "workstation": workstation,
		"mat": mat, "lot": lot, "qty": fmt.Sprintf("%d", quantity),
	})
}

func (c *opcuaIPC) PrepareVerify(operator, obd, bcid, mat, lot string) IPCResult {
	return c.call("prepareverify", map[string]interface{}{
		"operator": operator, "obd": obd,
		"bcid": bcid, "mat": mat, "lot": lot,
	})
}

func (c *opcuaIPC) VerifyLabel(operator, bc2d string) IPCResult {
	return c.call("verifylabel", map[string]interface{}{
		"operator": operator, "bc2d": bc2d,
	})
}

func (c *opcuaIPC) PrintRequest(operator string, flag int) IPCResult {
	return c.call("printrequest", map[string]interface{}{
		"operator": operator, "flag": fmt.Sprintf("%d", flag),
	})
}

func (c *opcuaIPC) LabelApplied(operator, labelCode string) IPCResult {
	return c.call("labelapplied", map[string]interface{}{
		"operator": operator, "labelCode": labelCode,
	})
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
