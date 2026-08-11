package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/handlers"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/ipc-server/internal/opcuaclient"
	"github.com/abheek/goPLC/ipc-server/internal/webui"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/shared/logging"
)

func main() {
	configPath := flag.String("config", "config/ipc.yaml", "Configuration file path")
	portOverride := flag.Int("port", 0, "HTTP server port (overrides config)")
	logDir := flag.String("log-dir", "applogs", "Application log directory")
	flag.Parse()

	dailyLog, err := logging.NewDailyFileWriter(*logDir, "ipc")
	if err != nil {
		log.Fatalf("Failed to initialize IPC log: %v", err)
	}
	defer dailyLog.Close()
	output := io.MultiWriter(os.Stdout, dailyLog)
	log.SetOutput(output)
	logx.SetOutput(output)
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	cfg, err := config.LoadIPCConfig(*configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	bridge.Configure(cfg)
	if err := audit.Configure(cfg.Audit); err != nil {
		log.Fatalf("Failed to initialize audit store: %v", err)
	}
	webui.ConfigureAdmin(cfg.Audit.AdminUser, cfg.Audit.AdminPassword)
	log.Printf("IPC server using remote server: %s", cfg.RemoteServer.URL)

	startLegacyOPCUAServer(cfg)

	oc := opcuaclient.NewManager(cfg)
	oc.Start()
	defer oc.Stop()
	handlers.SetPLCStatusProvider(oc)
	handlers.SetDashboardRefresh(cfg.Dashboard.BatchRefreshSec)

	serverPort := cfg.Port
	if *portOverride != 0 {
		serverPort = *portOverride
	}
	if serverPort == 0 {
		serverPort = 8082
	}
	addr := fmt.Sprintf(":%d", serverPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("IPC server listen on %s: %v", addr, err)
	}
	log.Printf("IPC server starting on %s", addr)
	handlers.SetServerState("running")
	log.Fatal(http.Serve(ln, newMux()))
}
