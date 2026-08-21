package ipccore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/ipc-server/internal/batches"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/downloader"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/printer"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/ipc-server/internal/verification"
	"github.com/abheek/goPLC/shared/types"
)

// batchContext is the current production batch. It is the single source of
// truth for verification: M1 prepares it on PreparePrint and M2 verifies
// against it, so neither PLC needs to carry batch parameters around.
// resumeEntry is one label awaiting (re)print in a resumed batch: the
// original sequence number and its code, consumed strictly in order.
type resumeEntry struct {
	Seq  int
	Code string
}

type batchContext struct {
	OBD, BCID, WKST, MAT, LOT string
	QTY                       int
	Operator                  string

	// Resume state: the ordered list of labels whose ledger entry has no
	// applied record, walked one entry per FLAG=1 print request.
	resumeQueue  []resumeEntry
	resumeCursor int
	verifiedBase int
}

type Core struct {
	mu          sync.Mutex
	activeBatch *batchContext
}

// defaultCore is the process-wide Core shared by the HTTP handlers and the OPC
// UA client, so activeBatch (set on PreparePrint) is visible to VerifyLabel
// regardless of which interface the request arrived over.
var defaultCore = New()

// Default returns the process-wide Core instance.
func Default() *Core {
	return defaultCore
}

func New() *Core {
	return &Core{}
}

func resultOK(msg string, data map[string]interface{}) Result {
	return Result{Success: true, Message: msg, HTTPStatus: http.StatusOK, Data: data}
}

func resultFail(status int, msg string) Result {
	return Result{Success: false, Message: msg, HTTPStatus: status}
}

func mustJSON(v interface{}) []byte {
	b, _ := json.Marshal(v)
	return b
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

// requireSession returns the live session for the PLC, or a hard 401 when the
// PLC has not logged in.
func requireSession(plcID string) (*session.Session, Result) {
	if plcID == "" {
		return nil, resultFail(http.StatusBadRequest, "PLCID required")
	}
	sess := session.Get(plcID)
	if sess == nil {
		return nil, resultFail(http.StatusUnauthorized, "login required")
	}
	return sess, Result{Success: true}
}

func (c *Core) Login(req Request) Result {
	if req.PLCID == "" {
		return resultFail(http.StatusBadRequest, "PLCID field required")
	}
	if req.User == "" || req.Password == "" {
		return resultFail(http.StatusBadRequest, "USER and PASSWORD fields required")
	}

	operatorID := NormalizeOperator(req.User)

	payload := map[string]interface{}{
		"PSWD": req.Password,
	}
	if !strings.HasSuffix(req.User, "@its.jnj.com") {
		payload["USER"] = req.User + "@its.jnj.com"
		logx.Infof("LOGIN: appended @its.jnj.com to USER -> %s", payload["USER"])
	} else {
		payload["USER"] = req.User
	}

	respBody, status, err := bridge.Forward("JnJLogin", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			session.Reset(req.PLCID, &session.Session{Operator: operatorID})
			logx.Infof("LOGIN: session created key=%q Operator=%q", req.PLCID, operatorID)
			return resultOK("login successful", nil)
		}
	}

	var msg string
	if m, _ := resp["message"].(string); m != "" {
		msg = m
	} else {
		msg = "login failed"
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: msg, HTTPStatus: hs}
}

func (c *Core) Logout(req Request) Result {
	if req.PLCID == "" {
		return resultFail(http.StatusBadRequest, "PLCID field required")
	}
	session.Delete(req.PLCID)
	logx.Infof("LOGOUT: session removed for plcID=%q", req.PLCID)
	return resultOK("logged out", nil)
}

// AcknowledgeCompletion records the M2 operator acknowledgement handshake.
// The PLC simulator owns the state transition; IPC only validates the session
// and acknowledges receipt so the event can be audited.
func (c *Core) AcknowledgeCompletion(req Request) Result {
	if req.PLCID != "plc.M2" {
		return resultFail(http.StatusForbidden, "only M2 may acknowledge completion")
	}
	if _, res := requireSession(req.PLCID); !res.Success {
		return res
	}
	return resultOK("M2 completion acknowledgement accepted", nil)
}

func (c *Core) SelectOBD(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if req.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"OBD":      req.OBD,
	}
	if req.WKST != "" {
		payload["WKST"] = req.WKST
	}

	respBody, status, err := bridge.Forward("JnJSearchOBD", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			session.Update(req.PLCID, func(s *session.Session) {
				s.OBD = req.OBD
				s.WKST = req.WKST
			})
			logx.Infof("SelectOBD: OBD=%s WKST=%s plcID=%s operator=%s", req.OBD, req.WKST, req.PLCID, sess.Operator)
			return resultOK("OBD selected", nil)
		}
	}

	msg := "OBD selection failed"
	if m, _ := resp["message"].(string); m != "" {
		msg = m
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: msg, HTTPStatus: hs}
}

func (c *Core) PrintSample(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if sess.WKST == "" {
		return resultFail(http.StatusBadRequest, "WKST required (select OBD first)")
	}
	if sess.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required (select OBD first)")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"WKST":     sess.WKST,
		"OBD":      sess.OBD,
	}

	respBody, status, err := bridge.Forward("JnJGetSampleLabel", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			if zpl, _ := resp["printstream"].(string); zpl != "" {
				printerAddr := bridge.PrinterAddress(sess.WKST)
				if printerAddr != "" {
					if pErr := printer.SendToPrinter(printerAddr, []byte(zpl)); pErr != nil {
						logx.Errorf("PrintSample: print error: %v", pErr)
					}
				} else {
					logx.Warnf("PrintSample: no printer configured for workstation %q", sess.WKST)
				}
			}
			return resultOK("sample label printed", nil)
		}
	}

	if status >= 400 {
		logx.Errorf("PrintSample: remote returned status=%d body=%s", status, string(respBody))
	}
	return resultOK("sample label print failed", nil)
}

func (c *Core) ConfirmSample(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	session.Update(req.PLCID, func(s *session.Session) {
		s.SampleConfirmed = true
	})
	logx.Infof("ConfirmSample: sample confirmed plcID=%s operator=%s", req.PLCID, sess.Operator)
	return resultOK("sample print confirmed", map[string]interface{}{"sample_confirmed": true})
}

func (c *Core) ClearLine(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if sess.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required (select OBD first)")
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"OBD":      sess.OBD,
	}
	if sess.WKST != "" {
		payload["WKST"] = sess.WKST
	}

	respBody, status, err := bridge.Forward("JnJConfirmClearance", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) == nil {
		if ok, _ := resp["success"].(bool); ok {
			clearID := pickString(resp, "clear_id", "CLEAR_ID", "clearId")
			session.Update(req.PLCID, func(s *session.Session) {
				s.ClearID = clearID
			})
			logx.Infof("ClearLine: clear_id=%s plcID=%s operator=%s", clearID, req.PLCID, sess.Operator)
			return resultOK("line cleared", map[string]interface{}{"clear_id": clearID})
		}
	}

	msg := "clear line failed"
	if m, _ := resp["message"].(string); m != "" {
		msg = m
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: msg, HTTPStatus: hs}
}

func (c *Core) PreparePrint(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	ctx := req.Context
	if ctx == nil {
		ctx = context.Background()
	}

	payload := map[string]interface{}{
		"OPERATOR": sess.Operator,
		"WKST":     sess.WKST,
		"OBD":      sess.OBD,
		"MAT":      req.MAT,
		"LOT":      req.LOT,
		"QTY":      req.QTY,
	}

	respBody, status, err := bridge.Forward("JnJGenerateLabels", mustJSON(payload))
	if err != nil {
		return resultFail(http.StatusBadGateway, "failed to reach remote server")
	}

	var resp map[string]interface{}
	if json.Unmarshal(respBody, &resp) != nil {
		return resultFail(http.StatusBadGateway, "invalid remote response")
	}

	ok, _ := resp["success"].(bool)
	if !ok {
		msg := "print prep failed"
		if m, _ := resp["message"].(string); m != "" {
			msg = m
		}
		if status >= 400 {
			logx.Errorf("PreparePrint: remote returned status=%d body=%s", status, string(respBody))
		}
		hs := status
		if hs == 0 {
			hs = http.StatusOK
		}
		return Result{Success: false, Message: msg, HTTPStatus: hs}
	}

	mat := pickString(resp, "MAT", "material_no")
	lot := pickString(resp, "LOT", "lot", "batch_no")
	qtyStr := req.QTY
	bcid := pickString(resp, "bcid", "BCID", "batchCardID")
	downloadURL := pickString(resp, "download_url", "downloadUrl")

	if bcid == "" || downloadURL == "" {
		return resultFail(http.StatusBadGateway, "print response missing BCID or download URL")
	}

	remote, configured := bridge.RemoteServerConfig()
	if !configured {
		return resultFail(http.StatusInternalServerError, "IPC bridge is not configured")
	}

	resolvedURL, resolveErr := downloader.ResolveURL(remote.URL, downloadURL)
	if resolveErr != nil {
		return resultFail(http.StatusBadGateway, resolveErr.Error())
	}

	dl := downloader.New(remote, bridge.LabelRoot())
	manifest, downloadErr := dl.Download(ctx, resolvedURL, sess.OBD, bcid)
	if downloadErr != nil {
		logx.Errorf("PreparePrint: download error: %v", downloadErr)
		return resultFail(http.StatusBadGateway, "label download failed: "+downloadErr.Error())
	}

	quantity, _ := strconv.Atoi(qtyStr)
	if err := batches.WriteManifest(bridge.LabelRoot(), batches.Manifest{
		OBD:             sess.OBD,
		BCID:            bcid,
		Material:        mat,
		Lot:             lot,
		Quantity:        quantity,
		DownloadedAt:    time.Now(),
		DownloadedFiles: manifest.Files,
	}); err != nil {
		logx.Errorf("PreparePrint: manifest error: %v", err)
		_ = batches.Remove(bridge.LabelRoot(), sess.OBD, bcid)
		return resultFail(http.StatusInternalServerError, "batch manifest failed: "+err.Error())
	}

	logx.Infof("PreparePrint: downloaded %d files to %s plcID=%s operator=%s", len(manifest.Files), manifest.Directory, req.PLCID, sess.Operator)

	verifyReq := Request{
		PLCID: req.PLCID,
		OBD:   sess.OBD,
		BCID:  bcid,
		MAT:   mat,
		LOT:   lot,
	}
	if vRes := c.PrepareVerify(verifyReq); !vRes.Success {
		_ = batches.Remove(bridge.LabelRoot(), sess.OBD, bcid)
		return resultFail(http.StatusInternalServerError, "verify preparation failed: "+vRes.Message)
	}

	c.mu.Lock()
	c.activeBatch = &batchContext{
		OBD:      sess.OBD,
		BCID:     bcid,
		WKST:     sess.WKST,
		MAT:      mat,
		LOT:      lot,
		QTY:      quantity,
		Operator: sess.Operator,
	}
	c.mu.Unlock()

	session.Update(req.PLCID, func(s *session.Session) {
		s.BCID = bcid
		s.MAT = mat
		s.LOT = lot
		s.QTY = qtyStr
	})

	return resultOK("print prepared", map[string]interface{}{"bcid": bcid})
}

// ResumeBatch re-enters an existing on-disk batch by its batch card ID so the
// remaining unverified labels can be printed and verified in a new cycle. The
// OBD and workstation come from the operator's session (SelectOBD), so only a
// batch under the selected OBD can be resumed. No remote call is made: the
// batch directory is the source of truth. The session is seeded with the
// remaining quantity and Resumed=true, and the shared activeBatch context is
// repointed so M2 verification works immediately.
func (c *Core) ResumeBatch(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}
	if req.BCID == "" {
		return resultFail(http.StatusBadRequest, "BCID required")
	}
	if sess.OBD == "" {
		return resultFail(http.StatusBadRequest, "OBD required (select OBD first)")
	}
	if sess.WKST == "" {
		return resultFail(http.StatusBadRequest, "WKST required (select OBD first)")
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, sess.OBD, req.BCID, req.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil || len(codes) == 0 {
		return resultFail(http.StatusNotFound, fmt.Sprintf("no incomplete batch %s under OBD %s", req.BCID, sess.OBD))
	}

	// Build the resume queue: every label whose ledger entry has no applied
	// record, in sequence order. Applied-but-unverified labels count as done.
	store := verification.New(root)
	queue, verifiedBase, qErr := buildResumeQueue(store, req.BCID, sess.OBD)
	if qErr != nil {
		return resultFail(http.StatusNotFound, "no verification data for BCID "+req.BCID)
	}
	if len(queue) == 0 {
		return resultFail(http.StatusConflict, "batch already fully processed")
	}

	mat, lot := "", ""
	if ledger, lErr := store.Get(req.BCID, sess.OBD); lErr == nil {
		mat, lot = ledger.MAT, ledger.LOT
	}

	session.Update(req.PLCID, func(s *session.Session) {
		s.BCID = req.BCID
		s.MAT = mat
		s.LOT = lot
		s.QTY = strconv.Itoa(len(queue))
		s.BatchComplete = false
		s.Resumed = true
	})

	c.mu.Lock()
	c.activeBatch = &batchContext{
		OBD:          sess.OBD,
		BCID:         req.BCID,
		WKST:         sess.WKST,
		MAT:          mat,
		LOT:          lot,
		QTY:          len(codes),
		Operator:     sess.Operator,
		resumeQueue:  queue,
		verifiedBase: verifiedBase,
	}
	c.mu.Unlock()

	logx.Infof("ResumeBatch: BCID=%s OBD=%s total=%d verified=%d queue=%d plcID=%s operator=%s",
		req.BCID, sess.OBD, len(codes), verifiedBase, len(queue), req.PLCID, sess.Operator)

	return resultOK("batch resumed", map[string]interface{}{
		"obd":            sess.OBD,
		"bcid":           req.BCID,
		"mat":            mat,
		"lot":            lot,
		"quantity":       len(queue),
		"labelsTotal":    len(codes),
		"labelsVerified": verifiedBase,
	})
}

// buildResumeQueue walks the batch ledger and returns the labels still to be
// applied (no applied record) in sequence order, plus the number of labels
// already applied (the progress baseline for a resumed cycle).
func buildResumeQueue(store *verification.Store, bcid, obd string) ([]resumeEntry, int, error) {
	ledger, err := store.Get(bcid, obd)
	if err != nil {
		return nil, 0, err
	}
	queue := []resumeEntry{}
	applied := 0
	for _, l := range ledger.Labels {
		if len(l.Applied) == 0 {
			queue = append(queue, resumeEntry{Seq: l.Seq, Code: l.LabelCode})
		} else {
			applied++
		}
	}
	sort.Slice(queue, func(i, j int) bool { return queue[i].Seq < queue[j].Seq })
	return queue, applied, nil
}

// ListIncompleteBatches returns every batch card under the session's selected
// OBD. A batch card is simply a subdirectory of the OBD folder; enrichment
// counts (MAT/LOT/print state) come from the card's .labels.json when one is
// on disk. Cards with no ledger are always listed; a ledger only suppresses a
// card when it confirms every label verified.
func (c *Core) ListIncompleteBatches(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	batches := []types.IncompleteBatch{}
	if sess.OBD != "" {
		root := bridge.LabelRoot()
		bcids := []string{}
		if req.BCID != "" {
			if info, err := os.Stat(filepath.Join(root, sess.OBD, req.BCID)); err == nil && info.IsDir() {
				bcids = append(bcids, req.BCID)
			}
		} else if entries, err := os.ReadDir(filepath.Join(root, sess.OBD)); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					bcids = append(bcids, e.Name())
				}
			}
		}
		for _, bcid := range bcids {
			b := types.IncompleteBatch{BCID: bcid}
			c.enrichBatchCard(root, sess.OBD, &b)
			if b.Total > 0 && b.Remaining <= 0 {
				continue
			}
			batches = append(batches, b)
		}
		sort.Slice(batches, func(i, j int) bool { return batches[i].BCID < batches[j].BCID })
	}
	if req.BCID != "" && len(batches) == 0 {
		return resultFail(http.StatusNotFound, "incomplete batch not found: "+req.BCID)
	}

	ids := make([]string, len(batches))
	for i, b := range batches {
		ids[i] = b.BCID
	}
	audit.Record(audit.Input{
		EventType: map[bool]string{true: "INCOMPLETE_DETAILS", false: "INCOMPLETE_SCAN"}[req.BCID != ""],
		Source:    audit.PLC(req.PLCID),
		Target:    "IPC",
		Operator:  sess.Operator,
		Endpoint:  "IPCIncompleteBatches",
		Success:   true,
		Details:   fmt.Sprintf("OBD=%s bcid=%s cards=%d %v", sess.OBD, req.BCID, len(batches), ids),
	})
	logx.Infof("ListIncompleteBatches: OBD=%s found=%d plcID=%s operator=%s", sess.OBD, len(batches), req.PLCID, sess.Operator)
	return resultOK("incomplete batches listed", map[string]interface{}{"incompleteBatches": batches})
}

// enrichBatchCard fills a candidate's parameters from its .labels.json ledger
// when present. A missing or unreadable ledger leaves the zero values so the
// card still shows up in the pick list.
func (c *Core) enrichBatchCard(root, obd string, b *types.IncompleteBatch) {
	data, err := os.ReadFile(filepath.Join(root, obd, b.BCID, b.BCID+".labels.json"))
	if err != nil {
		return
	}
	var ledger struct {
		MAT    string `json:"mat"`
		LOT    string `json:"lot"`
		Labels []struct {
			Prints   []time.Time `json:"prints"`
			Applied  []time.Time `json:"applied"`
			Verified []struct {
				Passed bool `json:"passed"`
			} `json:"verified"`
		} `json:"labels"`
	}
	if json.Unmarshal(data, &ledger) != nil {
		return
	}
	b.MAT = ledger.MAT
	b.LOT = ledger.LOT
	b.Total = len(ledger.Labels)
	for _, l := range ledger.Labels {
		if len(l.Prints) > 0 {
			b.Printed++
		}
		if len(l.Applied) > 0 {
			b.Applied++
		}
		passed := false
		for _, v := range l.Verified {
			if v.Passed {
				passed = true
				break
			}
		}
		if passed {
			b.Verified++
		}
		// Same criterion as execution: a label still to process is one
		// without an applied record.
		if len(l.Applied) == 0 {
			b.Remaining++
		}
	}
}

func (c *Core) PrepareVerify(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	if req.OBD == "" || req.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required")
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, req.OBD, req.BCID, req.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return resultFail(http.StatusNotFound, "label code file not found")
	}

	if err := verification.New(root).Prepare(req.BCID, req.OBD, req.MAT, req.LOT, codes); err != nil {
		return resultFail(http.StatusInternalServerError, err.Error())
	}

	logx.Infof("PrepareVerify: loaded %d label codes for BCID=%s OBD=%s plcID=%s operator=%s", len(codes), req.BCID, req.OBD, req.PLCID, sess.Operator)
	return resultOK("prepared "+strconv.Itoa(len(codes))+" label codes for verification", nil)
}

func (c *Core) PrintRequest(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	if sess.OBD == "" || sess.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required (prepare print first)")
	}
	if sess.WKST == "" {
		return resultFail(http.StatusBadRequest, "WKST required (select OBD first)")
	}

	root := bridge.LabelRoot()
	lblPath := filepath.Join(root, sess.OBD, sess.BCID, sess.BCID+".lbl")
	codes, err := verification.ParseLBL(lblPath)
	if err != nil {
		return resultFail(http.StatusNotFound, "label code file not found")
	}
	labelsTotal := len(codes)
	if labelsTotal == 0 {
		return resultFail(http.StatusInternalServerError, "no label codes found for batch")
	}

	store := verification.New(root)

	// A resumed batch walks the resume queue fixed at ResumeBatch time:
	// FLAG=1 hands out the next unapplied label and advances the cursor,
	// FLAG=0 re-hands the current one without advancing (reprint). Every
	// queued label is therefore printed exactly once per cycle, regardless
	// of when verifications land.
	if sess.Resumed {
		c.mu.Lock()
		batch := c.activeBatch
		if batch == nil || len(batch.resumeQueue) == 0 || batch.resumeCursor >= len(batch.resumeQueue) {
			c.mu.Unlock()
			// Unreachable in a normal cycle (the engine stops requesting
			// prints once complete=true); labelsTotal 0 keeps the engine's
			// feed gate satisfied if it ever fires.
			return resultOK("batch already complete", map[string]interface{}{
				"seq":           0,
				"labelCode":     "",
				"labelsPrinted": labelsTotal,
				"labelsTotal":   0,
				"complete":      true,
			})
		}
		entryIndex := batch.resumeCursor
		if req.Flag == 0 && entryIndex > 0 {
			entryIndex--
		}
		entry := batch.resumeQueue[entryIndex]
		if req.Flag != 0 {
			batch.resumeCursor++
		}
		queueLen := len(batch.resumeQueue)
		printed := batch.verifiedBase + batch.resumeCursor
		complete := req.Flag != 0 && batch.resumeCursor >= queueLen
		c.mu.Unlock()

		seq := entry.Seq
		labelCode := entry.Code

		labelPath := filepath.Join(root, sess.OBD, sess.BCID, fmt.Sprintf("label-%d.prn", seq))
		if content, readErr := os.ReadFile(labelPath); readErr == nil {
			printerAddr := bridge.PrinterAddress(sess.WKST)
			if printerAddr != "" {
				if pErr := printer.SendToPrinter(printerAddr, content); pErr != nil {
					logx.Errorf("PrintRequest: print error: %v", pErr)
				}
			} else {
				logx.Warnf("PrintRequest: no printer configured for workstation %q", sess.WKST)
			}
		} else {
			logx.Warnf("PrintRequest: label file %s not found (simulated print)", labelPath)
		}

		if err := store.TrackPrint(sess.BCID, sess.OBD, seq); err != nil {
			logx.Warnf("PrintRequest: failed to track print: %v", err)
		}

		session.Update(req.PLCID, func(s *session.Session) {
			if printed > s.LabelsPrinted {
				s.LabelsPrinted = printed
			}
			s.BatchComplete = complete
		})
		logx.Infof("PrintRequest(resume): BCID=%s OBD=%s seq=%d/%d printed=%d/%d flag=%d labelCode=%s plcID=%s operator=%s",
			sess.BCID, sess.OBD, seq, queueLen, printed, labelsTotal, req.Flag, labelCode, req.PLCID, sess.Operator)

		return resultOK("print job sent to WS "+sess.WKST, map[string]interface{}{
			"seq":           seq,
			"labelCode":     labelCode,
			"labelsPrinted": printed,
			"labelsTotal":   queueLen,
			"complete":      complete,
		})
	}

	seq := store.CurrentSeq(sess.BCID)
	if req.Flag >= 1 {
		seq++
	}
	if seq < 1 {
		seq = 1
	}

	if seq > labelsTotal {
		return resultOK("batch already complete", map[string]interface{}{
			"seq":           labelsTotal,
			"labelCode":     "",
			"labelsPrinted": labelsTotal,
			"labelsTotal":   labelsTotal,
			"complete":      true,
		})
	}

	labelCode := codes[seq-1]
	labelPath := filepath.Join(root, sess.OBD, sess.BCID, fmt.Sprintf("label-%d.prn", seq))
	if content, readErr := os.ReadFile(labelPath); readErr == nil {
		printerAddr := bridge.PrinterAddress(sess.WKST)
		if printerAddr != "" {
			if pErr := printer.SendToPrinter(printerAddr, content); pErr != nil {
				logx.Errorf("PrintRequest: print error: %v", pErr)
			}
		} else {
			logx.Warnf("PrintRequest: no printer configured for workstation %q", sess.WKST)
		}
	} else {
		logx.Warnf("PrintRequest: label file %s not found (simulated print)", labelPath)
	}

	if err := store.TrackPrint(sess.BCID, sess.OBD, seq); err != nil {
		logx.Warnf("PrintRequest: failed to track print: %v", err)
	}

	session.Update(req.PLCID, func(s *session.Session) {
		s.LabelsPrinted = seq
		s.BatchComplete = seq >= labelsTotal
	})
	logx.Infof("PrintRequest: BCID=%s OBD=%s seq=%d/%d labelCode=%s plcID=%s operator=%s", sess.BCID, sess.OBD, seq, labelsTotal, labelCode, req.PLCID, sess.Operator)

	return resultOK("print job sent to WS "+sess.WKST, map[string]interface{}{
		"seq":           seq,
		"labelCode":     labelCode,
		"labelsPrinted": seq,
		"labelsTotal":   labelsTotal,
		"complete":      seq >= labelsTotal,
	})
}

func (c *Core) LabelApplied(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	if sess.OBD == "" || sess.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required (prepare print first)")
	}
	if req.BC2D == "" {
		return resultFail(http.StatusBadRequest, "label code required")
	}

	if err := verification.New(bridge.LabelRoot()).ApplyCode(sess.BCID, sess.OBD, req.BC2D); err != nil {
		return resultFail(http.StatusOK, err.Error())
	}
	logx.Infof("LabelApplied: code=%s BCID=%s OBD=%s plcID=%s", req.BC2D, sess.BCID, sess.OBD, req.PLCID)
	return resultOK("label apply recorded", map[string]interface{}{"labelCode": req.BC2D})
}

func (c *Core) VerifyLabel(req Request) Result {
	sess, res := requireSession(req.PLCID)
	if !res.Success {
		return res
	}

	c.mu.Lock()
	batch := c.activeBatch
	c.mu.Unlock()
	if batch == nil {
		return resultFail(http.StatusBadRequest, "no active batch (prepare print first)")
	}

	logx.Infof("IPCVerifyCalled {\"BC2D\":%q,\"OPERATOR\":%q}", req.BC2D, sess.Operator)

	if req.BC2D == "" {
		return resultFail(http.StatusBadRequest, "no label code read")
	}

	if err := verification.New(bridge.LabelRoot()).Verify(batch.BCID, batch.OBD, req.BC2D); err != nil {
		return resultFail(http.StatusOK, err.Error())
	}
	return resultOK("label verification accepted", nil)
}

func (c *Core) CompleteBatch(req Request) Result {
	if req.OBD == "" || req.BCID == "" {
		return resultFail(http.StatusBadRequest, "OBD and BCID required")
	}

	root := bridge.LabelRoot()
	completions, err := verification.New(root).VerifiedCodes(req.BCID, req.OBD)
	if err != nil || len(completions) == 0 {
		return resultOK("no verified labels to sync", map[string]interface{}{
			"synced": 0,
			"total":  0,
		})
	}

	forwardPayload := map[string]interface{}{
		"OBD":         req.OBD,
		"BCID":        req.BCID,
		"completions": completions,
	}

	logx.Infof("CompleteBatch: -> SERVER JnJConfirmCompletion: obd=%s bcid=%s completions=%d", req.OBD, req.BCID, len(completions))
	respBody, status, fErr := bridge.Forward("JnJConfirmCompletion", mustJSON(forwardPayload))
	if fErr != nil {
		return resultFail(http.StatusBadGateway, "sync failed to reach remote server")
	}

	var serverResp map[string]interface{}
	success := false
	if json.Unmarshal(respBody, &serverResp) == nil {
		if s, _ := serverResp["success"].(bool); s {
			success = true
		}
	}

	if success {
		dir := filepath.Join(root, req.OBD, req.BCID)
		if err := os.RemoveAll(dir); err != nil {
			logx.Errorf("CompleteBatch: remove batch directory: %v", err)
		}
		return resultOK("all verified labels synced", map[string]interface{}{
			"synced": len(completions),
			"total":  len(completions),
		})
	}

	data := map[string]interface{}{
		"synced": 0,
		"total":  len(completions),
	}
	if serverResp != nil {
		data["server_response"] = serverResp
	}
	hs := status
	if hs == 0 {
		hs = http.StatusOK
	}
	return Result{Success: false, Message: "sync failed, try again", HTTPStatus: hs, Data: data}
}
