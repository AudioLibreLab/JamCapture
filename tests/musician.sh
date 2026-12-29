#!/usr/bin/env bash
# A simulated musician: real clicks in a real Chrome, a fake guitar and mic,
# real recordings. Each scenario has its own PipeWire session: the sound card,
# the apps and the JamCapture of this computer are not touched. Silent.
#
# Needs: pipewire, wireplumber, pipewire-pulse, pw-jack, dbus-run-session,
# ffmpeg, python3, curl, Chrome, Node 22+, Go. Usage: tests/musician.sh [scenario...]
# (the files of tests/musician, without .mjs; all of them by default).
# JOBS: how many at the same time (3). JAMCAPTURE: a program to test, instead of
# building this one. A scenario that fails keeps its folder: logs, screenshots.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)

# --- inside the private session of one scenario ------------------------------
if [ "${1:-}" = --inside ]; then
    pids=()
    trap 'kill "${pids[@]}" 2>/dev/null || true; wait 2>/dev/null || true' EXIT
    pipewire > "$WORK/pipewire.log" 2>&1 & pids+=($!)
    for _ in $(seq 50); do pw-cli info 0 > /dev/null 2>&1 && break; sleep 0.1; done
    wireplumber > "$WORK/wireplumber.log" 2>&1 & pids+=($!)
    pipewire-pulse > "$WORK/pulse.log" 2>&1 & pids+=($!)
    for n in jc_speakers jc_guitar jc_mic; do
        pw-cli create-node adapter "{ factory.name=support.null-audio-sink node.name=$n node.description=$n media.class=Audio/Sink object.linger=true audio.position=[FL FR] }" > /dev/null
    done
    for _ in $(seq 50); do [ "$(pw-link -o | grep -c '^jc_.*:monitor_F[LR]$')" -ge 6 ] && [ -S "$XDG_RUNTIME_DIR/pulse/native" ] && break; sleep 0.1; done
    wpctl set-default "$(pw-cli ls Node | awk '/^\tid/{id=$2} /node.name = "jc_speakers"/{print id}' | tr -d ,)"
    "$JAMCAPTURE" serve --no-tray --port "$PORT" --config "$WORK/config.yaml" > "$WORK/serve.log" 2>&1 & pids+=($!)
    export SERVER_PID=$!
    for _ in $(seq 50); do curl -sf -o /dev/null "http://localhost:$PORT/status" && break; sleep 0.2; done
    rc=0
    timeout 150 node "$ROOT/tests/musician/$2.mjs" > "$WORK/result.txt" 2>&1 || rc=$?
    exit "$rc"
fi

# --- one scenario: its folders and its configuration -------------------------
scenario() { # scenario NAME PORT
    local work
    work=$(mktemp -d "/tmp/jc-$1-XXXXXX") # short: the path of a socket is limited
    mkdir -p "$work"/{run,recordings,backing,home/.config/wireplumber/wireplumber.conf.d}
    chmod 700 "$work/run"
    # The sound card belongs to the session of the user.
    echo 'wireplumber.profiles = { main = { hardware.audio = disabled, hardware.bluetooth = disabled, hardware.video-capture = disabled } }' \
        > "$work/home/.config/wireplumber/wireplumber.conf.d/no-hardware.conf"
    cat > "$work/config.yaml" <<YAML
version: 2
active_config: band
language: en
audio: {backend: pipewire, sample_rate: 48000}
globals:
  output: {recordings_directory: $work/recordings, backingtracks_directory: $work/backing}
definitions:
  channels:
    - {id: g, name: guitar, type: hardware, sources: ["jc_guitar:monitor_FL"], audiomode: mono, volume: 1.0}
    - {id: m, name: mic, type: hardware, sources: ["jc_mic:monitor_FL"], audiomode: mono, volume: 1.0}
configs:
  band: {auto_mix: true, channels: [{ref: g}, {ref: m}], output: {format: flac}}
  solo: {auto_mix: true, channels: [{ref: g}], output: {format: flac}}
YAML
    local rc=0 start=$SECONDS
    env -u DISPLAY -u WAYLAND_DISPLAY -u PULSE_SERVER -u PIPEWIRE_REMOTE -u PIPEWIRE_RUNTIME_DIR \
        WORK="$work" PORT="$2" HOME="$work/home" XDG_RUNTIME_DIR="$work/run" XDG_CONFIG_HOME="$work/home/.config" \
        XDG_STATE_HOME="$work/home/.local/state" NO_AT_BRIDGE=1 LC_ALL=C.UTF-8 \
        dbus-run-session -- "$ROOT/tests/musician.sh" --inside "$1" > "$work/session.log" 2>&1 || rc=$?
    { # in one go: the scenarios end in any order
        echo "=== $1 ($((SECONDS - start)) s)"
        cat "$work/result.txt" || tail -15 "$work/session.log"
        [ "$rc" = 0 ] || echo "❌ $1 failed ($rc): see $work"
    } > "$OUT/$1"
    cat "$OUT/$1"
    [ "$rc" != 0 ] || rm -rf "$work" || true # a last process may still write there
    return "$rc"
}

OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
export JAMCAPTURE=${JAMCAPTURE:-$OUT/jamcapture}
[ "$JAMCAPTURE" != "$OUT/jamcapture" ] || (cd "$ROOT" && go build -o "$JAMCAPTURE" .)
if [ $# = 0 ]; then
    for f in "$ROOT"/tests/musician/*.mjs; do
        name=$(basename "$f" .mjs)
        [ "$name" = lib ] || set -- "$@" "$name"
    done
fi
for name in "$@"; do
    [ -f "$ROOT/tests/musician/$name.mjs" ] || { echo "no scenario named $name"; exit 2; }
done
port=${JAMCAPTURE_MUSICIAN_PORT:-8110}
failed=0
running=0
for name in "$@"; do
    if [ "$running" -ge "${JOBS:-3}" ]; then
        wait -n || failed=$((failed + 1))
        running=$((running - 1))
    fi
    scenario "$name" "$port" &
    port=$((port + 1))
    running=$((running + 1))
done
while [ "$running" -gt 0 ]; do
    wait -n || failed=$((failed + 1))
    running=$((running - 1))
done
echo
[ "$failed" = 0 ] || { echo "❌ $failed scenario(s) failed"; exit 1; }
echo "✅ the musician is happy"
