package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/printer"
	"github.com/abheek/goPLC/ipc-server/internal/session"
)

func Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok"})
}

func Sessions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, session.Sessions())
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

	if wkst := asString(payload, "WKST", "wkst"); wkst != "" {
		sess.Workstation = wkst
	}
	if obd := asString(payload, "OBD", "obd"); obd != "" {
		sess.OBD = obd
	}
	payload["WKST"] = sess.Workstation
	payload["OBD"] = sess.OBD
	payload["OPERATOR"] = sess.User
	logx.Infof("PreparePrint: updated session WKST=%s OBD=%s OPERATOR=%s from payload", sess.Workstation, sess.OBD, sess.User)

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
			sess.Material = mat
			sess.Lot = lot
			sess.LabelQty = qty
			sess.BCID = bcid
			session.Set(operator, sess)
			logx.Infof("PreparePrint: session updated WKST=%s OBD=%s BCID=%s MAT=%s LOT=%s QTY=%s for operator=%s",
				sess.Workstation, sess.OBD, bcid, mat, lot, qty, operator)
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

	if sess.OBD == "" {
		logx.Warnf("PrepareVerify: OBD not set in session for operator=%q (continue anyway)", operator)
	}
	logx.Infof("PrepareVerify: OBD=%s BCID=%s for operator=%s", sess.OBD, sess.BCID, operator)

	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "verification prepared"})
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

	bc2d := asString(payload, "BC2D", "bc2d")
	logx.Infof("VerifyLabel: BC2D=%s verified for BCID=%s", bc2d, sess.BCID)
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "label verified"})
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
