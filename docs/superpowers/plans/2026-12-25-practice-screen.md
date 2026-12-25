# Practice Screen Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Practise one passage of a backing track on its own screen, slowed down if needed, and record over it with REC.

**Architecture:** The service keeps a loop and a speed per backing track in `conf.yaml`. One player script, shared by the
Record and Practice pages, plays the backing track through Signalsmith Stretch, or through `<audio>` where AudioWorklet is missing.

**Tech Stack:** Go, plain JavaScript, Signalsmith Stretch 1.3.2, node harnesses, headless Chrome.

**Spec:** `docs/superpowers/specs/2026-12-25-practice-screen-design.md`

## Global Constraints

- Speed 50 to 100 % in steps of 5. Markers: 0 <= A < B <= length, 50 ms apart at least, in seconds of the original track.
- `conf.yaml` files without `tracks` are read as they are. The audio file is never modified.
- Signalsmith: `SignalsmithStretch.js` of npm `signalsmith-stretch` 1.3.2, sha256
  `fe0e23b6bb5dbffb231a91e7dc39f9d2a7d10c7f793fb0237d819ca748f7f778`, with its MIT notice. Nothing downloaded at run time.
- Create its node with `numberOfInputs: 1`: with 0 it stays silent.
- Every page fits a phone (`tests/phone.sh`).

## Review Focus

- REC pressed before the track is decoded: the track starts when ready, the recording is not lost. (Task 3, 5)
- `conf.yaml` damaged by hand: set aside as `conf.yaml.broken`, choosing a track still works. (Task 1)
- Track changed while the previous one still loads: the last chosen one plays. (Task 3)
- Track shorter than the saved markers: plays whole, markers not deleted. (Task 3)
- READY lasting over 30 s: Chrome may drop a silent stream, so "muted" is -80 dB, not zero. (Task 3)

---

### Task 1: Settings per backing track (service and API)

**Files:** Create `internal/service/track_settings.go`, `internal/service/track_settings_test.go`. Modify `internal/service/service.go`,
`recordings.go`, `song_names.go`, `internal/server/server.go`, `internal/server/recordings_api_test.go`.

**Interfaces, produces:**
- `type TrackLoop struct{ Enabled bool; Start, End float64 }`, `type TrackSettings struct{ Loop TrackLoop; Speed int }` (lower-case yaml and json keys)
- `BackingtrackInfo.Settings TrackSettings` as `settings`; speed 100 and no loop by default
- `SetTrackSettings(name string, set TrackSettings) error` in `Service`
- `POST /api/backingtracks/settings` with `{"name", "loop": {"enabled","start","end"}, "speed"}`

- [ ] Failing tests: saved and listed; old file; kept by choose, rename, remix with another format; dropped by the trash and by delete;
  speed 45, 101 and 72 refused; start -1, end 0.04 after start and unknown file refused; damaged file set aside; concurrent saves of
  several tracks all kept (`-race`).
- [ ] Implement. One read-modify-write helper under `backingtrackMutex`, written through a temp file and a rename.
- [ ] `go test -race -count=1 ./internal/service ./internal/server`: PASS. Commit.

### Task 2: A looped session is one recording

**Files:** Modify `internal/service/service.go` (and callers of `StartReady`), `internal/server/server.go`. Test `internal/service/track_settings_test.go`, `internal/server`.

**Interfaces, produces:** `StartReadyLooped(songName string) (string, error)` in `Service`; form field `looped=true` on `/ready`.

- [ ] Failing tests: with Auto takes and keep full saved on, a looped session arms neither; `TakesMode()` still answers on, on; the
  next normal session arms both.
- [ ] Implement, `StartReady` unchanged for its callers. Tests PASS. Commit.

### Task 3: Shared player

**Files:** Create `web/static/stretch.js` (library and notice), `web/static/player.js`, `internal/server/testdata/player_harness.js`,
`tests/loop.sh`, `tests/loop.mjs`. Modify `internal/server/server.go` (`staticAssetTypes`), `web/static/progress.js`, `internal/server/pages_test.go`, `.github/workflows/ci.yml`.

**Interfaces, produces:** `window.JCPlayer(audio)` returns an object with the `<audio>` names the pages use: `paused`, `currentTime`, `duration`,
`volume`, `play()`, `pause()`, `addEventListener(name, fn)`, and
- `load(url, settings)`: `settings` for a backing track, `null` for a take (always `<audio>`, normal speed, no loop)
- `unload()`, `setSettings(settings)` live, `startPoint()` (A when a passage loops, else 0), `exact` (false on the fallback), `peaks(n)`

- [ ] Failing harness scenarios: take on `<audio>`; loop passed to the engine; live speed; fallback jump; last chosen track wins;
  markers past the end ignored; engine failure falls back; context suspended after pause.
- [ ] Implement. `⏮` uses `startPoint()`.
- [ ] `tests/loop.sh`: real headless Chrome, test signal, 100 % and 70 %: each repeat within 5 ms, no silence, right tone. PASS. Commit.

### Task 4: Practice page

**Files:** Create `web/static/practice.html`, `web/static/practice.js`, `web/static/waveform.js`, `internal/server/testdata/practice_harness.js`.
Modify `internal/server/server.go` (route `/practice`), `web/static/jc.css`, `internal/server/pages_test.go`, `tests/phone.mjs`.

**Interfaces, produces:** `window.JCWaveform(canvas, {onSelect(a,b), onMove(which,t), onDone(), onSeek(t)})` with `set(state)` and `zoom(what)`.

- [ ] Failing harness scenarios: A then B starts the loop; loop off keeps markers; typed time; refused marker order; steps of 10, 100 and
  1 ms; saved once per change; save error shown; no playback while READY or RECORDING; keys ignored in a field; no current track.
- [ ] Implement the screen of the spec. Tests and `tests/phone.sh` PASS. Commit.

### Task 5: Record page

**Files:** Modify `web/static/index.html`, `web/static/record.js`, `internal/server/testdata/record_harness.js`, `internal/server/pages_test.go`,
`docs/web-server-guide.md`, `README.md` if it lists these controls.

- [ ] Failing harness scenarios: summary line for a passage, a whole-track loop and none; REC restarts at A; Auto takes greyed out with a loop
  and back afterwards, `/ready` gets `looped=true` and the saved mode; REC before the track is loaded.
- [ ] Implement; remove the slider and the switch. All tests PASS. Commit.

### Task 6: Whole check

- [ ] `go vet ./...`, `go test -race -count=1 ./...`, `go build -tags nosystray`, `tests/phone.sh`, `tests/loop.sh`, `tests/e2e.sh`.
- [ ] Real Chrome on a real JamCapture: practise, reload, REC. Push, PR (`Closes #33`), CI, review.
