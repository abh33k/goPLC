package handlers

import (
	"net/http"
	"sync/atomic"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/opcuaclient"
)

const defaultBatchRefreshSec = 5

var (
	startedAt      = time.Now()
	serverState    atomic.Value
	batchRefresh   atomic.Int64
	statusProvider atomic.Value
)

func init() {
	serverState.Store("starting")
	batchRefresh.Store(int64(defaultBatchRefreshSec))
}

// SetServerState records the IPC server lifecycle state ("starting", "running").
func SetServerState(state string) {
	serverState.Store(state)
}

// SetDashboardRefresh sets the Batch Management auto-refresh interval in
// seconds. Values <= 0 fall back to the default.
func SetDashboardRefresh(sec int) {
	if sec <= 0 {
		sec = defaultBatchRefreshSec
	}
	batchRefresh.Store(int64(sec))
}

// SetPLCStatusProvider wires the OPC UA client manager into the status handler.
func SetPLCStatusProvider(m *opcuaclient.Manager) {
	statusProvider.Store(m)
}

// Status reports server lifecycle state and per-PLC connectivity. Public so the
// unauthenticated landing page can render status before login.
func Status(w http.ResponseWriter, r *http.Request) {
	state, _ := serverState.Load().(string)
	if state == "" {
		state = "starting"
	}
	payload := map[string]interface{}{
		"status":            state,
		"started_at":        startedAt.Format(time.RFC3339),
		"batch_refresh_sec": batchRefresh.Load(),
		"plcs":              []opcuaclient.PLCStatus{},
	}
	if m, ok := statusProvider.Load().(*opcuaclient.Manager); ok && m != nil {
		payload["plcs"] = m.Status()
	}
	writeJSON(w, http.StatusOK, payload)
}
