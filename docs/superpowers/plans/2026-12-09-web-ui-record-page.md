# Web UI redesign, PR 1: Record page and signal lights — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the main page with the one-screen Record page of style C, with a green/grey
signal light per track measured inside the recording FFmpeg.

**Architecture:** The recorder adds one metering branch per channel to its existing
`filter_complex` (`asplit` → `asetnsamples` → `astats` → `ametadata` writing RMS levels to one
text file per channel → `anullsink`); a goroutine reads those files and keeps, per channel, the
last time the level was above the threshold. `SessionInfo.Signal` carries it through the
service to `/status`, which the page already polls. The page is rewritten in plain HTML/CSS/JS
with a new stylesheet; the old page stays reachable at `/recordings` until PR 2.

**Tech Stack:** Go (net/http, embed), FFmpeg filters, vanilla JS, CSS custom properties.

**Spec:** `docs/superpowers/specs/2026-12-09-web-ui-redesign-design.md` (PR 1 of "Delivery").
Mock: `.superpowers/brainstorm/107714-1796826204/content/record-mock-v5.html` (copy its CSS
tokens and layout; it is the visual reference).

## Global Constraints

- Recording rules (`CLAUDE.md`): JACK only, one multi-channel FFmpeg JACK client
  (`pw-jack ffmpeg -f jack -channels N -i jamcapture_rec`), one MKV track per channel with
  `title=<channel name>`, in configuration order. The metering branch must not change the
  recorded tracks.
- No audio sample flows through Go: Go only reads the level text written by FFmpeg.
- Shared state read by HTTP handlers and written by readers needs a lock, with a
  `*_race_test.go` style test under `-race`.
- No build step, no new JS/CSS dependency, no runtime CDN on the new page (Pico CSS and htmx
  are not loaded by it).
- Signal: RMS level above **-50 dBFS** within the last **1 s** = green; otherwise grey.
- UI wording: "Backing track", "Auto takes", "Keep full recording", "Latest takes", "Profile",
  "Recordings", "Settings". Track names as in the MKV (`guitar`, `mic`, `backingtrack`).
- Every bug fix or behaviour starts with a failing test (`CLAUDE.md`).

## Review Focus

- **A slow or stuck level reader must never block FFmpeg:** FFmpeg writes to files, not pipes
  (Task 1 test: the recording completes and tracks are unchanged with no reader running).
- **A channel with no level line yet (first second, or FFmpeg failed to start) is grey, not
  an error** (Task 2 test `TestSignalUnknownChannelIsGrey`).
- **A stereo channel (backingtrack, Carla) gets one light**, not two (Task 1 test: one level
  file per channel, stereo included).
- **Space bar while typing the song name must not start REC** (Task 5 manual check, listed in
  its verification step).
- **Profile change refused during a session** (`ErrSessionActive`): the Profile row is hidden
  while READY/RECORDING, and a refusal from `/ready` is shown as an error, not swallowed
  (Task 5 manual check).

---

### Task 1: Metering branches in the recording filter graph

**Files:**
- Modify: `internal/audio/pipewire_recorder.go` (`buildFilterComplex`, FFmpeg args near line 448)
- Create: `internal/audio/meter.go`
- Test: `internal/audio/meter_test.go`

**Interfaces:**
- Produces: `func meterFilters(mapLabels []string, dir string, sampleRate int) (parts []string, recLabels []string)`
  in `meter.go`: for each `mapLabels[i]`, splits it into a recorded label `[rec<i>]` and a
  metering branch `asetnsamples=n=<sampleRate/10>,astats=metadata=1:reset=1,ametadata=mode=print:key=lavfi.astats.Overall.RMS_level:file=<dir>/level_<i>.txt:direct=1,anullsink`.
  `recLabels` replaces `mapLabels` in the `-map` arguments.
- Produces: `func levelFile(dir string, i int) string` (path of channel i's file).

- [ ] **Step 1: Write the failing tests** in `meter_test.go`
  - `TestMeterFiltersOneBranchPerChannel`: 3 map labels (`[ch0]`, `[ch1]`, `[stereo_0]`),
    dir `/tmp/x`, rate 48000 → `recLabels == ["[rec0]","[rec1]","[rec2]"]`; parts contain
    `asetnsamples=n=4800`, `file=/tmp/x/level_2.txt`, and exactly 3 `anullsink`.
  - `TestMeterGraphKeepsTracksAndWritesLevels` (needs `ffmpeg`, skip if absent): build a
    2-channel input (`-f lavfi -i "sine=f=440:d=2" -f lavfi -i "anullsrc=d=2"` merged to 2
    channels), run FFmpeg with `buildFilterComplex` + `meterFilters` for channels `guitar`
    (mono, sine) and `mic` (mono, silence), output MKV. Assert: 2 tracks titled
    `guitar,mic`; the guitar track's `max_volume` equals the same graph without metering
    (±0.1 dB); `level_0.txt` has RMS values > -50 and `level_1.txt` only values ≤ -50 or `-inf`.

- [ ] **Step 2: Run them to verify they fail**
  Run: `go test ./internal/audio -run 'TestMeter' -count=1`
  Expected: FAIL, `meterFilters` undefined.

- [ ] **Step 3: Implement `meterFilters` and `levelFile` in `meter.go`; in the recorder,
  create the levels dir with `os.MkdirTemp("", "jamcapture-levels-")` before starting
  FFmpeg (path without `:` so it needs no filtergraph escaping), append the meter parts to
  `-filter_complex` and map `recLabels`.** Store the dir on the recorder (`levelsDir`) and
  remove it in `Stop`/`Cleanup`.

- [ ] **Step 4: Run tests**
  Run: `go test -race ./internal/audio -count=1`
  Expected: PASS.

- [ ] **Step 5: Commit**
  `git commit -m "feat(audio): measure each channel's level inside the recording FFmpeg"`

### Task 2: Level reader and per-channel signal

**Files:**
- Modify: `internal/audio/meter.go`, `internal/audio/recorder.go` (`SessionInfo`),
  `internal/audio/pipewire_recorder.go` (`GetStatus`, start/stop of the reader)
- Test: `internal/audio/meter_test.go`, `internal/audio/meter_race_test.go`

**Interfaces:**
- Consumes: `levelFile(dir, i)` (Task 1).
- Produces: `type levelMeter struct` with
  `func newLevelMeter(dir string, channels []string) *levelMeter`,
  `func (m *levelMeter) poll(now time.Time)` (reads new lines of each file since the last
  offset, records `lastAbove[channel] = now` when a value > -50),
  `func (m *levelMeter) signal(now time.Time) map[string]bool` (true when `now - lastAbove ≤ 1s`).
  Constants `signalThresholdDB = -50.0`, `signalWindow = time.Second`.
- Produces: `SessionInfo.Signal map[string]bool \`json:"signal"\``, filled by `GetStatus`
  while RECORDING.

- [ ] **Step 1: Write the failing tests**
  - `TestSignalFromLevelLines`: write `level_0.txt` with `lavfi.astats.Overall.RMS_level=-23.5`
    and `level_1.txt` with `lavfi.astats.Overall.RMS_level=-inf`; `poll(t0)`;
    `signal(t0+500ms) == {guitar:true, mic:false}`; `signal(t0+1.5s)["guitar"] == false`.
  - `TestSignalUnknownChannelIsGrey`: no files at all → `signal(now)` has every channel
    `false`, no error, no panic.
  - `TestSignalReadsOnlyNewLines`: append a loud line after a first `poll`; the second `poll`
    at a later time moves `lastAbove`.
  - `meter_race_test.go` `TestLevelMeterConcurrentNoRace`: one goroutine calls `poll` in a
    loop while another calls `GetStatus`/`signal` 100 times, under `-race`.

- [ ] **Step 2: Run them to verify they fail**
  Run: `go test ./internal/audio -run 'TestSignal|TestLevelMeter' -count=1`
  Expected: FAIL, `newLevelMeter` undefined.

- [ ] **Step 3: Implement `levelMeter` (mutex-guarded), start a goroutine polling every
  250 ms from `recordingWorker` until `stop`, and fill `Signal` in `GetStatus` while
  RECORDING.** Lines that do not parse are skipped.

- [ ] **Step 4: Run tests**
  Run: `go test -race ./internal/audio -count=1`
  Expected: PASS.

- [ ] **Step 5: Commit**
  `git commit -m "feat(audio): per-channel signal from the measured levels"`

### Task 3: Signal through the service and `/status`

**Files:**
- Modify: `internal/service/service.go` (`RecordingSession`, `GetRecordingStatus`)
- Test: `internal/service/takes_test.go` (fake recorder) or a new `status_test.go`;
  `internal/server/server_test.go`

**Interfaces:**
- Consumes: `SessionInfo.Signal` (Task 2).
- Produces: `RecordingSession.Signal map[string]bool \`json:"signal"\``; `/status` JSON
  `session.signal` = `{"guitar":true,"mic":false,"backingtrack":true}`.

- [ ] **Step 1: Write the failing tests**
  - service: a fake recorder returning `Signal{"guitar":true}` while RECORDING →
    `GetRecordingStatus()` session `Signal["guitar"] == true`.
  - server: `/status` with a fake service whose session has that signal → JSON contains
    `"signal":{"guitar":true}`.
- [ ] **Step 2: Run them to verify they fail** — `go test ./internal/service ./internal/server -count=1`, FAIL on the missing field.
- [ ] **Step 3: Copy `Signal` into `RecordingSession`.**
- [ ] **Step 4: Run** `go test -race ./... -count=1` — PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(service): expose per-channel signal in the status"`

### Task 4: Stylesheet and page routes

**Files:**
- Create: `web/static/jc.css` (style C tokens, light + dark via `[data-theme="dark"]` and
  `prefers-color-scheme` when `auto`, matching `theme.js`)
- Rename: `web/static/index.html` → `web/static/recordings.html` (unchanged content, plus a
  link back to Record)
- Modify: `internal/server/server.go` (route `/recordings` serving `static/recordings.html`)
- Test: `internal/server/server_test.go`

**Interfaces:**
- Produces: CSS classes used by Task 5: `.nav`, `.card`, `.card.rec`, `.state`, `.timer`,
  `.recbtn`, `.lights`, `.light.on`, `.group`, `.row`, `.row.sub`, `.switch.on`,
  `.help` (the ⓘ icon) and `.popover`. Values copied from `record-mock-v5.html`.

- [ ] **Step 1: Write the failing test** `TestRecordingsPageServed`: GET `/recordings` → 200,
  body contains `Backingtracks` (the old page's player tabs).
- [ ] **Step 2: Run** `go test ./internal/server -run TestRecordingsPageServed -count=1` — FAIL (404).
- [ ] **Step 3: Add the route, rename the page, write `jc.css`.**
- [ ] **Step 4: Run** `go test -race ./internal/server -count=1` — PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(web): style C stylesheet, old main page moved to /recordings"`

### Task 5: The Record page

**Files:**
- Create: `web/static/index.html` (new Record page) and `web/static/record.js`
- Test: `internal/server/server_test.go` (page served, key elements present); manual check
  in the browser.

**Interfaces:**
- Consumes: `/status` (`status`, `session.song_name`, `start_time`, `channel_names`,
  `signal`, `backing_apps`, `waiting_for`, `message`), `/ready`, `/stop`, `/cancel`,
  `/api/backing-sources`, `/config/active`, `/config/profiles`, `/config/select`, `/api/takes-mode`,
  `/api/backingtracks`, `/api/backingtracks/selected`, `/api/backingtracks/select`,
  `/api/backingtracks/stream/<name>`, `/api/latest-recording`, `/api/recording/<file>`.
  Read each handler before using it: request/response shapes are not repeated here.
- Produces: localStorage keys `jamcapture-backing-on` (default `true`), and the existing
  `jamcapture-theme`.

Page content, top to bottom, as in the spec "Record screen": nav (Record · Recordings ·
Settings · theme), song title (editable when idle), session card (state, timer, REC button,
one light per channel from `channel_names`; at rest and READY a line "Backing: <apps> playing"
or "no backing app playing" from the running apps of `/api/backing-sources`, polled every 2 s), Backing track group (switch; chooser row
with ▶/❚❚ and "change ›" opening a panel that lists `/api/backingtracks` and selects one), Auto takes group (switch; Keep full recording under it, shown only when on), Latest takes group (one row per take of the last
session, ▶ inline, "all recordings ›"), Profile group ("2i2 ›" opening the list of profiles),
"Backing apps playing" group while recording. ⓘ help after Backing track, Auto takes, Keep full recording,
the lights, Latest takes and Profile (texts: the `title` attributes of the mock). No
subtitle or hint line under any label.

- [ ] **Step 1: Write the failing test** `TestRecordPageHasControls`: GET `/` → body contains
  `id="rec"`, `id="lights"`, `id="backing-switch"`, `id="auto-takes"`, `jc.css`, and does
  not contain `pico`.
- [ ] **Step 2: Run** `go test ./internal/server -run TestRecordPageHasControls -count=1` — FAIL.
- [ ] **Step 3: Write `index.html` and `record.js`.** Behaviour to keep from the old page:
  unique song name returned by `/ready`; READY shows "Waiting for <names>…" from
  `waiting_for`; errors from any call are shown in the card; backing track started with REC
  when the switch is on (reuse the old page's backing run logic, `startBackingRun` /
  `backingRun`, moved into `record.js`); space bar = REC/STOP except in an input; sections
  Profile/Latest takes hidden and title read-only while READY/RECORDING.
- [ ] **Step 4: Run** `go vet ./... && go test -race ./... -count=1` — PASS. Then manual check
  on `./jamcapture serve --port 8099` with the 2i2: REC/STOP by click and space bar; space
  in the title does not start REC; lights green on guitar and backingtrack, grey on a silent
  input; backing switch off → no track starts with REC; auto takes on → takes listed after
  STOP; profile change while recording impossible; dark theme; window narrowed to phone
  width stays usable; no console errors.
- [ ] **Step 5: Run the e2e** `./tests/e2e.sh` (or rely on CI) — PASS.
- [ ] **Step 6: Commit** `git commit -m "feat(web): one-screen Record page in style C with signal lights"`
