package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/logx"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/shared/logging"
)

func main() {
	configPath := flag.String("config", "config/ipc.yaml", "Configuration file path")
	port := flag.Int("port", 18500, "HTTP server port")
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

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("IPC server starting on %s", addr)
	log.Fatal(http.ListenAndServe(addr, newMux()))
}
