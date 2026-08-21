package main

import (
	"net/http"

	"github.com/abheek/goPLC/ipc-server/internal/handlers"
	"github.com/abheek/goPLC/ipc-server/internal/webui"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handlers.Health)
	mux.HandleFunc("/api/status", handlers.Status)
	mux.Handle("/ipc/IPCLogin", auditIPC(http.HandlerFunc(handlers.Login)))
	mux.Handle("/ipc/IPCLogout", auditIPC(http.HandlerFunc(handlers.Logout)))
	mux.Handle("/ipc/IPCAcknowledgeCompletion", auditIPC(http.HandlerFunc(handlers.AcknowledgeCompletion)))
	mux.Handle("/ipc/IPCSelectOBD", auditIPC(http.HandlerFunc(handlers.SelectOBD)))
	mux.Handle("/ipc/IPCPrintSample", auditIPC(http.HandlerFunc(handlers.PrintSample)))
	mux.Handle("/ipc/IPCConfirmSample", auditIPC(http.HandlerFunc(handlers.ConfirmSample)))
	mux.Handle("/ipc/IPCClearLine", auditIPC(http.HandlerFunc(handlers.ClearLine)))
	mux.Handle("/ipc/IPCPreparePrint", auditIPC(http.HandlerFunc(handlers.PreparePrint)))
	mux.Handle("/ipc/IPCResumeBatch", auditIPC(http.HandlerFunc(handlers.ResumeBatch)))
	mux.Handle("/ipc/IPCIncompleteBatches", auditIPC(http.HandlerFunc(handlers.IncompleteBatches)))
	mux.Handle("/ipc/IPCVerifyLabel", auditIPC(http.HandlerFunc(handlers.VerifyLabel)))
	mux.Handle("/ipc/IPCLabelApplied", auditIPC(http.HandlerFunc(handlers.LabelApplied)))
	mux.Handle("/ipc/IPCPrintRequest", auditIPC(http.HandlerFunc(handlers.PrintRequest)))
	mux.Handle("/ipc/IPCCompleteBatch", webui.RequireMutation(auditIPC(http.HandlerFunc(handlers.CompleteBatch))))
	mux.Handle("/api/batches", webui.RequireAuth(http.HandlerFunc(handlers.Batches)))
	mux.Handle("/api/batches/detail", webui.RequireAuth(http.HandlerFunc(handlers.BatchDetail)))
	mux.Handle("/api/audit", webui.RequireAuth(http.HandlerFunc(webui.Audit)))
	mux.Handle("/api/audit/export", webui.RequireAuth(http.HandlerFunc(webui.AuditExport)))
	mux.HandleFunc("/api/auth/login", webui.DashboardLogin)
	mux.HandleFunc("/api/auth/me", webui.DashboardMe)
	mux.HandleFunc("/api/auth/logout", webui.DashboardLogout)

	mux.HandleFunc("/", webui.Dashboard)
	mux.HandleFunc("/static/", webui.Static)
	mux.Handle("/logs", webui.RequireAuth(http.HandlerFunc(webui.Logs)))
	mux.Handle("/logs/stream", webui.RequireAuth(http.HandlerFunc(webui.LogsStream)))
	return mux
}
