package opcuaclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/shared/mailbox"
)

// buildRequest maps a typed mailbox snapshot into an ipccore.Request for the
// given command code.
func (c *connection) buildRequest(code uint16, vals map[string]interface{}) ipccore.Request {
	req := ipccore.Request{PLCID: c.plcID}
	if got := tagString(vals, mailbox.ReqPlcID); got != "" && got != c.plcID {
		logx.Warnf("opcuaclient %s: Req_PlcID mismatch: got %q", c.plcID, got)
	}
	switch code {
	case mailbox.OpLogin:
		req.User = tagString(vals, mailbox.ReqUser)
		req.Password = tagString(vals, mailbox.ReqPassword)
	case mailbox.OpSelectOBD:
		req.OBD = tagString(vals, mailbox.ReqOBD)
		req.WKST = tagString(vals, mailbox.ReqWkst)
	case mailbox.OpPreparePrint:
		req.MAT = tagString(vals, mailbox.ReqMAT)
		req.LOT = tagString(vals, mailbox.ReqLOT)
		req.QTY = strconv.Itoa(asInt(vals[mailbox.ReqQty]))
	case mailbox.OpPrintRequest:
		req.Flag = int(asInt16(vals[mailbox.ReqFlag]))
	case mailbox.OpLabelApplied:
		req.BC2D = tagString(vals, mailbox.ReqBC2D)
	case mailbox.OpVerifyLabel:
		req.BC2D = tagString(vals, mailbox.ReqBC2D)
	case mailbox.OpResumeBatch:
		req.BCID = tagString(vals, mailbox.ReqBCID)
	case mailbox.OpIncompleteBatches:
		req.BCID = tagString(vals, mailbox.ReqBCID)
	case mailbox.OpCompleteBatch:
		req.OBD = tagString(vals, mailbox.ReqOBD)
		req.BCID = tagString(vals, mailbox.ReqBCID)
	}
	return req
}

// dispatch executes the command against the shared IPC core.
func (c *connection) dispatch(req ipccore.Request, code uint16) ipccore.Result {
	endpoint := mailboxEndpoint(code)
	eventType := "PLC_REQUEST"
	correlation := fmt.Sprintf("mailbox-%s-%d", c.plcID, time.Now().UnixNano())
	audit.Record(audit.Input{EventType: eventType, Source: audit.PLC(c.plcID), Target: "IPC", Operator: req.User, Endpoint: endpoint, CorrelationID: correlation, Data: req, Details: "OPC-UA mailbox request received"})
	res := c.dispatchCore(req, code)
	audit.Record(audit.Input{EventType: "PLC_RESPONSE", Source: "IPC", Target: audit.PLC(c.plcID), Endpoint: endpoint, CorrelationID: correlation, Data: res, HTTPStatus: res.HTTPStatus, Success: res.Success, Details: "OPC-UA mailbox response sent"})
	return res
}

func (c *connection) dispatchCore(req ipccore.Request, code uint16) ipccore.Result {
	switch code {
	case mailbox.OpLogin:
		return c.core.Login(req)
	case mailbox.OpLogout:
		return c.core.Logout(req)
	case mailbox.OpSelectOBD:
		return c.core.SelectOBD(req)
	case mailbox.OpPrintSample:
		return c.core.PrintSample(req)
	case mailbox.OpConfirmSample:
		return c.core.ConfirmSample(req)
	case mailbox.OpClearLine:
		return c.core.ClearLine(req)
	case mailbox.OpPreparePrint:
		return c.core.PreparePrint(req)
	case mailbox.OpPrintRequest:
		return c.core.PrintRequest(req)
	case mailbox.OpLabelApplied:
		return c.core.LabelApplied(req)
	case mailbox.OpVerifyLabel:
		return c.core.VerifyLabel(req)
	case mailbox.OpResumeBatch:
		return c.core.ResumeBatch(req)
	case mailbox.OpIncompleteBatches:
		return c.core.ListIncompleteBatches(req)
	case mailbox.OpCompleteBatch:
		return c.core.CompleteBatch(req)
	case mailbox.OpAcknowledgeCompletion:
		return c.core.AcknowledgeCompletion(req)
	default:
		return ipccore.Result{
			Success:    false,
			Message:    fmt.Sprintf("unknown command code %d", code),
			HTTPStatus: http.StatusNotFound,
		}
	}
}

func mailboxEndpoint(code uint16) string {
	names := map[uint16]string{mailbox.OpLogin: "IPCLogin", mailbox.OpLogout: "IPCLogout", mailbox.OpAcknowledgeCompletion: "IPCAcknowledgeCompletion", mailbox.OpSelectOBD: "IPCSelectOBD", mailbox.OpPrintSample: "IPCPrintSample", mailbox.OpConfirmSample: "IPCConfirmSample", mailbox.OpClearLine: "IPCClearLine", mailbox.OpPreparePrint: "IPCPreparePrint", mailbox.OpPrintRequest: "IPCPrintRequest", mailbox.OpLabelApplied: "IPCLabelApplied", mailbox.OpVerifyLabel: "IPCVerifyLabel", mailbox.OpResumeBatch: "IPCResumeBatch", mailbox.OpIncompleteBatches: "IPCIncompleteBatches", mailbox.OpCompleteBatch: "IPCCompleteBatch"}
	if name, ok := names[code]; ok {
		return name
	}
	return fmt.Sprintf("opcode-%d", code)
}

// respCode maps an ipccore.Result onto the mailbox error-code contract.
func respCode(res ipccore.Result) uint16 {
	if res.Success {
		return mailbox.ErrSuccess
	}
	switch res.HTTPStatus {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
		http.StatusNotFound, http.StatusConflict, http.StatusBadGateway:
		return uint16(res.HTTPStatus)
	default:
		return mailbox.ErrInvalid
	}
}

// writeResponse publishes the result into the Resp_* and IPC-owned St_* tags.
func (c *connection) writeResponse(ctx context.Context, seq uint32, res ipccore.Result) error {
	values := map[string]interface{}{
		mailbox.RespSeq:     seq,
		mailbox.RespSuccess: res.Success,
		mailbox.RespCode:    respCode(res),
		mailbox.RespMessage: res.Message,
	}
	for k, v := range res.Data {
		switch k {
		case "bcid":
			values[mailbox.RespBCID] = fmt.Sprint(v)
		case "clear_id":
			values[mailbox.RespClearID] = fmt.Sprint(v)
		case "obd":
			values[mailbox.RespOBD] = fmt.Sprint(v)
		case "mat":
			values[mailbox.RespMAT] = fmt.Sprint(v)
		case "lot":
			values[mailbox.RespLOT] = fmt.Sprint(v)
		case "quantity":
			values[mailbox.RespQty] = asInt32(v)
		case "incompleteBatches":
			if b, err := json.Marshal(v); err == nil {
				values[mailbox.RespPayload] = string(b)
			}
		case "labelCode":
			values[mailbox.RespLabelCode] = fmt.Sprint(v)
		case "seq":
			values[mailbox.RespSeqNo] = asUint16(v)
		case "labelsPrinted":
			values[mailbox.RespLabelsPrinted] = asUint32(v)
		case "labelsTotal":
			values[mailbox.RespLabelsTotal] = asUint32(v)
		case "complete":
			values[mailbox.RespComplete] = toBool(v)
		}
	}
	c.addSessionState(values)
	return c.write(ctx, values)
}

// addSessionState refreshes the IPC-owned St_* tags from the session store so
// the PLC always sees the latest business state after a completion.
func (c *connection) addSessionState(values map[string]interface{}) {
	values[mailbox.StOperator] = ""
	values[mailbox.StWorkstation] = ""
	values[mailbox.StOBD] = ""
	values[mailbox.StBCID] = ""
	values[mailbox.StMAT] = ""
	values[mailbox.StLOT] = ""
	values[mailbox.StQty] = int32(0)
	values[mailbox.StLabelsPrinted] = int32(0)
	values[mailbox.StLabelsTotal] = int32(0)
	values[mailbox.StClearID] = ""
	values[mailbox.StSampleConfirmed] = false

	sess := session.Get(c.plcID)
	if sess == nil {
		return
	}
	values[mailbox.StOperator] = sess.Operator
	values[mailbox.StWorkstation] = sess.WKST
	values[mailbox.StOBD] = sess.OBD
	values[mailbox.StBCID] = sess.BCID
	values[mailbox.StMAT] = sess.MAT
	values[mailbox.StLOT] = sess.LOT
	values[mailbox.StQty] = int32(parseInt(sess.QTY))
	values[mailbox.StLabelsPrinted] = int32(sess.LabelsPrinted)
	values[mailbox.StClearID] = sess.ClearID
	values[mailbox.StSampleConfirmed] = sess.SampleConfirmed
}
