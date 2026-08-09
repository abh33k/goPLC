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
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/batches"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/downloader"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/printer"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/ipc-server/internal/verification"
)

type Core struct{}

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

func (c *Core) Login(req Request) Result {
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
			session.Set(operatorID, &session.Session{User: operatorID})
			logx.Infof("LOGIN: session created key=%q User=%q", operatorID, operatorID)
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
	op := req.Operator
	if op == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR field required")
	}
	session.Delete(op)
	logx.Infof("LOGOUT: session removed for operator=%q", op)
	return resultOK("logged out", nil)
}

func (c *Core) SelectOBD(req Request) Result {
	if req.Operator == "" || req.OBD == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR and OBD required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		logx.Errorf("SelectOBD: session not found for operator=%q, available sessions: %v", req.Operator, session.Keys())
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.User,
		"OBD":      req.OBD,
		"WKST":     req.WKST,
	}

	respBody, status, err := bridge.Forward("JnJSearchOBD", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			sess.Workstation = req.WKST
			sess.OBD = req.OBD
			session.Set(req.Operator, sess)
			logx.Infof("SelectOBD: session updated WKST=%s OBD=%s for operator=%s", sess.Workstation, sess.OBD, req.Operator)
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
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		logx.Errorf("PrintSample: session not found for operator=%q, available sessions: %v", req.Operator, session.Keys())
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.User,
		"WKST":     sess.Workstation,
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
				printerAddr := bridge.PrinterAddress(sess.Workstation)
				if printerAddr != "" {
					if pErr := printer.SendToPrinter(printerAddr, []byte(zpl)); pErr != nil {
						logx.Errorf("PrintSample: print error: %v", pErr)
					}
				} else {
					logx.Warnf("PrintSample: no printer configured for workstation %q", sess.Workstation)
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
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}

	sess.SampleConfirmed = true
	session.Set(req.Operator, sess)
	logx.Infof("ConfirmSample: sample confirmed for operator=%s OBD=%s", req.Operator, sess.OBD)
	return resultOK("sample print confirmed", nil)
}

func (c *Core) ClearLine(req Request) Result {
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		logx.Errorf("ClearLine: session not found for operator=%q, available sessions: %v", req.Operator, session.Keys())
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}

	obd := req.OBD
	if obd == "" {
		obd = sess.OBD
	}
	if obd == "" {
		return resultFail(http.StatusBadRequest, "OBD required")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.User,
		"OBD":      obd,
	}
	if sess.Workstation != "" {
		payload["WKST"] = sess.Workstation
	}

	respBody, status, err := bridge.Forward("JnJConfirmClearance", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			clearID := pickString(resp, "clear_id", "CLEAR_ID", "clearId")
			sess.ClearID = clearID
			session.Set(req.Operator, sess)
			logx.Infof("ClearLine: session updated clear_id=%s for operator=%s", clearID, req.Operator)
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
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		logx.Errorf("PreparePrint: session not found for operator=%q, available sessions: %v", req.Operator, session.Keys())
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}

	updated := *sess
	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}

	if req.WKST != "" {
		updated.Workstation = req.WKST
	}
	if req.OBD != "" {
		updated.OBD = req.OBD
	}

	payload := map[string]interface{}{
		"OPERATOR": updated.User,
		"WKST":     updated.Workstation,
		"OBD":      updated.OBD,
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
	qty := req.QTY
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
	manifest, downloadErr := dl.Download(ctx, resolvedURL, updated.OBD, bcid)
	if downloadErr != nil {
		logx.Errorf("PreparePrint: download error: %v", downloadErr)
		return resultFail(http.StatusBadGateway, "label download failed: "+downloadErr.Error())
	}

	updated.Material = mat
	updated.Lot = lot
	updated.LabelQty = qty
	updated.BCID = bcid

	quantity, _ := strconv.Atoi(qty)
	if err := batches.WriteManifest(bridge.LabelRoot(), batches.Manifest{
		OBD:             updated.OBD,
		BCID:            updated.BCID,
		Material:        updated.Material,
		Lot:             updated.Lot,
		Quantity:        quantity,
		DownloadedAt:    time.Now(),
		DownloadedFiles: manifest.Files,
	}); err != nil {
		logx.Errorf("PreparePrint: manifest error: %v", err)
		_ = batches.Remove(bridge.LabelRoot(), updated.OBD, updated.BCID)
		return resultFail(http.StatusInternalServerError, "batch manifest failed: "+err.Error())
	}

	session.Set(req.Operator, &updated)
	logx.Infof("PreparePrint: downloaded %d files to %s", len(manifest.Files), manifest.Directory)
	logx.Infof("PreparePrint: session updated WKST=%s OBD=%s BCID=%s MAT=%s LOT=%s QTY=%s for operator=%s",
		updated.Workstation, updated.OBD, bcid, mat, lot, qty, req.Operator)

	verifyReq := Request{Operator: req.Operator}
	if vRes := c.PrepareVerify(verifyReq); !vRes.Success {
		_ = batches.Remove(bridge.LabelRoot(), updated.OBD, updated.BCID)
		return resultFail(http.StatusInternalServerError, "verify preparation failed: "+vRes.Message)
	}

	return resultOK("print prepared", map[string]interface{}{"bcid": bcid})
}

func (c *Core) PrepareVerify(req Request) Result {
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		logx.Errorf("PrepareVerify: session not found for operator=%q", req.Operator)
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}

	updated := *sess
	if req.OBD != "" {
		updated.OBD = req.OBD
	}
	if req.BCID != "" {
		updated.BCID = req.BCID
	}
	if req.MAT != "" {
		updated.Material = req.MAT
	}
	if req.LOT != "" {
		updated.Lot = req.LOT
	}

	if updated.OBD == "" || updated.BCID == "" {
		return resultFail(http.StatusBadRequest, "no active print batch found, run PreparePrint first")
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, updated.OBD, updated.BCID, updated.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return resultFail(http.StatusNotFound, "label code file not found")
	}

	if err := verification.New(root).Prepare(updated.BCID, updated.OBD, updated.Material, updated.Lot, codes); err != nil {
		return resultFail(http.StatusInternalServerError, err.Error())
	}

	session.Set(req.Operator, &updated)
	logx.Infof("PrepareVerify: loaded %d label codes for BCID=%s OBD=%s operator=%s", len(codes), updated.BCID, updated.OBD, req.Operator)
	return resultOK("prepared "+strconv.Itoa(len(codes))+" label codes for verification", nil)
}

func (c *Core) PrintRequest(req Request) Result {
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	sess := session.Get(req.Operator)
	if sess == nil {
		logx.Errorf("PrintRequest: session not found for operator=%q", req.Operator)
		return resultFail(http.StatusUnauthorized, "session not found, please login first")
	}
	if sess.OBD == "" || sess.BCID == "" {
		return resultFail(http.StatusBadRequest, "no active print batch found, run PreparePrint first")
	}
	if req.BCID != "" && req.BCID != sess.BCID {
		return resultFail(http.StatusConflict, "session/batch mismatch")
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
		printerAddr := bridge.PrinterAddress(sess.Workstation)
		if printerAddr != "" {
			if pErr := printer.SendToPrinter(printerAddr, content); pErr != nil {
				logx.Errorf("PrintRequest: print error: %v", pErr)
			}
		} else {
			logx.Warnf("PrintRequest: no printer configured for workstation %q", sess.Workstation)
		}
	} else {
		logx.Warnf("PrintRequest: label file %s not found (simulated print)", labelPath)
	}

	if err := store.TrackPrint(sess.BCID, sess.OBD, seq); err != nil {
		logx.Warnf("PrintRequest: failed to track print: %v", err)
	}
	logx.Infof("PrintRequest: BCID=%s OBD=%s seq=%d/%d labelCode=%s operator=%s", sess.BCID, sess.OBD, seq, labelsTotal, labelCode, req.Operator)

	return resultOK("print job sent to WS "+sess.Workstation, map[string]interface{}{
		"seq":           seq,
		"labelCode":     labelCode,
		"labelsPrinted": seq,
		"labelsTotal":   labelsTotal,
		"complete":      seq >= labelsTotal,
	})
}

func (c *Core) LabelApplied(req Request) Result {
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	obd := req.OBD
	bcid := req.BCID

	if obd == "" || bcid == "" {
		sess := session.Get(req.Operator)
		if sess == nil {
			logx.Errorf("LabelApplied: session not found for operator=%q", req.Operator)
			return resultFail(http.StatusUnauthorized, "session not found, please login first")
		}
		obd = sess.OBD
		bcid = sess.BCID
	}

	if obd == "" || bcid == "" {
		return resultFail(http.StatusBadRequest, "no active print batch found")
	}

	if req.LabelCode == "" {
		return resultFail(http.StatusOK, "no label code provided")
	}

	if err := verification.New(bridge.LabelRoot()).ApplyLabel(bcid, obd, req.LabelCode); err != nil {
		return resultFail(http.StatusOK, err.Error())
	}
	return resultOK("label apply recorded", nil)
}

func (c *Core) VerifyLabel(req Request) Result {
	if req.Operator == "" {
		return resultFail(http.StatusBadRequest, "OPERATOR required")
	}

	obd := req.OBD
	bcid := req.BCID

	if obd == "" || bcid == "" {
		sess := session.Get(req.Operator)
		if sess == nil {
			logx.Errorf("VerifyLabel: session not found for operator=%q", req.Operator)
			return resultFail(http.StatusUnauthorized, "session not found, please login first")
		}
		obd = sess.OBD
		bcid = sess.BCID
	}

	if obd == "" || bcid == "" {
		return resultFail(http.StatusBadRequest, "no active print batch found")
	}

	logx.Infof("IPCVerifyCalled {\"BC2D\":%q,\"OPERATOR\":%q}", req.BC2D, req.Operator)

	if req.BC2D == "" {
		return resultOK("no label code read", nil)
	}

	if err := verification.New(bridge.LabelRoot()).Verify(bcid, obd, req.BC2D); err != nil {
		return resultFail(http.StatusOK, err.Error())
	}
	return resultOK("label verification accepted", nil)
}

func (c *Core) CompleteBatch(req Request) Result {
	obd := req.OBD
	bcid := req.BCID

	if obd == "" || bcid == "" {
		for _, key := range session.Keys() {
			sess := session.Get(key)
			if sess != nil && sess.BCID != "" {
				obd = sess.OBD
				bcid = sess.BCID
				break
			}
		}
	}

	if obd == "" || bcid == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required and no active batch found")
	}

	root := bridge.LabelRoot()
	completions, err := verification.New(root).VerifiedCodes(bcid, obd)
	if err != nil || len(completions) == 0 {
		return resultOK("no verified labels to sync", map[string]interface{}{
			"synced": 0,
			"total":  0,
		})
	}

	forwardPayload := map[string]interface{}{
		"OBD":         obd,
		"BCID":        bcid,
		"completions": completions,
	}

	logx.Infof("CompleteBatch: -> SERVER JnJConfirmCompletion: obd=%s bcid=%s completions=%d", obd, bcid, len(completions))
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
		dir := filepath.Join(root, obd, bcid)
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
