package opcuaclient

import (
	"context"
	"sync"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/shared/mailbox"
)

// Manager owns one OPC UA client connection per enabled PLC and the
// cross-connection M1→M2 batch handoff. Its lifecycle spans the whole IPC
// process: Start spawns the connection goroutines and Stop cancels them.
type Manager struct {
	cfg   *config.IPCConfig
	core  *ipccore.Core
	nsURI string

	mu     sync.RWMutex
	conns  map[string]*connection
	cancel context.CancelFunc
}

// NewManager builds a Manager from the IPC config. A missing namespace falls
// back to the mailbox default.
func NewManager(cfg *config.IPCConfig) *Manager {
	nsURI := cfg.OpcUA.Namespace
	if nsURI == "" {
		nsURI = mailbox.NamespaceURI
	}
	return &Manager{
		cfg:   cfg,
		core:  ipccore.Default(),
		conns: make(map[string]*connection, len(cfg.PLCs)),
		nsURI: nsURI,
	}
}

// Start launches one connection goroutine per enabled PLC. Connections retry
// with backoff until Stop is called, so the IPC server can start before the
// PLC servers do.
func (m *Manager) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	for _, plc := range m.cfg.PLCs {
		if !plc.Enabled || plc.Endpoint == "" {
			continue
		}
		pollRate := time.Duration(plc.PollRate) * time.Millisecond
		if pollRate <= 0 {
			pollRate = 200 * time.Millisecond
		}
		conn := newConnection(m, plc.ID, plc.Endpoint, m.nsURI, pollRate)
		m.mu.Lock()
		m.conns[plc.ID] = conn
		m.mu.Unlock()
		go conn.run(ctx)
	}
	logx.Infof("opcuaclient: %d enabled PLC connection(s) started", len(m.conns))
}

// Stop cancels all connection goroutines.
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
}

// handoffToM2 mirrors the M1 session batch onto M2's IPC-owned state tags so
// the M2 PLC learns OBD/BCID/MAT/LOT/QTY without an HTTP SyncBatch round trip.
// It runs in the M1 connection's worker after a successful PreparePrint.
func (m *Manager) handoffToM2() {
	m2, ok := m.connection(mailbox.PlcM2ID)
	if !ok {
		logx.Warnf("opcuaclient: no %s connection for batch handoff", mailbox.PlcM2ID)
		return
	}
	sess := session.Get(mailbox.PlcM1ID)
	if sess == nil {
		logx.Warnf("opcuaclient: no %s session for batch handoff", mailbox.PlcM1ID)
		return
	}
	values := map[string]interface{}{
		mailbox.StOBD:  sess.OBD,
		mailbox.StBCID: sess.BCID,
		mailbox.StMAT:  sess.MAT,
		mailbox.StLOT:  sess.LOT,
		mailbox.StQty:  parseInt(sess.QTY),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m2.write(ctx, values); err != nil {
		logx.Warnf("opcuaclient: M2 batch handoff write: %v", err)
		return
	}
	logx.Infof("opcuaclient: M2 batch handoff ok (obd=%s bcid=%s)", sess.OBD, sess.BCID)
}

// connection returns the connection registered for plcID.
func (m *Manager) connection(plcID string) (*connection, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.conns[plcID]
	return c, ok
}

// ConnectionCount returns the number of registered connections (debug aid).
func (m *Manager) ConnectionCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.conns)
}

// PLCStatus describes one configured PLC's dashboard-facing connectivity.
type PLCStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	Connected bool   `json:"connected"`
}

// Status returns the connectivity snapshot for every configured PLC, ordered by
// configuration. A PLC with no active connection reports Connected=false.
func (m *Manager) Status() []PLCStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PLCStatus, 0, len(m.cfg.PLCs))
	for _, plc := range m.cfg.PLCs {
		status := PLCStatus{ID: plc.ID, Name: plc.Name, Endpoint: plc.Endpoint}
		if conn, ok := m.conns[plc.ID]; ok {
			status.Connected = conn.client() != nil
		}
		out = append(out, status)
	}
	return out
}
