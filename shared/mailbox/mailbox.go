// Package mailbox defines the OPC UA tag contract shared by the IPC OPC UA
// client and the PlcSim OPC UA servers. Tag names mirror Sysmac-style global
// variables with Network Publish = Input/Output. Keeping the contract here
// prevents drift between the two modules.
package mailbox

const (
	// NamespaceURI is the OPC UA namespace that hosts the mailbox tags in the
	// PlcSim stand-in servers. The client discovers its index from the server's
	// namespace array at connect time.
	NamespaceURI = "urn:goplc:plc"

	// PlcM1ID and PlcM2ID are the session keys used on the IPC wire and in the
	// IPC session store.
	PlcM1ID = "plc.M1"
	PlcM2ID = "plc.M2"
)

// Tag types.
const (
	TypeBool   = "bool"
	TypeUint16 = "uint16"
	TypeUint32 = "uint32"
	TypeInt16  = "int16"
	TypeInt32  = "int32"
	TypeString = "string"
)

// Request tags — PLC writes, IPC client reads.
const (
	ReqStrobe   = "Req_Strobe"
	ReqCode     = "Req_Code"
	ReqSeq      = "Req_Seq"
	ReqPlcID    = "Req_PlcID"
	ReqUser     = "Req_User"
	ReqPassword = "Req_Password"
	ReqOBD      = "Req_OBD"
	ReqWkst     = "Req_Wkst"
	ReqMAT      = "Req_MAT"
	ReqLOT      = "Req_LOT"
	ReqQty      = "Req_Qty"
	ReqFlag     = "Req_Flag"
	ReqBC2D     = "Req_BC2D"
	ReqBCID     = "Req_BCID"
)

// Response tags — IPC client writes, PLC reads.
const (
	RespSeq           = "Resp_Seq"
	RespSuccess       = "Resp_Success"
	RespCode          = "Resp_Code"
	RespMessage       = "Resp_Message"
	RespBCID          = "Resp_BCID"
	RespClearID       = "Resp_ClearID"
	RespLabelCode     = "Resp_LabelCode"
	RespSeqNo         = "Resp_SeqNo"
	RespLabelsPrinted = "Resp_LabelsPrinted"
	RespLabelsTotal   = "Resp_LabelsTotal"
	RespComplete      = "Resp_Complete"
	RespOBD           = "Resp_OBD"
	RespMAT           = "Resp_MAT"
	RespLOT           = "Resp_LOT"
	RespQty           = "Resp_Qty"
	RespPayload       = "Resp_Payload"
)

// IPC-owned state tags — IPC client writes, PLC reads.
const (
	StOperator        = "St_Operator"
	StWorkstation     = "St_Workstation"
	StOBD             = "St_OBD"
	StBCID            = "St_BCID"
	StMAT             = "St_MAT"
	StLOT             = "St_LOT"
	StQty             = "St_Qty"
	StLabelsPrinted   = "St_LabelsPrinted"
	StLabelsTotal     = "St_LabelsTotal"
	StClearID         = "St_ClearID"
	StSampleConfirmed = "St_SampleConfirmed"
	StHB              = "St_HB"
	StIPCConnected    = "St_IPCConnected"
)

// PLC-owned state tags — PLC writes, IPC client reads.
const (
	StState             = "St_State"
	StRunning           = "St_Running"
	StRobot             = "St_Robot"
	StBoxCount          = "St_BoxCount"
	StApplied           = "St_Applied"
	StScanned           = "St_Scanned"
	StPassed            = "St_Passed"
	StRejected          = "St_Rejected"
	StPrinterLabelReady = "St_PrinterLabelReady"
	StFault             = "St_Fault"
)

// Command codes (Req_Code).
const (
	OpLogin                 uint16 = 1
	OpLogout                uint16 = 2
	OpSelectOBD             uint16 = 3
	OpPrintSample           uint16 = 4
	OpConfirmSample         uint16 = 5
	OpClearLine             uint16 = 6
	OpPreparePrint          uint16 = 7
	OpPrintRequest          uint16 = 8
	OpLabelApplied          uint16 = 9
	OpVerifyLabel           uint16 = 10
	OpCompleteBatch         uint16 = 11
	OpAcknowledgeCompletion uint16 = 12
	OpResumeBatch           uint16 = 13
	OpIncompleteBatches     uint16 = 14
)

// Error codes (Resp_Code).
const (
	ErrSuccess      uint16 = 0
	ErrInvalid      uint16 = 400
	ErrLogin        uint16 = 401
	ErrNotPermitted uint16 = 403
	ErrNotFound     uint16 = 404
	ErrConflict     uint16 = 409
	ErrUpstream     uint16 = 502
)

// TagDef describes one mailbox tag.
type TagDef struct {
	Name     string
	Type     string
	MaxBytes int // string tags only; 0 = no limit
}

var tagDefs = []TagDef{
	{ReqStrobe, TypeBool, 0},
	{ReqCode, TypeUint16, 0},
	{ReqSeq, TypeUint32, 0},
	{ReqPlcID, TypeString, 8},
	{ReqUser, TypeString, 32},
	{ReqPassword, TypeString, 32},
	{ReqOBD, TypeString, 32},
	{ReqWkst, TypeString, 8},
	{ReqMAT, TypeString, 16},
	{ReqLOT, TypeString, 16},
	{ReqQty, TypeInt32, 0},
	{ReqFlag, TypeInt16, 0},
	{ReqBC2D, TypeString, 64},
	{ReqBCID, TypeString, 32},

	{RespSeq, TypeUint32, 0},
	{RespSuccess, TypeBool, 0},
	{RespCode, TypeUint16, 0},
	{RespMessage, TypeString, 128},
	{RespBCID, TypeString, 32},
	{RespClearID, TypeString, 32},
	{RespLabelCode, TypeString, 64},
	{RespSeqNo, TypeUint16, 0},
	{RespLabelsPrinted, TypeUint32, 0},
	{RespLabelsTotal, TypeUint32, 0},
	{RespComplete, TypeBool, 0},
	{RespOBD, TypeString, 32},
	{RespMAT, TypeString, 16},
	{RespLOT, TypeString, 16},
	{RespQty, TypeInt32, 0},
	{RespPayload, TypeString, 2048},

	{StOperator, TypeString, 32},
	{StWorkstation, TypeString, 8},
	{StOBD, TypeString, 32},
	{StBCID, TypeString, 32},
	{StMAT, TypeString, 16},
	{StLOT, TypeString, 16},
	{StQty, TypeInt32, 0},
	{StLabelsPrinted, TypeInt32, 0},
	{StLabelsTotal, TypeInt32, 0},
	{StClearID, TypeString, 32},
	{StSampleConfirmed, TypeBool, 0},
	{StHB, TypeUint32, 0},
	{StIPCConnected, TypeBool, 0},

	{StState, TypeString, 32},
	{StRunning, TypeBool, 0},
	{StRobot, TypeString, 16},
	{StBoxCount, TypeInt32, 0},
	{StApplied, TypeInt32, 0},
	{StScanned, TypeInt32, 0},
	{StPassed, TypeInt32, 0},
	{StRejected, TypeInt32, 0},
	{StPrinterLabelReady, TypeBool, 0},
	{StFault, TypeString, 32},
}

var (
	// TagsByName maps tag name to its definition.
	TagsByName = func() map[string]TagDef {
		m := make(map[string]TagDef, len(tagDefs))
		for _, t := range tagDefs {
			m[t.Name] = t
		}
		return m
	}()

	// RequestTags lists the request tags in read order.
	RequestTags = []string{
		ReqStrobe, ReqCode, ReqSeq, ReqPlcID, ReqUser, ReqPassword,
		ReqOBD, ReqWkst, ReqMAT, ReqLOT, ReqQty, ReqFlag, ReqBC2D, ReqBCID,
	}
)
