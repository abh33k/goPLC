package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRemoteRequest struct {
	Endpoint string
	Payload  map[string]interface{}
}

type fakeLoftware struct {
	mu            sync.Mutex
	requests      []recordedRemoteRequest
	failEndpoints map[string]bool
	baseURL       string
}

func newFakeLoftware() *fakeLoftware {
	return &fakeLoftware{failEndpoints: make(map[string]bool)}
}

func (f *fakeLoftware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/labels/":
			_, _ = io.WriteString(w, `<a href="E2E-BCID-001.lbl">lbl</a><a href="label-1.prn">prn</a>`)
		case "/labels/E2E-BCID-001.lbl":
			_, _ = io.WriteString(w, "LABEL-001\nLABEL-002\nLABEL-003\n")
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
	f.requests = append(f.requests, recordedRemoteRequest{Endpoint: endpoint, Payload: payload})
	fail := f.failEndpoints[endpoint]
	f.mu.Unlock()

	if fail {
		writeRemoteJSON(w, http.StatusBadGateway, map[string]interface{}{
			"success": false,
			"message": "simulated Loftware failure",
		})
		return
	}

	response := map[string]interface{}{"success": true, "message": "ok"}
	switch endpoint {
	case "JnJLogin":
		response["message"] = "login successful"
	case "JnJSearchOBD":
		response["message"] = "OBD found"
	case "JnJGetSampleLabel":
		response["message"] = "sample label ready"
	case "JnJConfirmClearance":
		response["message"] = "clearance confirmed"
		response["clear_id"] = "E2E-CLEAR-001"
	case "JnJGenerateLabels":
		response["message"] = "labels generated"
		response["bcid"] = "E2E-BCID-001"
		response["download_url"] = f.baseURL + "/labels/"
	default:
		response["message"] = "handled"
	}
	writeRemoteJSON(w, http.StatusOK, response)
}

func writeRemoteJSON(w http.ResponseWriter, status int, response map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}

func (f *fakeLoftware) requestsSnapshot() []recordedRemoteRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]recordedRemoteRequest, len(f.requests))
	copy(result, f.requests)
	return result
}

func (f *fakeLoftware) fail(endpoint string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failEndpoints[endpoint] = true
}

func startIPCForTest(t *testing.T, remoteURL string) string {
	t.Helper()

	root := repositoryRoot(t)
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "ipc.yaml")
	config := fmt.Sprintf("remoteServer:\n  url: %s/api\n  auth:\n    username: test-user\n    password: test-pass\nprinters: {}\nlabels:\n  root: %s/LabelDL\n", remoteURL, tempDir)
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatalf("write IPC test config: %v", err)
	}

	binaryPath := filepath.Join(tempDir, "ipcserver")
	build := exec.Command("go", "build", "-o", binaryPath, "./ipc-server/cmd/ipc")
	build.Dir = root
	build.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build IPC server: %v\n%s", err, output)
	}

	port := freeTCPPort(t)
	baseURL := "http://127.0.0.1:" + port
	cmd := exec.Command(binaryPath, "-config", configPath, "-port", port)
	cmd.Dir = root
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start IPC server: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	client := &http.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		response, err := client.Get(baseURL + "/health")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return baseURL
			}
		}
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			t.Fatalf("IPC server exited during startup: %s", output.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("IPC server did not become ready: %s", output.String())
	return ""
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test filename")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "../../.."))
}

func freeTCPPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve TCP port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	return fmt.Sprintf("%d", port)
}

func useHTTPIPC(t *testing.T, baseURL string) {
	t.Helper()
	previousIPC := ipc
	previousBaseURL, hadBaseURL := os.LookupEnv("IPC_BASE_URL")
	ipc = &httpIPC{}
	if err := os.Setenv("IPC_BASE_URL", baseURL); err != nil {
		t.Fatalf("set IPC_BASE_URL: %v", err)
	}
	t.Cleanup(func() {
		ipc = previousIPC
		if hadBaseURL {
			_ = os.Setenv("IPC_BASE_URL", previousBaseURL)
		} else {
			_ = os.Unsetenv("IPC_BASE_URL")
		}
	})
}

func setupHTTPM1(t *testing.T, m1, m2 *Engine) {
	t.Helper()
	m1.SetM2Engine(m2)
	m1.Start()
	m2.Start()
	t.Cleanup(func() {
		m1.Stop()
		m2.Stop()
	})

	if err := m1.Login("e2e-m1", "pass"); err != nil {
		t.Fatalf("M1 login: %v", err)
	}
	if err := m1.SelectOBD("E2E-OBD", "51"); err != nil {
		t.Fatalf("M1 select OBD: %v", err)
	}
	if err := m1.PrintSample(); err != nil {
		t.Fatalf("M1 print sample: %v", err)
	}
	if err := m1.ConfirmSample(); err != nil {
		t.Fatalf("M1 confirm sample: %v", err)
	}
	if err := m1.ClearLine(); err != nil {
		t.Fatalf("M1 clear line: %v", err)
	}
	if err := m2.Login("e2e-m2", "pass"); err != nil {
		t.Fatalf("M2 login: %v", err)
	}
}

func TestHTTPIPCEndToEndWorkflow(t *testing.T) {
	remote := newFakeLoftware()
	remoteServer := httptest.NewServer(remote)
	defer remoteServer.Close()
	remote.baseURL = remoteServer.URL

	ipcURL := startIPCForTest(t, remoteServer.URL)
	useHTTPIPC(t, ipcURL)
	m1 := NewEngine("PLC1", EngineTypePLC1, 100)
	m2 := NewEngine("PLC2", EngineTypePLC2, 100)
	setupHTTPM1(t, m1, m2)

	if err := m1.PreparePrint("E2E-MAT", "E2E-LOT", 3); err != nil {
		t.Fatalf("M1 prepare print: %v", err)
	}

	m1State := m1.GetState()
	if m1.GetCurrentState() != "PREPARED" {
		t.Fatalf("expected M1 PREPARED, got %s", m1.GetCurrentState())
	}
	if m1State.Batch.ClearID != "E2E-CLEAR-001" || m1State.Batch.BCID != "E2E-BCID-001" {
		t.Fatalf("unexpected M1 IPC values: clearID=%q bcid=%q", m1State.Batch.ClearID, m1State.Batch.BCID)
	}

	m2State := m2.GetState()
	if m2.GetCurrentState() != "PREPARED" {
		t.Fatalf("expected M2 PREPARED, got %s", m2.GetCurrentState())
	}
	if m2State.Batch.OBD != "E2E-OBD" || m2State.Batch.BCID != "E2E-BCID-001" ||
		m2State.Batch.ClearID != "E2E-CLEAR-001" || m2State.Batch.Quantity != 3 {
		t.Fatalf("unexpected M2 synced batch: %+v", m2State.Batch)
	}

	requests := remote.requestsSnapshot()
	var endpoints []string
	for _, request := range requests {
		endpoints = append(endpoints, request.Endpoint)
	}
	expected := []string{
		"JnJLogin",
		"JnJSearchOBD",
		"JnJGetSampleLabel",
		"JnJConfirmClearance",
		"JnJLogin",
		"JnJGenerateLabels",
	}
	if fmt.Sprint(endpoints) != fmt.Sprint(expected) {
		t.Fatalf("unexpected Loftware call order: got %v want %v", endpoints, expected)
	}

	for _, request := range requests {
		if request.Endpoint != "JnJGenerateLabels" {
			continue
		}
		if request.Payload["OPERATOR"] != "E2E-M1" || request.Payload["OBD"] != "E2E-OBD" ||
			request.Payload["WKST"] != "51" || request.Payload["MAT"] != "E2E-MAT" ||
			request.Payload["LOT"] != "E2E-LOT" || request.Payload["QTY"] != "3" {
			t.Fatalf("unexpected generate-labels payload: %+v", request.Payload)
		}
		return
	}
	t.Fatal("missing JnJGenerateLabels request")
}

func TestHTTPIPCEndToEndPreparePrintFailureDoesNotCommit(t *testing.T) {
	remote := newFakeLoftware()
	remote.fail("JnJGenerateLabels")
	remoteServer := httptest.NewServer(remote)
	defer remoteServer.Close()
	remote.baseURL = remoteServer.URL

	ipcURL := startIPCForTest(t, remoteServer.URL)
	useHTTPIPC(t, ipcURL)
	m1 := NewEngine("PLC1", EngineTypePLC1, 100)
	m2 := NewEngine("PLC2", EngineTypePLC2, 100)
	setupHTTPM1(t, m1, m2)

	if err := m1.PreparePrint("E2E-MAT", "E2E-LOT", 3); err == nil {
		t.Fatal("expected PreparePrint to fail")
	}
	if m1.GetCurrentState() != "LINE_CLEARED" {
		t.Fatalf("expected M1 to remain LINE_CLEARED, got %s", m1.GetCurrentState())
	}
	if m2.GetCurrentState() != "LOGGED_IN" {
		t.Fatalf("expected M2 to remain LOGGED_IN, got %s", m2.GetCurrentState())
	}
	if batch := m1.GetState().Batch; batch.Mat != "" || batch.Lot != "" || batch.Quantity != 0 || batch.BCID != "" {
		t.Fatalf("M1 batch was partially committed: %+v", batch)
	}
}
