package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/handlers"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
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
	log.Printf("IPC server using remote server: %s", cfg.RemoteServer.URL)

	if cfg.OpcUA.Port > 0 {
		opcuaSrv := handlers.NewOPCUAServer(&handlers.OPCUAConfig{Port: cfg.OpcUA.Port, PKIDir: "pki"})
		go func() {
			if err := opcuaSrv.Start(); err != nil {
				log.Printf("OPC UA server error: %v", err)
			}
		}()
		defer opcuaSrv.Stop()
		log.Printf("OPC UA server configured on port %d", cfg.OpcUA.Port)
	}

	serverPort := cfg.Port
	if *portOverride != 0 {
		serverPort = *portOverride
	}
	if serverPort == 0 {
		serverPort = 18500
	}
	addr := fmt.Sprintf(":%d", serverPort)
	log.Printf("IPC server starting on %s", addr)
	log.Fatal(http.ListenAndServe(addr, newMux()))
}
