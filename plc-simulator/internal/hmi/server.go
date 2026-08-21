package hmi

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/manager"
	"github.com/abheek/goPLC/shared/types"
	"github.com/abheek/goPLC/shared/version"
	"github.com/gorilla/websocket"
)

type connWriter struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (cw *connWriter) WriteMessage(msgType int, data []byte) error {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	return cw.conn.WriteMessage(msgType, data)
}

// UpdateMessage is the discriminated message pushed over the WebSocket.
// Type is one of "panel" (operator panels, 200ms), "cell" (animation, 50ms),
// "event" (fault changes, pushed immediately), or "restart" (a PLC restart
// just occurred; clients should reset to IDLE).
type UpdateMessage struct {
	Type string       `json:"type"`
	PLC1 *PLCResponse `json:"PLC1,omitempty"`
	PLC2 *PLCResponse `json:"PLC2,omitempty"`
}

type Server struct {
	mgr          *manager.Manager
	port         int
	webRoot      string
	clients      map[*connWriter]bool
	upgrader     websocket.Upgrader
	mu           sync.RWMutex
	stopChan     chan struct{}
	evtMu        sync.Mutex
	faultSignals map[string]string
}

type HMIMessage struct {
	PLC    string                 `json:"plc"`
	Action string                 `json:"action"`
	Data   map[string]interface{} `json:"data,omitempty"`
}

type PLCResponse struct {
	Success bool                   `json:"success"`
	PLC     string                 `json:"plc"`
	State   string                 `json:"state"`
	Data    map[string]interface{} `json:"data,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

func NewServer(mgr *manager.Manager, port int, webRoot string) *Server {
	if webRoot == "" {
		webRoot = "."
	}
	return &Server{
		mgr:     mgr,
		port:    port,
		webRoot: webRoot,
		clients: make(map[*connWriter]bool),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true
			},
		},
		stopChan:     make(chan struct{}),
		faultSignals: make(map[string]string),
	}
}

func (s *Server) Start() error {
	http.HandleFunc("/", s.handleIndex)
	http.HandleFunc("/ws", s.handleWebSocket)
	http.HandleFunc("/api/status", s.handleStatus)
	http.HandleFunc("/api/action", s.handleAction)

	staticDir := filepath.Join(s.webRoot, "plc-simulator", "web", "static")
	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir))))

	addr := fmt.Sprintf(":%d", s.port)
	log.Printf("HMI server starting on http://localhost%s", addr)

	// Wire engine updates to the event channel so fault changes are pushed to
	// clients immediately instead of waiting for the next panel frame.
	s.registerFaultListeners()

	go func() {
		if err := http.ListenAndServe(addr, nil); err != nil && err != http.ErrServerClosed {
			log.Printf("HMI server error: %v", err)
		}
	}()

	return nil
}

// registerFaultListeners attaches the event-channel callback to both engines.
// It is re-invoked after a PLC restart because RestartAll rebuilds the engine
// instances.
func (s *Server) registerFaultListeners() {
	if m1 := s.mgr.GetM1(); m1 != nil {
		m1.OnUpdate(s.handleEngineUpdate)
	}
	if m2 := s.mgr.GetM2(); m2 != nil {
		m2.OnUpdate(s.handleEngineUpdate)
	}
}

func (s *Server) Stop() {
	close(s.stopChan)
	log.Println("HMI server stopped")
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	indexFile := filepath.Join(s.webRoot, "plc-simulator", "web", "static", "index.html")
	data, err := os.ReadFile(indexFile)
	if err != nil {
		http.Error(w, "index unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(strings.ReplaceAll(string(data), "__APP_VERSION__", version.String())))
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		return
	}

	cw := &connWriter{conn: conn}

	s.mu.Lock()
	s.clients[cw] = true
	s.mu.Unlock()

	log.Printf("WebSocket client connected: %s", conn.RemoteAddr())

	msg := s.getPanelUpdate()
	respBytes, _ := json.Marshal(msg)
	cw.WriteMessage(websocket.TextMessage, respBytes)

	go s.sendPeriodicUpdates(cw)
	s.handleWebSocketMessages(cw)
}

func (s *Server) handleWebSocketMessages(cw *connWriter) {
	defer func() {
		cw.conn.Close()
		s.mu.Lock()
		delete(s.clients, cw)
		s.mu.Unlock()
		log.Printf("WebSocket client disconnected: %s", cw.conn.RemoteAddr())
	}()

	for {
		_, msg, err := cw.conn.ReadMessage()
		if err != nil {
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				return
			}
			log.Printf("WebSocket read error: %v", err)
			return
		}

		var hmiMsg HMIMessage
		if err := json.Unmarshal(msg, &hmiMsg); err != nil {
			log.Printf("Invalid message format: %v", err)
			continue
		}

		plcResp := s.processAction(hmiMsg)

		respBytes, _ := json.Marshal(plcResp)
		if err := cw.WriteMessage(websocket.TextMessage, respBytes); err != nil {
			log.Printf("WebSocket write error: %v", err)
			return
		}
	}
}

func (s *Server) sendPeriodicUpdates(cw *connWriter) {
	// Animation frames stream fast enough for the browser to interpolate the
	// continuous conveyor; operator panel frames refresh at a lower rate; fault
	// changes arrive out-of-band through the event channel.
	cellTicker := time.NewTicker(50 * time.Millisecond)
	panelTicker := time.NewTicker(200 * time.Millisecond)
	defer cellTicker.Stop()
	defer panelTicker.Stop()

	for {
		select {
		case <-cellTicker.C:
			if err := s.writeUpdate(cw, s.getCellUpdate()); err != nil {
				return
			}
		case <-panelTicker.C:
			if err := s.writeUpdate(cw, s.getPanelUpdate()); err != nil {
				return
			}
		case <-s.stopChan:
			return
		}
	}
}

func (s *Server) writeUpdate(cw *connWriter, msg UpdateMessage) error {
	respBytes, _ := json.Marshal(msg)
	return cw.WriteMessage(websocket.TextMessage, respBytes)
}

func (s *Server) getPanelUpdate() UpdateMessage {
	msg := UpdateMessage{Type: "panel"}

	m1 := s.mgr.GetM1()
	m2 := s.mgr.GetM2()

	if m1 != nil {
		msg.PLC1 = &PLCResponse{
			Success: true,
			PLC:     "PLC1",
			State:   m1.GetCurrentState(),
			Data:    m1.GetPanelSnapshot(),
		}
	}

	if m2 != nil {
		msg.PLC2 = &PLCResponse{
			Success: true,
			PLC:     "PLC2",
			State:   m2.GetCurrentState(),
			Data:    m2.GetPanelSnapshot(),
		}
	}

	return msg
}

func (s *Server) getCellUpdate() UpdateMessage {
	msg := UpdateMessage{Type: "cell"}

	if m1 := s.mgr.GetM1(); m1 != nil {
		data := m1.GetPanelSnapshot()
		data["cell"] = m1.GetCellSnapshot()
		msg.PLC1 = &PLCResponse{
			Success: true,
			PLC:     "PLC1",
			State:   m1.GetCurrentState(),
			Data:    data,
		}
	}

	return msg
}

func (s *Server) handleEngineUpdate(state string, data map[string]interface{}) {
	plcID, _ := data["plcID"].(string)
	sig := faultSignature(data)

	s.evtMu.Lock()
	if s.faultSignals[plcID] == sig {
		s.evtMu.Unlock()
		return
	}
	s.faultSignals[plcID] = sig
	s.evtMu.Unlock()

	evt := &PLCResponse{
		Success: true,
		PLC:     plcID,
		State:   state,
		Data: map[string]interface{}{
			"activeFaults": data["activeFaults"],
			"fault":        data["fault"],
			"faultType":    data["faultType"],
		},
	}
	msg := UpdateMessage{Type: "event"}
	if plcID == "PLC2" {
		msg.PLC2 = evt
	} else {
		msg.PLC1 = evt
	}
	s.broadcast(msg)
}

func (s *Server) broadcast(msg UpdateMessage) {
	respBytes, _ := json.Marshal(msg)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for cw := range s.clients {
		if err := cw.WriteMessage(websocket.TextMessage, respBytes); err != nil {
			log.Printf("WebSocket write error: %v", err)
		}
	}
}

// restartPLCs reboots both simulated PLCs to IDLE in-process and tells every
// client to reset. Engines are rebuilt, so the fault listeners and the fault
// signature cache must be refreshed before the next event can be compared.
func (s *Server) restartPLCs() error {
	if err := s.mgr.RestartAll(); err != nil {
		return err
	}

	s.registerFaultListeners()
	s.evtMu.Lock()
	s.faultSignals = make(map[string]string)
	s.evtMu.Unlock()

	s.broadcast(UpdateMessage{Type: "restart"})
	return nil
}

func (s *Server) processAction(msg HMIMessage) PLCResponse {
	// System-wide actions are handled before the per-engine lookup.
	switch msg.Action {
	case "estop":
		if err := s.mgr.HandleEmergencyStop(); err != nil {
			return PLCResponse{Success: false, PLC: msg.PLC, Error: err.Error()}
		}
		return PLCResponse{Success: true, PLC: msg.PLC, State: s.stateFor(msg.PLC)}
	case "resetSystem":
		if err := s.restartPLCs(); err != nil {
			return PLCResponse{Success: false, PLC: msg.PLC, Error: err.Error()}
		}
		return PLCResponse{Success: true, PLC: msg.PLC, State: "IDLE"}
	}

	eng := s.mgr.GetEngine(msg.PLC)
	if eng == nil {
		return PLCResponse{
			Success: false,
			PLC:     msg.PLC,
			Error:   fmt.Sprintf("Unknown PLC: %s", msg.PLC),
		}
	}

	var err error
	var state string

	switch msg.Action {
	case "login":
		username, _ := msg.Data["username"].(string)
		password, _ := msg.Data["password"].(string)
		err = eng.Login(username, password)

	case "selectOBD":
		obd, _ := msg.Data["obd"].(string)
		workstation, _ := msg.Data["workstation"].(string)
		err = eng.SelectOBD(obd, workstation)

	case "resumeBatch":
		bcid, _ := msg.Data["bcid"].(string)
		err = eng.ResumeBatch(bcid)

	case "selectResumeBatch":
		bcid, _ := msg.Data["bcid"].(string)
		err = eng.SelectResumeBatch(bcid)

	case "printSample":
		err = eng.PrintSample()

	case "confirmSample":
		err = eng.ConfirmSample()

	case "clearLine":
		err = eng.ClearLine()

	case "acknowledgeCompletion":
		err = eng.AcknowledgeCompletion()

	case "feedBox":
		err = eng.FeedBox()

	case "setAutoFeed":
		enabled, _ := msg.Data["enabled"].(bool)
		eng.SetExecuteAutoFeed(enabled)

	case "setFeedSpeed":
		if ms, ok := msg.Data["ms"].(float64); ok {
			eng.SetFeedSpeed(int(ms))
		}

	case "setPrintSpeed":
		if ms, ok := msg.Data["ms"].(float64); ok {
			eng.SetPrintSpeed(int(ms))
		}

	case "injectFault":
		device, _ := msg.Data["device"].(string)
		code, _ := msg.Data["code"].(string)
		eng.InjectFault(device, code)

	case "clearFault":
		device, _ := msg.Data["device"].(string)
		eng.ClearFault(device)

	case "clearAllFaults":
		eng.ClearAllFaults()

	case "resetError":
		err = eng.ResetError()

	case "preparePrint":
		mat, _ := msg.Data["mat"].(string)
		lot, _ := msg.Data["lot"].(string)
		quantity := int32(0)
		if q, ok := msg.Data["quantity"].(float64); ok {
			quantity = int32(q)
		}
		err = eng.PreparePrint(mat, lot, quantity)

	case "prepareVerify":
		err = eng.PrepareVerify()

	case "verifyLabel":
		bc2d, _ := msg.Data["bc2d"].(string)
		err = eng.VerifyLabel(bc2d)

	case "startCycle":
		cycleTimeMs := int32(30000)
		if ct, ok := msg.Data["cycleTimeMs"].(float64); ok {
			cycleTimeMs = int32(ct)
		}
		err = eng.StartCycle(cycleTimeMs)

	case "startBothCycles":
		cycleTimeMs := int32(30000)
		if ct, ok := msg.Data["cycleTimeMs"].(float64); ok {
			cycleTimeMs = int32(ct)
		}
		err = s.mgr.HandleCycleStart(cycleTimeMs)

	case "runSameOBD":
		err = s.mgr.HandleRunSameOBD()

	case "runNewOBD":
		err = s.mgr.HandleRunNewOBD()

	case "logout":
		err = eng.Logout()

	case "getState":
		state = eng.GetCurrentState()
		return PLCResponse{
			Success: true,
			PLC:     msg.PLC,
			State:   state,
			Data:    eng.GetState().GetSnapshot(),
		}

	default:
		return PLCResponse{
			Success: false,
			PLC:     msg.PLC,
			Error:   fmt.Sprintf("Unknown action: %s", msg.Action),
		}
	}

	if err != nil {
		return PLCResponse{
			Success: false,
			PLC:     msg.PLC,
			Error:   err.Error(),
		}
	}

	state = eng.GetCurrentState()
	return PLCResponse{
		Success: true,
		PLC:     msg.PLC,
		State:   state,
	}
}

// stateFor returns the current state name of the given PLC, or "" when unknown.
func (s *Server) stateFor(plcID string) string {
	eng := s.mgr.GetEngine(plcID)
	if eng == nil {
		return ""
	}
	return eng.GetCurrentState()
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	msg := s.getPanelUpdate()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(msg)
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var msg HMIMessage
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	resp := s.processAction(msg)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// faultSignature renders a stable string for the fault-relevant subset of a
// snapshot so the event channel only broadcasts on actual fault changes.
// State is deliberately excluded: state transitions flow through the panel
// refresh, and only fault changes should push an event.
func faultSignature(data map[string]interface{}) string {
	sig := ""
	if faults, ok := data["activeFaults"].(map[string]types.FaultState); ok {
		devices := make([]string, 0, len(faults))
		for device := range faults {
			devices = append(devices, device)
		}
		sort.Strings(devices)
		for _, device := range devices {
			fs := faults[device]
			sig += fmt.Sprintf("|%s:%s:%s", device, fs.Code, fs.Description)
		}
	}
	faultType, _ := data["faultType"].(string)
	return sig + "|ft=" + faultType
}
