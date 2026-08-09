module github.com/abheek/goPLC/ipc-server

go 1.26.0

require (
	github.com/abheek/goPLC/shared v0.0.0
	github.com/awcullen/opcua v1.4.0
	golang.org/x/net v0.35.0
)

require (
	github.com/djherbis/buffer v1.2.0 // indirect
	github.com/gammazero/deque v1.0.0 // indirect
	github.com/gammazero/workerpool v1.1.3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/abheek/goPLC/shared => ../shared
