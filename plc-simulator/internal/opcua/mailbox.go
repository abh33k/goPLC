package opcua

import (
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/shared/mailbox"
	"github.com/abheek/goPLC/shared/types"
)

const (
	mailPollInterval = 25 * time.Millisecond
	mailTimeout      = 5 * time.Second

	// minStrobeGap gives the IPC client's UA subscription time to observe the
	// falling edge before the next strobe raise. The operator-like interval
	// avoids coalescing consecutive requests into one edge.
	minStrobeGap = 700 * time.Millisecond
)

// lastStrobeClear is read/written only while a MailboxIPC mutex is held
// (roundTrip serializes all ops per process).
var lastStrobeClear time.Time

// MailboxIPC is an engine.IPCProvider that issues requests through the
// simulated PLC's OPC UA mailbox (shared/mailbox tags). Every engine IPC
// operation is a mailbox round-trip: the PLC writes params + code, bumps
// Req_Seq, raises Req_Strobe, and polls Resp_Seq until the IPC client
// publishes the correlated response.
type MailboxIPC struct {
	resolve func(mailboxID string) *Server

	mu  sync.Mutex
	seq uint32
}

// NewMailboxIPC builds a provider whose requests are resolved to the OPC UA
// server for the calling PLC. resolve maps a mailbox ID (plc.M1/plc.M2) to its
// server instance.
func NewMailboxIPC(resolve func(string) *Server) *MailboxIPC {
	return &MailboxIPC{resolve: resolve}
}

func (m *MailboxIPC) serverFor(plcID string) (*Server, error) {
	if m.resolve == nil {
		return nil, fmt.Errorf("no mailbox resolver configured")
	}
	srv := m.resolve(plcID)
	if srv == nil {
		return nil, fmt.Errorf("no OPC UA mailbox server for %s", plcID)
	}
	return srv, nil
}

// roundTrip executes one mailbox command (plan §5): write params + code, bump
// Req_Seq, raise Req_Strobe, poll until Resp_Seq correlates, then clear the
// strobe. Serialized per process so only one request is in flight at a time.
// Each step is logged so the request lifecycle is observable on the PLC side.
func (m *MailboxIPC) roundTrip(srv *Server, code uint16, args map[string]interface{}) engine.IPCResult {
	m.mu.Lock()
	defer m.mu.Unlock()

	plcID := srv.PLCID()

	for name, v := range args {
		if err := srv.SetTag(name, v); err != nil {
			return engine.IPCResult{Success: false, Message: err.Error()}
		}
	}
	if err := srv.SetTag(mailbox.ReqCode, code); err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}

	cur, ok := srv.GetTag(mailbox.ReqSeq)
	if !ok {
		return engine.IPCResult{Success: false, Message: "Req_Seq missing on mailbox server"}
	}
	m.seq = asUint32(cur) + 1
	if err := srv.SetTag(mailbox.ReqSeq, m.seq); err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	log.Printf("IPC [%s] mailbox REQ  -> opcode=%d(%s) seq=%d params=%s",
		plcID, code, opcodeName(code), m.seq, formatParams(args))

	if wait := minStrobeGap - time.Since(lastStrobeClear); wait > 0 {
		time.Sleep(wait)
	}
	if err := srv.SetTag(mailbox.ReqStrobe, true); err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	defer func() {
		_ = srv.SetTag(mailbox.ReqStrobe, false)
		lastStrobeClear = time.Now()
	}()
	log.Printf("IPC [%s] mailbox STROBE -> seq=%d raised, awaiting IPC client", plcID, m.seq)

	deadline := time.Now().Add(mailTimeout)
	for time.Now().Before(deadline) {
		respSeq, ok := srv.GetTag(mailbox.RespSeq)
		if ok && asUint32(respSeq) == m.seq {
			success, _ := srv.GetTag(mailbox.RespSuccess)
			message, _ := srv.GetTag(mailbox.RespMessage)
			log.Printf("IPC [%s] mailbox RESP <- seq=%d success=%v msg=%q", plcID, m.seq, asBool(success), asString(message))
			return engine.IPCResult{
				Success: asBool(success),
				Message: asString(message),
				Data:    responseData(srv),
			}
		}
		time.Sleep(mailPollInterval)
	}
	log.Printf("IPC [%s] mailbox TIMEOUT -> opcode=%d(%s) seq=%d (no response within %s)",
		plcID, code, opcodeName(code), m.seq, mailTimeout)
	return engine.IPCResult{
		Success: false,
		Message: fmt.Sprintf("IPC request via OPC UA timed out (code=%d seq=%d)", code, m.seq),
	}
}

// opcodeName maps a Req_Code to its human-readable operation name.
func opcodeName(code uint16) string {
	names := map[uint16]string{
		mailbox.OpLogin:                 "Login",
		mailbox.OpLogout:                "Logout",
		mailbox.OpSelectOBD:             "SelectOBD",
		mailbox.OpPrintSample:           "PrintSample",
		mailbox.OpConfirmSample:         "ConfirmSample",
		mailbox.OpClearLine:             "ClearLine",
		mailbox.OpPreparePrint:          "PreparePrint",
		mailbox.OpPrintRequest:          "PrintRequest",
		mailbox.OpLabelApplied:          "LabelApplied",
		mailbox.OpVerifyLabel:           "VerifyLabel",
		mailbox.OpCompleteBatch:         "CompleteBatch",
		mailbox.OpAcknowledgeCompletion: "AcknowledgeCompletion",
		mailbox.OpResumeBatch:           "ResumeBatch",
		mailbox.OpIncompleteBatches:     "IncompleteBatches",
	}
	if n, ok := names[code]; ok {
		return n
	}
	return "Unknown"
}

// formatParams renders request parameters deterministically for logging.
func formatParams(args map[string]interface{}) string {
	if len(args) == 0 {
		return ""
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(args))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, args[k]))
	}
	return strings.Join(parts, " ")
}

// responseData maps the Resp_* tags into the engine.IPCResult.Data keys that
// the engine's state machine consumes (see intFromData in engine.go, which
// only handles float64/int/int32, so mailbox numerics are normalized to int).
func responseData(srv *Server) map[string]interface{} {
	data := map[string]interface{}{}
	if v, ok := srv.GetTag(mailbox.RespBCID); ok && asString(v) != "" {
		data["bcid"] = asString(v)
	}
	if v, ok := srv.GetTag(mailbox.RespClearID); ok && asString(v) != "" {
		data["clear_id"] = asString(v)
	}
	if v, ok := srv.GetTag(mailbox.RespLabelCode); ok && asString(v) != "" {
		data["labelCode"] = asString(v)
	}
	if v, ok := srv.GetTag(mailbox.RespSeqNo); ok {
		data["seq"] = int(asUint32(v))
	}
	if v, ok := srv.GetTag(mailbox.RespLabelsPrinted); ok {
		data["labelsPrinted"] = int(asUint32(v))
	}
	if v, ok := srv.GetTag(mailbox.RespLabelsTotal); ok {
		data["labelsTotal"] = int(asUint32(v))
	}
	if v, ok := srv.GetTag(mailbox.RespComplete); ok {
		data["complete"] = asBool(v)
	}
	if v, ok := srv.GetTag(mailbox.RespOBD); ok && asString(v) != "" {
		data["obd"] = asString(v)
	}
	if v, ok := srv.GetTag(mailbox.RespMAT); ok && asString(v) != "" {
		data["mat"] = asString(v)
	}
	if v, ok := srv.GetTag(mailbox.RespLOT); ok && asString(v) != "" {
		data["lot"] = asString(v)
	}
	if v, ok := srv.GetTag(mailbox.RespQty); ok {
		data["quantity"] = int(asInt32(v))
	}
	if v, ok := srv.GetTag(mailbox.RespPayload); ok {
		if s := asString(v); s != "" {
			var list []types.IncompleteBatch
			if json.Unmarshal([]byte(s), &list) == nil {
				data["incompleteBatches"] = list
			}
		}
	}
	return data
}

// Login routes through the OPC UA mailbox (opcode 1).
func (m *MailboxIPC) Login(plcID, username, password string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	res := m.roundTrip(srv, mailbox.OpLogin, map[string]interface{}{
		mailbox.ReqPlcID:    plcID,
		mailbox.ReqUser:     username,
		mailbox.ReqPassword: password,
	})
	log.Printf("IPC [%s] mailbox login: success=%v msg=%q", plcID, res.Success, res.Message)
	return res
}

func (m *MailboxIPC) Logout(plcID string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpLogout, nil)
}

func (m *MailboxIPC) SelectOBD(plcID, obd, workstation string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpSelectOBD, map[string]interface{}{
		mailbox.ReqOBD:  obd,
		mailbox.ReqWkst: workstation,
	})
}

func (m *MailboxIPC) PrintSample(plcID string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpPrintSample, nil)
}

func (m *MailboxIPC) ConfirmSample(plcID string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpConfirmSample, nil)
}

func (m *MailboxIPC) LineClear(plcID string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpClearLine, nil)
}

func (m *MailboxIPC) PreparePrint(plcID, mat, lot string, quantity int32) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpPreparePrint, map[string]interface{}{
		mailbox.ReqMAT: mat,
		mailbox.ReqLOT: lot,
		mailbox.ReqQty: quantity,
	})
}

func (m *MailboxIPC) VerifyLabel(plcID, bc2d string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpVerifyLabel, map[string]interface{}{
		mailbox.ReqBC2D: bc2d,
	})
}

func (m *MailboxIPC) PrintRequest(plcID string, flag int) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpPrintRequest, map[string]interface{}{
		mailbox.ReqFlag: flag,
	})
}

func (m *MailboxIPC) LabelApplied(plcID, labelCode string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpLabelApplied, map[string]interface{}{
		mailbox.ReqBC2D: labelCode,
	})
}

func (m *MailboxIPC) AcknowledgeCompletion(plcID string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpAcknowledgeCompletion, nil)
}

// ResumeBatch routes the typed batch card ID through the OPC UA mailbox
// (opcode 13). The IPC server validates the batch against the session's
// selected OBD and seeds the session.
func (m *MailboxIPC) ResumeBatch(plcID, bcid string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	return m.roundTrip(srv, mailbox.OpResumeBatch, map[string]interface{}{
		mailbox.ReqBCID: bcid,
	})
}

// IncompleteBatches lists continue-batch candidates for the session's OBD via
// mailbox opcode 14. The list travels as a JSON payload string.
func (m *MailboxIPC) IncompleteBatches(plcID, bcid string) engine.IPCResult {
	srv, err := m.serverFor(plcID)
	if err != nil {
		return engine.IPCResult{Success: false, Message: err.Error()}
	}
	// Always write Req_BCID (empty string for the whole-OBD check) so the tag
	// never retains a stale BCID from a prior details/ResumeBatch request,
	// which would turn the check into a single-card lookup.
	return m.roundTrip(srv, mailbox.OpIncompleteBatches, map[string]interface{}{
		mailbox.ReqBCID: bcid,
	})
}

// --- typed value helpers (mailbox nodes hold typed Go values) ---

func asString(v interface{}) string {
	if v == nil {
		return ""
	}
	return strings.TrimRight(fmt.Sprint(v), " \t\r\n\x00")
}

func asBool(v interface{}) bool {
	b, _ := v.(bool)
	return b
}

func asUint32(v interface{}) uint32 {
	if n, ok := toUint64(v); ok {
		return uint32(n)
	}
	return 0
}

func asInt32(v interface{}) int32 {
	if n, ok := toInt64(v); ok {
		return int32(n)
	}
	return 0
}

func toUint16(v interface{}) uint16 {
	if n, ok := toUint64(v); ok {
		return uint16(n)
	}
	return 0
}

func toUint32(v interface{}) uint32 {
	if n, ok := toUint64(v); ok {
		return uint32(n)
	}
	return 0
}

func toInt16(v interface{}) int16 {
	if n, ok := toInt64(v); ok {
		return int16(n)
	}
	return 0
}

func toInt32(v interface{}) int32 {
	if n, ok := toInt64(v); ok {
		return int32(n)
	}
	return 0
}

func toUint64(v interface{}) (uint64, bool) {
	switch n := v.(type) {
	case uint8:
		return uint64(n), true
	case uint16:
		return uint64(n), true
	case uint32:
		return uint64(n), true
	case uint64:
		return n, true
	case int8:
		return uint64(n), true
	case int16:
		return uint64(n), true
	case int32:
		return uint64(n), true
	case int:
		return uint64(n), true
	case int64:
		return uint64(n), true
	case float32:
		return uint64(n), true
	case float64:
		return uint64(n), true
	}
	return 0, false
}

func toInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}
