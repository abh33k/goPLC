package engine

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func setIPCBaseURLForTest(t *testing.T, url string) {
	t.Helper()
	previous, existed := os.LookupEnv("IPC_BASE_URL")
	if err := os.Setenv("IPC_BASE_URL", url); err != nil {
		t.Fatalf("set IPC_BASE_URL: %v", err)
	}
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("IPC_BASE_URL", previous)
		} else {
			_ = os.Unsetenv("IPC_BASE_URL")
		}
	})
}

func TestHTTPIPCRequestContracts(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantBody   map[string]interface{}
		response   map[string]interface{}
		call       func(*httpIPC) IPCResult
		wantResult IPCResult
	}{
		{
			name:     "login",
			path:     "/ipc/IPCLogin",
			wantBody: map[string]interface{}{"USER": "operator", "PSWD": "secret"},
			response: map[string]interface{}{"success": true, "message": "login successful"},
			call: func(c *httpIPC) IPCResult {
				return c.Login("operator", "secret")
			},
			wantResult: IPCResult{Success: true, Message: "login successful"},
		},
		{
			name:     "logout",
			path:     "/ipc/IPCLogout",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR"},
			response: map[string]interface{}{"success": true, "message": "logged out"},
			call: func(c *httpIPC) IPCResult {
				return c.Logout("OPERATOR")
			},
			wantResult: IPCResult{Success: true, Message: "logged out"},
		},
		{
			name:     "select OBD",
			path:     "/ipc/IPCSelectOBD",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "OBD": "OBD-001", "WKST": "51"},
			response: map[string]interface{}{"success": true, "message": "OBD found"},
			call: func(c *httpIPC) IPCResult {
				return c.SelectOBD("OPERATOR", "OBD-001", "51")
			},
			wantResult: IPCResult{Success: true, Message: "OBD found"},
		},
		{
			name:     "print sample",
			path:     "/ipc/IPCPrintSample",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "OBD": "OBD-001", "WKST": "51"},
			response: map[string]interface{}{"success": true, "message": "sample printed"},
			call: func(c *httpIPC) IPCResult {
				return c.PrintSample("OPERATOR", "OBD-001", "51")
			},
			wantResult: IPCResult{Success: true, Message: "sample printed"},
		},
		{
			name:     "confirm sample",
			path:     "/ipc/IPCConfirmSample",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "OBD": "OBD-001", "WKST": "51"},
			response: map[string]interface{}{"success": true, "message": "sample confirmed"},
			call: func(c *httpIPC) IPCResult {
				return c.ConfirmSample("OPERATOR", "OBD-001", "51")
			},
			wantResult: IPCResult{Success: true, Message: "sample confirmed"},
		},
		{
			name:     "clear line",
			path:     "/ipc/IPCClearLine",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "OBD": "OBD-001", "WKST": "51"},
			response: map[string]interface{}{"success": true, "message": "line cleared", "clear_id": "CLEAR-001"},
			call: func(c *httpIPC) IPCResult {
				return c.LineClear("OPERATOR", "OBD-001", "51")
			},
			wantResult: IPCResult{Success: true, Message: "line cleared"},
		},
		{
			name:     "prepare print",
			path:     "/ipc/IPCPreparePrint",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "OBD": "OBD-001", "WKST": "51", "MAT": "MAT-001", "LOT": "LOT-001", "QTY": "25"},
			response: map[string]interface{}{"success": true, "message": "print prepared", "bcid": "BCID-001"},
			call: func(c *httpIPC) IPCResult {
				return c.PreparePrint("OPERATOR", "OBD-001", "51", "MAT-001", "LOT-001", 25)
			},
			wantResult: IPCResult{Success: true, Message: "print prepared"},
		},
		{
			name:     "prepare verify",
			path:     "/ipc/IPCPrepareVerify",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "OBD": "OBD-001"},
			response: map[string]interface{}{"success": true, "message": "verification prepared"},
			call: func(c *httpIPC) IPCResult {
				return c.PrepareVerify("OPERATOR", "OBD-001", "", "", "")
			},
			wantResult: IPCResult{Success: true, Message: "verification prepared"},
		},
		{
			name:     "verify label",
			path:     "/ipc/IPCVerifyLabel",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "BC2D": "LABEL-001"},
			response: map[string]interface{}{"success": true, "message": "label verified"},
			call: func(c *httpIPC) IPCResult {
				return c.VerifyLabel("OPERATOR", "LABEL-001")
			},
			wantResult: IPCResult{Success: true, Message: "label verified"},
		},
		{
			name:     "print request",
			path:     "/ipc/IPCPrintRequest",
			wantBody: map[string]interface{}{"OPERATOR": "OPERATOR", "FLAG": float64(1)},
			response: map[string]interface{}{"success": true, "message": "print job sent", "seq": float64(2), "labelCode": "LABEL-002", "labelsPrinted": float64(2), "labelsTotal": float64(5), "complete": false},
			call: func(c *httpIPC) IPCResult {
				return c.PrintRequest("OPERATOR", 1)
			},
			wantResult: IPCResult{Success: true, Message: "print job sent"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("method = %s, want POST", r.Method)
				}
				if r.URL.Path != test.path {
					t.Errorf("path = %s, want %s", r.URL.Path, test.path)
				}
				if got := r.Header.Get("Content-Type"); got != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", got)
				}

				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request body: %v", err)
					return
				}
				var gotBody map[string]interface{}
				if err := json.Unmarshal(body, &gotBody); err != nil {
					t.Errorf("decode request body: %v", err)
					return
				}
				if !reflect.DeepEqual(gotBody, test.wantBody) {
					t.Errorf("body = %#v, want %#v", gotBody, test.wantBody)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(test.response)
			}))
			defer server.Close()
			setIPCBaseURLForTest(t, server.URL)

			result := test.call(&httpIPC{})
			if result.Success != test.wantResult.Success || result.Message != test.wantResult.Message {
				t.Fatalf("result = %+v, want success/message %+v", result, test.wantResult)
			}
			for key, want := range test.response {
				got, ok := result.Data[key]
				if !ok {
					t.Errorf("Data is missing key %q", key)
					continue
				}
				if got != want {
					t.Errorf("Data[%q] = %#v, want %#v", key, got, want)
				}
			}
		})
	}
}

func TestHTTPIPCNon2xxResponseFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"success":true,"message":"remote accepted unexpectedly"}`))
	}))
	defer server.Close()
	setIPCBaseURLForTest(t, server.URL)

	result := (&httpIPC{}).Login("operator", "secret")
	if result.Success {
		t.Fatal("expected non-2xx response to fail")
	}
	if result.Message != "remote accepted unexpectedly" {
		t.Fatalf("message = %q, want remote response message", result.Message)
	}
}

func TestHTTPIPCInvalidJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer server.Close()
	setIPCBaseURLForTest(t, server.URL)

	result := (&httpIPC{}).Login("operator", "secret")
	if result.Success {
		t.Fatal("expected invalid JSON response to fail")
	}
	if !strings.Contains(result.Message, "invalid IPC response") {
		t.Fatalf("message = %q, want invalid IPC response", result.Message)
	}
}

func TestHTTPIPCConnectionFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := server.URL
	server.Close()
	setIPCBaseURLForTest(t, url)

	result := (&httpIPC{}).Login("operator", "secret")
	if result.Success {
		t.Fatal("expected connection failure")
	}
	if !strings.Contains(result.Message, "IPC connection failed") {
		t.Fatalf("message = %q, want IPC connection failed", result.Message)
	}
}

func TestHTTPIPCTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	defer server.Close()
	setIPCBaseURLForTest(t, server.URL)

	client := &httpIPC{client: &http.Client{Timeout: 10 * time.Millisecond}}
	result := client.Login("operator", "secret")
	if result.Success {
		t.Fatal("expected timeout")
	}
	if !strings.Contains(result.Message, "IPC connection failed") {
		t.Fatalf("message = %q, want IPC connection failed", result.Message)
	}
}
