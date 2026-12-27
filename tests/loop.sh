#!/usr/bin/env bash
# Checks in a real browser that a looped backing track keeps the beat, at full
# speed and slowed down, in its key or transposed. Needs Go, Node 22+, FFmpeg and Chrome; silent.
# Usage: ./tests/loop.sh
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
PORT=${JAMCAPTURE_LOOP_PORT:-8097}
WORK=$(mktemp -d)
SERVER=""
cleanup() {
    [ -n "$SERVER" ] && kill "$SERVER" 2>/dev/null || true
    rm -rf "$WORK"
}
trap cleanup EXIT

(cd "$ROOT" && go build -o "$WORK/jamcapture" .)
mkdir -p "$WORK/Recordings" "$WORK/BackingTracks"
# A 440 Hz tone, with a click at 2 s, and one at 9 s for the join.
ffmpeg -v error -f lavfi -i "aevalsrc='0.1*sin(2*PI*440*t)+if(between(t,2,2.005)+between(t,9,9.005),0.8,0)':s=48000:d=20" -ac 2 "$WORK/BackingTracks/click.wav"
cat > "$WORK/config.yaml" <<YAML
version: 2
active_config: loop
audio: {backend: pipewire, sample_rate: 48000}
globals:
  output:
    recordings_directory: $WORK/Recordings
    backingtracks_directory: $WORK/BackingTracks
definitions:
  channels:
    - {id: guitar, name: guitar, type: hardware, sources: ["in:capture_FL"], audiomode: mono, volume: 1}
configs:
  loop:
    channels: [{ref: guitar}]
    output: {format: flac}
YAML

HOME="$WORK" "$WORK/jamcapture" serve --no-tray --port "$PORT" --config "$WORK/config.yaml" > "$WORK/serve.log" 2>&1 &
SERVER=$!
for _ in $(seq 50); do curl -sf "http://localhost:$PORT/" > /dev/null && break; sleep 0.2; done
curl -sf "http://localhost:$PORT/" > /dev/null || { cat "$WORK/serve.log"; exit 1; }
node "$ROOT/tests/loop.mjs" "http://localhost:$PORT" click.wav
