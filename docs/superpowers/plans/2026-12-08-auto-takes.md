# Auto Takes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** With "auto takes" on, one continuous recording is split at STOP into one MKV per take, cut on the backing track's silences.

**Architecture:** Recording is untouched. A new package `internal/takes` holds the pure logic
(parse `silencedetect` output, compute take intervals) and the FFmpeg calls (detect, cut).
`service.SplitTakes` wraps it; the web `/stop` handler and `cmd/record.go` call it after
`StopRecording` when auto takes was requested, then auto-mix each take.

**Tech Stack:** Go, Cobra, FFmpeg (`silencedetect`, `-c copy`), htmx/Pico CSS web UI.

**Spec:** `docs/superpowers/specs/2026-12-08-auto-takes-design.md`

## Global Constraints

- Detection: backing channels = `cfg.Channels[i].Type == "software"`, mixed, then `silencedetect=noise=-40dB:d=5`.
- Take = sound stretch, cut from `start - 2 s` to `silence_start + 5 s`, clamped to `[0, duration]`.
- Padded takes may overlap when two songs are 5–7 s apart; that is accepted (no trimming between takes).
- Stretches shorter than 10 s (measured on the sound itself, before padding) are dropped.
- Output names `<song>-take01.mkv`, `-take02.mkv`… in `cfg.Output.Directory`, `-c copy`, all tracks and `title` metadata kept.
- The continuous file is deleted only after every take is written, unless keep-full is on (web switch "Keep full recording", **off by default**; CLI `--keep-full`). 0 or 1 take, or any error: original kept, error logged and reported.
- Parameters are Go constants in `internal/takes`: `NoiseDB = -40`, `MinSilence = 5s`, `PreRoll = 2s`, `PostRoll = 5s`, `MinTake = 10s`.
- Web UI: two Pico **switches** (`<input type="checkbox" role="switch">`) next to REC: "Auto takes" and "Keep full recording" (off by default, disabled while Auto takes is off). CLI: `record --auto-takes [--keep-full]`.
- No change to the recorder (`internal/audio/`); recording rules in `CLAUDE.md` stay intact.
- Logs, comments and commit messages in English; never add Claude as co-author.

## Review Focus

1. Recording ends while the backing track still plays (no trailing `silence_start`): last take must run to EOF.
2. Recording starts with silence, or starts directly with sound (no leading silence event): first take starts at `max(0, start-2)`.
3. Profile with no `software` channel: SplitTakes returns an error, original file untouched, auto-mix still runs on the original.
4. A `<song>-takeNN.mkv` already exists: never overwrite it; fail before deleting the original.
5. The auto-takes and keep-full flags must not leak to the next recording when the next REC is made with the switch off.

---

### Task 1: Pure take computation

**Files:**
- Create: `internal/takes/takes.go`
- Test: `internal/takes/takes_test.go`

**Interfaces:**
- Produces:
  - `type Silence struct { Start, End float64 }` — `End < 0` when silence runs to EOF.
  - `type Interval struct { Start, End float64 }` (seconds)
  - `func ParseSilenceDetect(stderr string) (silences []Silence, duration float64, err error)` — reads `Duration: HH:MM:SS.xx` and the `silence_start: X` / `silence_end: Y | silence_duration: Z` lines.
  - `func ComputeTakes(silences []Silence, duration float64) []Interval`
  - the constants from Global Constraints.

- [ ] **Step 1: Write failing tests**

```go
func TestParseSilenceDetect(t *testing.T) {
	out := `  Duration: 00:01:05.50, start: 0.000000, bitrate: 1411 kb/s
[silencedetect @ 0x1] silence_start: 0
[silencedetect @ 0x1] silence_end: 6.2 | silence_duration: 6.2
[silencedetect @ 0x1] silence_start: 30.5
[silencedetect @ 0x1] silence_end: 40 | silence_duration: 9.5
[silencedetect @ 0x1] silence_start: 60.1`
	s, d, err := ParseSilenceDetect(out)
	// err == nil, d == 65.5
	// s == []Silence{{0, 6.2}, {30.5, 40}, {60.1, -1}}
}
func TestParseSilenceDetectNoDuration(t *testing.T)    // error when "Duration:" missing
func TestComputeTakesTwoSongs(t *testing.T)            // silences above, d=65.5 → [{4.2,35.5},{38,65.1}]
func TestComputeTakesNoSilence(t *testing.T)           // nil, 120 → [{0,120}]
func TestComputeTakesSoundUntilEOF(t *testing.T)       // [{0,5}], 50 → [{3,50}] (EOF clamp)
func TestComputeTakesDropsShort(t *testing.T)          // [{0,20},{28,90}], 95 → sounds 20–28 (8 s) and 90–95 (5 s) dropped → []
func TestComputeTakesKeepsExactlyMin(t *testing.T)     // [{0,5},{15,-1}], 40 → sound 5–15 (10 s) kept → [{3,20}]
func TestComputeTakesAllSilence(t *testing.T)          // [{0,-1}], 30 → []
```

- [ ] **Step 2: Run, verify FAIL**

Run: `go test ./internal/takes/` — Expected: FAIL (undefined symbols).

- [ ] **Step 3: Implement** `ParseSilenceDetect` (regexps on the three line forms; unmatched `silence_start` → `End = -1`) and `ComputeTakes` (sound stretches = complement of silences in `[0, duration]`; keep those `>= MinTake`; pad with `PreRoll`/`PostRoll`, clamp).

- [ ] **Step 4: Run, verify PASS**

Run: `go test -race -count=1 ./internal/takes/` — Expected: PASS.

- [ ] **Step 5: Commit** — `git add internal/takes && git commit -m "feat(takes): compute takes from silencedetect output"`

---

### Task 2: FFmpeg detect + cut (`takes.Split`)

**Files:**
- Modify: `internal/takes/takes.go`
- Test: `internal/takes/split_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces: `func Split(inputFile string, backingTracks []int, keepOriginal bool) ([]string, error)` — returns the written take paths. `backingTracks` are MKV audio stream indices (`[0:a:i]`).

Behaviour:
- `len(backingTracks) == 0` → error, nothing written.
- Detection: `ffmpeg -hide_banner -nostats -i in -filter_complex "[0:a:i][0:a:j]amix=inputs=N,silencedetect=noise=-40dB:d=5" -f null -` (single track: no `amix`).
- `len(takes) <= 1` → return `[]string{}`, nil; original untouched.
- Before writing anything, check no `<base>-takeNN.mkv` target exists → error otherwise.
- Cut each: `ffmpeg -ss S -to E -i in -map 0 -c copy -y out`. On any failure, remove takes already written, return error, keep original.
- All written → `os.Remove(inputFile)` unless `keepOriginal`.

- [ ] **Step 1: Write failing tests** (skip with `t.Skip` when `exec.LookPath("ffmpeg")` fails). Helper `makeMKV(t, dir)` builds a 2-track FLAC MKV with lavfi: track 0 `guitar` = constant sine, track 1 `backing` = sine 15 s / silence 8 s / sine 15 s / silence 8 s (`aevalsrc` with `between(t,…)`), `title` metadata on both.
  - `TestSplitTwoTakes`: `Split(in, []int{1}, false)` → 2 paths `song-take01.mkv`, `song-take02.mkv`; original removed; each take has 2 audio streams with titles `guitar`, `backing` (via `ffprobe`); take01 duration ≈ 20 s ±0.5 (0 → 15+5).
  - `TestSplitKeepOriginal`: same file, `keepOriginal=true` → 2 takes and the original still exists.
  - `TestSplitNoBackingTracks`: error, original still exists, no take file.
  - `TestSplitExistingTakeNotOverwritten`: pre-create `song-take01.mkv` → error; original and the pre-existing file unchanged.
  - `TestSplitSingleTakeKeepsOriginal`: backing sound throughout → `[]`, nil; original exists.

- [ ] **Step 2: Run, verify FAIL** — `go test ./internal/takes/ -run Split` → FAIL (undefined `Split`).

- [ ] **Step 3: Implement `Split`** as above (`exec.Command`, stderr captured, `ParseSilenceDetect`, `ComputeTakes`).

- [ ] **Step 4: Run, verify PASS** — `go test -race -count=1 ./internal/takes/` → PASS.

- [ ] **Step 5: Commit** — `git commit -m "feat(takes): split a recording into takes with ffmpeg"`

---

### Task 3: Service method

**Files:**
- Modify: `internal/service/service.go` (interface at line ~29, new method near `StopRecording`)
- Test: `internal/service/service_test.go`

**Interfaces:**
- Consumes: `takes.Split`, `mix.AnalyzeMKVFile`.
- Produces: `SplitTakes(songName string, keepOriginal bool) ([]string, error)` on `Service` — returns take **song names** (`song-take01`…), usable with `Mix`.

Backing track indices: analyse the MKV, keep tracks whose `Title` equals the name of a `cfg.Channels` entry with `Type == "software"`. On error: `setLastError("Auto takes failed: …")`.

- [ ] **Step 1: Failing test** `TestSplitTakesNoSoftwareChannel`: config with only a `hardware` channel, MKV built with the Task 2 helper (copy it into the test or export it from a `takestest` helper file) → error, original exists, `GetLastError()` contains `"Auto takes failed"`. Plus `TestSplitTakesReturnsSongNames` with a `software` channel titled `backing` → `[]string{"song-take01","song-take02"}`.
- [ ] **Step 2: Run** `go test ./internal/service/ -run SplitTakes` → FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race -count=1 ./internal/service/` → PASS.
- [ ] **Step 5: Commit** — `git commit -m "feat(service): add SplitTakes"`

---

### Task 4: Web server + switch

**Files:**
- Modify: `internal/server/server.go` (`Server` struct, `handleStartReady` ~l.435, `handleStopRecording` ~l.533)
- Modify: `web/static/index.html` (record form ~l.1024, `/ready` request ~l.1627)
- Test: `internal/server/server_test.go`, `internal/server/race_test.go`

**Interfaces:**
- Consumes: `Service.SplitTakes`.
- Produces: form fields `auto_takes=true|false` and `keep_full=true|false` on `POST /ready`; `/stop` JSON adds `"takes": []string` and, on failure, `"takes_error": string`.

Behaviour:
- `Server` gets `autoTakes, keepFull bool` guarded by `stateMu`, **both set on every successful `/ready`** from the form values (so switch off → false; Review Focus 5).
- `/stop`: after `StopRecording`, if `autoTakes` → `SplitTakes(song, keepFull)`. If it returns ≥ 2 takes, auto-mix each take (when `AutoMix`), not the original. If empty or error, auto-mix the original as today.
- UI: `<label><input type="checkbox" role="switch" id="auto-takes" name="auto_takes"> Auto takes</label>` and `<label><input type="checkbox" role="switch" id="keep-full" name="keep_full"> Keep full recording</label>` in the record form; keep-full unchecked by default and `disabled` while auto-takes is off; both persisted in `localStorage` (`jamcapture.autoTakes`, `jamcapture.keepFull`); appended to the `/ready` form data. After STOP, show the number of takes (or `takes_error`) in the existing response area.

- [ ] **Step 1: Failing tests** with a fake `Service` (struct embedding `service.Service`, overriding `StartReady`, `StopRecording`, `CurrentSongName`, `SplitTakes`, `Mix`):
  - `TestReadyStoresAutoTakes`: `/ready` with `auto_takes=true` then `/stop` → `SplitTakes` called once; then `/ready` without the field then `/stop` → not called. Same test checks `keep_full=true` reaches `SplitTakes` as `true`, and is `false` when the field is absent.
  - `TestStopMixesEachTake`: SplitTakes returns 2 names, `AutoMix` on → `Mix` called with both names, not with the original.
  - `TestStopSplitErrorMixesOriginal`: SplitTakes errors → response has `takes_error`, `Mix` called with original.
  - In `race_test.go`: concurrent `/ready` and `/stop` under `-race`.
- [ ] **Step 2: Run** `go test ./internal/server/` → FAIL.
- [ ] **Step 3: Implement** server changes, then the switch in `index.html`.
- [ ] **Step 4: Run** `go vet ./... && go test -race -count=1 ./...` → PASS.
- [ ] **Step 5: Manual check** — `go build && ./jamcapture serve --port 8080`: the switch shows next to REC, stays set after reload, desktop and narrow width.
- [ ] **Step 6: Commit** — `git commit -m "feat(web): auto takes switch"`

---

### Task 5: CLI flag, docs, e2e

**Files:**
- Modify: `cmd/record.go`
- Modify: `README.md`, `docs/web-server-guide.md` (one short section each)
- Create: `tests/auto-takes-e2e.sh` (or extend `tests/e2e-test.sh` if it fits its structure)

**Interfaces:**
- Consumes: `Service.SplitTakes`.

Behaviour: `record --auto-takes [--keep-full]`: after `StopRecording`, `SplitTakes(songName, keepFull)`; `--keep-full` without `--auto-takes` is an error; mix each take if ≥ 2, else the original (same rule as Task 4). Log the take names.

- [ ] **Step 1: Implement** the flag (no unit test: `cmd/` has none; covered by e2e).
- [ ] **Step 2: e2e script**: with PipeWire up, play a generated backing file (sound 15 s / silence 8 s / sound 15 s) through a `software` source while `jamcapture record --auto-takes e2e-takes` runs, SIGINT after it ends, assert `e2e-takes-take01.mkv` and `-take02.mkv` exist and `e2e-takes.mkv` is gone.
- [ ] **Step 3: Run** `./tests/auto-takes-e2e.sh` → PASS (needs real PipeWire; report honestly if not runnable).
- [ ] **Step 4: Docs** — README and web guide: what the two switches do, naming, thresholds, original kept on failure.
- [ ] **Step 5: Run** `go vet ./... && go test -race -count=1 ./... && go build -tags nosystray` → all PASS.
- [ ] **Step 6: Commit** — `git commit -m "feat(cli): record --auto-takes, docs and e2e"`
