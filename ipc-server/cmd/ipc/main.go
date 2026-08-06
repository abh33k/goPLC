package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/shared/config"
)

func main() {
	configPath := flag.String("config", "config/ipc.yaml", "Configuration file path")
	port := flag.Int("port", 18500, "HTTP server port")
	flag.Parse()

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
