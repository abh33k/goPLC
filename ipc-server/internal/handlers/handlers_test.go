package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/shared/config"
)

type remoteResponse struct {
	status int
	body   map[string]interface{}
}

type remoteRequest struct {
	endpoint string
	payload  map[string]interface{}
}

type fakeLoftware struct {
	mu         sync.Mutex
	responses  map[string]remoteResponse
	requests   []remoteRequest
	defaultRes remoteResponse
}

func newFakeLoftware() *fakeLoftware {
	return &fakeLoftware{
		responses: make(map[string]remoteResponse),
		defaultRes: remoteResponse{
			status: http.StatusOK,
			body:   map[string]interface{}{"success": true, "message": "ok"},
		},
	}
}

func (f *fakeLoftware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request", http.StatusBadRequest)
		return
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	endpoint := strings.TrimPrefix(r.URL.Path, "/api/")
	f.mu.Lock()
	f.requests = append(f.requests, remoteRequest{endpoint: endpoint, payload: payload})
	response, ok := f.responses[endpoint]
	if !ok {
		response = f.defaultRes
	}
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.status)
	_ = json.NewEncoder(w).Encode(response.body)
}

func (f *fakeLoftware) setResponse(endpoint string, status int, body map[string]interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[endpoint] = remoteResponse{status: status, body: body}
}

func (f *fakeLoftware) requestsSnapshot() []remoteRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]remoteRequest, len(f.requests))
	copy(result, f.requests)
	return result
}

func setupHandlerTest(t *testing.T, remote *fakeLoftware) {
	t.Helper()
	server := httptest.NewServer(remote)
	bridge.Configure(&config.IPCConfig{
		RemoteServer: config.RemoteServerConfig{URL: server.URL + "/api"},
		Printers:     config.PrinterConfig{},
	})
	t.Cleanup(server.Close)
}

func requestJSON(t *testing.T, handler http.HandlerFunc, payload interface{}) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler(recorder, req)

	var response map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode handler response %q: %v", recorder.Body.String(), err)
	}
	return recorder, response
}

func seedSession(t *testing.T, operator string, value *session.Session) {
	t.Helper()
	session.Set(operator, value)
	t.Cleanup(func() { session.Delete(operator) })
}

func findRemoteRequest(t *testing.T, remote *fakeLoftware, endpoint string) remoteRequest {
	t.Helper()
	for _, request := range remote.requestsSnapshot() {
		if request.endpoint == endpoint {
			return request
		}
	}
	t.Fatalf("missing remote request for %s", endpoint)
	return remoteRequest{}
}

func assertPayloadFields(t *testing.T, payload map[string]interface{}, expected map[string]interface{}) {
	t.Helper()
	for key, want := range expected {
		got, ok := payload[key]
		if !ok {
			t.Errorf("payload missing %q", key)
			continue
		}
		if got != want {
			t.Errorf("payload[%q] = %#v, want %#v", key, got, want)
		}
	}
}

func TestLoginContract(t *testing.T) {
	remote := newFakeLoftware()
	remote.setResponse("JnJLogin", http.StatusOK, map[string]interface{}{"success": true, "message": "login successful"})
	setupHandlerTest(t, remote)

	status, response := requestJSON(t, Login, map[string]interface{}{"USER": "alice", "PSWD": "secret"})
	if status.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", status.Code)
	}
	if response["success"] != true || response["message"] != "login successful" {
		t.Fatalf("response = %#v", response)
	}

	request := findRemoteRequest(t, remote, "JnJLogin")
	assertPayloadFields(t, request.payload, map[string]interface{}{"USER": "alice@its.jnj.com", "PSWD": "secret"})
	operator := session.Get("ALICE")
	if operator == nil || operator.User != "ALICE" {
		t.Fatalf("expected ALICE session, got %#v", operator)
	}
	session.Delete("ALICE")
}

func TestLoginFailureDoesNotCreateSession(t *testing.T) {
	remote := newFakeLoftware()
	remote.setResponse("JnJLogin", http.StatusUnauthorized, map[string]interface{}{"success": false, "message": "invalid credentials"})
	setupHandlerTest(t, remote)

	status, response := requestJSON(t, Login, map[string]interface{}{"USER": "bad-user", "PSWD": "bad-pass"})
	if status.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status.Code)
	}
	if response["success"] != false || response["message"] != "invalid credentials" {
		t.Fatalf("response = %#v", response)
	}
	if session.Get("BAD-USER") != nil {
		t.Fatal("failed login created a session")
	}
}

func TestSessionInjectionAndClearID(t *testing.T) {
	remote := newFakeLoftware()
	remote.setResponse("JnJSearchOBD", http.StatusOK, map[string]interface{}{"success": true, "message": "OBD found"})
	remote.setResponse("JnJGetSampleLabel", http.StatusOK, map[string]interface{}{"success": true, "message": "sample ready"})
	remote.setResponse("JnJConfirmClearance", http.StatusOK, map[string]interface{}{"success": true, "message": "clearance confirmed", "clear_id": "CLEAR-123"})
	setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE"})

	status, response := requestJSON(t, SelectOBD, map[string]interface{}{"OPERATOR": "alice", "OBD": "OBD-123", "WKST": "51"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("select response: status=%d response=%#v", status.Code, response)
	}
	selectRequest := findRemoteRequest(t, remote, "JnJSearchOBD")
	assertPayloadFields(t, selectRequest.payload, map[string]interface{}{"OPERATOR": "ALICE", "OBD": "OBD-123", "WKST": "51"})

	status, response = requestJSON(t, PrintSample, map[string]interface{}{"OPERATOR": "alice"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("print response: status=%d response=%#v", status.Code, response)
	}
	printRequest := findRemoteRequest(t, remote, "JnJGetSampleLabel")
	assertPayloadFields(t, printRequest.payload, map[string]interface{}{"OPERATOR": "ALICE", "OBD": "OBD-123", "WKST": "51"})

	status, response = requestJSON(t, ClearLine, map[string]interface{}{"OPERATOR": "alice"})
	if status.Code != http.StatusOK || response["success"] != true || response["clear_id"] != "CLEAR-123" {
		t.Fatalf("clear response: status=%d response=%#v", status.Code, response)
	}
	clearRequest := findRemoteRequest(t, remote, "JnJConfirmClearance")
	assertPayloadFields(t, clearRequest.payload, map[string]interface{}{"OPERATOR": "ALICE", "OBD": "OBD-123", "WKST": "51"})
	if got := session.Get("ALICE").ClearID; got != "CLEAR-123" {
		t.Fatalf("session ClearID = %q, want CLEAR-123", got)
	}
}

func TestPreparePrintContractAndBCID(t *testing.T) {
	remote := newFakeLoftware()
	remote.setResponse("JnJGenerateLabels", http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "labels generated",
		"bcid":    "BCID-456",
		"MAT":     "MAT-456",
		"LOT":     "LOT-456",
	})
	setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-456", Workstation: "52"})

	status, response := requestJSON(t, PreparePrint, map[string]interface{}{
		"OPERATOR": "alice",
		"MAT":      "MAT-456",
		"LOT":      "LOT-456",
		"QTY":      "25",
	})
	if status.Code != http.StatusOK || response["success"] != true || response["bcid"] != "BCID-456" {
		t.Fatalf("prepare response: status=%d response=%#v", status.Code, response)
	}
	request := findRemoteRequest(t, remote, "JnJGenerateLabels")
	assertPayloadFields(t, request.payload, map[string]interface{}{
		"OPERATOR": "ALICE",
		"OBD":      "OBD-456",
		"WKST":     "52",
		"MAT":      "MAT-456",
		"LOT":      "LOT-456",
		"QTY":      "25",
	})

	operator := session.Get("ALICE")
	if operator.BCID != "BCID-456" || operator.Material != "MAT-456" || operator.Lot != "LOT-456" || operator.LabelQty != "25" {
		t.Fatalf("unexpected session after prepare: %+v", operator)
	}
}

func TestLocalHandlersAndLogout(t *testing.T) {
	remote := newFakeLoftware()
	setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-789", BCID: "BCID-789"})

	status, response := requestJSON(t, ConfirmSample, map[string]interface{}{"OPERATOR": "alice"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("confirm response: status=%d response=%#v", status.Code, response)
	}
	if !session.Get("ALICE").SampleConfirmed {
		t.Fatal("sample confirmation was not stored")
	}

	status, response = requestJSON(t, PrepareVerify, map[string]interface{}{"OPERATOR": "alice"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("prepare verify response: status=%d response=%#v", status.Code, response)
	}

	status, response = requestJSON(t, VerifyLabel, map[string]interface{}{"OPERATOR": "alice", "BC2D": "LABEL-789"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("verify response: status=%d response=%#v", status.Code, response)
	}

	status, response = requestJSON(t, Logout, map[string]interface{}{"OPERATOR": "alice"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("logout response: status=%d response=%#v", status.Code, response)
	}
	if session.Get("ALICE") != nil {
		t.Fatal("logout did not remove session")
	}
}

func TestHandlerValidation(t *testing.T) {
	remote := newFakeLoftware()
	setupHandlerTest(t, remote)

	tests := []struct {
		name    string
		handler http.HandlerFunc
		body    string
		status  int
	}{
		{name: "invalid JSON", handler: Login, body: "not-json", status: http.StatusBadRequest},
		{name: "missing user", handler: Login, body: `{}`, status: http.StatusBadRequest},
		{name: "missing operator", handler: SelectOBD, body: `{}`, status: http.StatusBadRequest},
		{name: "unknown session", handler: ClearLine, body: `{"OPERATOR":"UNKNOWN"}`, status: http.StatusUnauthorized},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(test.body))
			recorder := httptest.NewRecorder()
			test.handler(recorder, req)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, test.status, recorder.Body.String())
			}
		})
	}
}

func TestRemoteFailureIsReturned(t *testing.T) {
	remote := newFakeLoftware()
	remote.setResponse("JnJSearchOBD", http.StatusBadGateway, map[string]interface{}{"success": false, "message": "Loftware unavailable"})
	setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE"})

	status, response := requestJSON(t, SelectOBD, map[string]interface{}{"OPERATOR": "alice", "OBD": "OBD-FAIL", "WKST": "51"})
	if status.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", status.Code)
	}
	if response["success"] != false || response["message"] != "Loftware unavailable" {
		t.Fatalf("response = %#v", response)
	}
	if value := session.Get("ALICE"); value.OBD != "" || value.Workstation != "" {
		t.Fatalf("failed OBD selection updated session: %+v", value)
	}
}
