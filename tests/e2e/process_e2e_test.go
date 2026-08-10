package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/abheek/goPLC/tests/mock"
)

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func waitHTTP(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 500 {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", url)
}

func writeProcessConfigs(t *testing.T, configDir string, loftware *mock.FakeLoftware, ipcPort, hmiPort, m1Port, m2Port int, labelRoot string) (string, string) {
	t.Helper()
	ipcConfig := fmt.Sprintf(`port: %d
opcua:
  port: %d
  namespace: "urn:goplc:plc"
plcs:
  - id: plc.M1
    endpoint: "opc.tcp://localhost:%d"
    enabled: true
  - id: plc.M2
    endpoint: "opc.tcp://localhost:%d"
    enabled: true
remoteServer:
  url: %q
  auth:
    username: ""
    password: ""
printers: {}
labels:
  root: %q
`, ipcPort, freePort(t), m1Port, m2Port, loftware.APIURL(), labelRoot)
	plcConfig := fmt.Sprintf(`ipc:
  url: "http://127.0.0.1:%d"
  opcuaEndpoint: "opc.tcp://127.0.0.1:%d"
plcs: []
  port: %d
workflow:
  cycleTimeMs: 30000
`, ipcPort, freePort(t), hmiPort)
	ipcPath := filepath.Join(configDir, "ipc.yaml")
	plcPath := filepath.Join(configDir, "plc.yaml")
	if err := os.WriteFile(ipcPath, []byte(ipcConfig), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plcPath, []byte(plcConfig), 0644); err != nil {
		t.Fatal(err)
	}
	return ipcPath, plcPath
}

func postAction(t *testing.T, url string, payload map[string]interface{}) map[string]interface{} {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out["success"].(bool) {
		t.Fatalf("action failed with HTTP %d: %v", resp.StatusCode, out)
	}
	return out
}

func TestProcessWorkflowAgainstMockLoftware(t *testing.T) {
	if os.Getenv("GOPLC_PROCESS_E2E") != "1" {
		t.Skip("set GOPLC_PROCESS_E2E=1 to run the process-level PLC/IPC/OPC-UA test")
	}
	root := projectRoot(t)
	remote := mock.NewFakeLoftware(t)
	remote.SetLabels("/labels/", "CODE-1\n", map[string]string{"label-1.prn": "^XA^XZ"})
	remote.SetResponse("JnJLogin", 200, map[string]interface{}{"success": true})
	remote.SetResponse("JnJSearchOBD", 200, map[string]interface{}{"success": true})
	remote.SetResponse("JnJGetSampleLabel", 200, map[string]interface{}{"success": true})
	remote.SetResponse("JnJConfirmClearance", 200, map[string]interface{}{"success": true, "clear_id": "CLEAR-E2E"})
	remote.SetResponse("JnJGenerateLabels", 200, map[string]interface{}{"success": true, "bcid": "BCID-E2E", "MAT": "MAT-E2E", "LOT": "LOT-E2E"})

	work := t.TempDir()
	labelRoot := filepath.Join(work, "labels")
	ipcPort, hmiPort, m1Port, m2Port := freePort(t), freePort(t), freePort(t), freePort(t)
	ipcConfig, plcConfig := writeProcessConfigs(t, work, remote, ipcPort, hmiPort, m1Port, m2Port, labelRoot)
	plcBinary := filepath.Join(work, "plcserver")
	ipcBinary := filepath.Join(work, "ipcserver")
	for _, command := range [][2]string{{plcBinary, "./plc-simulator/cmd/server"}, {ipcBinary, "./ipc-server/cmd/ipc"}} {
		cmd := exec.Command("go", "build", "-o", command[0], command[1])
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", command[1], err, output)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ipc := exec.CommandContext(ctx, ipcBinary, "-config", ipcConfig, "-port", strconv.Itoa(ipcPort), "-log-dir", filepath.Join(work, "logs"))
	ipc.Dir = root
	ipc.Stdout, ipc.Stderr = os.Stdout, os.Stderr
	if err := ipc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ipc.Process.Kill(); _ = ipc.Wait() })
	waitHTTP(t, fmt.Sprintf("http://127.0.0.1:%d/health", ipcPort))

	plc := exec.CommandContext(ctx, plcBinary, "-port", strconv.Itoa(hmiPort), "-m1-port", strconv.Itoa(m1Port), "-m2-port", strconv.Itoa(m2Port), "-web-root", root, "-log-dir", filepath.Join(work, "logs"), "-plc-config", plcConfig)
	plc.Dir = root
	plc.Stdout, plc.Stderr = os.Stdout, os.Stderr
	if err := plc.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plc.Process.Kill(); _ = plc.Wait() })
	waitHTTP(t, fmt.Sprintf("http://127.0.0.1:%d/api/status", hmiPort))
	// The IPC client connects asynchronously to both PLC OPC-UA servers. Wait
	// for the subscriptions before issuing the first mailbox request; otherwise
	// a one-shot strobe can be raised before the monitored item exists.
	time.Sleep(2 * time.Second)

	hmiURL := fmt.Sprintf("http://127.0.0.1:%d/api/action", hmiPort)
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC2", "action": "login", "data": map[string]interface{}{"username": "checker", "password": "pw"}})
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC1", "action": "login", "data": map[string]interface{}{"username": "operator", "password": "pw"}})
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC1", "action": "selectOBD", "data": map[string]interface{}{"obd": "OBD-E2E", "workstation": "51"}})
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC1", "action": "printSample"})
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC1", "action": "confirmSample"})
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC1", "action": "clearLine"})
	postAction(t, hmiURL, map[string]interface{}{"plc": "PLC1", "action": "preparePrint", "data": map[string]interface{}{"mat": "MAT-E2E", "lot": "LOT-E2E", "quantity": 1}})
	if remote.RequestCount("JnJGenerateLabels") != 1 {
		t.Fatalf("generate calls=%d", remote.RequestCount("JnJGenerateLabels"))
	}
	if _, err := os.Stat(filepath.Join(labelRoot, "OBD-E2E", "BCID-E2E", "BCID-E2E.lbl")); err != nil {
		t.Fatalf("downloaded label missing: %v", err)
	}
}
