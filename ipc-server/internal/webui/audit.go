package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
)

func Audit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAuthJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"success": false, "message": "method not allowed"})
		return
	}
	if audit.StoreInstance() == nil {
		writeAuthJSON(w, http.StatusServiceUnavailable, map[string]interface{}{"success": false, "message": "audit store unavailable"})
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before_id"), 10, 64)
	entries, more, err := audit.StoreInstance().List(before, 500, r.URL.Query().Get("from"), r.URL.Query().Get("to"), r.URL.Query().Get("event_type"), r.URL.Query().Get("plc_id"))
	if err != nil {
		writeAuthJSON(w, http.StatusInternalServerError, map[string]interface{}{"success": false, "message": err.Error()})
		return
	}
	var next int64
	if more && len(entries) > 0 {
		next = entries[len(entries)-1].ID
	}
	writeAuthJSON(w, http.StatusOK, map[string]interface{}{"entries": entries, "has_more": more, "next_before_id": next})
}

func AuditExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAuthJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"success": false, "message": "method not allowed"})
		return
	}
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if !validDateRange(from, to) {
		writeAuthJSON(w, http.StatusBadRequest, map[string]interface{}{"success": false, "message": "from and to must be valid dates"})
		return
	}
	if audit.StoreInstance() == nil {
		writeAuthJSON(w, http.StatusServiceUnavailable, map[string]interface{}{"success": false, "message": "audit store unavailable"})
		return
	}
	loc, _ := time.LoadLocation("Asia/Singapore")
	name := "ipc_audit_" + time.Now().In(loc).Format("2006-01-02") + ".alog"
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	fmt.Fprintf(w, "IPC AUDIT LOG\nTimezone: Asia/Singapore\nFrom: %s\nTo: %s\n\n", from, to)
	if err := audit.Export(w, 0, from, to, r.URL.Query().Get("event_type"), r.URL.Query().Get("plc_id")); err != nil {
		return
	}
	if sess, ok := dashboardSessions.session(r); ok {
		audit.Record(audit.Input{EventType: "EXPORT", Direction: "INTERNAL", Source: "DASHBOARD", Operator: sess.Operator, Endpoint: "/api/audit/export", Success: true, Details: from + " to " + to})
	}
}

func AuditDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAuthJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"success": false, "message": "method not allowed"})
		return
	}
	if audit.StoreInstance() == nil {
		writeAuthJSON(w, http.StatusServiceUnavailable, map[string]interface{}{"success": false, "message": "audit store unavailable"})
		return
	}
	var payload struct {
		From   string `json:"from"`
		To     string `json:"to"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !validDateRange(payload.From, payload.To) || payload.Reason == "" {
		writeAuthJSON(w, http.StatusBadRequest, map[string]interface{}{"success": false, "message": "from, to, and reason are required"})
		return
	}
	sess, _ := dashboardSessions.session(r)
	count, err := audit.StoreInstance().SoftDelete(payload.From, payload.To, sess.Operator, payload.Reason)
	if err != nil {
		writeAuthJSON(w, http.StatusInternalServerError, map[string]interface{}{"success": false, "message": err.Error()})
		return
	}
	audit.Record(audit.Input{EventType: "DELETE", Direction: "INTERNAL", Source: "DASHBOARD", Operator: sess.Operator, Endpoint: "/api/audit/delete", Success: true, Details: fmt.Sprintf("soft deleted %d records: %s to %s; reason=%s", count, payload.From, payload.To, payload.Reason)})
	writeAuthJSON(w, http.StatusOK, map[string]interface{}{"success": true, "deleted": count})
}

func validDateRange(from, to string) bool {
	if from == "" || to == "" {
		return false
	}
	f, ferr := time.Parse("2006-01-02", from)
	t, terr := time.Parse("2006-01-02", to)
	return ferr == nil && terr == nil && !t.Before(f)
}
