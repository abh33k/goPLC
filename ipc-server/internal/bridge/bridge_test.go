package bridge

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abheek/goPLC/shared/config"
)

func TestForwardContractAndMasking(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/JnJLogin" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:pass"))
		if r.Header.Get("Authorization") != want {
			t.Fatalf("auth = %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "alice") {
			t.Fatalf("body = %s", body)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer server.Close()
	Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{URL: server.URL + "/api", Auth: config.Auth{Username: "user", Password: "pass"}}})
	body, status, err := Forward("JnJLogin", []byte(`{"USER":"alice","PSWD":"secret123"}`))
	if err != nil || status != http.StatusCreated || string(body) != `{"success":true}` {
		t.Fatalf("forward body=%s status=%d err=%v", body, status, err)
	}
	if got := MaskSensitive([]byte(`{"PSWD":"secret123"}`)); got != `{"PSWD":"se*****23"}` {
		t.Fatalf("mask = %s", got)
	}
}

func TestForwardConfigurationAndPrinterLookup(t *testing.T) {
	Configure(nil)
	if _, _, err := Forward("x", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v", err)
	}
	Configure(&config.IPCConfig{Printers: config.PrinterConfig{"51": "printer:9100"}})
	if PrinterAddress("51") != "printer:9100" || PrinterAddress("52") != "" {
		t.Fatal("printer lookup failed")
	}
}
