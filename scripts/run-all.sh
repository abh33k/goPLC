#!/bin/bash
set -e

cd "$(dirname "$0")/.."

cleanup() {
    echo ""
    echo "Shutting down..."
    kill $SERVER_PID 2>/dev/null || true
    wait $SERVER_PID 2>/dev/null || true
    echo "Shutdown complete"
}

trap cleanup SIGINT SIGTERM

echo "Building server..."
GOTOOLCHAIN=local go build -o bin/server ./plc-simulator/cmd/server

clear

echo "Starting server..."
./bin/server &
SERVER_PID=$!

echo ""
echo "=== Services Started ==="
echo "HMI: http://localhost:8081"
echo "M1:  TCP localhost:4840"
echo "M2:  TCP localhost:4841"
echo ""
echo "Press Ctrl+C to stop all services"
echo ""

wait $SERVER_PID
