package ipccore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/batches"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/downloader"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/printer"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/ipc-server/internal/verification"
)

// batchContext is the current production batch. It is the single source of
// truth for verification: M1 prepares it on PreparePrint and M2 verifies
// against it, so neither PLC needs to carry batch parameters around.
type batchContext struct {
	OBD, BCID, WKST, MAT, LOT string
	QTY                       int
	Operator                  string
}

type Core struct {
	mu          sync.Mutex
	activeBatch *batchContext
}

// defaultCore is the process-wide Core shared by the HTTP handlers and the OPC
// UA client, so activeBatch (set on PreparePrint) is visible to VerifyLabel
// regardless of which interface the request arrived over.
var defaultCore = New()

// Default returns the process-wide Core instance.
func Default() *Core {
	return defaultCore
}

func New() *Core {
	return &Core{}
}

func resultOK(msg string, data map[string]interface{}) Result {
	return Result{Success: true, Message: msg, HTTPStatus: http.StatusOK, Data: data}
}

func resultFail(status int, msg string) Result {
	return Result{Success: false, Message: msg, HTTPStatus: status}
}

func mustJSON(v interface{}) []byte {
	b, _ := json.Marshal(v)
	return b
}

func pickString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

// requireSession returns the live session for the PLC, or a hard 401 when the
// PLC has not logged in.
func requireSession(plcID string) (*session.Session, Result) {
	if plcID == "" {
		return nil, resultFail(http.StatusBadRequest, "PLCID required")
	}
	sess := session.Get(plcID)
	if sess == nil {
		return nil, resultFail(http.StatusUnauthorized, "login required")
	}
	return sess, Result{Success: true}
}

func (c *Core) Login(req Request) Result {
	if req.PLCID == "" {
		return resultFail(http.StatusBadRequest, "PLCID field required")
	}
	if req.User == "" || req.Password == "" {
		return resultFail(http.StatusBadRequest, "USER and PASSWORD fields required")
	}

	operatorID := NormalizeOperator(req.User)

	payload := map[string]interface{}{
		"PSWD": req.Password,
	}
	if !strings.HasSuffix(req.User, "@its.jnj.com") {
		payload["USER"] = req.User + "@its.jnj.com"
		logx.Infof("LOGIN: appended @its.jnj.com to USER -> %s", payload["USER"])
	} else {
		payload["USER"] = req.User
	}

	respBody, status, err := bridge.Forward("JnJLogin", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			session.Reset(req.PLCID, &session.Session{Operator: operatorID})
			logx.Infof("LOGIN: session created key=%q Operator=%q", req.PLCID, operatorID)
			return resultOK("login successful", nil)
		}
	}

	var msg string
	if m, _ := resp["message"].(string); m != "" {
		msg = m
	} else {
		msg = "login failed"
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: msg, HTTPStatus: hs}
}

func (c *Core) Logout(req Request) Result {
	if req.PLCID == "" {
		return resultFail(http.StatusBadRequest, "PLCID field required")
	}
	session.Delete(req.PLCID)
	logx.Infof("LOGOUT: session removed for plcID=%q", req.PLCID)
	return resultOK("logged out", nil)
}

// AcknowledgeCompletion records the M2 operator acknowledgement handshake.
// The PLC simulator owns the state transition; IPC only validates the session
// and acknowledges receipt so the event can be audited.
func (c *Core) AcknowledgeCompletion(req Request) Result {
	if req.PLCID != "plc.M2" {
		return resultFail(http.StatusForbidden, "only M2 may acknowledge completion")
	}
	if _, res := requireSession(req.PLCID); !res.Success {
		return res
	}
	return resultOK("M2 completion acknowledgement accepted", nil)
}

func (c *Core) SelectOBD(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if req.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"OBD":      req.OBD,
	}
	if req.WKST != "" {
		payload["WKST"] = req.WKST
	}

	respBody, status, err := bridge.Forward("JnJSearchOBD", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			session.Update(req.PLCID, func(s *session.Session) {
				s.OBD = req.OBD
				s.WKST = req.WKST
			})
			logx.Infof("SelectOBD: OBD=%s WKST=%s plcID=%s operator=%s", req.OBD, req.WKST, req.PLCID, sess.Operator)
			return resultOK("OBD selected", nil)
		}
	}

	msg := "OBD selection failed"
	if m, _ := resp["message"].(string); m != "" {
		msg = m
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: msg, HTTPStatus: hs}
}

func (c *Core) PrintSample(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if sess.WKST == "" {
		return resultFail(http.StatusBadRequest, "WKST required (select OBD first)")
	}
	if sess.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required (select OBD first)")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"WKST":     sess.WKST,
		"OBD":      sess.OBD,
	}

	respBody, status, err := bridge.Forward("JnJGetSampleLabel", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			if zpl, _ := resp["printstream"].(string); zpl != "" {
				printerAddr := bridge.PrinterAddress(sess.WKST)
				if printerAddr != "" {
					if pErr := printer.SendToPrinter(printerAddr, []byte(zpl)); pErr != nil {
						logx.Errorf("PrintSample: print error: %v", pErr)
					}
				} else {
					logx.Warnf("PrintSample: no printer configured for workstation %q", sess.WKST)
				}
			}
			return resultOK("sample label printed", nil)
		}
	}

	if status >= 400 {
		logx.Errorf("PrintSample: remote returned status=%d body=%s", status, string(respBody))
	}
	return resultOK("sample label print failed", nil)
}

func (c *Core) ConfirmSample(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	session.Update(req.PLCID, func(s *session.Session) {
		s.SampleConfirmed = true
	})
	logx.Infof("ConfirmSample: sample confirmed plcID=%s operator=%s", req.PLCID, sess.Operator)
	return resultOK("sample print confirmed", map[string]interface{}{"sample_confirmed": true})
}

func (c *Core) ClearLine(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if sess.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required (select OBD first)")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"OBD":      sess.OBD,
	}
	if sess.WKST != "" {
		payload["WKST"] = sess.WKST
	}

	respBody, status, err := bridge.Forward("JnJConfirmClearance", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			clearID := pickString(resp, "clear_id", "CLEAR_ID", "clearId")
			session.Update(req.PLCID, func(s *session.Session) {
				s.ClearID = clearID
			})
			logx.Infof("ClearLine: clear_id=%s plcID=%s operator=%s", clearID, req.PLCID, sess.Operator)
			return resultOK("line cleared", map[string]interface{}{"clear_id": clearID})
		}
	}

	msg := "clear line failed"
	if m, _ := resp["message"].(string); m != "" {
		msg = m
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: msg, HTTPStatus: hs}
}

func (c *Core) PreparePrint(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"WKST":     sess.WKST,
		"OBD":      sess.OBD,
		"MAT":      req.MAT,
		"LOT":      req.LOT,
		"QTY":      req.QTY,
	}

	respBody, status, err := bridge.Forward("JnJGenerateLabels", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) != nil {
		return resultFail(http.StatusBadGateway, "invalid remote response")
	}

	ok, _ := resp["success"].(bool)
	if !ok {
		msg := "print prep failed"
		if m, _ := resp["message"].(string); m != "" {
			msg = m
		}
		if status >= 400 {
			logx.Errorf("PreparePrint: remote returned status=%d body=%s", status, string(respBody))
		}
		hs := status
		if hs == 0 {
			hs = http.StatusOK
		}
		return Result{Success: false, Message: msg, HTTPStatus: hs}
	}

	mat := pickString(resp, "MAT", "material_no")
	lot := pickString(resp, "LOT", "lot", "batch_no")
	qtyStr := req.QTY
	bcid := pickString(resp, "bcid", "BCID", "batchCardID")
	downloadURL := pickString(resp, "download_url", "downloadUrl")

	if bcid == "" || downloadURL == "" {
		return resultFail(http.StatusBadGateway, "print response missing BCID or download URL")
	}

	remote, configured := bridge.RemoteServerConfig()
	if !configured {
		return resultFail(http.StatusInternalServerError, "IPC bridge is not configured")
	}

	resolvedURL, resolveErr := downloader.ResolveURL(remote.URL, downloadURL)
	if resolveErr != nil {
		return resultFail(http.StatusBadGateway, resolveErr.Error())
	}

	dl := downloader.New(remote, bridge.LabelRoot())
	manifest, downloadErr := dl.Download(ctx, resolvedURL, sess.OBD, bcid)
	if downloadErr != nil {
		logx.Errorf("PreparePrint: download error: %v", downloadErr)
		return resultFail(http.StatusBadGateway, "label download failed: "+downloadErr.Error())
	}

	quantity, _ := strconv.Atoi(qtyStr)
	if err := batches.WriteManifest(bridge.LabelRoot(), batches.Manifest{
		OBD:             sess.OBD,
		BCID:            bcid,
		Material:        mat,
		Lot:             lot,
		Quantity:        quantity,
		DownloadedAt:    time.Now(),
		DownloadedFiles: manifest.Files,
	}); err != nil {
		logx.Errorf("PreparePrint: manifest error: %v", err)
		_ = batches.Remove(bridge.LabelRoot(), sess.OBD, bcid)
		return resultFail(http.StatusInternalServerError, "batch manifest failed: "+err.Error())
	}

	logx.Infof("PreparePrint: downloaded %d files to %s plcID=%s operator=%s", len(manifest.Files), manifest.Directory, req.PLCID, sess.Operator)

	verifyReq := Request{
		PLCID: req.PLCID,
		OBD:   sess.OBD,
		BCID:  bcid,
		MAT:   mat,
		LOT:   lot,
	}
	if vRes := c.PrepareVerify(verifyReq); !vRes.Success {
		_ = batches.Remove(bridge.LabelRoot(), sess.OBD, bcid)
		return resultFail(http.StatusInternalServerError, "verify preparation failed: "+vRes.Message)
	}

	c.mu.Lock()
	c.activeBatch = &batchContext{
		OBD:      sess.OBD,
		BCID:     bcid,
		WKST:     sess.WKST,
		MAT:      mat,
		LOT:      lot,
		QTY:      quantity,
		Operator: sess.Operator,
	}
	c.mu.Unlock()

	session.Update(req.PLCID, func(s *session.Session) {
		s.BCID = bcid
		s.MAT = mat
		s.LOT = lot
		s.QTY = qtyStr
	})

	return resultOK("print prepared", map[string]interface{}{"bcid": bcid})
}

func (c *Core) PrepareVerify(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	if req.OBD == "" || req.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required")
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, req.OBD, req.BCID, req.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return resultFail(http.StatusNotFound, "label code file not found")
	}

	if err := verification.New(root).Prepare(req.BCID, req.OBD, req.MAT, req.LOT, codes); err != nil {
		return resultFail(http.StatusInternalServerError, err.Error())
	}

	logx.Infof("PrepareVerify: loaded %d label codes for BCID=%s OBD=%s plcID=%s operator=%s", len(codes), req.BCID, req.OBD, req.PLCID, sess.Operator)
	return resultOK("prepared "+strconv.Itoa(len(codes))+" label codes for verification", nil)
}

func (c *Core) PrintRequest(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	if sess.OBD == "" || sess.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required (prepare print first)")
	}
	if sess.WKST == "" {
		return resultFail(http.StatusBadRequest, "WKST required (select OBD first)")
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, sess.OBD, sess.BCID, sess.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return resultFail(http.StatusNotFound, "label code file not found")
	}
	labelsTotal := len(codes)
	if labelsTotal == 0 {
		return resultFail(http.StatusInternalServerError, "no label codes found for batch")
	}

	store := verification.New(root)
	seq := store.CurrentSeq(sess.BCID)
	if req.Flag >= 1 {
		seq++
	}
	if seq < 1 {
		seq = 1
	}

	if seq > labelsTotal {
		return resultOK("batch already complete", map[string]interface{}{
			"seq":           labelsTotal,
			"labelCode":     "",
			"labelsPrinted": labelsTotal,
			"labelsTotal":   labelsTotal,
			"complete":      true,
		})
	}

	labelCode := codes[seq-1]
	labelPath := filepath.Join(root, sess.OBD, sess.BCID, fmt.Sprintf("label-%d.prn", seq))
	if content, readErr := os.ReadFile(labelPath); readErr == nil {
		printerAddr := bridge.PrinterAddress(sess.WKST)
		if printerAddr != "" {
			if pErr := printer.SendToPrinter(printerAddr, content); pErr != nil {
				logx.Errorf("PrintRequest: print error: %v", pErr)
			}
		} else {
			logx.Warnf("PrintRequest: no printer configured for workstation %q", sess.WKST)
		}
	} else {
		logx.Warnf("PrintRequest: label file %s not found (simulated print)", labelPath)
	}

	if err := store.TrackPrint(sess.BCID, sess.OBD, seq); err != nil {
		logx.Warnf("PrintRequest: failed to track print: %v", err)
	}

	session.Update(req.PLCID, func(s *session.Session) {
		s.LabelsPrinted = seq
		s.BatchComplete = seq >= labelsTotal
	})
	logx.Infof("PrintRequest: BCID=%s OBD=%s seq=%d/%d labelCode=%s plcID=%s operator=%s", sess.BCID, sess.OBD, seq, labelsTotal, labelCode, req.PLCID, sess.Operator)

	return resultOK("print job sent to WS "+sess.WKST, map[string]interface{}{
		"seq":           seq,
		"labelCode":     labelCode,
		"labelsPrinted": seq,
		"labelsTotal":   labelsTotal,
		"complete":      seq >= labelsTotal,
	})
}

func (c *Core) LabelApplied(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	if sess.OBD == "" || sess.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required (prepare print first)")
	}

	code, err := verification.New(bridge.LabelRoot()).ApplyNext(sess.BCID, sess.OBD)
	if err != nil {
		return resultFail(http.StatusOK, err.Error())
	}
	logx.Infof("LabelApplied: code=%s BCID=%s OBD=%s plcID=%s", code, sess.BCID, sess.OBD, req.PLCID)
	return resultOK("label apply recorded", map[string]interface{}{"labelCode": code})
}

func (c *Core) VerifyLabel(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	c.mu.Lock()
	batch := c.activeBatch
	c.mu.Unlock()
	if batch == nil {
		return resultFail(http.StatusBadRequest, "no active batch (prepare print first)")
	}

	logx.Infof("IPCVerifyCalled {\"BC2D\":%q,\"OPERATOR\":%q}", req.BC2D, sess.Operator)

	if req.BC2D == "" {
		return resultFail(http.StatusBadRequest, "no label code read")
	}

	if err := verification.New(bridge.LabelRoot()).Verify(batch.BCID, batch.OBD, req.BC2D); err != nil {
		return resultFail(http.StatusOK, err.Error())
	}
	return resultOK("label verification accepted", nil)
}

func (c *Core) CompleteBatch(req Request) Result {
	if req.OBD == "" || req.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required")
	}

	root := bridge.LabelRoot()
	completions, err := verification.New(root).VerifiedCodes(req.BCID, req.OBD)
	if err != nil || len(completions) == 0 {
		return resultOK("no verified labels to sync", map[string]interface{}{
			"synced": 0,
			"total":  0,
		})
	}

	forwardPayload := map[string]interface{}{
		"OBD":         req.OBD,
		"BCID":        req.BCID,
		"completions": completions,
	}

	logx.Infof("CompleteBatch: -> SERVER JnJConfirmCompletion: obd=%s bcid=%s completions=%d", req.OBD, req.BCID, len(completions))
	respBody, status, fErr := bridge.Forward("JnJConfirmCompletion", mustJSON(forwardPayload))
	if fErr != nil {
		return resultFail(http.StatusBadGateway, "sync failed to reach remote server")
	}

	var serverResp map[string]interface{}
	success := false
	if json.Unmarshal(respBody, &serverResp) == nil {
		if s, _ := serverResp["success"].(bool); s {
			success = true
		}
	}

	if success {
		dir := filepath.Join(root, req.OBD, req.BCID)
		if err := os.RemoveAll(dir); err != nil {
			logx.Errorf("CompleteBatch: remove batch directory: %v", err)
		}
		return resultOK("all verified labels synced", map[string]interface{}{
			"synced": len(completions),
			"total":  len(completions),
		})
	}

	data := map[string]interface{}{
		"synced": 0,
		"total":  len(completions),
	}
	if serverResp != nil {
		data["server_response"] = serverResp
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: "sync failed, try again", HTTPStatus: hs, Data: data}
}
