package opcua

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/awcullen/opcua/server"
	"github.com/awcullen/opcua/ua"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/shared/mailbox"
)

// Server is one simulated PLC's OPC UA server. It exposes the shared mailbox
// tag set (Req_*, Resp_*, St_*) as variables in the urn:goplc:plc namespace,
// mirroring Sysmac Network Publish variables. The engine drives the mailbox
// in-process via SetTag/GetTag; the IPC server reaches it over UA-TCP.
type Server struct {
	engine *engine.Engine
	plcID  string
	port   int
	pkiDir string

	srv           *server.Server
	nodes         map[string]*server.VariableNode
	mu            sync.RWMutex
	stop          chan struct{}
	lastHeartbeat time.Time
}

// Config holds server configuration.
type Config struct {
	Port  int
	PLCID string // mailbox ID (plc.M1/plc.M2)
}

// NewServer creates a new OPC UA server for the given simulated PLC.
func NewServer(eng *engine.Engine, cfg Config) *Server {
	return &Server{
		engine: eng,
		plcID:  cfg.PLCID,
		port:   cfg.Port,
		pkiDir: filepath.Join("pki", "goplc-"+cfg.PLCID),
		nodes:  make(map[string]*server.VariableNode),
		stop:   make(chan struct{}),
	}
}

// Start brings the OPC UA server up on the configured port. It does not block.
func (s *Server) Start() error {
	certFile, keyFile, err := s.ensurePKI()
	if err != nil {
		return fmt.Errorf("PKI setup: %w", err)
	}

	endpointURL := fmt.Sprintf("opc.tcp://localhost:%d", s.port)
	srv, err := server.New(
		ua.ApplicationDescription{
			ApplicationURI:  fmt.Sprintf("urn:goplc:%s", s.plcID),
			ProductURI:      "https://github.com/abheek/goPLC",
			ApplicationName: ua.LocalizedText{Text: fmt.Sprintf("goPLC %s", s.plcID), Locale: "en"},
			ApplicationType: ua.ApplicationTypeServer,
			DiscoveryURLs:   []string{endpointURL},
		},
		certFile,
		keyFile,
		endpointURL,
		server.WithBuildInfo(ua.BuildInfo{
			ProductURI:       "https://github.com/abheek/goPLC",
			ManufacturerName: "abheek",
			ProductName:      "goPLC " + s.plcID + " Simulated PLC",
			SoftwareVersion:  "0.1.0",
		}),
		server.WithAnonymousIdentity(true),
		server.WithSecurityPolicyNone(true),
		server.WithInsecureSkipVerify(),
		server.WithRolePermissions([]ua.RolePermissionType{
			{RoleID: ua.ObjectIDWellKnownRoleAnonymous, Permissions: ua.PermissionTypeBrowse | ua.PermissionTypeRead | ua.PermissionTypeWrite},
		}),
	)
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	s.srv = srv

	nm := srv.NamespaceManager()
	nsIndex := nm.Add(mailbox.NamespaceURI)

	parentID, err := s.addMachineObject(nm, nsIndex)
	if err != nil {
		return err
	}

	s.mu.Lock()
	for name, def := range mailbox.TagsByName {
		s.nodes[name] = s.addVar(nm, nsIndex, parentID, name, def)
	}
	s.mu.Unlock()

	log.Printf("[%s] OPC UA server starting on %s (namespace ID %d, %d tags)",
		s.plcID, endpointURL, nsIndex, len(s.nodes))

	go func() {
		if err := srv.ListenAndServe(); err != nil {
			select {
			case <-s.stop:
			default:
				log.Printf("[%s] OPC UA server error: %v", s.plcID, err)
			}
		}
	}()
	go s.monitorIPCHeartbeat()

	return nil
}

func (s *Server) monitorIPCHeartbeat() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.mu.RLock()
			last := s.lastHeartbeat
			s.mu.RUnlock()
			if last.IsZero() || time.Since(last) > 3*time.Second {
				s.engine.SetIPCConnected(false)
			}
		case <-s.stop:
			return
		}
	}
}

// Stop halts the OPC UA server.
func (s *Server) Stop() {
	select {
	case <-s.stop:
	default:
		close(s.stop)
	}
	if s.srv != nil {
		_ = s.srv.Close()
	}
	log.Printf("[%s] OPC UA server stopped", s.plcID)
}

// PLCID returns the mailbox ID served by this instance.
func (s *Server) PLCID() string {
	return s.plcID
}

// SetTag writes a mailbox tag in-process. Writing through the node's value
// triggers the subscription sampling poll, so the IPC client observes the
// change over UA-TCP.
func (s *Server) SetTag(name string, v interface{}) error {
	s.mu.RLock()
	node, ok := s.nodes[name]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("unknown mailbox tag %q", name)
	}
	if def, ok := mailbox.TagsByName[name]; ok {
		v = coerceTag(def.Type, v)
	}
	node.SetValue(ua.NewDataValue(v, ua.Good, time.Now(), 0, time.Now(), 0))
	return nil
}

// GetTag reads a mailbox tag in-process.
func (s *Server) GetTag(name string) (interface{}, bool) {
	s.mu.RLock()
	node, ok := s.nodes[name]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return node.Value().Value, true
}

func (s *Server) addMachineObject(nm *server.NamespaceManager, nsIndex uint16) (ua.NodeID, error) {
	objectsFolder, ok := nm.FindObject(ua.ParseNodeID("i=85"))
	if !ok {
		return nil, fmt.Errorf("objects folder not found")
	}
	objID := ua.NewNodeIDString(nsIndex, "Machine")
	obj := server.NewObjectNode(
		s.srv, objID,
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: "Machine"},
		ua.LocalizedText{Text: "Machine"},
		ua.LocalizedText{}, nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDOrganizes, IsInverse: true, TargetID: ua.NewExpandedNodeID(objectsFolder.NodeID())},
		},
		0,
	)
	nm.AddNode(obj)
	return objID, nil
}

func (s *Server) addVar(nm *server.NamespaceManager, nsIndex uint16, parentID ua.NodeID, name string, def mailbox.TagDef) *server.VariableNode {
	dataType, initial := dataTypeAndDefault(def.Type)
	dv := ua.NewDataValue(initial, ua.Good, time.Now(), 0, time.Now(), 0)
	node := server.NewVariableNode(
		s.srv,
		ua.NewNodeIDString(nsIndex, name),
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: name},
		ua.LocalizedText{Text: name},
		ua.LocalizedText{}, nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDHasComponent, IsInverse: true, TargetID: ua.NewExpandedNodeID(parentID)},
		},
		dv, dataType, -1, nil,
		byte(ua.AccessLevelsCurrentRead|ua.AccessLevelsCurrentWrite),
		0, false, nil,
	)
	nm.AddNode(node)

	// Log writes arriving over UA-TCP from the IPC client — the Resp_* result
	// tags and the IPC-owned St_* session tags. The 1 Hz St_HB heartbeat is
	// skipped so the log stays readable; everything else is observable.
	if name != mailbox.StHB {
		node.SetWriteValueHandler(func(_ *server.Session, req ua.WriteValue) (ua.DataValue, ua.StatusCode) {
			log.Printf("IPC [%s] UA-TCP WRITE: %s = %v", s.plcID, name, req.Value.Value)
			if name == mailbox.StIPCConnected {
				if connected, ok := req.Value.Value.(bool); ok {
					s.engine.SetIPCConnected(connected)
				}
			}
			return req.Value, ua.Good
		})
	} else {
		node.SetWriteValueHandler(func(_ *server.Session, req ua.WriteValue) (ua.DataValue, ua.StatusCode) {
			s.mu.Lock()
			s.lastHeartbeat = time.Now()
			s.mu.Unlock()
			s.engine.SetIPCConnected(true)
			return req.Value, ua.Good
		})
	}
	return node
}

// dataTypeAndDefault maps a mailbox type to its OPC UA DataType and a typed Go
// zero value, matching what the IPC client writes/reads.
func dataTypeAndDefault(typ string) (ua.NodeID, interface{}) {
	switch typ {
	case mailbox.TypeBool:
		return ua.DataTypeIDBoolean, false
	case mailbox.TypeUint16:
		return ua.DataTypeIDUInt16, uint16(0)
	case mailbox.TypeUint32:
		return ua.DataTypeIDUInt32, uint32(0)
	case mailbox.TypeInt16:
		return ua.DataTypeIDInt16, int16(0)
	case mailbox.TypeInt32:
		return ua.DataTypeIDInt32, int32(0)
	default:
		return ua.DataTypeIDString, ""
	}
}

// coerceTag converts v to the tag's declared type so node values always match
// the OPC UA data type.
func coerceTag(typ string, v interface{}) interface{} {
	switch typ {
	case mailbox.TypeBool:
		b, _ := v.(bool)
		return b
	case mailbox.TypeUint16:
		return toUint16(v)
	case mailbox.TypeUint32:
		return toUint32(v)
	case mailbox.TypeInt16:
		return toInt16(v)
	case mailbox.TypeInt32:
		return toInt32(v)
	default:
		return asString(v)
	}
}

func (s *Server) ensurePKI() (certFile, keyFile string, err error) {
	if err := os.MkdirAll(s.pkiDir, 0755); err != nil {
		return "", "", err
	}
	certFile = filepath.Join(s.pkiDir, "server.crt")
	keyFile = filepath.Join(s.pkiDir, "server.key")

	if _, err := os.Stat(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil {
			return certFile, keyFile, nil
		}
	}

	host, _ := os.Hostname()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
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
	pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	certOut.Close()

	keyBytes := x509.MarshalPKCS1PrivateKey(priv)
	keyOut, err := os.OpenFile(filepath.Clean(keyFile), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", "", err
	}
	pem.Encode(keyOut, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: keyBytes})
	keyOut.Close()

	log.Printf("[%s] generated self-signed certificate in %s", s.plcID, s.pkiDir)
	return certFile, keyFile, nil
}
