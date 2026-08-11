package config

import (
	"os"
	"sync"

	"gopkg.in/yaml.v3"
)

// Auth represents authentication credentials
type Auth struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// PLCConfig represents a single PLC configuration
type PLCConfig struct {
	ID       string `yaml:"id"`
	Endpoint string `yaml:"endpoint"`
	Name     string `yaml:"name"`
	PollRate int    `yaml:"pollRate"`
	Enabled  bool   `yaml:"enabled"`
}

// RemoteServerConfig represents the remote server configuration
type RemoteServerConfig struct {
	URL  string `yaml:"url"`
	Auth Auth   `yaml:"auth"`
}

// PrinterConfig represents printer mappings
type PrinterConfig map[string]string

type LabelConfig struct {
	Root string `yaml:"root"`
}

type AuditConfig struct {
	Database      string   `yaml:"database"`
	Timezone      string   `yaml:"timezone"`
	AdminUser     string   `yaml:"adminUser"`
	AdminPassword string   `yaml:"adminPassword"`
}

// PLCServerConfig represents the PLC simulator server configuration
type PLCServerConfig struct {
	ID         string `yaml:"id"`
	Endpoint   string `yaml:"endpoint"`
	Port       int    `yaml:"port"`
	Name       string `yaml:"name"`
	UpdateRate int    `yaml:"updateRate"`
}

// HMIServerConfig represents the HMI server configuration
type HMIServerConfig struct {
	Port int `yaml:"port"`
}

// WorkflowConfig represents workflow settings
type WorkflowConfig struct {
	CycleTimeMs int32 `yaml:"cycleTimeMs"`
}

// OpcUAConfig holds OPC UA settings for the IPC server.
type OpcUAConfig struct {
	Port int `yaml:"port"`
	// Namespace is the OPC UA namespace URI that hosts the mailbox tags for the
	// IPC OPC UA client. Defaults to the mailbox contract URI when empty.
	Namespace string `yaml:"namespace"`
}

// DashboardConfig holds IPC dashboard settings.
type DashboardConfig struct {
	// BatchRefreshSec is how often the Batch Management tab polls /api/batches.
	// Zero or negative falls back to the 5s default.
	BatchRefreshSec int `yaml:"batchRefreshSec"`
}

// IPCConfig is the configuration for the IPC server
type IPCConfig struct {
	Port         int                `yaml:"port"`
	OpcUA        OpcUAConfig        `yaml:"opcua"`
	PLCs         []PLCConfig        `yaml:"plcs"`
	RemoteServer RemoteServerConfig `yaml:"remoteServer"`
	Printers     PrinterConfig      `yaml:"printers"`
	Labels       LabelConfig        `yaml:"labels"`
	Audit        AuditConfig        `yaml:"audit"`
	Dashboard    DashboardConfig    `yaml:"dashboard"`
}

// PLCSimIPCConfig tells the PLC simulator where to reach the IPC server.
type PLCSimIPCConfig struct {
	URL           string `yaml:"url"`
	OpcUAEndpoint string `yaml:"opcuaEndpoint"`
}

// PLCSimConfig is the configuration for the PLC simulator
type PLCSimConfig struct {
	PLCs     []PLCServerConfig `yaml:"plcs"`
	HMI      HMIServerConfig   `yaml:"hmi"`
	Workflow WorkflowConfig    `yaml:"workflow"`
	IPC      PLCSimIPCConfig   `yaml:"ipc"`
}

// Config is the top-level configuration
type Config struct {
	CurrentEnv   string                        `yaml:"current_env"`
	Environments map[string]RemoteServerConfig `yaml:"environments"`
	PLCs         []PLCConfig                   `yaml:"plcs"`
	Printers     PrinterConfig                 `yaml:"printers"`
}

var (
	globalConfig *Config
	configMu     sync.RWMutex
)

// LoadConfig loads configuration from a YAML file
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	configMu.Lock()
	globalConfig = &cfg
	configMu.Unlock()

	return &cfg, nil
}

// Get returns the global configuration
func Get() *Config {
	configMu.RLock()
	defer configMu.RUnlock()
	return globalConfig
}

// LoadPLCSimConfig loads PLC simulator configuration
func LoadPLCSimConfig(path string) (*PLCSimConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg PLCSimConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// LoadIPCConfig loads IPC server configuration
func LoadIPCConfig(path string) (*IPCConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var cfg IPCConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// RemoteServer returns the remote server config for the current environment
func (c *Config) RemoteServer() *RemoteServerConfig {
	if c == nil {
		return nil
	}
	if server, ok := c.Environments[c.CurrentEnv]; ok {
		return &server
	}
	return nil
}

// PrinterAddress returns the printer address for a workstation
func (c *Config) PrinterAddress(workstation string) string {
	if c == nil {
		return ""
	}
	return c.Printers[workstation]
}
