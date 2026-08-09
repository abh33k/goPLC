package opcua

import (
	"context"
	"crypto/rsa"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gopcua/opcua/id"
	"github.com/gopcua/opcua/server"
	"github.com/gopcua/opcua/ua"

	"github.com/abheek/goPLC/ipc-server/internal/batches"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/downloader"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/ipc-server/internal/verification"
)

// TODO: evaluate structured OPC UA return types (e.g. PrintResult, ClearResult)
// for production deployments. Currently using generic {success, message, data}
// via the cmd/resp variable pattern.

type Server struct {
	srv    *server.Server
	ns     *server.MapNamespace
	cfg    *Config
	cancel context.CancelFunc
}

type Config struct {
	Port int
}

func New(cfg *Config) *Server {
	return &Server{cfg: cfg}
}

func (s *Server) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel

	opts := []server.Option{
		server.EnableSecurity("None", ua.MessageSecurityModeNone),
		server.EnableAuthMode(ua.UserTokenTypeAnonymous),
	}

	hostname, _ := os.Hostname()
	opts = append(opts,
		server.EndPoint("0.0.0.0", s.cfg.Port),
		server.EndPoint("localhost", s.cfg.Port),
		server.EndPoint(hostname, s.cfg.Port),
	)

	certPEM, keyPEM, err := generateCert([]string{"0.0.0.0", "localhost", hostname})
	if err != nil {
		return fmt.Errorf("generate cert: %w", err)
	}
	key, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("parse cert pair: %w", err)
	}
	pk, ok := key.PrivateKey.(*rsa.PrivateKey)
	if !ok {
		return fmt.Errorf("invalid private key type")
	}
	opts = append(opts, server.PrivateKey(pk), server.Certificate(certPEM))

	s.srv = server.New(opts...)
	s.ns = server.NewMapNamespace(s.srv, "IPC")
	log.Printf("OPC UA IPC namespace ID: %d", s.ns.ID())

	s.ns.Data["cmd/type"] = ""
	s.ns.Data["cmd/args"] = ""
	s.ns.Data["cmd/req_id"] = int32(0)
	s.ns.Data["resp/req_id"] = int32(0)
	s.ns.Data["resp/success"] = false
	s.ns.Data["resp/message"] = ""
	s.ns.Data["state/operator"] = ""
	s.ns.Data["state/obd"] = ""
	s.ns.Data["state/bcid"] = ""
	s.ns.Data["state/workstation"] = ""
	s.ns.Data["state/mat"] = ""
	s.ns.Data["state/lot"] = ""
	s.ns.Data["state/quantity"] = int32(0)
	s.ns.Data["state/labels_printed"] = int32(0)
	s.ns.Data["state/labels_total"] = int32(0)
	s.ns.Data["state/clear_id"] = ""
	s.ns.Data["state/sample_confirmed"] = false

	rootNS, err := s.srv.Namespace(0)
	if err != nil {
		return fmt.Errorf("get root namespace: %w", err)
	}
	rootNS.Objects().AddRef(s.ns.Objects(), id.HasComponent, true)

	go s.commandLoop(ctx)

	log.Printf("OPC UA server starting on port %d", s.cfg.Port)
	return s.srv.Start(ctx)
}

func (s *Server) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.srv != nil {
		s.srv.Close()
	}
}

func (s *Server) commandLoop(ctx context.Context) {
	for {
		select {
		case key := <-s.ns.ExternalNotification:
			if key == "cmd/type" {
				s.handleCommand()
			}
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) handleCommand() {
	s.ns.Mu.RLock()
	cmdType, _ := s.ns.Data["cmd/type"].(string)
	cmdArgs, _ := s.ns.Data["cmd/args"].(string)
	reqID, _ := s.ns.Data["cmd/req_id"].(int32)
	s.ns.Mu.RUnlock()

	var args map[string]interface{}
	if cmdArgs != "" {
		_ = json.Unmarshal([]byte(cmdArgs), &args)
	}

	var success bool
	var message string
	var data string

	switch strings.ToLower(cmdType) {
	case "login":
		success, message = s.handleLogin(args)
	case "logout":
		success, message = s.handleLogout(args)
	case "selectobd":
		success, message = s.handleSelectOBD(args)
	case "printsample":
		success, message = s.handlePrintSample(args)
	case "confirmsample":
		success, message = s.handleConfirmSample(args)
	case "clearline":
		success, message, data = s.handleClearLine(args)
	case "prepareprint":
		success, message, data = s.handlePreparePrint(args)
	case "prepareverify":
		success, message = s.handlePrepareVerify(args)
	case "printrequest":
		success, message, data = s.handlePrintRequest(args)
	case "labelapplied":
		success, message = s.handleLabelApplied(args)
	case "verifylabel":
		success, message = s.handleVerifyLabel(args)
	case "completebatch":
		success, message = s.handleCompleteBatch()
	default:
		success = false
		message = fmt.Sprintf("unknown command: %s", cmdType)
	}

	respMsg := message
	if data != "" {
		respMsg = data
	}
	s.ns.SetValue("resp/req_id", reqID)
	s.ns.SetValue("resp/success", success)
	s.ns.SetValue("resp/message", respMsg)
}

// --- argument helpers ---

func argString(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	v, _ := args[key].(string)
	return v
}

func mustJSON(v interface{}) []byte {
	b, _ := json.Marshal(v)
	return b
}

// --- command handlers ---

func (s *Server) handleLogin(args map[string]interface{}) (bool, string) {
	user := argString(args, "user")
	if user == "" {
		return false, `{"success":false,"message":"USER field required"}`
	}
	op := strings.ToUpper(strings.TrimSuffix(user, "@its.jnj.com"))
	session.Set(op, &session.Session{User: op})
	s.ns.SetValue("state/operator", op)
	logx.Infof("OPCUA LOGIN: session %q", op)
	return true, `{"success":true,"message":"login successful"}`
}

func (s *Server) handleLogout(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	if op == "" {
		return false, `{"success":false,"message":"OPERATOR required"}`
	}
	session.Delete(op)
	s.ns.SetValue("state/operator", "")
	logx.Infof("OPCUA LOGOUT: %q", op)
	return true, `{"success":true,"message":"logged out"}`
}

func (s *Server) handleSelectOBD(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	obd := argString(args, "obd")
	if op == "" || obd == "" {
		return false, `{"success":false,"message":"OPERATOR and OBD required"}`
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`
	}
	sess.Workstation = argString(args, "workstation")
	sess.OBD = obd
	session.Set(op, sess)
	s.ns.SetValue("state/obd", obd)
	s.ns.SetValue("state/workstation", sess.Workstation)
	return true, `{"success":true,"message":"OBD selected"}`
}

func (s *Server) handlePrintSample(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	if op == "" {
		return false, `{"success":false,"message":"OPERATOR required"}`
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`
	}
	payload := map[string]interface{}{
		"OPERATOR": sess.User,
		"WKST":     sess.Workstation,
		"OBD":      sess.OBD,
	}
	respBody, _, err := bridge.Forward("JnJGetSampleLabel", mustJSON(payload))
	if err != nil {
		return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, err)
	}
	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			return true, `{"success":true,"message":"sample printed"}`
		}
	}
	return false, `{"success":false,"message":"sample print failed"}`
}

func (s *Server) handleConfirmSample(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	if op == "" {
		return false, `{"success":false,"message":"OPERATOR required"}`
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`
	}
	sess.SampleConfirmed = true
	session.Set(op, sess)
	s.ns.SetValue("state/sample_confirmed", true)
	return true, `{"success":true,"message":"sample confirmed"}`
}

func (s *Server) handleClearLine(args map[string]interface{}) (bool, string, string) {
	op := argString(args, "operator")
	obd := argString(args, "obd")
	if op == "" || obd == "" {
		return false, `{"success":false,"message":"OPERATOR and OBD required"}`, ""
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`, ""
	}
	sess.Workstation = argString(args, "workstation")
	sess.OBD = obd
	payload := map[string]interface{}{
		"OPERATOR": sess.User,
		"WKST":     sess.Workstation,
		"OBD":      sess.OBD,
	}
	respBody, _, err := bridge.Forward("JnJConfirmClearance", mustJSON(payload))
	if err != nil {
		return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, err), ""
	}
	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			clearID := pickString(resp, "clear_id", "CLEAR_ID")
			sess.ClearID = clearID
			session.Set(op, sess)
			s.ns.SetValue("state/clear_id", clearID)
			d, _ := json.Marshal(map[string]interface{}{"success": true, "message": "line cleared", "clear_id": clearID})
			return true, "line cleared", string(d)
		}
	}
	return false, `{"success":false,"message":"clear line failed"}`, ""
}

func (s *Server) handlePreparePrint(args map[string]interface{}) (bool, string, string) {
	op := argString(args, "operator")
	obd := argString(args, "obd")
	if op == "" || obd == "" {
		return false, `{"success":false,"message":"OPERATOR and OBD required"}`, ""
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`, ""
	}
	sess.Workstation = argString(args, "workstation")
	sess.OBD = obd
	mat := argString(args, "mat")
	lot := argString(args, "lot")
	qtyStr := argString(args, "qty")
	payload := map[string]interface{}{
		"OPERATOR": sess.User,
		"WKST":     sess.Workstation,
		"OBD":      sess.OBD,
		"MAT":      mat,
		"LOT":      lot,
		"QTY":      qtyStr,
	}
	remote, configured := bridge.RemoteServerConfig()
	if !configured {
		return false, `{"success":false,"message":"IPC bridge not configured"}`, ""
	}
	respBody, _, err := bridge.Forward("JnJGenerateLabels", mustJSON(payload))
	if err != nil {
		return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, err), ""
	}
	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			bcid := pickString(resp, "bcid", "BCID")
			downloadURL := pickString(resp, "download_url", "downloadUrl")
			if bcid == "" || downloadURL == "" {
				return false, `{"success":false,"message":"missing BCID or download URL"}`, ""
			}
			resolvedURL, resolveErr := downloader.ResolveURL(remote.URL, downloadURL)
			if resolveErr != nil {
				return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, resolveErr), ""
			}
			root := bridge.LabelRoot()
			dl := downloader.New(remote, root)
			manifest, downloadErr := dl.Download(nil, resolvedURL, obd, bcid)
			if downloadErr != nil {
				return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, downloadErr), ""
			}
			sess.Material = mat
			sess.Lot = lot
			sess.BCID = bcid
			session.Set(op, sess)
			quantity := 0
			fmt.Sscanf(qtyStr, "%d", &quantity)
			_ = batches.WriteManifest(root, batches.Manifest{
				OBD:             obd,
				BCID:            bcid,
				Material:        mat,
				Lot:             lot,
				Quantity:        quantity,
				DownloadedAt:    time.Now(),
				DownloadedFiles: manifest.Files,
			})
			s.ns.SetValue("state/bcid", bcid)
			s.ns.SetValue("state/mat", mat)
			s.ns.SetValue("state/lot", lot)
			s.ns.SetValue("state/quantity", int32(quantity))
			d, _ := json.Marshal(map[string]interface{}{"success": true, "message": "print prepared", "bcid": bcid})
			return true, "print prepared", string(d)
		}
	}
	return false, `{"success":false,"message":"print prep failed"}`, ""
}

func (s *Server) handlePrepareVerify(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	obd := argString(args, "obd")
	if op == "" || obd == "" {
		return false, `{"success":false,"message":"OPERATOR and OBD required"}`
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`
	}
	if sess.BCID == "" {
		return false, `{"success":false,"message":"no active batch, run PreparePrint first"}`
	}
	root := bridge.LabelRoot()
	lblPath := root + "/" + obd + "/" + sess.BCID + "/" + sess.BCID + ".lbl"
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return false, `{"success":false,"message":"label code file not found"}`
	}
	if err := verification.New(root).Prepare(sess.BCID, obd, sess.Material, sess.Lot, codes); err != nil {
		return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, err)
	}
	return true, fmt.Sprintf(`{"success":true,"message":"prepared %d codes"}`, len(codes))
}

func (s *Server) handlePrintRequest(args map[string]interface{}) (bool, string, string) {
	op := argString(args, "operator")
	if op == "" {
		return false, `{"success":false,"message":"OPERATOR required"}`, ""
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`, ""
	}
	if sess.OBD == "" || sess.BCID == "" {
		return false, `{"success":false,"message":"no active batch"}`, ""
	}
	root := bridge.LabelRoot()
	lblPath := root + "/" + sess.OBD + "/" + sess.BCID + "/" + sess.BCID + ".lbl"
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return false, `{"success":false,"message":"label file not found"}`, ""
	}
	labelsTotal := len(codes)
	if labelsTotal == 0 {
		return false, `{"success":false,"message":"no label codes"}`, ""
	}
	flag := 0
	if f := argString(args, "flag"); f != "" {
		fmt.Sscanf(f, "%d", &flag)
	}
	store := verification.New(root)
	seq := store.CurrentSeq(sess.BCID)
	if flag >= 1 {
		seq++
	}
	if seq < 1 {
		seq = 1
	}
	if seq > labelsTotal {
		d, _ := json.Marshal(map[string]interface{}{
			"success": true, "message": "batch complete",
			"seq": labelsTotal, "labelCode": "",
			"labelsPrinted": labelsTotal, "labelsTotal": labelsTotal, "complete": true,
		})
		return true, "batch complete", string(d)
	}
	labelCode := codes[seq-1]
	if err := store.TrackPrint(sess.BCID, sess.OBD, seq); err != nil {
		logx.Warnf("OPCUA TrackPrint: %v", err)
	}
	s.ns.SetValue("state/labels_printed", int32(seq))
	s.ns.SetValue("state/labels_total", int32(labelsTotal))
	d, _ := json.Marshal(map[string]interface{}{
		"success": true, "message": "print requested",
		"seq": seq, "labelCode": labelCode,
		"labelsPrinted": seq, "labelsTotal": labelsTotal,
		"complete": seq >= labelsTotal,
	})
	return true, "print requested", string(d)
}

func (s *Server) handleLabelApplied(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	code := argString(args, "labelCode")
	if op == "" || code == "" {
		return false, `{"success":false,"message":"OPERATOR and labelCode required"}`
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`
	}
	if sess.BCID == "" {
		return false, `{"success":false,"message":"no active batch"}`
	}
	if err := verification.New(bridge.LabelRoot()).ApplyLabel(sess.BCID, sess.OBD, code); err != nil {
		return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, err)
	}
	return true, `{"success":true,"message":"apply recorded"}`
}

func (s *Server) handleVerifyLabel(args map[string]interface{}) (bool, string) {
	op := argString(args, "operator")
	bc2d := argString(args, "bc2d")
	if op == "" {
		return false, `{"success":false,"message":"OPERATOR required"}`
	}
	sess := session.Get(op)
	if sess == nil {
		return false, `{"success":false,"message":"session not found"}`
	}
	if sess.OBD == "" || sess.BCID == "" {
		return false, `{"success":false,"message":"no active batch"}`
	}
	if bc2d == "" {
		return false, `{"success":false,"message":"no label code read"}`
	}
	if err := verification.New(bridge.LabelRoot()).Verify(sess.BCID, sess.OBD, bc2d); err != nil {
		return false, fmt.Sprintf(`{"success":false,"message":"%v"}`, err)
	}
	return true, `{"success":true,"message":"label verified"}`
}

func (s *Server) handleCompleteBatch() (bool, string) {
	root := bridge.LabelRoot()

	// Find the first active session with a BCID
	var obd, bcid string
	for _, key := range session.Keys() {
		sess := session.Get(key)
		if sess != nil && sess.BCID != "" {
			obd = sess.OBD
			bcid = sess.BCID
			break
		}
	}
	if obd == "" || bcid == "" {
		return false, `{"success":false,"message":"no active batch found"}`
	}

	completions, err := verification.New(root).VerifiedCodes(bcid, obd)
	if err != nil || len(completions) == 0 {
		return false, `{"success":false,"message":"no verified labels"}`
	}

	forwardPayload := map[string]interface{}{
		"OBD": obd, "BCID": bcid, "completions": completions,
	}
	logx.Infof("OPCUA CompleteBatch: -> JnJConfirmCompletion obd=%s bcid=%s cnt=%d", obd, bcid, len(completions))
	respBody, _, fErr := bridge.Forward("JnJConfirmCompletion", mustJSON(forwardPayload))
	if fErr != nil {
		return false, `{"success":false,"message":"sync failed"}`
	}
	var serverResp map[string]interface{}
	ok := false
	if json.Unmarshal(respBody, &serverResp) == nil {
		if s, _ := serverResp["success"].(bool); s {
			ok = true
		}
	}
	if ok {
		dir := root + "/" + obd + "/" + bcid
		os.RemoveAll(dir)
		return true, fmt.Sprintf(`{"success":true,"message":"synced %d labels"}`, len(completions))
	}
	return false, `{"success":false,"message":"sync failed"}`
}

func pickString(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}
