package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/ipc-server/internal/session"
)

type auditResponseWriter struct {
	http.ResponseWriter
	body   bytes.Buffer
	status int
}

func (w *auditResponseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *auditResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.body.Write(p)
	return w.ResponseWriter.Write(p)
}

func responseSuccess(status int, body []byte) bool {
	success := status >= 200 && status < 300
	var payload map[string]interface{}
	if json.Unmarshal(body, &payload) == nil {
		if value, ok := payload["success"].(bool); ok {
			return value
		}
	}
	return success
}

func auditIPC(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		started := time.Now()
		correlation := "ipc-" + strings.ReplaceAll(started.Format("20060102150405.000000000"), ".", "")
		plcID, operator := auditRequestIdentity(body)
		if operator == "" {
			if sess := session.Get(plcID); sess != nil {
				operator = sess.Operator
			}
		}
		eventType := "PLC_REQUEST"
		if r.URL.Path == "/ipc/IPCAcknowledgeCompletion" {
			eventType = "M2_ACK_COMPLETION"
		}
		audit.Record(audit.Input{EventType: eventType, Direction: "INBOUND", Source: "PLC", PLCID: plcID, Operator: operator, Endpoint: r.URL.Path, CorrelationID: correlation, RequestData: body, Details: "IPC request received"})
		rw := &auditResponseWriter{ResponseWriter: w}
		next.ServeHTTP(rw, r)
		audit.Record(audit.Input{EventType: "PLC_RESPONSE", Direction: "OUTBOUND", Source: "IPC", PLCID: plcID, Operator: operator, Endpoint: r.URL.Path, CorrelationID: correlation, ResponseData: rw.body.Bytes(), HTTPStatus: rw.status, Success: responseSuccess(rw.status, rw.body.Bytes()), Details: "IPC response sent"})
	})
}

func auditRequestIdentity(body []byte) (string, string) {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", ""
	}
	plc, _ := payload["PLCID"].(string)
	if plc == "" {
		plc, _ = payload["plcId"].(string)
	}
	user, _ := payload["USER"].(string)
	return plc, user
}
