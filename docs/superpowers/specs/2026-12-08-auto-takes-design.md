# Auto takes: record once, split into takes at the end

Date: 2026-12-08 — status: approved 2026-12-08

## Intent

Arm JamCapture once, then just play: every time the backing track runs, a take is captured,
without touching the computer between songs. Serves the JamCapture demo video (promoting
AudioLibreLab): pick up the guitar, play several songs, takes show up on their own.

## Goals

- One recording session with "auto takes" on produces one file per take when stopped.
- A take starts ~2 s before the backing track (count-in clicks kept) and ends once the
  backing track has been silent for ~5 s.
- Works from the web UI (primary) and the CLI.

## Non-goals

- Listening to a take before the session ends (takes appear at STOP).
- MIDI pedal to start JJazzLab (separate step, later).
- Real-time level metering in the UI.

## Anti-goals

- Losing audio: if splitting fails or finds nothing, the full recording is kept untouched.
- New real-time code paths or a second FFmpeg JACK client (races).

## Approaches considered

- **A. Live trigger**: a detector FFmpeg on the backing channel starts/stops REC. Loses a
  variable 1–2 s at each start (FFmpeg start + `pw-link`), adds a second JACK client and
  repeated start/stop cycles. Rejected.
- **B. Continuous recording, split at STOP** — **chosen** (2026-12-08). Reuses the existing
  REC/STOP; pre-roll is exact; detection can be re-run on the same file. Cost: disk during
  the session only (FLAC in MKV, silence compresses to almost nothing).

## Design

1. **Arm**: the normal REC, with an "Auto takes" option (web UI toggle switch next to REC,
   CLI flag `--auto-takes` on `record`). Recording itself is unchanged.
2. **At STOP**, when auto takes is on, the service (`internal/service/`) runs the split:
   - Detection: `ffmpeg -i <song>.mkv -filter_complex` mixing the backing channels
     (same rule as the mixer: `Type == "software"`) + `silencedetect=noise=-40dB:d=5`,
     parse `silence_start` / `silence_end` from stderr.
   - Takes = sound stretches between silences. Cut each from `start - 2 s` to
     `silence_start + 5 s` (clamped to the file bounds).
   - Drop stretches shorter than 10 s (notification sounds, a stray note).
   - Write `<song>-take01.mkv`, `-take02.mkv`… with `-c copy`, all tracks and their
     `title` metadata kept (mixer contract: tracks `[0:0]`, `[0:1]`… unchanged).
   - Only after every take is written: delete the continuous file, unless the "Keep full
     recording" switch is on (off by default; CLI `--keep-full`). 0 or 1 take found, or
     any error: keep the original file and report it in `lastError` / logs.
3. Existing post-stop behaviour (AutoMix) applies to each take as it does to a normal
   recording today.
4. Parameters (threshold, silence duration, pre-roll, minimum length) are Go constants
   for now.

## Calls made by Claude (to check)

- Threshold -40 dB, tail 5 s into the silence (changed 2026-12-08: covers a ringing last
  chord; user will test it), minimum take 10 s.
- Naming `-takeNN`; continuous file deleted after a successful split.
- Option lives on the REC action, not in the profile config.

## Left to the builder

- Exact parsing of `silencedetect` output and its unit tests (pure function: silence
  events + duration → take intervals, test-first).
- Where the switch state is sent in the existing start-recording request.
- e2e coverage in `tests/` with a generated backing track (sound / silence / sound).
