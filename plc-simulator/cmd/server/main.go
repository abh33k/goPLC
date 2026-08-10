package main

import (
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/abheek/goPLC/plc-simulator/internal/engine"
	"github.com/abheek/goPLC/plc-simulator/internal/hmi"
	"github.com/abheek/goPLC/plc-simulator/internal/manager"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/shared/logging"
)

func main() {
	hmiPort := flag.Int("port", 8081, "HMI server port")
	m1Port := flag.Int("m1-port", 4840, "M1 PLC server port")
	m2Port := flag.Int("m2-port", 4841, "M2 PLC server port")
	webRoot := flag.String("web-root", ".", "Root directory for static files")
	logDir := flag.String("log-dir", "applogs", "Application log directory")
	plcConfig := flag.String("plc-config", "config/plc.yaml", "PLC simulator config file")
	flag.Parse()

	dailyLog, err := logging.NewDailyFileWriter(*logDir, "plc")
	if err != nil {
		log.Fatalf("Failed to initialize PLC log: %v", err)
	}
	defer dailyLog.Close()
	log.SetOutput(io.MultiWriter(os.Stdout, dailyLog))
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("Starting PLC HMI Application...")

	if cfg, err := config.LoadPLCSimConfig(*plcConfig); err == nil {
		if cfg.IPC.URL != "" && os.Getenv("IPC_BASE_URL") == "" {
			os.Setenv("IPC_BASE_URL", cfg.IPC.URL)
			log.Printf("PLC: IPC HTTP URL set from config: %s", cfg.IPC.URL)
		}
		if cfg.IPC.OpcUAEndpoint != "" && os.Getenv("IPC_OPCUA_ENDPOINT") == "" {
			os.Setenv("IPC_OPCUA_ENDPOINT", cfg.IPC.OpcUAEndpoint)
			log.Printf("PLC: IPC OPC UA endpoint set from config: %s", cfg.IPC.OpcUAEndpoint)
		}
	}

	mgr := manager.NewManager()

	mgr.AddPLC("PLC1", engine.EngineTypePLC1, *m1Port)
	mgr.AddPLC("PLC2", engine.EngineTypePLC2, *m2Port)

	mgr.SetupInterlocking()

	hmiServer := hmi.NewServer(mgr, *hmiPort, *webRoot)

	if err := mgr.StartAll(); err != nil {
		log.Fatalf("Failed to start managers: %v", err)
	}

	if err := hmiServer.Start(); err != nil {
		log.Fatalf("Failed to start HMI server: %v", err)
	}

	log.Printf("HMI: http://localhost:%d", *hmiPort)
	log.Printf("M1:  OPC UA opc.tcp://localhost:%d", *m1Port)
	log.Printf("M2:  OPC UA opc.tcp://localhost:%d", *m2Port)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	<-sigChan

	log.Println("Shutting down...")
	hmiServer.Stop()
	mgr.StopAll()
	log.Println("Shutdown complete")
}
