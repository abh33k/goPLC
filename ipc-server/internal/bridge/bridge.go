package bridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/shared/config"
)

var cfg *config.IPCConfig
var httpClient = &http.Client{Timeout: 10 * time.Second}

// Configure sets the IPC server configuration used by Forward.
func Configure(c *config.IPCConfig) {
	cfg = c
}

func RemoteServerConfig() (config.RemoteServerConfig, bool) {
	if cfg == nil {
		return config.RemoteServerConfig{}, false
	}
	return cfg.RemoteServer, true
}

func LabelRoot() string {
	if cfg == nil || cfg.Labels.Root == "" {
		return "LabelDL"
	}
	return cfg.Labels.Root
}

// Forward POSTs body to the Loftware endpoint on the remote server
// configured via Configure, attaching HTTP Basic auth.
func Forward(endpoint string, body []byte) ([]byte, int, error) {
	if cfg == nil {
		return nil, 0, fmt.Errorf("bridge not configured")
	}
	targetURL := strings.TrimRight(cfg.RemoteServer.URL, "/") + "/" + endpoint

	log.Printf("BRIDGE -> POST %s", targetURL)
	log.Printf("BRIDGE payload: %s", MaskSensitive(body))
	correlation := fmt.Sprintf("loftware-%d", time.Now().UnixNano())
	audit.Record(audit.Input{EventType: "LOFTWARE_REQUEST", Direction: "OUTBOUND", Source: "IPC", Endpoint: endpoint, CorrelationID: correlation, RequestData: body, Details: "Request sent to Loftware"})

	req, err := http.NewRequest("POST", targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}

	if cfg.RemoteServer.Auth.Username != "" {
		cred := base64.StdEncoding.EncodeToString(
			[]byte(cfg.RemoteServer.Auth.Username + ":" + cfg.RemoteServer.Auth.Password),
		)
		req.Header.Set("Authorization", "Basic "+cred)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		audit.Record(audit.Input{EventType: "LOFTWARE_RESPONSE", Direction: "INBOUND", Source: "LOFTWARE", Endpoint: endpoint, CorrelationID: correlation, HTTPStatus: 0, Success: false, Details: err.Error()})
		return nil, 0, fmt.Errorf("remote call: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}

	log.Printf("BRIDGE <- %d %s", resp.StatusCode, string(respBody))
	success := resp.StatusCode >= 200 && resp.StatusCode < 300
	var response map[string]interface{}
	if json.Unmarshal(respBody, &response) == nil {
		if value, ok := response["success"].(bool); ok {
			success = value
		}
	}
	audit.Record(audit.Input{EventType: "LOFTWARE_RESPONSE", Direction: "INBOUND", Source: "LOFTWARE", Endpoint: endpoint, CorrelationID: correlation, ResponseData: respBody, HTTPStatus: resp.StatusCode, Success: success, Details: "Response received from Loftware"})

	return respBody, resp.StatusCode, nil
}

// PrinterAddress returns the printer host:port for a workstation.
func PrinterAddress(workstation string) string {
	if cfg == nil {
		return ""
	}
	return cfg.Printers[workstation]
}

// MaskSensitive returns body as JSON with the PSWD field masked.
func MaskSensitive(body []byte) string {
	var m map[string]interface{}
	if json.Unmarshal(body, &m) != nil {
		return string(body)
	}
	for k, v := range m {
		if strings.EqualFold(k, "PSWD") && v != nil {
			s := fmt.Sprint(v)
			if len(s) > 4 {
				m[k] = s[:2] + strings.Repeat("*", len(s)-4) + s[len(s)-2:]
			} else {
				m[k] = "****"
			}
		}
	}
	sanitized, _ := json.Marshal(m)
	return string(sanitized)
}
