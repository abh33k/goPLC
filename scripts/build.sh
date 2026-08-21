#!/usr/bin/env bash
# Builds both server binaries, stamping the UI version
# (major.minor.yyyymmdd.iteration) via -ldflags. The iteration increments on
# every invocation; bump major/minor in shared/version/version.go.
set -euo pipefail
cd "$(dirname "$0")/.."

iter_file=".builditer"
[ -f "$iter_file" ] || echo 0 > "$iter_file"
n=$(($(cat "$iter_file") + 1))
echo "$n" > "$iter_file"
today=$(date +%Y%m%d)

ldflags="-X github.com/abheek/goPLC/shared/version.Date=$today -X github.com/abheek/goPLC/shared/version.Iteration=$n"

mkdir -p bin
(cd ipc-server && GOTOOLCHAIN=local go build -o ../bin/ipcserver -ldflags "$ldflags" ./cmd/ipc)
(cd plc-simulator && GOTOOLCHAIN=local go build -o ../bin/plcserver -ldflags "$ldflags" ./cmd/server)

echo "built bin/ipcserver bin/plcserver v0.0.$today.$n"
