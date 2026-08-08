package handlers

import (
	"encoding/json"
	"fmt"
	"io"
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

func Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok"})
}

func CompleteBatch(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	obd := asString(payload, "OBD", "obd")
	bcid := asString(payload, "BCID", "bcid")
	if obd == "" || bcid == "" {
		errResp(w, http.StatusBadRequest, "obd and bcid required")
		return
	}

	dir := filepath.Join(bridge.LabelRoot(), obd, bcid)
	completions, err := verification.New(bridge.LabelRoot()).VerifiedCodes(bcid, obd)
	if err != nil || len(completions) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"synced":  0,
			"total":   0,
			"message": "no verified labels to sync",
		})
		return
	}

	forwardPayload := map[string]interface{}{
		"OBD":         obd,
		"BCID":        bcid,
		"completions": completions,
	}

	logx.Infof("CompleteBatch: -> SERVER JnJConfirmCompletion: obd=%s bcid=%s completions=%d", obd, bcid, len(completions))
	respBody, statusCode, fErr := forward(w, "JnJConfirmCompletion", forwardPayload)
	if fErr != nil {
		return
	}

	var serverResp map[string]interface{}
	ok := false
	if json.Unmarshal(respBody, &serverResp) == nil {
		if s, _ := serverResp["success"].(bool); s {
			ok = true
		}
	}

	if ok {
		if err := os.RemoveAll(dir); err != nil {
			logx.Errorf("CompleteBatch: remove batch directory: %v", err)
		}
	}

	resp := map[string]interface{}{
		"success": ok,
		"synced":  len(completions),
		"total":   len(completions),
	}
	if ok {
		resp["message"] = "all verified labels synced"
	} else {
		resp["server_response"] = serverResp
		if msg, _ := serverResp["message"].(string); msg != "" {
			resp["message"] = msg
		} else {
			resp["message"] = "sync failed, try again"
		}
	}

	writeJSON(w, statusOrOK(statusCode), resp)
}

func Batches(w http.ResponseWriter, r *http.Request) {
	items, err := batches.List(bridge.LabelRoot())
	if err != nil {
		errResp(w, http.StatusInternalServerError, fmt.Sprintf("list batches: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"batches": items})
}

func BatchDetail(w http.ResponseWriter, r *http.Request) {
	obd := r.URL.Query().Get("obd")
	bcid := r.URL.Query().Get("bcid")
	if obd == "" || bcid == "" {
		errResp(w, http.StatusBadRequest, "obd and bcid are required")
		return
	}
	details, err := batches.Details(bridge.LabelRoot(), obd, bcid)
	if err != nil {
		errResp(w, http.StatusNotFound, fmt.Sprintf("batch detail unavailable: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"obd": obd, "bcid": bcid, "details": details})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		logx.Errorf("write response error: %v", err)
	}
}

func errResp(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]interface{}{"success": false, "message": msg})
}

func readPayload(w http.ResponseWriter, r *http.Request) map[string]interface{} {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		errResp(w, http.StatusBadRequest, "failed to read request body")
		return nil
	}
	defer r.Body.Close()

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		errResp(w, http.StatusBadRequest, "invalid JSON payload")
		return nil
	}
	return payload
}

func getOperator(payload map[string]interface{}) string {
	for _, key := range []string{"OPERATOR", "operator"} {
		if v, ok := payload[key]; ok {
			if s, ok := v.(string); ok {
				return strings.ToUpper(strings.TrimSpace(s))
			}
		}
	}
	return ""
}

func asString(payload map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := payload[k]; ok {
			s := fmt.Sprint(v)
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func pickField(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			s := fmt.Sprint(v)
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

// responseFromRemote builds a normalized {success, message} response from a
// Loftware payload, retaining extra fields from extraKeys.
func responseFromRemote(resp map[string]interface{}, extraKeys ...string) map[string]interface{} {
	success, _ := resp["success"].(bool)
	message := "request failed"
	if m, ok := resp["message"].(string); ok && m != "" {
		message = m
	}
	out := map[string]interface{}{
		"success": success,
		"message": message,
	}
	for _, k := range extraKeys {
		if v, ok := resp[k]; ok {
			out[k] = v
		}
	}
	return out
}

// --- endpoints ---

func Login(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	rawUser := asString(payload, "USER", "user")
	if rawUser == "" {
		errResp(w, http.StatusBadRequest, "USER field is required")
		return
	}

	operatorID := strings.ToUpper(strings.TrimSuffix(rawUser, "@its.jnj.com"))
	if !strings.HasSuffix(rawUser, "@its.jnj.com") {
		payload["USER"] = rawUser + "@its.jnj.com"
		logx.Infof("LOGIN: appended @its.jnj.com to USER -> %s", payload["USER"])
	}

	respBody, status, err := forward(w, "JnJLogin", payload)
	if err != nil {
		return
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(respBody, &resp); err == nil {
		if success, ok := resp["success"].(bool); ok && success {
			session.Set(operatorID, &session.Session{User: operatorID})
			logx.Infof("LOGIN: session created key=%q User=%q", operatorID, operatorID)
		}
	}

	out := responseFromRemote(resp)
	writeJSON(w, statusOrOK(status), out)
}

func Logout(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	session.Delete(operator)
	logx.Infof("LOGOUT: session removed for operator=%q", operator)
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "logged out"})
}

func SelectOBD(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("SelectOBD: session not found for operator=%q, available sessions: %v", operator, session.Keys())
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}

	payload["OPERATOR"] = sess.User
	logx.Infof("SelectOBD: override OPERATOR -> %s (from session)", sess.User)

	respBody, status, err := forward(w, "JnJSearchOBD", payload)
	if err != nil {
		return
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(respBody, &resp); err == nil {
		if success, ok := resp["success"].(bool); ok && success {
			sess.Workstation = asString(payload, "WKST", "wkst")
			sess.OBD = asString(payload, "OBD", "obd")
			session.Set(operator, sess)
			logx.Infof("SelectOBD: session updated WKST=%s OBD=%s for operator=%s", sess.Workstation, sess.OBD, operator)
		}
	}

	out := responseFromRemote(resp)
	writeJSON(w, statusOrOK(status), out)
}

func PrintSample(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("PrintSample: session not found for operator=%q, available sessions: %v", operator, session.Keys())
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}

	if sess.Workstation != "" {
		payload["WKST"] = sess.Workstation
	}
	if sess.OBD != "" {
		payload["OBD"] = sess.OBD
	}
	payload["OPERATOR"] = sess.User
	logx.Infof("PrintSample: WKST=%s OBD=%s OPERATOR=%s", sess.Workstation, sess.OBD, sess.User)

	respBody, status, err := forward(w, "JnJGetSampleLabel", payload)
	if err != nil {
		return
	}

	var resp map[string]interface{}
	success := false
	if err := json.Unmarshal(respBody, &resp); err == nil {
		if s, ok := resp["success"].(bool); ok && s {
			success = true
			zpl, _ := resp["printstream"].(string)
			if zpl != "" {
				printerAddr := bridge.PrinterAddress(sess.Workstation)
				if printerAddr != "" {
					if pErr := printer.SendToPrinter(printerAddr, []byte(zpl)); pErr != nil {
						logx.Errorf("PrintSample: print error: %v", pErr)
					}
				} else {
					logx.Warnf("PrintSample: no printer configured for workstation %q", sess.Workstation)
				}
			}
		}
	}

	if status >= 400 {
		logx.Errorf("PrintSample: remote returned status=%d body=%s", status, string(respBody))
	}

	if success {
		writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "sample label printed"})
	} else {
		writeJSON(w, http.StatusOK, map[string]interface{}{"success": false, "message": "sample label print failed"})
	}
}

func ConfirmSample(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}

	sess.SampleConfirmed = true
	session.Set(operator, sess)
	logx.Infof("ConfirmSample: sample confirmed for operator=%s OBD=%s", operator, sess.OBD)

	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "sample print confirmed"})
}

func ClearLine(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("ClearLine: session not found for operator=%q, available sessions: %v", operator, session.Keys())
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}

	if sess.Workstation != "" {
		payload["WKST"] = sess.Workstation
	}
	if sess.OBD != "" {
		payload["OBD"] = sess.OBD
	}
	payload["OPERATOR"] = sess.User
	logx.Infof("ClearLine: injected WKST=%s OBD=%s OPERATOR=%s from session", sess.Workstation, sess.OBD, sess.User)

	respBody, status, err := forward(w, "JnJConfirmClearance", payload)
	if err != nil {
		return
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(respBody, &resp); err == nil {
		if success, ok := resp["success"].(bool); ok && success {
			clearID := pickField(resp, "clear_id", "CLEAR_ID", "clearId")
			sess.ClearID = clearID
			session.Set(operator, sess)
			logx.Infof("ClearLine: session updated clear_id=%s for operator=%s", clearID, operator)
		}
	}

	out := responseFromRemote(resp, "clear_id")
	writeJSON(w, statusOrOK(status), out)
}

func PreparePrint(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("PreparePrint: session not found for operator=%q, available sessions: %v", operator, session.Keys())
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}

	updated := *sess
	if wkst := asString(payload, "WKST", "wkst"); wkst != "" {
		updated.Workstation = wkst
	}
	if obd := asString(payload, "OBD", "obd"); obd != "" {
		updated.OBD = obd
	}
	payload["WKST"] = updated.Workstation
	payload["OBD"] = updated.OBD
	payload["OPERATOR"] = updated.User
	logx.Infof("PreparePrint: updated session WKST=%s OBD=%s OPERATOR=%s from payload", updated.Workstation, updated.OBD, updated.User)

	respBody, status, err := forward(w, "JnJGenerateLabels", payload)
	if err != nil {
		return
	}

	var resp map[string]interface{}
	success := false
	bcid := ""
	if err := json.Unmarshal(respBody, &resp); err == nil {
		if s, ok := resp["success"].(bool); ok && s {
			success = true
			mat := pickField(resp, "MAT", "material_no")
			lot := pickField(resp, "LOT", "lot", "batch_no")
			qty := asString(payload, "QTY", "qty")
			bcid = pickField(resp, "bcid", "BCID", "batchCardID")
			downloadURL := pickField(resp, "download_url", "downloadUrl")
			if bcid == "" || downloadURL == "" {
				writeJSON(w, http.StatusBadGateway, map[string]interface{}{"success": false, "message": "print response missing BCID or download URL"})
				return
			}
			remote, configured := bridge.RemoteServerConfig()
			if !configured {
				errResp(w, http.StatusInternalServerError, "IPC bridge is not configured")
				return
			}
			resolvedURL, resolveErr := downloader.ResolveURL(remote.URL, downloadURL)
			if resolveErr != nil {
				writeJSON(w, http.StatusBadGateway, map[string]interface{}{"success": false, "message": resolveErr.Error()})
				return
			}
			manifest, downloadErr := downloader.New(remote, bridge.LabelRoot()).Download(r.Context(), resolvedURL, updated.OBD, bcid)
			if downloadErr != nil {
				logx.Errorf("PreparePrint: download error: %v", downloadErr)
				writeJSON(w, http.StatusBadGateway, map[string]interface{}{"success": false, "message": fmt.Sprintf("label download failed: %v", downloadErr)})
				return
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
				writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"success": false, "message": fmt.Sprintf("batch manifest failed: %v", err)})
				return
			}
			session.Set(operator, &updated)
			logx.Infof("PreparePrint: downloaded %d files to %s", len(manifest.Files), manifest.Directory)
			logx.Infof("PreparePrint: session updated WKST=%s OBD=%s BCID=%s MAT=%s LOT=%s QTY=%s for operator=%s",
				updated.Workstation, updated.OBD, bcid, mat, lot, qty, operator)
		}
	}

	if status >= 400 {
		logx.Errorf("PreparePrint: remote returned status=%d body=%s", status, string(respBody))
	}

	if success {
		writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "print prepared", "bcid": bcid})
	} else {
		writeJSON(w, http.StatusOK, map[string]interface{}{"success": false, "message": "print prep failed, try again"})
	}
}

func PrepareVerify(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("PrepareVerify: session not found for operator=%q", operator)
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}

	updated := *sess
	if obd := asString(payload, "OBD", "obd"); obd != "" {
		updated.OBD = obd
	}
	if bcid := asString(payload, "BCID", "bcid"); bcid != "" {
		updated.BCID = bcid
	}
	if mat := asString(payload, "MAT", "mat"); mat != "" {
		updated.Material = mat
	}
	if lot := asString(payload, "LOT", "lot"); lot != "" {
		updated.Lot = lot
	}

	if updated.OBD == "" || updated.BCID == "" {
		errResp(w, http.StatusBadRequest, "no active print batch found, run PreparePrint first")
		return
	}
	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, updated.OBD, updated.BCID, updated.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		errResp(w, http.StatusNotFound, "label code file not found")
		return
	}
	if err := verification.New(root).Prepare(updated.BCID, updated.OBD, updated.Material, updated.Lot, codes); err != nil {
		errResp(w, http.StatusInternalServerError, err.Error())
		return
	}
	session.Set(operator, &updated)
	logx.Infof("PrepareVerify: loaded %d label codes for BCID=%s OBD=%s operator=%s", len(codes), updated.BCID, updated.OBD, operator)

	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": fmt.Sprintf("prepared %d label codes for verification", len(codes))})
}

func VerifyLabel(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("VerifyLabel: session not found for operator=%q", operator)
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}
	if sess.OBD == "" || sess.BCID == "" {
		errResp(w, http.StatusBadRequest, "no active print batch found")
		return
	}

	input, err := json.Marshal(payload)
	if err != nil {
		errResp(w, http.StatusBadRequest, "invalid verification input")
		return
	}
	logx.Infof("IPCVerifyCalled %s", string(input))
	bc2d := asString(payload, "BC2D", "bc2d")
	if bc2d == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"success": false, "message": "no label code read"})
		return
	}
	if err := verification.New(bridge.LabelRoot()).Verify(sess.BCID, sess.OBD, bc2d); err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "label verification accepted",
	})
}

func LabelApplied(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("LabelApplied: session not found for operator=%q", operator)
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}
	if sess.OBD == "" || sess.BCID == "" {
		errResp(w, http.StatusBadRequest, "no active print batch found")
		return
	}

	labelCode := asString(payload, "LABEL_CODE", "labelCode", "BC2D")
	input, _ := json.Marshal(payload)
	logx.Infof("IPCLabelApplied %s", string(input))
	if labelCode == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"message": "no label code provided",
		})
		return
	}

	if err := verification.New(bridge.LabelRoot()).ApplyLabel(sess.BCID, sess.OBD, labelCode); err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "label apply recorded",
	})
}

func PrintRequest(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	operator := getOperator(payload)
	if operator == "" {
		errResp(w, http.StatusBadRequest, "OPERATOR field is required")
		return
	}

	sess := session.Get(operator)
	if sess == nil {
		logx.Errorf("PrintRequest: session not found for operator=%q", operator)
		errResp(w, http.StatusUnauthorized, "session not found, please login first")
		return
	}
	if sess.OBD == "" || sess.BCID == "" {
		errResp(w, http.StatusBadRequest, "no active print batch found, run PreparePrint first")
		return
	}
	if bcid := asString(payload, "BCID", "bcid"); bcid != "" && bcid != sess.BCID {
		errResp(w, http.StatusConflict, "session/batch mismatch")
		return
	}

	flag := 0
	if raw := asString(payload, "FLAG", "flag"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			errResp(w, http.StatusBadRequest, "FLAG must be an integer")
			return
		}
		flag = parsed
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, sess.OBD, sess.BCID, sess.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		errResp(w, http.StatusNotFound, "label code file not found")
		return
	}
	labelsTotal := len(codes)
	if labelsTotal == 0 {
		errResp(w, http.StatusInternalServerError, "no label codes found for batch")
		return
	}

	store := verification.New(root)
	seq := store.CurrentSeq(sess.BCID)
	if flag >= 1 {
		seq++
	}
	if seq < 1 {
		seq = 1
	}

	if seq > labelsTotal {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"success":       true,
			"message":       "batch already complete",
			"seq":           labelsTotal,
			"labelCode":     "",
			"labelsPrinted": labelsTotal,
			"labelsTotal":   labelsTotal,
			"complete":      true,
		})
		return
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
	logx.Infof("PrintRequest: BCID=%s OBD=%s seq=%d/%d labelCode=%s operator=%s", sess.BCID, sess.OBD, seq, labelsTotal, labelCode, operator)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success":       true,
		"message":       fmt.Sprintf("print job sent to WS %s", sess.Workstation),
		"seq":           seq,
		"labelCode":     labelCode,
		"labelsPrinted": seq,
		"labelsTotal":   labelsTotal,
		"complete":      seq >= labelsTotal,
	})
}

// --- helpers that touch bridge/config ---

// forward marshals payload, sends it via the bridge, and on transport errors
// writes a 502 response and returns an error so the caller aborts.
func forward(w http.ResponseWriter, endpoint string, payload map[string]interface{}) ([]byte, int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		errResp(w, http.StatusInternalServerError, "failed to process request")
		return nil, 0, err
	}
	logx.Infof("%s: -> SERVER: %s", endpoint, bridge.MaskSensitive(body))
	respBody, status, err := bridge.Forward(endpoint, body)
	if err != nil {
		logx.Errorf("%s: failed to reach remote server: %v", endpoint, err)
		errResp(w, http.StatusBadGateway, "failed to reach remote server")
		return nil, 0, err
	}
	logx.Infof("%s: <- SERVER: status=%d %s", endpoint, status, string(respBody))
	return respBody, status, nil
}

func statusOrOK(status int) int {
	if status == 0 {
		return http.StatusOK
	}
	return status
}
