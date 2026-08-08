package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/batches"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/ipc-server/internal/verification"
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
	mu            sync.Mutex
	responses     map[string]remoteResponse
	requests      []remoteRequest
	defaultRes    remoteResponse
	baseURL       string
	failDownloads bool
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
	if r.Method == http.MethodGet {
		if f.failDownloads {
			http.Error(w, "download unavailable", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/labels/":
			_, _ = io.WriteString(w, `<a href="batch.lbl">lbl</a><a href="label-1.prn">prn</a>`)
		case "/labels/batch.lbl":
			_, _ = io.WriteString(w, "CODE-1\nCODE-2\n")
		case "/labels/label-1.prn":
			_, _ = io.WriteString(w, "^XA^XZ")
		default:
			http.NotFound(w, r)
		}
		return
	}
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
	if endpoint == "JnJGenerateLabels" && response.body["success"] == true {
		response.body["download_url"] = f.baseURL + "/labels/"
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

func setupHandlerTest(t *testing.T, remote *fakeLoftware) string {
	t.Helper()
	server := httptest.NewServer(remote)
	remote.baseURL = server.URL
	root := t.TempDir()
	bridge.Configure(&config.IPCConfig{
		RemoteServer: config.RemoteServerConfig{URL: server.URL + "/api"},
		Printers:     config.PrinterConfig{},
		Labels:       config.LabelConfig{Root: root},
	})
	t.Cleanup(server.Close)
	return root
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
	_ = setupHandlerTest(t, remote)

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
	_ = setupHandlerTest(t, remote)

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
	_ = setupHandlerTest(t, remote)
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
	_ = setupHandlerTest(t, remote)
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

func TestPreparePrintDownloadFailureDoesNotCommit(t *testing.T) {
	remote := newFakeLoftware()
	remote.failDownloads = true
	setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-FAIL", Workstation: "51"})

	status, response := requestJSON(t, PreparePrint, map[string]interface{}{
		"OPERATOR": "alice",
		"MAT":      "MAT-FAIL",
		"LOT":      "LOT-FAIL",
		"QTY":      "5",
	})
	if status.Code != http.StatusBadGateway || response["success"] != false {
		t.Fatalf("response: status=%d response=%#v", status.Code, response)
	}
	operator := session.Get("ALICE")
	if operator.BCID != "" || operator.Material != "" || operator.Lot != "" || operator.LabelQty != "" {
		t.Fatalf("failed download committed session: %+v", operator)
	}
}

func TestLocalHandlersAndLogout(t *testing.T) {
	remote := newFakeLoftware()
	root := setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-789", BCID: "BCID-789"})
	batchDir := filepath.Join(root, "OBD-789", "BCID-789")
	if err := os.MkdirAll(batchDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batchDir, "BCID-789.lbl"), []byte("LABEL-789\n"), 0644); err != nil {
		t.Fatal(err)
	}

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
	status, response = requestJSON(t, VerifyLabel, map[string]interface{}{"OPERATOR": "alice", "BC2D": "LABEL-789"})
	if status.Code != http.StatusOK || response["success"] != false {
		t.Fatalf("duplicate verify response: status=%d response=%#v", status.Code, response)
	}
	status, response = requestJSON(t, VerifyLabel, map[string]interface{}{"OPERATOR": "alice", "BC2D": "UNKNOWN-LABEL"})
	if status.Code != http.StatusOK || response["success"] != false {
		t.Fatalf("unknown verify response: status=%d response=%#v", status.Code, response)
	}

	status, response = requestJSON(t, Logout, map[string]interface{}{"OPERATOR": "alice"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("logout response: status=%d response=%#v", status.Code, response)
	}
	if session.Get("ALICE") != nil {
		t.Fatal("logout did not remove session")
	}
}

func TestPrintRequestContract(t *testing.T) {
	remote := newFakeLoftware()
	root := setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-PRINT", BCID: "BCID-PRINT", Workstation: "53"})
	batchDir := filepath.Join(root, "OBD-PRINT", "BCID-PRINT")
	if err := os.MkdirAll(batchDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batchDir, "BCID-PRINT.lbl"), []byte("CODE-1\nCODE-2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batchDir, "label-1.prn"), []byte("^XA^XZ"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := batches.WriteManifest(root, batches.Manifest{
		OBD:             "OBD-PRINT",
		BCID:            "BCID-PRINT",
		DownloadedAt:    time.Now(),
		DownloadedFiles: []string{"BCID-PRINT.lbl", "label-1.prn"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, resp := requestJSON(t, PrepareVerify, map[string]interface{}{"OPERATOR": "alice"}); resp["success"] != true {
		t.Fatalf("PrepareVerify: %#v", resp)
	}

	status, response := requestJSON(t, PrintRequest, map[string]interface{}{"OPERATOR": "alice", "FLAG": 1})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("first print: status=%d response=%#v", status.Code, response)
	}
	if response["seq"] != float64(1) || response["labelCode"] != "CODE-1" || response["labelsPrinted"] != float64(1) || response["labelsTotal"] != float64(2) || response["complete"] != false {
		t.Fatalf("unexpected first print response: %#v", response)
	}

	status, response = requestJSON(t, PrintRequest, map[string]interface{}{"OPERATOR": "alice", "FLAG": 0})
	if response["seq"] != float64(1) || response["complete"] != false {
		t.Fatalf("reprint should keep seq 1: %#v", response)
	}

	ledger, err := verification.New(root).Get("BCID-PRINT", "OBD-PRINT")
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Labels[0].Prints) != 2 {
		t.Fatalf("expected 2 prints for CODE-1, got %d", len(ledger.Labels[0].Prints))
	}

	summaries, err := batches.List(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 || summaries[0].LabelsPrinted != 2 {
		t.Fatalf("unexpected batch summaries: %#v", summaries)
	}

	details, err := batches.Details(root, "OBD-PRINT", "BCID-PRINT")
	if err != nil {
		t.Fatal(err)
	}
	if len(details) != 2 || details[0].Seq != 1 || details[0].Prints != 2 || details[1].Seq != 2 || details[1].Prints != 0 {
		t.Fatalf("unexpected batch details: %#v", details)
	}

	status, response = requestJSON(t, PrintRequest, map[string]interface{}{"OPERATOR": "alice", "FLAG": 1})
	if response["seq"] != float64(2) || response["labelCode"] != "CODE-2" || response["complete"] != true {
		t.Fatalf("advance should print seq 2 and complete: %#v", response)
	}

	status, response = requestJSON(t, PrintRequest, map[string]interface{}{"OPERATOR": "alice", "FLAG": 1})
	if response["success"] != true || response["complete"] != true || response["labelsPrinted"] != float64(2) {
		t.Fatalf("post-complete request should stay complete: %#v", response)
	}
}

func TestPrintRequestValidation(t *testing.T) {
	remote := newFakeLoftware()
	root := setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-PRINT", BCID: "BCID-PRINT", Workstation: "53"})
	batchDir := filepath.Join(root, "OBD-PRINT", "BCID-PRINT")
	if err := os.MkdirAll(batchDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batchDir, "BCID-PRINT.lbl"), []byte("CODE-1\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		body   map[string]interface{}
		status int
	}{
		{name: "missing operator", body: map[string]interface{}{"FLAG": 1}, status: http.StatusBadRequest},
		{name: "no session", body: map[string]interface{}{"OPERATOR": "UNKNOWN", "FLAG": 1}, status: http.StatusUnauthorized},
		{name: "bad flag", body: map[string]interface{}{"OPERATOR": "alice", "FLAG": "x"}, status: http.StatusBadRequest},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			status, _ := requestJSON(t, PrintRequest, test.body)
			if status.Code != test.status {
				t.Fatalf("status = %d, want %d", status.Code, test.status)
			}
		})
	}
}

func TestLabelApplied(t *testing.T) {
	remote := newFakeLoftware()
	root := setupHandlerTest(t, remote)
	seedSession(t, "ALICE", &session.Session{User: "ALICE", OBD: "OBD-APP", BCID: "BCID-APP", Workstation: "53"})
	batchDir := filepath.Join(root, "OBD-APP", "BCID-APP")
	if err := os.MkdirAll(batchDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(batchDir, "BCID-APP.lbl"), []byte("CODE-1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, resp := requestJSON(t, PrepareVerify, map[string]interface{}{"OPERATOR": "alice"}); resp["success"] != true {
		t.Fatalf("PrepareVerify: %#v", resp)
	}

	status, response := requestJSON(t, LabelApplied, map[string]interface{}{"OPERATOR": "alice", "LABEL_CODE": "CODE-1"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("apply response: status=%d response=%#v", status.Code, response)
	}
	status, response = requestJSON(t, LabelApplied, map[string]interface{}{"OPERATOR": "alice", "LABEL_CODE": "CODE-1"})
	if status.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("second apply response: status=%d response=%#v", status.Code, response)
	}
	status, response = requestJSON(t, LabelApplied, map[string]interface{}{"OPERATOR": "alice", "LABEL_CODE": "UNKNOWN"})
	if status.Code != http.StatusOK || response["success"] != false {
		t.Fatalf("unknown apply should fail: status=%d response=%#v", status.Code, response)
	}

	ledger, err := verification.New(root).Get("BCID-APP", "OBD-APP")
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Labels[0].Applied) != 2 {
		t.Fatalf("expected 2 applies, got %d", len(ledger.Labels[0].Applied))
	}
}

func TestHandlerValidation(t *testing.T) {
	remote := newFakeLoftware()
	_ = setupHandlerTest(t, remote)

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
	_ = setupHandlerTest(t, remote)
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
