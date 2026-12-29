#!/usr/bin/env bash
# JamCapture end-to-end tests, silent and self-contained.
#
# Creates PipeWire null sinks (jc_guitar, jc_backing, jc_backing2, later
# jc_late), records their monitors with temporary profiles, plays generated
# tones into them and checks the files written. Nothing is played on the
# speakers. jc_backing and jc_backing2 stand for backing apps (custom backing
# sources); every built-in app is disabled, so a browser playing on the
# machine is never recorded.
# Covers: plain record + auto-mix, the recordings list and delete to trash,
# a missing software instrument (record without it, it joins, wait for it),
# the built-in profile without instruments,
# song name validation, auto takes (fixed, two apps, random sessions), the CLI.
#
# Needs: a running PipeWire, pw-cli, pw-link, pw-play, pw-jack, ffmpeg, ffprobe,
# python3, curl, bc. Usage: tests/e2e.sh [number of random auto takes sessions]
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
RANDOM_RUNS=${1:-3}
PART=${JAMCAPTURE_E2E_PART:-all} # session, takes or random: the CI runs them side by side
case "$PART" in all | session | takes | random) ;; *) echo "no part named $PART"; exit 2 ;; esac
part() { [ "$PART" = all ] || [ "$PART" = "$1" ]; }
PORT=${JAMCAPTURE_E2E_PORT:-8099}
WORK=$(mktemp -d)
OUT="$WORK/out"
BIN="$WORK/jamcapture"
SERVER_PID=""
FAILURES=0
export LC_ALL=C

cleanup() {
    [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
    for n in jc_guitar jc_backing jc_backing2 jc_late jc_late-01; do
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

for n in jc_guitar jc_backing jc_backing2; do
    pw-cli create-node adapter "{ factory.name=support.null-audio-sink node.name=$n node.description=$n media.class=Audio/Sink object.linger=true audio.position=[FL FR] }" >/dev/null
done
for _ in $(seq 1 20); do
    [ "$(pw-link -o | grep -c '^jc_.*:monitor_F[LR]$')" -ge 6 ] && break
    sleep 0.25
done

cat > "$WORK/config.yaml" <<EOF
version: 2
active_config: e2e_takes
backing_sources:
  disabled: ["*"]
  custom:
    - id: jc_backing
      name: jc backing
      match: ["node:^jc_backing\$"]
    - id: jc_backing2
      name: jc backing 2
      match: ["node:^jc_backing2\$"]
definitions:
  channels:
    - id: e2e_guitar
      type: hardware
      sources: ["jc_guitar:monitor_FL"]
      audiomode: mono
      volume: 2.0
      delay: 0
    - id: jc_late
      type: software
      match: ["node:^jc_late"]
      audiomode: mono
      volume: 1.0
      delay: 0
configs:
  e2e_takes:
    auto_mix: true
    audio:
      sample_rate: 48000
    channels:
      - ref: e2e_guitar
        name: guitar
    output:
      directory: $OUT
      format: flac
  e2e_late:
    auto_mix: false
    audio:
      sample_rate: 48000
    channels:
      - ref: jc_late
        name: late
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

play() { # play NAME [BACKING_SINK]; never wait forever (e.g. no session manager)
    local limit target=${2:-jc_backing}
    limit=$(printf '%.0f' "$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$WORK/$1-backing.wav")")
    limit=$((limit + 20))
    timeout "$limit" pw-play --target jc_guitar "$WORK/$1-guitar.wav" &
    local g=$!
    timeout "$limit" pw-play --target "$target" "$WORK/$1-backing.wav" || fail "$1: pw-play timed out or failed"
    wait $g || true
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
# check NAME "pattern" "got durations" KEEP_FULL [EXPECTED [TOLERANCE]]
check() {
    local name=$1 pattern=$2 got=$3 keep=$4 expected=${5:-} tol=${6:-0.3}
    [ -n "$expected" ] || expected=$(expected_takes "$pattern")
    if ! python3 -I -c '
import sys
e, g = sys.argv[1].split(), sys.argv[2].split()
t = float(sys.argv[3])
sys.exit(0 if len(e) == len(g) and all(abs(float(a) - float(b)) <= t for a, b in zip(e, g)) else 1)
' "$expected" "$got" "$tol"; then
        fail "$name [$pattern]: expected takes [$expected], got [$got]"
        return
    fi
    if [ -z "$expected" ] || [ "$keep" = true ]; then
        [ -f "$OUT/$name.mkv" ] || { fail "$name: full recording should be kept"; return; }
    else
        [ ! -f "$OUT/$name.mkv" ] || { fail "$name: full recording should be removed"; return; }
    fi
    local f
    for f in "$OUT/$name"-take*.mkv; do
        [ -f "$f" ] || continue
        [ -f "${f%.mkv}.flac" ] || { fail "$name: take $(basename "$f") was not auto-mixed"; return; }
    done
    echo "✅ $name [$pattern]: takes [$got]"
}

status() { curl -s --max-time 10 "localhost:$PORT/status" | grep -o '"status":"[A-Z]*"' | cut -d'"' -f4 || true; }

create_late() {
    pw-cli create-node adapter "{ factory.name=support.null-audio-sink node.name=${1:-jc_late} node.description=${1:-jc_late} media.class=Audio/Sink object.linger=true audio.position=[FL FR] }" > /dev/null
}

wait_status() { # wait_status STATUS SECONDS
    for _ in $(seq 1 $(($2 * 4))); do [ "$(status)" = "$1" ] && return 0; sleep 0.25; done
    return 1
}

# --- web server --------------------------------------------------------------
"$BIN" serve --config "$WORK/config.yaml" --port "$PORT" > "$WORK/serve.log" 2>&1 &
SERVER_PID=$!
for _ in $(seq 1 40); do curl -s --max-time 5 -o /dev/null "localhost:$PORT/status" && break; sleep 0.25; done

# web_session NAME "pattern" KEEP_FULL [EXPECTED [TOLERANCE]]
web_session() {
    local name=$1 pattern=$2 keep=$3 want=${4:-} tol=${5:-0.3} resp
    make_audio "$name" "$pattern"
    resp=$(curl -s --max-time 30 -X POST -d "profile=e2e_takes&song=$name&auto_takes=true&keep_full=$keep" "localhost:$PORT/ready" || true)
    local effective
    effective=$(echo "$resp" | grep -o '"song":"[^"]*"' | cut -d'"' -f4 || true)
    if [ -z "$effective" ]; then
        fail "$name: /ready failed: $resp"
        return
    fi
    name=$effective
    wait_status RECORDING 10 || fail "$name: never reached RECORDING"
    sleep 2 # let pw-link connect the sources
    play "$name"
    curl -s --max-time 300 -X POST "localhost:$PORT/stop" > /dev/null
    check "$name" "$pattern" "$(take_durations "$name")" "$keep" "$want" "$tol"
}

if part session; then # -------------------------------------------------------
# Plain recording (no auto takes): one MKV with both tracks, auto-mixed
make_audio plain "s1 m8 s1"
curl -s --max-time 30 -X POST -d "profile=e2e_takes&song=plain" "localhost:$PORT/ready" > /dev/null
wait_status RECORDING 10 || fail "plain: never reached RECORDING"
sleep 2
play plain
curl -s --max-time 300 -X POST "localhost:$PORT/stop" > /dev/null
tracks=$(ffprobe -v error -show_entries stream_tags=title -of csv=p=0 "$OUT/plain.mkv" 2>/dev/null | paste -sd, || true)
# The mix must be audible, not only there: highest level in dB, above -60
# (a silent mix can read "-inf", which bc takes for 0)
level=$(ffmpeg -hide_banner -nostats -i "$OUT/plain.flac" -af volumedetect -f null - 2>&1 | sed -n 's/.*max_volume: \(.*\) dB/\1/p' || true)
if [ "$tracks" = "guitar,backingtrack" ] && [[ "$level" =~ ^-?[0-9]+(\.[0-9]+)?$ ]] && [ "$(echo "$level > -60" | bc)" = 1 ]; then
    echo "✅ plain recording: tracks [$tracks], mixed (peak $level dB)"
else
    fail "plain recording: tracks [$tracks], peak of the mix: ${level:-no mixed file} dB"
fi

# The Recordings page lists the song, and delete moves its files to .trash
if curl -s --max-time 10 "localhost:$PORT/api/recordings" | grep -q '"name":"plain"'; then
    echo "✅ /api/recordings lists plain"
else
    fail "/api/recordings does not list plain"
fi
# Rename moves the mix and the MKV together, spaces in the name included; the
# renamed song can be mixed again. Renamed back for the delete below
rename() { curl -s --max-time 10 -X POST -d "{\"name\":\"$1\",\"new_name\":\"$2\"}" "localhost:$PORT/api/recordings/rename"; }
remix() { rm -f "$OUT/$1.flac"; curl -s --max-time 60 -X POST -d "{\"filename\":\"$1.mkv\",\"track_volumes\":{\"guitar\":1},\"global_volume\":1}" "localhost:$PORT/api/mix/render"; }
if rename plain "Blues in A" | grep -q '"success":true' && [ -f "$OUT/Blues in A.mkv" ] && [ -f "$OUT/Blues in A.flac" ] &&
    [ ! -e "$OUT/plain.mkv" ] && remix "Blues in A" | grep -q '"success":true' && [ -s "$OUT/Blues in A.flac" ] &&
    rename "Blues in A" plain | grep -q '"success":true'; then
    echo "✅ rename moved the mix and the MKV, the renamed song is mixed again"
else
    fail "rename: files are $(ls "$OUT" | paste -sd,)"
fi
curl -s --max-time 10 -X POST -d '{"name":"plain"}' "localhost:$PORT/api/recordings/delete" > /dev/null
if [ -f "$OUT/.trash/plain.mkv" ] && [ -f "$OUT/.trash/plain.flac" ] && [ ! -e "$OUT/plain.mkv" ]; then
    echo "✅ delete moved plain to .trash"
else
    fail "delete: plain files not moved to $OUT/.trash ($(ls -A "$OUT/.trash" 2>/dev/null | paste -sd,))"
fi

# FFmpeg dies during a recording: noticed, kept, mixed, and REC works again
curl -s --max-time 30 -X POST -d "song=broken" "localhost:$PORT/ready" > /dev/null
if wait_status RECORDING 15; then
    sleep 6
    pkill -KILL -f "$OUT/broken.mkv" || true
    sleep 3
    kept=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$OUT/broken.flac" 2>/dev/null || true)
    if [ "$(status)" = ERROR ] && curl -s --max-time 10 "localhost:$PORT/status" | grep -q 'What was recorded is kept' &&
        [ "$(echo "${kept:-0} > 3" | bc)" = 1 ] && curl -s --max-time 30 -X POST -d "song=after" "localhost:$PORT/ready" | grep -q '"success":true'; then
        echo "✅ broken recording: noticed, ${kept} s kept and mixed, REC works again"
    else
        fail "broken recording: status $(status), kept ${kept:-nothing}"
    fi
    wait_status RECORDING 15 && sleep 2
    curl -s --max-time 60 -X POST "localhost:$PORT/stop" > /dev/null
    rm -f "$OUT"/broken.* "$OUT"/after.*
else
    fail "broken recording: never started"
fi

# Invalid song name is rejected
if curl -s --max-time 30 -X POST --data-urlencode "song=../escape" "localhost:$PORT/ready" | grep -q '"success":false'; then
    echo "✅ invalid song name rejected"
else
    fail "invalid song name accepted"
    curl -s --max-time 30 -X POST "localhost:$PORT/cancel" > /dev/null
fi

# A missing software instrument keeps the session READY until it appears
curl -s --max-time 30 -X POST -d "profile=e2e_late&song=late" "localhost:$PORT/ready" > /dev/null
sleep 2
if [ "$(status)" != READY ]; then
    fail "late source: status $(status), want READY while jc_late is missing"
fi
# "Record without it" records with what is there
curl -s --max-time 30 -X POST "localhost:$PORT/record-anyway" > /dev/null
if wait_status RECORDING 5 && curl -s "localhost:$PORT/status" | grep -q '"not_connected":\["late"\]'; then
    echo "✅ recording without the missing source"
else
    fail "record anyway: $(curl -s "localhost:$PORT/status" | head -c 400)"
fi
sleep 2
create_late
joins() { # joins NODE: linked to the take within 10 s
    for _ in $(seq 1 40); do
        pw-link -l | grep -A1 "^$1:monitor" | grep -q 'jamcapture_rec:input_1' && return 0
        sleep 0.25
    done
    return 1
}
destroy_node() { # destroy_node NODE
    pw-cli destroy "$(pw-cli ls Node | awk -v name="\"$1\"" '/^\tid/{id=$2} /node.name = /{if ($3 == name) print id}' | tr -d ,)" > /dev/null
}
if joins jc_late; then
    echo "✅ the source that appears joins the take"
else
    fail "late source: not linked to the running take"
    # Seen once in CI (2026-12-29), never reproduced: keep what tells why
    curl -s --max-time 10 "localhost:$PORT/status" | head -c 600; echo
    pw-link -l | grep -A2 -E '^(jc_late|jamcapture_rec)' || true
    tail -25 "$WORK/serve.log" | cut -c1-250
fi
# It restarts, with other port names
destroy_node jc_late
sleep 1
create_late jc_late-01
if joins jc_late-01; then
    echo "✅ the source that restarts under another name joins it again"
else
    fail "late source: not linked again after its restart"
fi
curl -s --max-time 300 -X POST "localhost:$PORT/stop" > /dev/null

# A missing source keeps the session READY until it appears
destroy_node jc_late-01
sleep 0.5
curl -s --max-time 30 -X POST -d "profile=e2e_late&song=late2" "localhost:$PORT/ready" > /dev/null
sleep 1.5
[ "$(status)" = READY ] || fail "late source: status $(status), want READY again"
create_late
if wait_status RECORDING 15; then
    echo "✅ READY -> RECORDING once the missing source appears"
else
    fail "late source: never reached RECORDING after jc_late appeared"
fi
curl -s --max-time 300 -X POST "localhost:$PORT/stop" > /dev/null

# The built-in profile: only what the computer plays, without any instrument
curl -s --max-time 30 -X POST -d "profile=computer-only" "localhost:$PORT/config/select" > /dev/null
curl -s --max-time 30 -X POST -d "song=computer" "localhost:$PORT/ready" > /dev/null
if wait_status RECORDING 5; then
    sleep 2
    timeout 20 pw-play --target jc_backing "$WORK/plain-backing.wav" || fail "computer-only: pw-play failed"
    curl -s --max-time 300 -X POST "localhost:$PORT/stop" > /dev/null
    peak=$(ffmpeg -hide_banner -i "$OUT/computer.mkv" -map 0:a:0 -af volumedetect -f null - 2>&1 | sed -n 's/.*max_volume: \(-\{0,1\}[0-9.]*\) dB/\1/p')
    if [ "$(ffprobe -v error -show_entries stream=index -of csv=p=0 "$OUT/computer.mkv" | wc -l)" = 1 ] && [ -s "$OUT/computer.flac" ] && [ "$(echo "${peak:--91} > -20" | bc)" = 1 ]; then
        echo "✅ computer only: one track, with the sound ($peak dB)"
    else
        fail "computer only: wrong tracks or no sound (peak ${peak:-none} dB)"
    fi
else
    fail "computer only: status $(status), want RECORDING at once"
    curl -s -X POST "localhost:$PORT/cancel" > /dev/null
fi
curl -s --max-time 30 -X POST -d "profile=e2e_takes" "localhost:$PORT/config/select" > /dev/null

fi

if part takes; then # ---------------------------------------------------------
# Scenarios are kept short (real time) but clear of the limits: songs >= 11 s
# vs 10 s, gaps >= 6.5 s and breaks <= 4 s vs 5 s. Keep full, a single song
# and take boundaries are covered by Go tests (internal/takes, service).
#
# Two songs, music until STOP (no trailing silence): take 1 = 2 + 12 + 5 s,
# take 2 runs to the end of the file, i.e. 2 + 12 + ~1 s until STOP, not + 5 s.
web_session until_stop "s6 m12 s7 m12" false "19.0 15.0" 1.0
# The "Latest recordings" tab lists every take of that session, in order
latest=$(curl -s --max-time 10 "localhost:$PORT/api/latest-recording" | python3 -I -c '
import json, sys
print(",".join(f["file_name"] for f in json.load(sys.stdin).get("files", [])))' || true)
if [ "$latest" = "until_stop-take01.flac,until_stop-take02.flac" ]; then
    echo "✅ latest recordings: [$latest]"
else
    fail "latest recordings: got [$latest], want both takes of until_stop"
fi
# Real-life traps: a 3 s break inside the first song (no split), a 4 s noise
# between songs (dropped): 2 takes, 2 + 15 + 5 = 22 s and 2 + 12 + 5 = 19 s.
web_session traps "s6 m6 s3 m6 s7 m4 s7 m12 s6" false

fi

if part random; then # --------------------------------------------------------
# Two backing apps in one session: song 1 from jc_backing, song 2 from
# jc_backing2, both summed on the backing track: 2 takes of 2 + 12 + 5 s.
make_audio two_apps_1 "s6 m12 s4"
make_audio two_apps_2 "s3 m12 s6"
resp=$(curl -s --max-time 30 -X POST -d "profile=e2e_takes&song=two_apps&auto_takes=true&keep_full=false" "localhost:$PORT/ready" || true)
if echo "$resp" | grep -q '"success":true'; then
    wait_status RECORDING 10 || fail "two_apps: never reached RECORDING"
    sleep 2
    play two_apps_1 jc_backing
    play two_apps_2 jc_backing2
    curl -s --max-time 300 -X POST "localhost:$PORT/stop" > /dev/null
    check two_apps "s6 m12 s4 s3 m12 s6" "$(take_durations two_apps)" false "19.0 19.0" 1.0
else
    fail "two_apps: /ready failed: $resp"
fi

# Random sessions: fixed seeds by default (set E2E_SEED to explore others); lengths
# stay clear of the limits (songs >= 11 s vs 10 s, gaps >= 6.5 s and pauses <= 4 s vs 5 s)
# so real-time timing jitter can't flip a result. A failure prints the pattern to replay.
for seed in $(seq 1 "$RANDOM_RUNS"); do
    pattern=$(python3 -I - "${E2E_SEED:-0}-$seed" <<'EOF'
import random, sys
rng = random.Random(sys.argv[1])
segs = [f"s{rng.uniform(6, 7):.1f}"]  # lead >= 6 s: clear of the 5 s silence threshold
for _ in range(rng.randint(2, 4)):
    kind = rng.choice(["song", "song", "song_with_pause", "noise"])
    if kind == "noise":
        segs.append(f"m{rng.uniform(3, 6):.1f}")
    elif kind == "song":
        segs.append(f"m{rng.uniform(11, 15):.1f}")
    else:
        segs += [f"m{rng.uniform(5, 7):.1f}", f"s{rng.uniform(2, 4):.1f}", f"m{rng.uniform(5, 7):.1f}"]
    segs.append(f"s{rng.uniform(6.5, 8):.1f}")
segs[-1] = f"s{max(float(segs[-1][1:]), 6.0):.1f}"
print(" ".join(segs))
EOF
)
    web_session "random$seed" "$pattern" false
done

fi

if part session; then # -------------------------------------------------------
# JamCapture is closed during a take, by a log out (TERM) or a closed terminal
# (HUP): the take is ended and mixed, nothing is left recording
for sig in TERM HUP; do
    if [ -z "$SERVER_PID" ]; then
        "$BIN" serve --config "$WORK/config.yaml" --port "$PORT" >> "$WORK/serve.log" 2>&1 &
        SERVER_PID=$!
        for _ in $(seq 1 40); do curl -s --max-time 5 -o /dev/null "localhost:$PORT/status" && break; sleep 0.25; done
    fi
    curl -s --max-time 30 -X POST -d "song=closed_$sig" "localhost:$PORT/ready" > /dev/null
    wait_status RECORDING 15 && sleep 4
    kill "-$sig" "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
    SERVER_PID=""
    if [ -s "$OUT/closed_$sig.flac" ] && ! pgrep -f "$OUT/closed_$sig.mkv" > /dev/null; then
        echo "✅ closed during a take ($sig): mixed, nothing left recording"
    else
        fail "closed during a take ($sig): $(find "$OUT" -maxdepth 1 -name "closed_$sig*" | paste -sd,), still recording: $(pgrep -f "$OUT/closed_$sig.mkv" | paste -sd,)"
        pkill -KILL -f "$OUT/closed_$sig.mkv" || true
    fi
done

# --- CLI ---------------------------------------------------------------------
pattern="s6 m12 s7 m11 s6"
make_audio cli "$pattern"
"$BIN" record --config "$WORK/config.yaml" --profile e2e_takes --auto-takes cli > "$WORK/cli.log" 2>&1 &
cli_pid=$!
for _ in $(seq 1 40); do pw-link -i | grep -q '^jamcapture_rec:' && break; sleep 0.25; done
sleep 2
play cli
kill -INT "$cli_pid"
for _ in $(seq 1 240); do kill -0 "$cli_pid" 2>/dev/null || break; sleep 0.25; done
if kill -0 "$cli_pid" 2>/dev/null; then
    fail "cli: record did not exit within 60 s after Ctrl+C; its log:"
    tail -30 "$WORK/cli.log"
    kill -9 "$cli_pid" 2>/dev/null || true
fi
wait "$cli_pid" 2>/dev/null || true
check cli "$pattern" "$(take_durations cli)" false
fi

echo
if [ "$FAILURES" -gt 0 ]; then
    echo "❌ $FAILURES e2e check(s) failed"
    exit 1
fi
echo "✅ all e2e checks passed ($PART)"
