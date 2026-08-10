package manager

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/plc-simulator/internal/opcua"
)

// plcSpec records the configuration an engine was added with so RestartAll can
// recreate both simulated PLCs as a fresh boot.
type plcSpec struct {
	id         string
	mailboxID  string
	engineType engine.EngineType
	port       int
}

type Manager struct {
	mu       sync.RWMutex
	engines  map[string]*engine.Engine
	servers  map[string]*opcua.Server
	m1       *engine.Engine
	m2       *engine.Engine
	specs    []plcSpec
	stopChan chan struct{}
}

func NewManager() *Manager {
	return &Manager{
		engines:  make(map[string]*engine.Engine),
		servers:  make(map[string]*opcua.Server),
		stopChan: make(chan struct{}),
	}
}

func (m *Manager) AddPLC(id string, engineType engine.EngineType, port int) *engine.Engine {
	var et engine.EngineType
	if engineType == engine.EngineTypePLC2 {
		et = engine.EngineTypePLC2
	} else {
		et = engine.EngineTypePLC1
	}

	mailboxID := "plc.M2"
	if et == engine.EngineTypePLC1 {
		mailboxID = "plc.M1"
	}

	eng := engine.NewEngine(id, et, 100)
	m.engines[id] = eng

	cfg := opcua.Config{Port: port, PLCID: mailboxID}
	srv := opcua.NewServer(eng, cfg)
	m.servers[mailboxID] = srv

	m.specs = append(m.specs, plcSpec{id: id, mailboxID: mailboxID, engineType: et, port: port})

	if et == engine.EngineTypePLC1 {
		m.m1 = eng
	} else {
		m.m2 = eng
	}

	// Both simulated PLCs drive their IPC through their own OPC UA mailbox so
	// login (and future ops) is independent of the IPC server's HTTP port.
	m.wireMailboxIPC(eng)

	return eng
}

// wireMailboxIPC routes the engine's IPC calls through the OPC UA mailbox with
// the HTTP IPC server as fallback for operations not yet mailbox-backed.
func (m *Manager) wireMailboxIPC(eng *engine.Engine) {
	eng.SetIPCProvider(opcua.NewMailboxIPC(m.serverFor, engine.NewHTTPIPCProvider()))
}

// serverFor resolves a mailbox ID (plc.M1/plc.M2) to its OPC UA server.
func (m *Manager) serverFor(mailboxID string) *opcua.Server {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.servers[mailboxID]
}

func (m *Manager) SetupInterlocking() {
	if m.m1 != nil && m.m2 != nil {
		m.m1.SetM2Engine(m.m2)
		m.m2.SetVerificationCallback(m.m1.ApplyVerificationResult)
	}
}

func (m *Manager) GetEngine(plcID string) *engine.Engine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.engines[plcID]
}

func (m *Manager) GetAllEngines() map[string]*engine.Engine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]*engine.Engine)
	for k, v := range m.engines {
		result[k] = v
	}
	return result
}

func (m *Manager) GetM1() *engine.Engine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.m1
}

func (m *Manager) GetM2() *engine.Engine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.m2
}

func (m *Manager) StartAll() error {
	for id, eng := range m.engines {
		eng.Start()
		log.Printf("[%s] Engine started", id)
	}

	for id, srv := range m.servers {
		if err := srv.Start(); err != nil {
			return fmt.Errorf("failed to start server %s: %w", id, err)
		}
		log.Printf("[%s] OPC UA server started", srv.PLCID())
	}

	return nil
}

func (m *Manager) StopAll() {
	close(m.stopChan)
	for _, srv := range m.servers {
		srv.Stop()
		log.Printf("[%s] OPC UA server stopped", srv.PLCID())
	}
	for id, eng := range m.engines {
		eng.Stop()
		log.Printf("[%s] Engine stopped", id)
	}
}

// RestartAll powers both simulated PLCs down and back up as a fresh boot:
// engines and OPC-UA TCP servers are rebuilt from the recorded specs, and the
// interlock wiring is re-established. New engine/server instances are required
// because both Stop() methods close a stopChan that Start() would otherwise
// observe as already closed. The HMI (a separate layer) stays up across the
// restart.
func (m *Manager) RestartAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.specs) == 0 {
		return fmt.Errorf("no PLCs configured")
	}

	for _, srv := range m.servers {
		srv.Stop()
		log.Printf("[%s] OPC UA server stopped", srv.PLCID())
	}
	for id, eng := range m.engines {
		eng.Stop()
		log.Printf("[%s] Engine stopped", id)
	}

	m.engines = make(map[string]*engine.Engine)
	m.servers = make(map[string]*opcua.Server)
	m.m1 = nil
	m.m2 = nil

	for _, spec := range m.specs {
		m.AddPLC(spec.id, spec.engineType, spec.port)
	}
	m.SetupInterlocking()

	return m.StartAll()
}

func (m *Manager) HandleCycleStart(cycleTimeMs int32) error {
	if m.m1 == nil || m.m2 == nil {
		return fmt.Errorf("both M1 and M2 engines must be configured")
	}

	if err := m.m1.StartCycle(cycleTimeMs); err != nil {
		return fmt.Errorf("M1 start cycle failed: %w", err)
	}

	if err := m.m2.StartMirrorCycle(); err != nil {
		return fmt.Errorf("M2 start cycle failed: %w", err)
	}

	return nil
}

func (m *Manager) HandleRunSameOBD() error {
	if m.m1 == nil {
		return fmt.Errorf("M1 engine must be configured")
	}

	if err := m.m1.RunSameOBD(); err != nil {
		return fmt.Errorf("M1 run same OBD failed: %w", err)
	}
	return nil
}

func (m *Manager) HandleRunNewOBD() error {
	if m.m1 == nil {
		return fmt.Errorf("M1 engine must be configured")
	}

	if err := m.m1.RunNewOBD(); err != nil {
		return fmt.Errorf("M1 run new OBD failed: %w", err)
	}
	return nil
}

// HandleEmergencyStop halts both engines and cells atomically. EmergencyStop
// is idempotent, so engines not mid-cycle are left untouched.
func (m *Manager) HandleEmergencyStop() error {
	if m.m1 == nil || m.m2 == nil {
		return fmt.Errorf("both M1 and M2 engines must be configured")
	}

	if err := m.m1.EmergencyStop(); err != nil {
		return fmt.Errorf("M1 emergency stop failed: %w", err)
	}
	if err := m.m2.EmergencyStop(); err != nil {
		return fmt.Errorf("M2 emergency stop failed: %w", err)
	}
	return nil
}

// HandleResetSystem restores both engines to PREPARED after a fault. M1's
// retained batch is re-synced to M2 so the line is ready to re-run.
func (m *Manager) HandleResetSystem() error {
	if m.m1 == nil || m.m2 == nil {
		return fmt.Errorf("both M1 and M2 engines must be configured")
	}

	if err := m.m1.ResetSystem(); err != nil {
		return fmt.Errorf("M1 reset system failed: %w", err)
	}
	if err := m.m2.ResetSystem(); err != nil {
		return fmt.Errorf("M2 reset system failed: %w", err)
	}

	if m.m1.GetCurrentState() == "PREPARED" {
		m.m2.SyncBatch(m.m1.GetState().Batch)
		m.m2.SyncExecuteStats(0, 0, 0, 0)
	}
	return nil
}

func (m *Manager) StartPeriodicUpdates(interval time.Duration, callback func(string, map[string]interface{})) {
	ticker := time.NewTicker(interval)
	go func() {
		for {
			select {
			case <-ticker.C:
				for id, eng := range m.engines {
					state := eng.GetCurrentState()
					data := map[string]interface{}{
						"plcID": id,
						"state": state,
						"data":  eng.GetState().GetSnapshot(),
					}
					go callback(id, data)
				}
			case <-m.stopChan:
				ticker.Stop()
				return
			}
		}
	}()
}
