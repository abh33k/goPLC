package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/abheek/goPLC/ipc-server/internal/batches"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
)

func Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok"})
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

func Login(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	rawUser := asString(payload, "USER", "user")
	req := ipccore.Request{
		PLCID:    asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		User:     rawUser,
		Password: asString(payload, "PSWD", "pswd", "password"),
	}
	res := core.Login(req)
	writeResult(w, res)
}

func Logout(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		BCID:  asString(payload, "BCID", "bcid"),
	}
	res := core.Logout(req)
	writeResult(w, res)
}

func AcknowledgeCompletion(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}
	res := core.AcknowledgeCompletion(ipccore.Request{PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid")})
	writeResult(w, res)
}

func SelectOBD(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		OBD:   asString(payload, "OBD", "obd"),
		WKST:  asString(payload, "WKST", "wkst"),
	}
	res := core.SelectOBD(req)
	writeResult(w, res)
}

func PrintSample(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		BC2D:  asString(payload, "BC2D", "bc2d", "labelCode", "label_code"),
	}
	res := core.PrintSample(req)
	writeResult(w, res)
}

func ConfirmSample(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
	}
	res := core.ConfirmSample(req)
	writeResult(w, res)
}

func ClearLine(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
	}
	res := core.ClearLine(req)
	writeResult(w, res)
}

func PreparePrint(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		Context: r.Context(),
		PLCID:   asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		MAT:     asString(payload, "MAT", "mat"),
		LOT:     asString(payload, "LOT", "lot"),
		QTY:     asString(payload, "QTY", "qty"),
	}
	res := core.PreparePrint(req)
	writeResult(w, res)
}

func PrintRequest(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	rawFlag := asString(payload, "FLAG", "flag")
	flag := 0
	if rawFlag != "" {
		var err error
		flag, err = strconv.Atoi(rawFlag)
		if err != nil {
			errResp(w, http.StatusBadRequest, "FLAG must be an integer")
			return
		}
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		Flag:  flag,
	}
	res := core.PrintRequest(req)
	writeResult(w, res)
}

func LabelApplied(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		BC2D:  asString(payload, "BC2D", "bc2d", "labelCode", "label_code"),
	}
	res := core.LabelApplied(req)
	writeResult(w, res)
}

func VerifyLabel(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		BC2D:  asString(payload, "BC2D", "bc2d"),
	}
	res := core.VerifyLabel(req)
	writeResult(w, res)
}

func ResumeBatch(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		BCID:  asString(payload, "BCID", "bcid"),
	}
	res := core.ResumeBatch(req)
	writeResult(w, res)
}

func IncompleteBatches(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		PLCID: asString(payload, "PLCID", "plcId", "plc_id", "plcid"),
		BCID:  asString(payload, "BCID", "bcid"),
	}
	res := core.ListIncompleteBatches(req)
	writeResult(w, res)
}

func CompleteBatch(w http.ResponseWriter, r *http.Request) {
	payload := readPayload(w, r)
	if payload == nil {
		return
	}

	req := ipccore.Request{
		OBD:  asString(payload, "OBD", "obd"),
		BCID: asString(payload, "BCID", "bcid"),
	}
	res := core.CompleteBatch(req)
	writeResult(w, res)
}
