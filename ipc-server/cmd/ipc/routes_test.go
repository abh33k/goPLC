package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewMuxRegistersPublicRoutes(t *testing.T) {
	mux := newMux()
	for _, path := range []string{"/health", "/", "/static/index.html", "/logs"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound {
			t.Fatalf("GET %s is not registered", path)
		}
	}
	for _, path := range []string{"/ipc/IPCLogin", "/ipc/IPCLogout", "/ipc/IPCSelectOBD", "/ipc/IPCPrintSample", "/ipc/IPCConfirmSample", "/ipc/IPCClearLine", "/ipc/IPCPreparePrint", "/ipc/IPCVerifyLabel", "/ipc/IPCLabelApplied", "/ipc/IPCPrintRequest", "/ipc/IPCCompleteBatch"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound {
			t.Fatalf("POST %s is not registered", path)
		}
	}
}

func TestLogStreamContentType(t *testing.T) {
	mux := newMux()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/logs/stream", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}
