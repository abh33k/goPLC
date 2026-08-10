//go:build !legacy_ipc_opcua_server

package main

import "github.com/abheek/goPLC/shared/config"

func startLegacyOPCUAServer(_ *config.IPCConfig) {}
