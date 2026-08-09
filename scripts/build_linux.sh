#!/bin/bash
set -e
cd /home/abheek/projects/goPLC

OUT="linux-export"
rm -rf "$OUT"
mkdir -p "$OUT"/{plc-simulator/web/static/{js,assets},config,LabelDL,gen,logs}

LDFLAGS="-s -w"

echo "Building plcserver (linux)..."
GOOS=linux GOARCH=amd64 GOTOOLCHAIN=local go build -ldflags="$LDFLAGS" -o "$OUT/plcserver" ./plc-simulator/cmd/server

echo "Building ipcserver (linux)..."
cd ipc-server
GOWORK=off GOOS=linux GOARCH=amd64 GOTOOLCHAIN=local go build -mod=vendor -ldflags="$LDFLAGS" -o "../$OUT/ipcserver" ./cmd/ipc
cd /home/abheek/projects/goPLC

echo "Building lms (linux)..."
cd /home/abheek/projects/goLMS
GOOS=linux GOARCH=amd64 go build -ldflags="$LDFLAGS" -o /home/abheek/projects/goPLC/"$OUT/lms" .
cd /home/abheek/projects/goPLC

echo "Copying config..."
cp config/ipc.yaml "$OUT/config/"

echo "Copying web assets..."
cp plc-simulator/web/static/index.html "$OUT/plc-simulator/web/static/"
cp plc-simulator/web/static/preset.ini "$OUT/plc-simulator/web/static/"
cp plc-simulator/web/static/js/app.js "$OUT/plc-simulator/web/static/js/"
cp plc-simulator/web/static/assets/*.svg "$OUT/plc-simulator/web/static/assets/"

cp scripts/test_opcua.py "$OUT/"
cat > "$OUT/requirements.txt" << 'REQ'
asyncua>=1.1
REQ

if [ -d /home/abheek/projects/goLMS/gen ]; then
  cp -r /home/abheek/projects/goLMS/gen/* "$OUT/gen/"
fi

echo "Creating run.sh..."
cat > "$OUT/run.sh" << 'SH'
#!/bin/bash
set -e

DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$DIR"

# Kill any leftovers from a prior run
pkill -f "./lms" 2>/dev/null || true
pkill -f "./ipcserver" 2>/dev/null || true
pkill -f "./plcserver" 2>/dev/null || true
sleep 1

echo "Starting goLMS Label Management..."
./lms &
LMS_PID=$!

echo "Starting IPC Server..."
./ipcserver -config config/ipc.yaml &
IPC_PID=$!

sleep 2

echo "Starting PLC HMI..."
./plcserver -web-root . &
PLC_PID=$!

echo ""
echo "============================================"
echo " All services started"
echo "   LMS:  http://localhost:8090"
echo "   IPC:  http://localhost:18500  (OPC UA: port 4842)"
echo "   HMI:  http://localhost:8081"
echo "============================================"
echo ""
echo "Press Ctrl+C to stop all services."

trap "echo 'Stopping...'; kill $LMS_PID $IPC_PID $PLC_PID 2>/dev/null; wait; echo 'All stopped.'" INT TERM
wait
SH
chmod +x "$OUT/run.sh"

echo "Creating Dockerfile..."
cat > "$OUT/Dockerfile" << 'DF'
FROM alpine:3.20

RUN apk add --no-cache ca-certificates

WORKDIR /app

COPY . .

EXPOSE 8081 18500 8090 4840 4841 4842

CMD ["./run.sh"]
DF

echo "Packaging tar.gz..."
rm -f linux-export.tar.gz
tar -czf linux-export.tar.gz "$OUT/"

echo "Done. Created linux-export.tar.gz ($(du -sh linux-export.tar.gz | cut -f1))"
