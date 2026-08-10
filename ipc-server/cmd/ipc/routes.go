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
	mux.HandleFunc("/ipc/IPCVerifyLabel", handlers.VerifyLabel)
	mux.HandleFunc("/ipc/IPCLabelApplied", handlers.LabelApplied)
	mux.HandleFunc("/ipc/IPCPrintRequest", handlers.PrintRequest)
	mux.Handle("/ipc/IPCCompleteBatch", webui.RequireMutation(http.HandlerFunc(handlers.CompleteBatch)))
	mux.Handle("/api/batches", webui.RequireAuth(http.HandlerFunc(handlers.Batches)))
	mux.Handle("/api/batches/detail", webui.RequireAuth(http.HandlerFunc(handlers.BatchDetail)))
	mux.HandleFunc("/api/auth/login", webui.DashboardLogin)
	mux.HandleFunc("/api/auth/me", webui.DashboardMe)
	mux.HandleFunc("/api/auth/logout", webui.DashboardLogout)

	mux.HandleFunc("/", webui.Dashboard)
	mux.HandleFunc("/static/", webui.Static)
	mux.Handle("/logs", webui.RequireAuth(http.HandlerFunc(webui.Logs)))
	mux.Handle("/logs/stream", webui.RequireAuth(http.HandlerFunc(webui.LogsStream)))
	return mux
}
