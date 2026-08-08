package main

import (
	"net/http"

	"github.com/abheek/goPLC/ipc-server/internal/handlers"
	"github.com/abheek/goPLC/ipc-server/internal/webui"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handlers.Health)
	mux.HandleFunc("/ipc/IPCLogin", handlers.Login)
	mux.HandleFunc("/ipc/IPCLogout", handlers.Logout)
	mux.HandleFunc("/ipc/IPCSelectOBD", handlers.SelectOBD)
	mux.HandleFunc("/ipc/IPCPrintSample", handlers.PrintSample)
	mux.HandleFunc("/ipc/IPCConfirmSample", handlers.ConfirmSample)
	mux.HandleFunc("/ipc/IPCClearLine", handlers.ClearLine)
	mux.HandleFunc("/ipc/IPCPreparePrint", handlers.PreparePrint)
	mux.HandleFunc("/ipc/IPCPrepareVerify", handlers.PrepareVerify)
	mux.HandleFunc("/ipc/IPCVerifyLabel", handlers.VerifyLabel)
	mux.HandleFunc("/ipc/IPCLabelApplied", handlers.LabelApplied)
	mux.HandleFunc("/ipc/IPCPrintRequest", handlers.PrintRequest)
	mux.HandleFunc("/ipc/IPCCompleteBatch", handlers.CompleteBatch)
	mux.HandleFunc("/api/batches", handlers.Batches)
	mux.HandleFunc("/api/batches/detail", handlers.BatchDetail)

	mux.HandleFunc("/", webui.Dashboard)
	mux.HandleFunc("/static/", webui.Static)
	mux.HandleFunc("/logs", webui.Logs)
	mux.HandleFunc("/logs/stream", webui.LogsStream)
	return mux
}
