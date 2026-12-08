#!/usr/bin/env bash
# End-to-end test of auto takes, silent and self-contained.
#
# Creates two PipeWire null sinks (jc_guitar, jc_backing), records their
# monitors with a temporary profile, plays generated tones into them and checks
# the takes written at STOP. Nothing is played on the speakers.
#
# Needs: a running PipeWire, pw-cli, pw-link, pw-play, pw-jack, ffmpeg, ffprobe,
# python3, curl. Usage: tests/auto-takes-e2e.sh [number of random sessions]
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
RANDOM_RUNS=${1:-3}
PORT=${JAMCAPTURE_E2E_PORT:-8099}
WORK=$(mktemp -d)
OUT="$WORK/out"
BIN="$WORK/jamcapture"
SERVER_PID=""
FAILURES=0
export LC_ALL=C

cleanup() {
    [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
    for n in jc_guitar jc_backing; do
        id=$(pw-cli ls Node | awk -v n="\"$n\"" '/^\tid/{id=$2} $0 ~ "node.name = " n {print id}' | tr -d ,)
        [ -n "$id" ] && pw-cli destroy "$id" >/dev/null 2>&1 || true
    done
    rm -rf "$WORK"
}
trap cleanup EXIT

fail() { echo "❌ $*"; FAILURES=$((FAILURES + 1)); }

# --- setup -------------------------------------------------------------------
mkdir -p "$OUT"
(cd "$ROOT" && go build -o "$BIN" .)

for n in jc_guitar jc_backing; do
    pw-cli create-node adapter "{ factory.name=support.null-audio-sink node.name=$n node.description=$n media.class=Audio/Sink object.linger=true audio.position=[FL FR] }" >/dev/null
done
for i in $(seq 1 20); do
    [ "$(pw-link -o | grep -c '^jc_.*:monitor_F[LR]$')" -ge 4 ] && break
    sleep 0.25
done

cat > "$WORK/config.yaml" <<EOF
active_config: e2e_takes
definitions:
  channels:
    - id: e2e_guitar
      type: hardware
      sources: ["jc_guitar:monitor_FL"]
      audiomode: mono
      volume: 2.0
      delay: 0
    - id: e2e_backing
      type: software
      sources: ["jc_backing:monitor_FL", "jc_backing:monitor_FR"]
      audiomode: stereo
      volume: 0.8
      delay: 0
configs:
  e2e_takes:
    auto_mix: false
    audio:
      sample_rate: 48000
    channels:
      - ref: e2e_guitar
        name: guitar
      - ref: e2e_backing
        name: backing
    output:
      directory: $OUT
      format: flac
EOF

# make_audio NAME "s3 m15 s8 ..." -> NAME-guitar.wav, NAME-backing.wav
# s<sec> = silence on the backing track, m<sec> = music; the guitar plays all along.
make_audio() {
    local name=$1 pattern=$2 expr="0" t=0 end
    for seg in $pattern; do
        end=$(echo "$t + ${seg:1}" | bc)
        [ "${seg:0:1}" = m ] && expr="$expr+between(t,$t,$end)"
        t=$end
    done
    ffmpeg -hide_banner -loglevel error -f lavfi \
        -i "aevalsrc='if($expr,0.5*sin(2*PI*220*t),0)|if($expr,0.5*sin(2*PI*330*t),0)':d=$t:s=48000" \
        -y "$WORK/$name-backing.wav"
    ffmpeg -hide_banner -loglevel error -f lavfi -i "sine=f=440:d=$t:sample_rate=48000" \
        -af volume=0.2 -y "$WORK/$name-guitar.wav"
}

play() {
    pw-play --target jc_guitar "$WORK/$1-guitar.wav" &
    local g=$!
    pw-play --target jc_backing "$WORK/$1-backing.wav"
    wait $g
    sleep 1
}

# take_durations NAME -> "22.0 19.0" (durations of NAME-takeNN.mkv)
take_durations() {
    local f
    for f in "$OUT/$1"-take*.mkv; do
        [ -f "$f" ] || continue
        printf '%.1f ' "$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$f")"
    done
}

# expected_takes "pattern" -> durations of the takes the design promises:
# sounds closer than 5 s merge, sounds under 10 s are dropped, each take is
# padded by 2 s before and 5 s after; fewer than two takes -> no split.
expected_takes() {
    python3 -I - "$1" <<'EOF'
import sys
sounds, t = [], 0.0
for seg in sys.argv[1].split():
    d = float(seg[1:])
    if seg[0] == "m":
        sounds.append([t, t + d])
    t += d
merged = []
for a, b in sounds:
    if merged and a - merged[-1][1] < 5:
        merged[-1][1] = b
    else:
        merged.append([a, b])
takes = [b - a + 7 for a, b in merged if b - a >= 10]
print(" ".join(f"{d:.1f}" for d in takes) if len(takes) >= 2 else "")
EOF
}

# check NAME "pattern" "got durations" KEEP_FULL
check() {
    local name=$1 pattern=$2 got=$3 keep=$4 expected
    expected=$(expected_takes "$pattern")
    if ! python3 -I -c '
import sys
e, g = sys.argv[1].split(), sys.argv[2].split()
sys.exit(0 if len(e) == len(g) and all(abs(float(a) - float(b)) <= 0.3 for a, b in zip(e, g)) else 1)
' "$expected" "$got"; then
        fail "$name [$pattern]: expected takes [$expected], got [$got]"
        return
    fi
    if [ -z "$expected" ] || [ "$keep" = true ]; then
        [ -f "$OUT/$name.mkv" ] || { fail "$name: full recording should be kept"; return; }
    else
        [ ! -f "$OUT/$name.mkv" ] || { fail "$name: full recording should be removed"; return; }
    fi
    echo "✅ $name [$pattern]: takes [$got]"
}

# --- web server --------------------------------------------------------------
"$BIN" serve --config "$WORK/config.yaml" --port "$PORT" > "$WORK/serve.log" 2>&1 &
SERVER_PID=$!
for i in $(seq 1 40); do curl -s -o /dev/null "localhost:$PORT/status" && break; sleep 0.25; done

web_session() {
    local name=$1 pattern=$2 keep=$3 resp status
    make_audio "$name" "$pattern"
    resp=$(curl -s -X POST -d "song=$name&auto_takes=true&keep_full=$keep" "localhost:$PORT/ready")
    name=$(echo "$resp" | grep -o '"song":"[^"]*"' | cut -d'"' -f4)
    for i in $(seq 1 40); do
        status=$(curl -s "localhost:$PORT/status" | grep -o '"status":"[A-Z]*"' || true)
        [ "$status" = '"status":"RECORDING"' ] && break
        sleep 0.25
    done
    sleep 2 # let pw-link connect the sources
    play "$name"
    curl -s -X POST "localhost:$PORT/stop" > /dev/null
    check "$name" "$pattern" "$(take_durations "$name")" "$keep"
}

web_session two_songs "s3 m15 s8 m12 s6" false
web_session keep_full "s3 m15 s8 m12 s6" true
web_session one_song "s3 m15 s6" false

for seed in $(seq 1 "$RANDOM_RUNS"); do
    pattern=$(python3 -I - "$seed$RANDOM" <<'EOF'
import random, sys
rng = random.Random(sys.argv[1])
segs = [f"s{rng.uniform(3, 5):.1f}"]
for _ in range(rng.randint(2, 4)):
    kind = rng.choice(["song", "song", "song_with_pause", "noise"])
    if kind == "noise":
        segs.append(f"m{rng.uniform(3, 8):.1f}")
    elif kind == "song":
        segs.append(f"m{rng.uniform(10, 25):.1f}")
    else:
        segs += [f"m{rng.uniform(6, 12):.1f}", f"s{rng.uniform(2, 4):.1f}", f"m{rng.uniform(6, 12):.1f}"]
    segs.append(f"s{rng.uniform(5.5, 12):.1f}")
segs[-1] = f"s{max(float(segs[-1][1:]), 6.0):.1f}"
print(" ".join(segs))
EOF
)
    web_session "random$seed" "$pattern" false
done

kill "$SERVER_PID" 2>/dev/null || true
wait "$SERVER_PID" 2>/dev/null || true
SERVER_PID=""

# --- CLI ---------------------------------------------------------------------
pattern="s3 m15 s8 m12 s6"
make_audio cli "$pattern"
"$BIN" record --config "$WORK/config.yaml" --auto-takes cli > "$WORK/cli.log" 2>&1 &
cli_pid=$!
for i in $(seq 1 40); do pw-link -i | grep -q '^jamcapture_rec:' && break; sleep 0.25; done
sleep 2
play cli
kill -INT "$cli_pid"
wait "$cli_pid" || true
check cli "$pattern" "$(take_durations cli)" false

echo
if [ "$FAILURES" -gt 0 ]; then
    echo "❌ $FAILURES auto takes e2e check(s) failed"
    exit 1
fi
echo "✅ all auto takes e2e checks passed"
