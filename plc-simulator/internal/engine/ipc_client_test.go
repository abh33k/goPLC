package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestHTTPIPCContractAndResponseData(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if payload["PLCID"] != "plc.M1" {
			t.Errorf("PLCID = %v", payload["PLCID"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"message":"ok","bcid":"B-1","clear_id":"C-1","labelCode":"CODE-1","seq":1,"complete":true}`))
	}))
	defer server.Close()
	previous := os.Getenv("IPC_BASE_URL")
	if err := os.Setenv("IPC_BASE_URL", server.URL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Setenv("IPC_BASE_URL", previous) })

	p := NewHTTPIPCProvider()
	if !p.Login("plc.M1", "alice", "secret").Success {
		t.Fatal("login failed")
	}
	result := p.PreparePrint("plc.M1", "MAT", "LOT", 2)
	if !result.Success || result.Data["bcid"] != "B-1" || result.Data["labelCode"] != "CODE-1" {
		t.Fatalf("result = %+v", result)
	}
	if len(paths) != 2 || paths[0] != "/ipc/IPCLogin" || paths[1] != "/ipc/IPCPreparePrint" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestHTTPIPCFailureAndInvalidResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"success":false,"message":"upstream down"}`))
	}))
	defer server.Close()
	previous := os.Getenv("IPC_BASE_URL")
	_ = os.Setenv("IPC_BASE_URL", server.URL)
	t.Cleanup(func() { _ = os.Setenv("IPC_BASE_URL", previous) })
	result := NewHTTPIPCProvider().Login("plc.M1", "a", "b")
	if result.Success || result.Message != "upstream down" {
		t.Fatalf("result = %+v", result)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("not-json")) }))
	defer bad.Close()
	_ = os.Setenv("IPC_BASE_URL", bad.URL)
	result = NewHTTPIPCProvider().Logout("plc.M1")
	if result.Success {
		t.Fatal("invalid response should fail")
	}
}

func TestSetIPCForTestingRestoresProvider(t *testing.T) {
	fake := newRecordingIPC()
	previous := SetIPCForTesting(fake)
	if SetIPCForTesting(previous) != fake {
		t.Fatal("provider swap did not return previous provider")
	}
}
