module github.com/abheek/goPLC/plc-simulator

go 1.22.0

toolchain go1.22.2

require (
	github.com/abheek/goPLC/shared v0.0.0
	github.com/gorilla/websocket v1.5.3
)

require github.com/gopcua/opcua v0.7.0 // indirect

replace github.com/abheek/goPLC/shared => ../shared
