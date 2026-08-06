package bridge

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abheek/goPLC/shared/config"
)

func TestForwardContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/JnJLogin" {
			t.Errorf("path = %s, want /api/JnJLogin", r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("bridge-user:bridge-pass"))
		if got := r.Header.Get("Authorization"); got != wantAuth {
			t.Errorf("Authorization = %q, want %q", got, wantAuth)
		}
		body, _ := io.ReadAll(r.Body)
		var payload map[string]interface{}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		if payload["USER"] != "operator" {
			t.Errorf("USER = %#v, want operator", payload["USER"])
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"success":true,"message":"ok"}`))
	}))
	defer server.Close()

	Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{
		URL:  server.URL + "/api/",
		Auth: config.Auth{Username: "bridge-user", Password: "bridge-pass"},
	}})

	body, status, err := Forward("JnJLogin", []byte(`{"USER":"operator"}`))
	if err != nil {
		t.Fatalf("Forward failed: %v", err)
	}
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	if string(body) != `{"success":true,"message":"ok"}` {
		t.Fatalf("body = %s", body)
	}
}

func TestForwardRequiresConfiguration(t *testing.T) {
	Configure(nil)
	_, _, err := Forward("JnJLogin", []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "bridge not configured") {
		t.Fatalf("error = %v, want bridge not configured", err)
	}
}

func TestForwardTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	defer server.Close()
	Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{URL: server.URL}})
	previousClient := httpClient
	httpClient = &http.Client{Timeout: 10 * time.Millisecond}
	t.Cleanup(func() { httpClient = previousClient })

	_, _, err := Forward("SlowEndpoint", []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "remote call") {
		t.Fatalf("error = %v, want remote call timeout", err)
	}
}

func TestMaskSensitive(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "long password", body: `{"PSWD":"secret123"}`, want: `{"PSWD":"se*****23"}`},
		{name: "short password", body: `{"PSWD":"pass"}`, want: `{"PSWD":"****"}`},
		{name: "case insensitive", body: `{"pswd":"secret123"}`, want: `{"pswd":"se*****23"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := MaskSensitive([]byte(test.body)); got != test.want {
				t.Fatalf("MaskSensitive = %s, want %s", got, test.want)
			}
		})
	}
}
