package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewMuxRegistersRoutes(t *testing.T) {
	mux := newMux()

	getRoutes := []string{
		"/health",
		"/",
		"/static/app.js",
		"/logs",
	}
	for _, path := range getRoutes {
		t.Run("GET "+path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, req)
			if recorder.Code == http.StatusNotFound {
				t.Fatalf("route %s returned 404", path)
			}
			if recorder.Code != http.StatusOK {
				t.Fatalf("route %s returned %d, want 200", path, recorder.Code)
			}
		})
	}

	requestRoutes := []string{
		"/ipc/IPCLogin",
		"/ipc/IPCLogout",
		"/ipc/IPCSelectOBD",
		"/ipc/IPCPrintSample",
		"/ipc/IPCConfirmSample",
		"/ipc/IPCClearLine",
		"/ipc/IPCPreparePrint",
		"/ipc/IPCPrepareVerify",
		"/ipc/IPCVerifyLabel",
		"/ipc/IPCLabelApplied",
		"/ipc/IPCPrintRequest",
		"/ipc/IPCCompleteBatch",
	}
	for _, path := range requestRoutes {
		t.Run("POST "+path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, req)
			if recorder.Code == http.StatusNotFound {
				t.Fatalf("route %s returned 404", path)
			}
		})
	}
}

func TestNewMuxRegistersLogStream(t *testing.T) {
	mux := newMux()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/logs/stream", nil).WithContext(ctx)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", got)
	}
}
