package handlers

import (
	"fmt"

	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
)

func (s *Server) dispatchLogin(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "user")),
		User:     argString(args, "user"),
		Password: argString(args, "password"),
	}
	res := 	core.Login(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchLogout(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
	}
	res := 	core.Logout(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchSelectOBD(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
		OBD:      argString(args, "obd"),
		WKST:     argString(args, "workstation"),
	}
	res := 	core.SelectOBD(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchPrintSample(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
	}
	res := 	core.PrintSample(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchConfirmSample(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
	}
	res := 	core.ConfirmSample(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchClearLine(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
		OBD:      argString(args, "obd"),
	}
	res := 	core.ClearLine(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchPreparePrint(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
		OBD:      argString(args, "obd"),
		WKST:     argString(args, "workstation"),
		MAT:      argString(args, "mat"),
		LOT:      argString(args, "lot"),
		QTY:      argString(args, "qty"),
	}
	res := 	core.PreparePrint(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchPrintRequest(args map[string]interface{}) (bool, string, string) {
	flag := 0
	if f := argString(args, "flag"); f != "" {
		fmt.Sscanf(f, "%d", &flag)
	}
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
		BCID:     argString(args, "bcid"),
		Flag:     flag,
	}
	res := 	core.PrintRequest(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchLabelApplied(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator:  ipccore.NormalizeOperator(argString(args, "operator")),
		LabelCode: argString(args, "labelCode"),
	}
	res := 	core.LabelApplied(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchVerifyLabel(args map[string]interface{}) (bool, string, string) {
	req := ipccore.Request{
		Operator: ipccore.NormalizeOperator(argString(args, "operator")),
		BC2D:     argString(args, "bc2d"),
	}
	res := 	core.VerifyLabel(req)
	succ, msg := buildResult(res)
	return succ, msg, req.Operator
}

func (s *Server) dispatchCompleteBatch() (bool, string, string) {
	req := ipccore.Request{}
	res := 	core.CompleteBatch(req)
	succ, msg := buildResult(res)
	return succ, msg, ""
}
