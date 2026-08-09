#!/bin/bash
set -e

cd "$(dirname "$0")/.."

echo "Stopping existing server processes..."
pkill -f 'bin/(server|plcserver)' 2>/dev/null || true
for i in 1 2 3 4 5 6 7 8 9 10; do
    if ! pgrep -f 'bin/(server|plcserver)' >/dev/null; then
        break
    fi
    sleep 0.5
done

echo "Building server..."
export PATH=/usr/local/go/bin:$PATH
GOTOOLCHAIN=local go build -o bin/server ./plc-simulator/cmd/server

clear

echo "Starting server..."
exec ./bin/server "$@"
