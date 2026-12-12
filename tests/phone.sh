#!/usr/bin/env bash
# Checks that every page of the web UI fits a phone screen (no sideways
# scrolling), with a long recordings folder. Needs Go, Node 22+ and Chrome;
# no audio: the pages are only displayed. Usage: ./tests/phone.sh
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
PORT=${JAMCAPTURE_PHONE_PORT:-8098}
WORK=$(mktemp -d)
SERVER=""
cleanup() {
    [ -n "$SERVER" ] && kill "$SERVER" 2>/dev/null || true
    rm -rf "$WORK"
}
trap cleanup EXIT

(cd "$ROOT" && go build -o "$WORK/jamcapture" .)
long="$WORK/recordings_of_my_jam_sessions_with_a_name_that_has_no_space/Recordings"
mkdir -p "$long"
cat > "$WORK/config.yaml" <<YAML
version: 2
active_config: phone
audio: {backend: pipewire, sample_rate: 48000}
globals:
  output:
    recordings_directory: $long
definitions:
  channels:
    - {id: guitar, name: guitar, type: hardware, sources: ["in:capture_FL"], audiomode: mono, volume: 1}
configs:
  phone:
    channels: [{ref: guitar}]
    output: {format: flac}
YAML

HOME="$WORK" "$WORK/jamcapture" serve --no-tray --port "$PORT" --config "$WORK/config.yaml" > "$WORK/serve.log" 2>&1 &
SERVER=$!
for _ in $(seq 50); do curl -sf "http://localhost:$PORT/" > /dev/null && break; sleep 0.2; done
curl -sf "http://localhost:$PORT/" > /dev/null || { cat "$WORK/serve.log"; exit 1; }
node "$ROOT/tests/phone.mjs" "http://localhost:$PORT"
