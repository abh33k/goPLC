module github.com/abheek/goPLC/plc-simulator

go 1.23

require (
	github.com/abheek/goPLC/shared v0.0.0
	github.com/gorilla/websocket v1.5.3
)

require (
	github.com/awcullen/opcua v1.4.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/abheek/goPLC/shared => ../shared
