module github.com/abheek/goPLC/ipc-server

go 1.22.0

toolchain go1.22.2

require (
	github.com/abheek/goPLC/shared v0.0.0
	golang.org/x/net v0.35.0
)

require gopkg.in/yaml.v3 v3.0.1 // indirect

replace github.com/abheek/goPLC/shared => ../shared
