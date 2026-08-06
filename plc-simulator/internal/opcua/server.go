package opcua

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sync"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
)

// Server implements a PLC server that responds to polling requests
type Server struct {
	engine   *engine.Engine
	listener net.Listener
	port     int
	clients  map[net.Conn]bool
	mu       sync.RWMutex
	stopChan chan struct{}
}

// Config holds server configuration
type Config struct {
	Port int
}

// Request represents an incoming request from IPC
type Request struct {
	Action string                 `json:"action"`
	Data   map[string]interface{} `json:"data,omitempty"`
}

// Response represents a response to IPC
type Response struct {
	Success bool                   `json:"success"`
	State   string                 `json:"state"`
	Data    map[string]interface{} `json:"data,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

// NewServer creates a new PLC server
func NewServer(engine *engine.Engine, cfg Config) *Server {
	return &Server{
		engine:   engine,
		port:     cfg.Port,
		clients:  make(map[net.Conn]bool),
		stopChan: make(chan struct{}),
	}
}

// Start begins the TCP server
func (s *Server) Start() error {
	addr := fmt.Sprintf(":%d", s.port)
	var err error
	s.listener, err = net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to start server: %w", err)
	}

	log.Printf("PLC server listening on %s", addr)

	go s.acceptLoop()

	return nil
}

// Stop halts the server
func (s *Server) Stop() {
	close(s.stopChan)
	if s.listener != nil {
		s.listener.Close()
	}
	s.mu.Lock()
	for client := range s.clients {
		client.Close()
	}
	s.mu.Unlock()
	log.Println("PLC server stopped")
}

// acceptLoop handles incoming connections
func (s *Server) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.stopChan:
				return
			default:
				log.Printf("Accept error: %v", err)
				continue
			}
		}

		s.mu.Lock()
		s.clients[conn] = true
		s.mu.Unlock()

		log.Printf("Client connected: %s", conn.RemoteAddr())
		go s.handleClient(conn)
	}
}

// handleClient processes requests from a connected client
func (s *Server) handleClient(conn net.Conn) {
	defer func() {
		conn.Close()
		s.mu.Lock()
		delete(s.clients, conn)
		s.mu.Unlock()
		log.Printf("Client disconnected: %s", conn.RemoteAddr())
	}()

	decoder := json.NewDecoder(conn)
	encoder := json.NewEncoder(conn)

	for {
		var req Request
		if err := decoder.Decode(&req); err != nil {
			if err != net.ErrClosed {
				log.Printf("Decode error from %s: %v", conn.RemoteAddr(), err)
			}
			return
		}

		resp := s.processRequest(req)
		if err := encoder.Encode(resp); err != nil {
			log.Printf("Encode error to %s: %v", conn.RemoteAddr(), err)
			return
		}
	}
}

// processRequest handles a single request
func (s *Server) processRequest(req Request) Response {
	switch req.Action {
	case "getState", "getStatus":
		return s.handleGetState()
	case "login":
		return s.handleLogin(req.Data)
	case "selectOBD":
		return s.handleSelectOBD(req.Data)
	case "printSample":
		return s.handlePrintSample()
	case "clearLine":
		return s.handleClearLine()
	case "preparePrint":
		return s.handlePreparePrint(req.Data)
	case "startCycle":
		return s.handleStartCycle(req.Data)
	default:
		return Response{
			Success: false,
			Error:   fmt.Sprintf("Unknown action: %s", req.Action),
		}
	}
}

func (s *Server) handleGetState() Response {
	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
		Data:    s.engine.GetState().GetSnapshot(),
	}
}

func (s *Server) handleLogin(data map[string]interface{}) Response {
	username, _ := data["username"].(string)
	password, _ := data["password"].(string)

	if err := s.engine.Login(username, password); err != nil {
		return Response{Success: false, Error: err.Error()}
	}

	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
	}
}

func (s *Server) handleSelectOBD(data map[string]interface{}) Response {
	obd, _ := data["obd"].(string)
	workstation, _ := data["workstation"].(string)

	if err := s.engine.SelectOBD(obd, workstation); err != nil {
		return Response{Success: false, Error: err.Error()}
	}

	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
	}
}

func (s *Server) handlePrintSample() Response {
	if err := s.engine.PrintSample(); err != nil {
		return Response{Success: false, Error: err.Error()}
	}

	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
	}
}

func (s *Server) handleClearLine() Response {
	if err := s.engine.ClearLine(); err != nil {
		return Response{Success: false, Error: err.Error()}
	}

	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
	}
}

func (s *Server) handlePreparePrint(data map[string]interface{}) Response {
	mat, _ := data["mat"].(string)
	lot, _ := data["lot"].(string)
	quantity := int32(0)
	if q, ok := data["quantity"].(float64); ok {
		quantity = int32(q)
	}

	if err := s.engine.PreparePrint(mat, lot, quantity); err != nil {
		return Response{Success: false, Error: err.Error()}
	}

	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
	}
}

func (s *Server) handleStartCycle(data map[string]interface{}) Response {
	cycleTimeMs := int32(30000) // Default 30 seconds
	if ct, ok := data["cycleTimeMs"].(float64); ok {
		cycleTimeMs = int32(ct)
	}

	if err := s.engine.StartCycle(cycleTimeMs); err != nil {
		return Response{Success: false, Error: err.Error()}
	}

	return Response{
		Success: true,
		State:   s.engine.GetCurrentState(),
	}
}
