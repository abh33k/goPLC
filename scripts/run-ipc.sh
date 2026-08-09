#!/bin/bash
set -e

cd "$(dirname "$0")/.."

echo "Stopping existing IPC server processes..."
pkill -f 'bin/ipcserver' 2>/dev/null || true
for i in 1 2 3 4 5 6 7 8 9 10; do
    if ! pgrep -f 'bin/ipcserver' >/dev/null; then
        break
    fi
    sleep 0.5
done

echo "Building IPC server..."
export PATH=/usr/local/go/bin:$PATH
GOTOOLCHAIN=local go build -o bin/ipcserver ./ipc-server/cmd/ipc

clear

echo "Starting IPC server..."
exec ./bin/ipcserver -config config/ipc.yaml -port 18500 "$@"
