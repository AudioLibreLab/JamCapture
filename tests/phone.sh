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
backing="$WORK/BackingTracks"
mkdir -p "$long" "$backing"
# A recording that is a backing track, and a file added by hand (empty: only listed).
take="A_song_with_a_rather_long_name_20261219_083109"
touch "$long/$take.mkv" "$long/$take.flac" "$backing/$take.flac" "$backing/An_added_backing_track_with_a_long_name_100bpm.mp3"
# The Practice page shows the current track.
cat > "$backing/conf.yaml" <<YAML
selected_backingtrack: $take.flac
tracks:
  $take.flac: {loop: {enabled: true, start: 62.5, end: 125.25}, speed: 70, link: 'https://example.com/a'}
  An_added_backing_track_with_a_long_name_100bpm.mp3: {speed: 100, link: 'https://example.com/b'}
YAML
cat > "$WORK/config.yaml" <<YAML
version: 2
active_config: phone
audio: {backend: pipewire, sample_rate: 48000}
globals:
  output:
    recordings_directory: $long
    backingtracks_directory: $backing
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
for language in en fr; do
    curl -sf -o /dev/null --data "language=$language" "http://localhost:$PORT/api/language"
    echo "--- $language"
    node "$ROOT/tests/phone.mjs" "http://localhost:$PORT"
done
