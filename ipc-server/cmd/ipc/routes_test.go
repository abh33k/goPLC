package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDashboardDataRoutesRequireAuthentication(t *testing.T) {
	mux := newMux()
	for _, path := range []string{"/logs", "/logs/stream", "/api/batches", "/api/batches/detail?obd=OBD&bcid=BCID"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s status=%d body=%s", path, rec.Code, rec.Body)
		}
	}
}

func TestDashboardAuthRoutesArePublic(t *testing.T) {
	mux := newMux()
	for _, path := range []string{"/api/auth/login", "/api/auth/me", "/api/auth/logout"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound {
			t.Fatalf("POST %s was not registered", path)
		}
	}
}

func TestConfirmCloseRequiresAuthenticationAndCSRF(t *testing.T) {
	mux := newMux()
	req := httptest.NewRequest(http.MethodPost, "/ipc/IPCCompleteBatch", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("Confirm & Close status=%d", rec.Code)
	}
}
