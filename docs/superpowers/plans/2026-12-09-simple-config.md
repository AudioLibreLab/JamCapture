# Simple Configuration (phase 1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `jamcapture serve` writes one hardware profile per interface, and every known app that plays feeds one automatic `backing` track; no backing configuration for regular users.

**Architecture:** Config format v2 (`version: 2`): profiles list instrument channels plus backing settings; a built-in list of backing apps (code) with optional `backing_sources` overrides. Software sources are matched live from `pw-dump` by criteria (binary, JACK name, node name, Flatpak id) in the audio package; the recorder resolves software instruments while READY waits and links every running backing node into the `backing` track's two JACK inputs during the recording. Auto takes splits on the `backing` track.

**Tech Stack:** Go, Cobra, viper/yaml.v3, PipeWire (`pw-dump`, `pw-link`), FFmpeg JACK, htmx/vanilla JS + Pico CSS.

**Spec:** `docs/superpowers/specs/2026-12-09-simple-config-design.md`

## Global Constraints

- Config `version: 2` required; any other value or none → load error: `config format is out of date (version %d, want 2): run 'jamcapture config init' (it backs up your file)`.
- Backing track name: `backing` (constant `config.BackingTrackName`), stereo, default volume 0.8, delay 0.
- Built-in backing apps, all enabled by default: chrome, chromium, firefox, brave, edge, opera, vlc, spotify, rhythmbox, fluidsynth. Verified: chrome (`binary:chrome`), fluidsynth (`jack:^fluidsynth$`); others `Verified: false`.
- Match criterion syntax: `binary:<exact, case-insensitive>`, `jack:<regexp on node.name, JACK clients only>`, `node:<regexp on node.name>`, `flatpak:<exact app id>`; any one criterion matching is enough.
- Never match: the node named `jamcapture_rec`, and nodes with a `device.id` property (hardware).
- Recording rules (CLAUDE.md): JACK only, one FFmpeg JACK client `jamcapture_rec`, one MKV track per channel titled with the channel name, links with `pw-link`.
- Layering: `cmd/` and `internal/server/` go through `internal/service/`, except detection commands (`cmd/config.go`, `cmd/sources.go`) which may call `internal/audio/` directly.
- Every bug fix / behaviour starts with a failing test (CLAUDE.md); new concurrent paths get `-race` tests.
- User-facing text in English.

## Review Focus

1. A backing app that starts playing during RECORDING must be linked within 0.5 s, or the 2 s count-in kept by auto takes is lost → Task 3 `TestBackingLinkedOnFirstTick` + linker interval constant `backingLinkInterval = 500 * time.Millisecond`.
2. A paused app (node present, not running) must not be linked twice or flap: `ensureConnected` is idempotent and an idle node is disconnected once → Task 3 `TestBackingIdleNodeDisconnectedOnce`.
3. Two nodes of one app (two Chrome windows) are both linked (summed), not blocked as duplicates → Task 3 `TestBackingTwoNodesBothLinked`.
4. JamCapture's own node and hardware nodes never match, even with a matching binary or name → Task 2 `TestParseOutputNodesExcludesOwnAndHardware`.
5. Changing the backing source list or adding a source while READY/RECORDING is refused (409), so the live recorder's config never changes under it → Task 6 `TestBackingSourcesWriteRefusedDuringSession`.

---

### Task 1: Config format v2

**Files:**
- Modify: `internal/config/config.go` (types, `LoadWithProfile`, `convertProfileToConfig`, `ValidateConfigurationFormat`, `validateChannelDefinition`)
- Create: `internal/config/backing.go`
- Test: `internal/config/config_v2_test.go`; update existing config tests' fixtures to `version: 2`

**Interfaces:**
- Produces:
  - `const BackingTrackName = "backing"`; `const ConfigVersion = 2`
  - `RootConfig.Version int` (`version`), `RootConfig.BackingSources *BackingSourcesConfig` (`backing_sources`)
  - `type BackingSourcesConfig struct { Disabled []string (disabled); Custom []BackingSource (custom) }` — `Disabled` accepts `"*"` (all built-ins)
  - `type BackingSource struct { ID, Name string; Match []string; Verified bool (yaml:"-") }`
  - `ConfigProfile.Backing *BackingSettings` (`backing`); `type BackingSettings struct { Volume *float64; Delay *int; Off bool }` (yaml `volume`, `delay`, `off`)
  - `ChannelDefinition.Match []string` (`match`); `Channel.Match []string`, `Channel.Role string` (`"instrument"`|`"backing"`)
  - `Config.BackingSources []BackingSource` (enabled list, filled by `LoadWithProfile`)
  - `func BuiltinBackingSources() []BackingSource`
  - `func (r *RootConfig) EnabledBackingSources() []BackingSource` — built-ins minus `Disabled`, then `Custom` (a custom id replaces the built-in with that id)
  - `type Criterion struct { Kind, Pattern string; re *regexp.Regexp }`; `func ParseCriterion(s string) (Criterion, error)`

- [ ] **Step 1: Write the failing tests** in `config_v2_test.go`:
  - `TestLoadRefusesConfigWithoutVersion`: a v1 YAML (no `version`) → error containing `version 0, want 2` and `jamcapture config init`.
  - `TestLoadAppendsBackingChannel`: profile `2i2` with two hardware refs → `cfg.Channels` has 3 channels, last `{Name: "backing", Role: "backing", AudioMode: "stereo", Volume: 0.8, Delay: 0}`, first two `Role: "instrument"`.
  - `TestLoadBackingOverridesAndOff`: `backing: {delay: 200, volume: 0.5}` → backing channel Delay 200, Volume 0.5; `backing: {off: true}` → no backing channel.
  - `TestSoftwareChannelWithMatch`: a definition `{id: carla, type: software, match: ["jack:^Carla$"]}` (no `sources`) loads; the channel has `Match` set, `AudioMode` `stereo`, `Role` `instrument`; a software definition with neither `sources` nor `match` → error `'sources' or 'match' is required`.
  - `TestParseCriterion`: `binary:chrome` ok; `jack:^Carla$` ok; `node:([` → error; `foo:bar` → error `unknown match kind "foo"`.
  - `TestEnabledBackingSources`: no `backing_sources` → 10 built-ins in the order of the Global Constraints list; `disabled: [spotify]` → 9, no spotify; `disabled: ["*"]` + one custom → only the custom; custom id `chrome` → replaces the built-in.
- [ ] **Step 2: Run** `go test -count=1 -run 'V2|Backing|Criterion|WithMatch|WithoutVersion' ./internal/config/` — Expected: FAIL (undefined types).
- [ ] **Step 3: Implement.** `backing.go` holds `BuiltinBackingSources` (match criteria: chrome `binary:chrome`, `binary:google-chrome`, `node:^Google Chrome`; chromium `binary:chromium`, `node:^Chromium`; firefox `binary:firefox`, `node:^Firefox`; brave `binary:brave`, `node:^Brave`; edge `binary:msedge`, `node:^Microsoft Edge`; opera `binary:opera`, `node:^Opera`; vlc `binary:vlc`, `flatpak:org.videolan.VLC`; spotify `binary:spotify`, `flatpak:com.spotify.Client`; rhythmbox `binary:rhythmbox`, `flatpak:org.gnome.Rhythmbox3`; fluidsynth `jack:^fluidsynth$`), `EnabledBackingSources`, `ParseCriterion`. `ValidateConfigurationFormat` checks `Version == ConfigVersion` first, validates every `match` with `ParseCriterion` (definitions and custom sources). `convertProfileToConfig` sets `Role: "instrument"` and copies `Match`; `LoadWithProfile` appends the backing channel unless `Backing.Off`, and sets `cfg.BackingSources`. Remove the legacy `"monitor"` case in `GetChannelVolume`/`GetChannelDelay` (config.go:823) in favour of `BackingTrackName`.
- [ ] **Step 4: Update existing fixtures** in `internal/config/*_test.go` and `examples/pipewire.yaml` to `version: 2` (remove software channels from `examples/pipewire.yaml` profiles: backing is automatic now).
- [ ] **Step 5: Run** `go test -race -count=1 ./internal/config/` — Expected: PASS.
- [ ] **Step 6: Commit** `feat(config): format v2 with automatic backing track and match criteria`.

### Task 2: Output nodes and matching

**Files:**
- Create: `internal/audio/nodes.go`, `internal/audio/testdata/pwdump-sample.json`
- Test: `internal/audio/nodes_test.go`

**Interfaces:**
- Consumes: `config.Criterion`, `config.ParseCriterion` (Task 1)
- Produces:
  - `type OutputNode struct { ID int; Name, Binary, AppName, FlatpakID string; JACK, Running bool; Ports []string }` — `Ports` = `port.alias` of audio output ports (`port.direction == "out"`, `format.dsp` contains `audio`), ordered by `port.id`
  - `func ParseOutputNodes(objects []map[string]interface{}) []OutputNode` — binary/app name/Flatpak id from the node props, else from its client (`client.id`); `JACK` when the client's `client.api == "jack"`; `Running` = node `info.state == "running"`; nodes without audio output ports are skipped
  - `func ListOutputNodes() ([]OutputNode, error)` — `parsePwDump` + `ParseOutputNodes`
  - `func MatchNodes(nodes []OutputNode, criteria []config.Criterion) []OutputNode`
  - `func SuggestMatch(n OutputNode) string` — `jack:^<QuoteMeta(name)>$` for JACK nodes, else `binary:<binary>` when known, else `node:^<QuoteMeta(name)>$`

- [ ] **Step 1: Build the fixture**: `pw-dump > /tmp/x.json`, keep only the Node, Port and Client objects of Chrome, Carla, fluidsynth, `alsa_playback.java`, one `alsa_input…` hardware node; add a synthetic `jamcapture_rec` node with an output port. Strip serial numbers (public repo).
- [ ] **Step 2: Write the failing tests**:
  - `TestParseOutputNodes`: Chrome → `Binary: "chrome"`, `Ports: ["Google Chrome:output_FL", "Google Chrome:output_FR"]`, `JACK: false`; Carla → `JACK: true`, `Ports: ["Carla:audio-out1", "Carla:audio-out2"]` (no `events-out`); fluidsynth → `Binary: "java"`, `JACK: true`.
  - `TestParseOutputNodesExcludesOwnAndHardware`: no node named `jamcapture_rec`, none with `alsa_input` in its name.
  - `TestMatchNodes`: `binary:chrome` → Chrome only; `jack:^Carla$` → Carla only; `node:^fluidsynth$` → fluidsynth; `jack:^Google` → none (Chrome is not JACK); `binary:java` → fluidsynth and `alsa_playback.java`.
  - `TestSuggestMatch`: Carla → `jack:^Carla$`; Chrome → `binary:chrome`.
- [ ] **Step 3: Run** `go test -count=1 -run 'OutputNodes|MatchNodes|SuggestMatch' ./internal/audio/` — Expected: FAIL.
- [ ] **Step 4: Implement** in `nodes.go`.
- [ ] **Step 5: Run** the same command — Expected: PASS.
- [ ] **Step 6: Commit** `feat(audio): list output nodes from pw-dump and match them by criteria`.

### Task 3: Recorder — software instruments and the automatic backing track

**Files:**
- Modify: `internal/audio/pipewire_recorder.go`, `internal/audio/recorder.go` (`SessionInfo`)
- Test: `internal/audio/backing_test.go`

**Interfaces:**
- Consumes: Task 1 `Channel.Match/Role`, `Config.BackingSources`; Task 2 `OutputNode`, `MatchNodes`, `ListOutputNodes`
- Produces:
  - `SessionInfo.BackingApps []string` (`json:"backing_apps"`, ids of the apps linked now), `SessionInfo.WaitingFor []string` (`json:"waiting_for"`, instrument channel names not found yet)
  - `PipeWireRecorder.listNodes func() ([]OutputNode, error)` (default `ListOutputNodes`; tests inject) and `PipeWireRecorder.links linker` where `type linker interface { Connect(src, dst string) error; Disconnect(src, dst string) error }` (default wraps `ensureConnected`/`DisconnectPorts`)
  - `const backingLinkInterval = 500 * time.Millisecond`
  - `func channelInputs(ch config.Channel) int` — 2 for stereo, 1 for mono; used by FFmpeg arg building, `buildFilterComplex`, `recordingWorker` and `buildConnectionMap` instead of `len(ch.Sources)`

- [ ] **Step 1: Write the failing tests** (fake `listNodes` and `linker`; no PipeWire):
  - `TestResolveInstrumentsWaitsForMatch`: profile with a `carla` instrument (`jack:^Carla$`) and no Carla node → `checkAllSourcesAvailable()` false and session `WaitingFor == ["carla"]`; with the Carla node → true and the channel's sources are `["Carla:audio-out1", "Carla:audio-out2"]`.
  - `TestBackingLinkedOnFirstTick`: backing inputs are `jamcapture_rec:input_3/4` (after two mono instruments); a running Chrome node → one tick of `linkBacking` connects `Google Chrome:output_FL→input_3` and `output_FR→input_4`; `BackingApps == ["chrome"]`.
  - `TestBackingIdleNodeDisconnectedOnce`: Chrome linked, then not running → one Disconnect per port; a further idle tick → no call.
  - `TestBackingTwoNodesBothLinked`: two running Chrome nodes → both connected to the same inputs.
  - `TestBackingNodeGoneThenBack`: Chrome node disappears → dropped from `BackingApps`, no error; a new Chrome node (new ID, name `Google Chrome-01`) → linked.
  - `TestBackingMonoNodeFeedsBothSides`: a node with one port → connected to input_3 and input_4.
  - `TestBackingDisabledAppIgnored`: `Config.BackingSources` without chrome → no Connect.
- [ ] **Step 2: Run** `go test -race -count=1 -run 'Backing|ResolveInstruments' ./internal/audio/` — Expected: FAIL.
- [ ] **Step 3: Implement.** READY: the source-monitoring tick calls `listNodes` once, resolves `Match` instruments into a session copy of the channels (never mutating `r.cfg`), sets `WaitingFor`, and treats unresolved instruments as missing. RECORDING: `recordingWorker` links instruments as today, then starts a goroutine ticking every `backingLinkInterval` that calls `linkBacking(nodes)`: for each enabled backing source, match nodes; running ones → `Connect` each port (mono → both inputs), idle ones → `Disconnect` once, vanished ones → forget; update `BackingApps` under the session lock. The existing `connectionMonitor` keeps handling instruments only. `hasDuplicateSources` ignores the backing track.
- [ ] **Step 4: Run** `go test -race -count=1 ./internal/audio/` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(audio): live matching of software instruments and automatic backing track`.

### Task 4: Service — auto takes on the backing track, status

**Files:**
- Modify: `internal/service/service.go` (`SplitTakes`, status message), `cmd/mix.go`, `cmd/run.go` (backing volume/delay lookups by `config.BackingTrackName`)
- Test: `internal/service/takes_test.go`

**Interfaces:**
- Consumes: Task 1 `config.BackingTrackName`, Task 3 `SessionInfo.WaitingFor/BackingApps`

- [ ] **Step 1: Write the failing tests**:
  - `TestSplitTakesUsesBackingTrackOnly`: an MKV with tracks `guitar`, `carla` (software instrument, continuous tone) and `backing` (two songs) → 2 takes (today's code would also listen to `carla` and find 1).
  - `TestSplitTakesNoBackingTrack`: config with `backing: {off: true}` → error `no backing track in this recording`.
  - `TestStatusMessageNamesWaitingSources`: READY with `WaitingFor == ["carla"]` → message `Waiting for carla…`.
- [ ] **Step 2: Run** `go test -count=1 -run 'SplitTakes|WaitingSources' ./internal/service/` — Expected: FAIL.
- [ ] **Step 3: Implement**: `SplitTakes` selects MKV tracks whose title is `config.BackingTrackName`; the status message uses `WaitingFor`; replace the `"monitor"` lookups in `cmd/mix.go` and `cmd/run.go`.
- [ ] **Step 4: Run** `go test -race -count=1 ./internal/service/ ./cmd/...` — Expected: PASS.
- [ ] **Step 5: Commit** `feat(takes): split on the backing track only`.

### Task 5: Generation v2 and CLI

**Files:**
- Modify: `internal/config/generate.go`, `internal/config/software_registry.go` (delete what is no longer used), `cmd/config.go`, `cmd/serve.go`
- Create: `internal/config/write.go`
- Test: `internal/config/generate_test.go`, `internal/config/write_test.go`

**Interfaces:**
- Consumes: Tasks 1–2
- Produces:
  - `func GenerateConfig(devices []DetectedDevice, genericPorts []NamedPort) *RootConfig` (version 2)
  - `func SetBackingSourceEnabled(file, id string, enabled bool) error`
  - `func AddCustomBackingSource(file string, src BackingSource) error` (error if the id exists)
  - `func AddInstrumentChannel(file string, def ChannelDefinition, profile string) error` (`profile == ""` → definition only; else also appends `ref` to that profile)
  - all three read the file with `ValidateConfigurationFormat`, change the `RootConfig`, write it back with `yaml.Marshal`

- [ ] **Step 1: Write the failing tests**:
  - `TestGenerateOneProfilePerKnownInterface`: a 2i2 + two generic ports → profiles exactly `{"2i2"}`, `active_config: 2i2`, `version: 2`, no `2i2_studio`/`2i2_hardware`, no software definition.
  - `TestGenerateTwoKnownInterfaces`: 2i2 + 4i4 → `{"2i2", "4i4", "all_devices"}`.
  - `TestGenerateNoKnownInterface`: generic ports only → `{"default"}`.
  - `TestSetBackingSourceEnabled`: disable `spotify` → reload → `EnabledBackingSources` lacks spotify; enable → back.
  - `TestAddCustomBackingSource` and `TestAddInstrumentChannelToProfile` (profile `2i2` gains `ref: carla`; the config still loads).
- [ ] **Step 2: Run** `go test -count=1 ./internal/config/` — Expected: FAIL.
- [ ] **Step 3: Implement**; then in `cmd/config.go`: remove `inithardware`/`initsoftware` and their helpers; `config init` uses the new `GenerateConfig`; add `config sources` (prints id, name, enabled, verified, `●` when playing via `audio.ListOutputNodes`), `config sources enable|disable <id>`, `config add-source` (interactive list from `ListOutputNodes`, prompts name and role; flags `--match`, `--name`, `--role instrument|backing`, `--profile`). `cmd/serve.go` first run calls the same init path.
- [ ] **Step 4: Run** `go vet ./... && go test -race -count=1 ./...` — Expected: PASS.
- [ ] **Step 5: Manual check** with `HOME=$(mktemp -d) ./jamcapture config init` then `config sources` — Expected: one `2i2` profile; 10 sources listed, `● chrome` when Chrome plays.
- [ ] **Step 6: Commit** `feat(config): one profile per interface, config sources and add-source commands`.

### Task 6: Server and web UI

**Files:**
- Modify: `internal/service/service.go` (methods below), `internal/server/server.go`, `web/static/index.html`, `web/static/config.html`
- Test: `internal/server/backing_sources_test.go`

**Interfaces:**
- Consumes: Task 5 writers, Task 2 `ListOutputNodes`, `SuggestMatch`
- Produces (service):
  - `ListBackingSources() ([]BackingSourceStatus, error)`; `type BackingSourceStatus struct { ID, Name string; Enabled, Custom, Verified, Playing bool }`
  - `SetBackingSourceEnabled(id string, enabled bool) error`
  - `ListPlayingSources() ([]PlayingSource, error)`; `type PlayingSource struct { NodeID int; Name, Binary string; JACK bool; SuggestedMatch, KnownAs string }`
  - `AddSource(name, role, match string, addToProfile bool) error`
  - each write returns `ErrSessionActive` while READY/RECORDING, then reloads the current profile
- Produces (HTTP): `GET /api/backing-sources`, `POST /api/backing-sources/toggle` (`id`, `enabled`), `GET /api/sources/playing`, `POST /api/sources/add` (`name`, `role`, `match`, `add_to_profile`); writes answer 409 on `ErrSessionActive`

- [ ] **Step 1: Write the failing tests** (fake service as in `internal/server/takes_test.go`):
  - `TestBackingSourcesList` (JSON fields `id`, `name`, `enabled`, `playing`).
  - `TestBackingSourcesWriteRefusedDuringSession`: toggle and add return 409 when the service returns `ErrSessionActive`.
  - `TestAddSourceForwardsFields`: role `instrument`, `add_to_profile=true` reach the service.
- [ ] **Step 2: Run** `go test -race -count=1 ./internal/server/` — Expected: FAIL.
- [ ] **Step 3: Implement** service methods and handlers. Web:
  - `index.html`: during a session, a line `Backing: ● Chrome, ● fluidsynth` from `session.backing_apps` (or `Backing: waiting for an app to play`); READY shows `Waiting for <names>…` from `waiting_for`; Auto takes hint becomes `— splits on the backing track`; in the Backingtracks tab, REC with the browser's source disabled shows a warning (`navigator.userAgent` → chrome/firefox/… id; checked against `/api/backing-sources`).
  - `config.html`: a "Backing sources" section (checkbox per app, `●` when playing, "unverified" badge); an "Add a source" form (list from `/api/sources/playing`, name, role radio, "add to the current profile" checkbox ticked by default for instruments).
- [ ] **Step 4: Run** `go test -race -count=1 ./... && go build -tags nosystray ./...` — Expected: PASS.
- [ ] **Step 5: Check in a browser** (`./jamcapture serve --no-tray --config <temp config>`): the sources list, add-source with Chrome playing, the backing line during a recording. Screenshot both pages.
- [ ] **Step 6: Commit** `feat(web): backing sources list and add-source in the Configuration tab`.

### Task 7: End-to-end tests and docs

**Files:**
- Modify: `tests/e2e.sh`, `README.md`, `docs/configuration.md`, `docs/web-server-guide.md`, `CLAUDE.md` (config format line if any), `tests/README.md`

- [ ] **Step 1: Migrate the e2e config** in `tests/e2e.sh`: `version: 2`; `backing_sources: {disabled: ["*"], custom: [{id: jc_backing, name: jc backing, match: ["node:^jc_backing$"]}, {id: jc_backing2, …"node:^jc_backing2$"}]}` (`"*"` so a Chrome playing on the developer's machine is never recorded); `e2e_takes` profile = `jc_guitar` only (backing automatic); `e2e_late` profile = a software instrument `jc_late` with `match: ["node:^jc_late$"]`.
- [ ] **Step 2: Add the scenario `two_apps`**: song 1 played to `jc_backing`, song 2 to `jc_backing2` (create the second null sink like `jc_late`), one session with auto takes → 2 takes, expected lengths computed as in the other scenarios.
- [ ] **Step 3: Run** `./tests/e2e.sh 1` — Expected: `✅ all e2e checks passed`.
- [ ] **Step 4: Docs**: README quick start (`serve`, open the page, play your backing track, REC); `docs/configuration.md` rewritten for v2 (profiles, backing sources list, `disabled`, `custom`, software instruments with `match`, `config init/sources/add-source`, the known effect: any enabled app that sounds is recorded, including the JamCapture page replaying a take); web guide: Record section, Configuration tab. Remove every mention of `inithardware`, `initsoftware`, `_studio`, `2i2_chrome`.
- [ ] **Step 5: Run** `grep -rn 'inithardware\|initsoftware\|_studio\|2i2_chrome' README.md docs/*.md tests cmd internal web` — Expected: no output.
- [ ] **Step 6: Commit** `test(e2e)+docs: config v2, automatic backing track`.

## After the plan

- Migrate the author's `~/.config/jamcapture.yaml` by hand with them (backup first): not part of the code.
- Phase 2 (profile editor) is a separate plan.
