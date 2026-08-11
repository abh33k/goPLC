//go:build legacy_ipc_opcua_server

package handlers

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/awcullen/opcua/server"
	"github.com/awcullen/opcua/ua"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/ipc-server/internal/verification"
)

type Server struct {
	srv     *server.Server
	cfg     *OPCUAConfig
	pkiDir  string
	mu      sync.RWMutex
	cmdType string
	cmdArgs string
	cmdReq  int64
	respReq int64
	success bool
	message string
	state   map[string]interface{}
}

type OPCUAConfig struct {
	Port   int
	PKIDir string
}

func NewOPCUAServer(cfg *OPCUAConfig) *Server {
	return &Server{
		cfg:   cfg,
		state: make(map[string]interface{}),
	}
}

func (s *Server) Start() error {
	s.pkiDir = s.cfg.PKIDir
	if s.pkiDir == "" {
		s.pkiDir = "pki"
	}

	certFile, keyFile, err := s.ensurePKI()
	if err != nil {
		return fmt.Errorf("PKI setup: %w", err)
	}

	host, _ := os.Hostname()
	endpointURL := fmt.Sprintf("opc.tcp://%s:%d", host, s.cfg.Port)

	srv, err := server.New(
		ua.ApplicationDescription{
			ApplicationURI:  fmt.Sprintf("urn:%s:goplc-ipc", host),
			ProductURI:      "https://github.com/abheek/goPLC",
			ApplicationName: ua.LocalizedText{Text: "goPLC IPC Server", Locale: "en"},
			ApplicationType: ua.ApplicationTypeServer,
			DiscoveryURLs:   []string{endpointURL},
		},
		certFile,
		keyFile,
		endpointURL,
		server.WithBuildInfo(ua.BuildInfo{
			ProductURI:       "https://github.com/abheek/goPLC",
			ManufacturerName: "abheek",
			ProductName:      "goPLC IPC OPC UA Server",
			SoftwareVersion:  "0.1.0",
		}),
		server.WithAnonymousIdentity(true),
		server.WithSecurityPolicyNone(true),
		server.WithInsecureSkipVerify(),
		server.WithRolePermissions([]ua.RolePermissionType{
			{RoleID: ua.ObjectIDWellKnownRoleAnonymous, Permissions: ua.PermissionTypeBrowse | ua.PermissionTypeRead | ua.PermissionTypeWrite},
			{RoleID: ua.ObjectIDWellKnownRoleOperator, Permissions: ua.PermissionTypeBrowse | ua.PermissionTypeRead | ua.PermissionTypeWrite | ua.PermissionTypeCall},
		}),
	)
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	s.srv = srv

	nm := srv.NamespaceManager()
	nsIndex := nm.Add("urn:goplc:ipc")

	objectsFolder, ok := nm.FindObject(ua.ParseNodeID("i=85"))
	if !ok {
		return fmt.Errorf("objects folder not found")
	}

	ipcObjID := ua.NewNodeIDString(nsIndex, "IPC")
	ipcObj := server.NewObjectNode(
		srv, ipcObjID,
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: "IPC"},
		ua.LocalizedText{Text: "IPC"},
		ua.LocalizedText{}, nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDOrganizes, IsInverse: true, TargetID: ua.NewExpandedNodeID(objectsFolder.NodeID())},
		},
		0,
	)
	nm.AddNode(ipcObj)

	s.initState()
	s.createVars(nm, nsIndex, ipcObjID)
	s.createRespVars(nm, nsIndex, ipcObjID)
	s.createStateVars(nm, nsIndex, ipcObjID)

	log.Printf("OPC UA server starting on port %d (namespace ID %d)", s.cfg.Port, nsIndex)
	return srv.ListenAndServe()
}

func (s *Server) Stop() {
	if s.srv != nil {
		s.srv.Close()
	}
}

func (s *Server) initState() {
	s.state["operator"] = ""
	s.state["obd"] = ""
	s.state["bcid"] = ""
	s.state["workstation"] = ""
	s.state["mat"] = ""
	s.state["lot"] = ""
	s.state["quantity"] = int32(0)
	s.state["labels_printed"] = int32(0)
	s.state["labels_total"] = int32(0)
	s.state["clear_id"] = ""
	s.state["sample_confirmed"] = false
}

func (s *Server) addVar(nm *server.NamespaceManager, nsIndex uint16, parentID ua.NodeID, name string, dataType ua.NodeID, initial interface{}) *server.VariableNode {
	dv := ua.NewDataValue(initial, 0, time.Now(), 0, time.Now(), 0)
	accessLevel := byte(ua.AccessLevelsCurrentRead | ua.AccessLevelsCurrentWrite)
	node := server.NewVariableNode(
		s.srv, ua.NewNodeIDString(nsIndex, name),
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: name},
		ua.LocalizedText{Text: name}, ua.LocalizedText{}, nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDHasComponent, IsInverse: true, TargetID: ua.NewExpandedNodeID(parentID)},
		},
		dv, dataType, -1, nil, accessLevel, 0, false, nil,
	)
	nm.AddNode(node)
	return node
}

func (s *Server) createVars(nm *server.NamespaceManager, nsIndex uint16, parentID ua.NodeID) {
	cmdReq := s.addVar(nm, nsIndex, parentID, "cmd/req_id", ua.DataTypeIDInt64, int64(0))
	cmdReq.SetWriteValueHandler(func(session *server.Session, req ua.WriteValue) (ua.DataValue, ua.StatusCode) {
		if v, ok := req.Value.Value.(int64); ok {
			s.mu.Lock()
			s.cmdReq = v
			s.mu.Unlock()
		}
		return req.Value, ua.Good
	})

	cmdArgs := s.addVar(nm, nsIndex, parentID, "cmd/args", ua.DataTypeIDString, "")
	cmdArgs.SetWriteValueHandler(func(session *server.Session, req ua.WriteValue) (ua.DataValue, ua.StatusCode) {
		if v, ok := req.Value.Value.(string); ok {
			s.mu.Lock()
			s.cmdArgs = v
			s.mu.Unlock()
		}
		return req.Value, ua.Good
	})

	cmdType := s.addVar(nm, nsIndex, parentID, "cmd/type", ua.DataTypeIDString, "")
	cmdType.SetWriteValueHandler(func(session *server.Session, req ua.WriteValue) (ua.DataValue, ua.StatusCode) {
		if v, ok := req.Value.Value.(string); ok {
			s.mu.Lock()
			s.cmdType = v
			s.mu.Unlock()
			go s.executeCommand()
		}
		return req.Value, ua.Good
	})
}

func (s *Server) createRespVars(nm *server.NamespaceManager, nsIndex uint16, parentID ua.NodeID) {
	respReq := s.addVar(nm, nsIndex, parentID, "resp/req_id", ua.DataTypeIDInt64, int64(0))
	respReq.SetReadValueHandler(func(session *server.Session, req ua.ReadValueID) ua.DataValue {
		s.mu.RLock()
		v := s.respReq
		s.mu.RUnlock()
		return ua.NewDataValue(v, 0, time.Now(), 0, time.Now(), 0)
	})

	respSucc := s.addVar(nm, nsIndex, parentID, "resp/success", ua.DataTypeIDBoolean, false)
	respSucc.SetReadValueHandler(func(session *server.Session, req ua.ReadValueID) ua.DataValue {
		s.mu.RLock()
		v := s.success
		s.mu.RUnlock()
		return ua.NewDataValue(v, 0, time.Now(), 0, time.Now(), 0)
	})

	respMsg := s.addVar(nm, nsIndex, parentID, "resp/message", ua.DataTypeIDString, "")
	respMsg.SetReadValueHandler(func(session *server.Session, req ua.ReadValueID) ua.DataValue {
		s.mu.RLock()
		v := s.message
		s.mu.RUnlock()
		return ua.NewDataValue(v, 0, time.Now(), 0, time.Now(), 0)
	})
}

func (s *Server) createStateVars(nm *server.NamespaceManager, nsIndex uint16, parentID ua.NodeID) {
	stateKeys := []struct {
		name string
		typ  ua.NodeID
	}{
		{"state/operator", ua.DataTypeIDString},
		{"state/obd", ua.DataTypeIDString},
		{"state/bcid", ua.DataTypeIDString},
		{"state/workstation", ua.DataTypeIDString},
		{"state/mat", ua.DataTypeIDString},
		{"state/lot", ua.DataTypeIDString},
		{"state/quantity", ua.DataTypeIDInt32},
		{"state/labels_printed", ua.DataTypeIDInt32},
		{"state/labels_total", ua.DataTypeIDInt32},
		{"state/clear_id", ua.DataTypeIDString},
		{"state/sample_confirmed", ua.DataTypeIDBoolean},
	}

	for _, sk := range stateKeys {
		stateKey := strings.TrimPrefix(sk.name, "state/")
		node := s.addVar(nm, nsIndex, parentID, sk.name, sk.typ, getDefaultStateVal(stateKey))
		capturedKey := stateKey
		node.SetReadValueHandler(func(session *server.Session, req ua.ReadValueID) ua.DataValue {
			s.mu.RLock()
			val, ok := s.state[capturedKey]
			s.mu.RUnlock()
			if !ok {
				return ua.NewDataValue(nil, 0, time.Now(), 0, time.Now(), 0)
			}
			return ua.NewDataValue(val, 0, time.Now(), 0, time.Now(), 0)
		})
	}
}

func (s *Server) setResp(reqID int64, success bool, message string) {
	s.mu.Lock()
	s.respReq = reqID
	s.success = success
	s.message = message
	s.mu.Unlock()
}

func (s *Server) setState(key string, val interface{}) {
	s.mu.Lock()
	s.state[key] = val
	s.mu.Unlock()
}

func (s *Server) executeCommand() {
	s.mu.RLock()
	cmdType := s.cmdType
	cmdArgs := s.cmdArgs
	reqID := s.cmdReq
	s.mu.RUnlock()

	var args map[string]interface{}
	if cmdArgs != "" {
		json.Unmarshal([]byte(cmdArgs), &args)
	}

	var success bool
	var message string
	var sessionKey string
	var req ipccore.Request
	var res ipccore.Result
	correlation := fmt.Sprintf("opcua-%d", time.Now().UnixNano())
	eventType := "PLC_REQUEST"
	source := audit.PLC(asString(args, "plcid", "plcID", "plc_id"))
	if strings.EqualFold(cmdType, "completebatch") {
		eventType = "M2_ACK_COMPLETION"
		source = "PLC M2"
	}
	audit.Record(audit.Input{EventType: eventType, Source: source, Target: "IPC", Endpoint: cmdType, CorrelationID: correlation, Data: args, Details: "OPC-UA IPC request received"})

	switch strings.ToLower(cmdType) {
	case "login":
		success, message, sessionKey, req, res = s.dispatchLogin(args)
	case "logout":
		success, message, sessionKey, req, res = s.dispatchLogout(args)
	case "selectobd":
		success, message, sessionKey, req, res = s.dispatchSelectOBD(args)
	case "printsample":
		success, message, sessionKey, req, res = s.dispatchPrintSample(args)
	case "confirmsample":
		success, message, sessionKey, req, res = s.dispatchConfirmSample(args)
	case "clearline":
		success, message, sessionKey, req, res = s.dispatchClearLine(args)
	case "prepareprint":
		success, message, sessionKey, req, res = s.dispatchPreparePrint(args)
	case "printrequest":
		success, message, sessionKey, req, res = s.dispatchPrintRequest(args)
	case "labelapplied":
		success, message, sessionKey, req, res = s.dispatchLabelApplied(args)
	case "verifylabel":
		success, message, sessionKey, req, res = s.dispatchVerifyLabel(args)
	case "completebatch":
		success, message, sessionKey, req, res = s.dispatchCompleteBatch()
	default:
		message = fmt.Sprintf(`{"success":false,"message":"unknown command: %s"}`, cmdType)
	}

	s.setResp(reqID, success, message)
	audit.Record(audit.Input{EventType: "PLC_RESPONSE", Source: "IPC", Target: audit.PLC(sessionKey), Operator: operatorForPLC(sessionKey), Endpoint: cmdType, CorrelationID: correlation, Data: map[string]interface{}{"success": success, "message": message}, Success: success, Details: "OPC-UA IPC response sent"})
	s.syncState(sessionKey, req, res)
}

func operatorForPLC(plcID string) string {
	if sess := session.Get(plcID); sess != nil {
		return sess.Operator
	}
	return ""
}

func (s *Server) syncState(plcID string, req ipccore.Request, res ipccore.Result) {
	sess := session.Get(plcID)
	if sess == nil {
		return
	}
	s.setState("operator", sess.Operator)
	s.setState("workstation", sess.WKST)
	s.setState("obd", sess.OBD)
	s.setState("bcid", sess.BCID)
	s.setState("mat", sess.MAT)
	s.setState("lot", sess.LOT)
	if sess.QTY != "" {
		if qty, err := strconv.Atoi(sess.QTY); err == nil {
			s.setState("quantity", int32(qty))
		}
	}
	s.setState("clear_id", sess.ClearID)
	s.setState("sample_confirmed", sess.SampleConfirmed)
	s.setState("labels_printed", int32(sess.LabelsPrinted))
	s.setState("labels_total", int32(0))

	if sess.BCID != "" && sess.OBD != "" {
		root := bridge.LabelRoot()
		lblPath := filepath.Join(root, sess.OBD, sess.BCID, sess.BCID+".lbl")
		if codes, err := verification.ParseLBL(lblPath); err == nil {
			s.setState("labels_total", int32(len(codes)))
		}
	}

	if res.Success && res.Data != nil {
		if clearID, ok := res.Data["clear_id"].(string); ok && clearID != "" {
			s.setState("clear_id", clearID)
		}
	}
}

func getDefaultStateVal(key string) interface{} {
	defs := map[string]interface{}{
		"operator":         "",
		"obd":              "",
		"bcid":             "",
		"workstation":      "",
		"mat":              "",
		"lot":              "",
		"quantity":         int32(0),
		"labels_printed":   int32(0),
		"labels_total":     int32(0),
		"clear_id":         "",
		"sample_confirmed": false,
	}
	if v, ok := defs[key]; ok {
		return v
	}
	return nil
}

func (s *Server) ensurePKI() (certFile, keyFile string, err error) {
	dir := s.pkiDir
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", "", err
	}
	certFile = filepath.Join(dir, "server.crt")
	keyFile = filepath.Join(dir, "server.key")

	if _, err := os.Stat(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil {
			return certFile, keyFile, nil
		}
	}

	host, _ := os.Hostname()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", fmt.Errorf("serial: %w", err)
	}

	template := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(5, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{host, "localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return "", "", fmt.Errorf("create cert: %w", err)
	}

	certOut, err := os.Create(filepath.Clean(certFile))
	if err != nil {
		return "", "", err
	}
	defer certOut.Close()
	pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes})

	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", err
	}
	keyOut, err := os.OpenFile(filepath.Clean(keyFile), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", "", err
	}
	defer keyOut.Close()
	pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	log.Printf("Generated self-signed certificate in %s", dir)
	return certFile, keyFile, nil
}
