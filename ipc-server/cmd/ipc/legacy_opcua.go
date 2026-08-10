//go:build legacy_ipc_opcua_server

package main

import (
	"log"

	"github.com/abheek/goPLC/ipc-server/internal/handlers"
	"github.com/abheek/goPLC/shared/config"
)

func startLegacyOPCUAServer(cfg *config.IPCConfig) {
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
}
