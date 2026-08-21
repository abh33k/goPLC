//go:build legacy_ipc_opcua_server

package handlers

import (
	"fmt"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
)

func (s *Server) dispatchLogin(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID:    asString(args, "plcid", "plcID", "plc_id"),
		User:     argString(args, "user"),
		Password: argString(args, "password"),
	}
	res := core.Login(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchLogout(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
	}
	res := core.Logout(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchSelectOBD(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
		OBD:   argString(args, "obd"),
		WKST:  argString(args, "workstation"),
	}
	res := core.SelectOBD(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchPrintSample(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
	}
	res := core.PrintSample(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchConfirmSample(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
	}
	res := core.ConfirmSample(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchClearLine(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
	}
	res := core.ClearLine(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchPreparePrint(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
		MAT:   argString(args, "mat"),
		LOT:   argString(args, "lot"),
		QTY:   argString(args, "qty"),
	}
	res := core.PreparePrint(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchPrintRequest(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	flag := 0
	if f := argString(args, "flag"); f != "" {
		fmt.Sscanf(f, "%d", &flag)
	}
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
		Flag:  flag,
	}
	res := core.PrintRequest(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchLabelApplied(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
		BC2D:  argString(args, "bc2d"),
	}
	res := core.LabelApplied(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchVerifyLabel(args map[string]interface{}) (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{
		PLCID: asString(args, "plcid", "plcID", "plc_id"),
		BC2D:  argString(args, "bc2d"),
	}
	res := core.VerifyLabel(req)
	succ, msg := buildResult(res)
	return succ, msg, req.PLCID, req, res
}

func (s *Server) dispatchCompleteBatch() (bool, string, string, ipccore.Request, ipccore.Result) {
	req := ipccore.Request{}
	res := core.CompleteBatch(req)
	succ, msg := buildResult(res)
	return succ, msg, "", req, res
}
