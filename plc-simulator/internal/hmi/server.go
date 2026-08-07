package hmi

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/manager"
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

type Server struct {
	mgr      *manager.Manager
	port     int
	webRoot  string
	clients  map[*connWriter]bool
	upgrader websocket.Upgrader
	mu       sync.RWMutex
	stopChan chan struct{}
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

type BroadcastMessage struct {
	PLC1 *PLCResponse `json:"PLC1"`
	PLC2 *PLCResponse `json:"PLC2"`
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
		stopChan: make(chan struct{}),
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

	go func() {
		if err := http.ListenAndServe(addr, nil); err != nil && err != http.ErrServerClosed {
			log.Printf("HMI server error: %v", err)
		}
	}()

	return nil
}

func (s *Server) Stop() {
	close(s.stopChan)
	log.Println("HMI server stopped")
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	indexFile := filepath.Join(s.webRoot, "plc-simulator", "web", "static", "index.html")
	http.ServeFile(w, r, indexFile)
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

	msg := s.getStateUpdate()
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
	// Stream often enough for the browser to interpolate continuous conveyor
	// motion without making the animation depend on sparse half-second frames.
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			msg := s.getStateUpdate()
			respBytes, _ := json.Marshal(msg)
			if err := cw.WriteMessage(websocket.TextMessage, respBytes); err != nil {
				return
			}
		case <-s.stopChan:
			return
		}
	}
}

func (s *Server) getStateUpdate() BroadcastMessage {
	msg := BroadcastMessage{}

	m1 := s.mgr.GetM1()
	m2 := s.mgr.GetM2()

	if m1 != nil {
		msg.PLC1 = &PLCResponse{
			Success: true,
			PLC:     "PLC1",
			State:   m1.GetCurrentState(),
			Data:    m1.GetSnapshot(),
		}
	}

	if m2 != nil {
		msg.PLC2 = &PLCResponse{
			Success: true,
			PLC:     "PLC2",
			State:   m2.GetCurrentState(),
			Data:    m2.GetSnapshot(),
		}
	}

	return msg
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
		if err := s.mgr.HandleResetSystem(); err != nil {
			return PLCResponse{Success: false, PLC: msg.PLC, Error: err.Error()}
		}
		return PLCResponse{Success: true, PLC: msg.PLC, State: s.stateFor(msg.PLC)}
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
	msg := s.getStateUpdate()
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
