package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadIPCConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipc.yaml")
	data := []byte(`port: 8082
remoteServer:
  url: http://loftware/api
  auth:
    username: user
    password: pass
labels:
  root: labels
plcs:
  - id: plc.M1
    endpoint: opc.tcp://localhost:4840
    enabled: true
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadIPCConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8082 || cfg.RemoteServer.URL != "http://loftware/api" || cfg.Labels.Root != "labels" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.PLCs) != 1 || cfg.PLCs[0].ID != "plc.M1" || !cfg.PLCs[0].Enabled {
		t.Fatalf("unexpected PLC config: %+v", cfg.PLCs)
	}
}

func TestLoadPLCSimConfigAndMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plc.yaml")
	if err := os.WriteFile(path, []byte("hmi:\n  port: 8081\nworkflow:\n  cycleTimeMs: 30000\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadPLCSimConfig(path)
	if err != nil || cfg.HMI.Port != 8081 || cfg.Workflow.CycleTimeMs != 30000 {
		t.Fatalf("config = %+v, err = %v", cfg, err)
	}
	if _, err := LoadIPCConfig(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("expected missing file error")
	}
}

func TestConfigHelpers(t *testing.T) {
	cfg := &Config{CurrentEnv: "dev", Environments: map[string]RemoteServerConfig{"dev": {URL: "http://dev"}}, Printers: PrinterConfig{"51": "printer:9100"}}
	if cfg.RemoteServer().URL != "http://dev" || cfg.PrinterAddress("51") != "printer:9100" {
		t.Fatal("config helper returned incorrect values")
	}
	if cfg.PrinterAddress("unknown") != "" || (&Config{}).RemoteServer() != nil {
		t.Fatal("empty config helper returned unexpected value")
	}
}
