# JamCapture — Architecture Review Backlog

Findings from the architecture audit (2026-06-18). No code changed yet.
Ordered by leverage, highest first.

> Key framing: no audio sample flows through Go — FFmpeg/JACK does all real-time
> work, Go only orchestrates. Go's GC is **not** in the audio path, so don't tune
> GC for audio; focus on the orchestration concurrency and on surfacing xruns.

## P1 — Concurrency data races (run `go test -race ./...` to confirm)
- [x] `server.cfg` mutated without a lock while HTTP handlers read it
      (`server.go` ~432, ~842). `profileLock` does NOT guard `cfg`. Fixed: `stateMu`;
      regression test `TestProfileSelectStatusConcurrentNoRace`.
- [x] `service.LoadProfile` reassigns `s.cfg` / `s.recorder` unsynchronized
      (`service.go:350-351`). Reached on every READY click. Fixed: swap under
      `configMutex`, reads through `GetConfig` / `getRecorder`; regression test
      `TestLoadProfileConcurrentWithStatusNoRace`.
- [x] `GetChannelStatus` writes `channelStatusCache` under `RLock`
      (`pipewire_recorder.go:283` → `:329`). Fixed: dedicated `channelStatusMu`;
      regression test `TestGetChannelStatusConcurrentNoRace`.
- [x] `stdoutBuf` / `stderrBuf` written by `readOutput` goroutines, read in
      `stopFFmpeg`, no synchronization. Reached when FFmpeg fails with more
      output than the pipe holds. Fixed: `outputMu`; regression test
      `TestStopFFmpegReadsStderrWhileReaderWritesNoRace`.
- [x] `Cleanup()` touches `ffmpegCmd` without the mutex. Reached when a
      profile change cleans up a recorder that is stopping. Fixed: `Cleanup`
      takes `r.mutex`; regression test `TestCleanupConcurrentWithStopNoRace`.

## P1 — `pw-link` fork-storm
- [ ] `ValidatePort` → `ListPorts` forks a full `pw-link -io` per source; the
      500ms source monitor runs checkAllSources **then** hasDuplicates each tick
      → dozens of subprocesses/sec. Mutualize: one `pw-dump` / `pw-link -io`
      per tick, parsed once and shared.

- [ ] Instruments matched by app (`resolveInstruments`, `backing.go`) are still linked by
      port name: two streams with the same name (Chrome opens several) could swap.
      Backing links use port object ids since PR #11; do the same here.
- [x] `/sources` scans (pw-link per source) on every poll of every open page. Fixed:
      3 s cache at rest (`channelStatusTTL`); test `TestChannelStatusCachedAtRest`.

## P2 — Audio reliability / observability
- [ ] Xruns are detected but never surfaced (`pipewire_recorder.go:464` logs
      only). Add to `RecordingSession` + web status.
- [ ] Ensure the FFmpeg JACK client gets RT scheduling priority
      (rtkit / `RLIMIT_RTPRIO`) — currently not guaranteed.
- [ ] No FFmpeg health-check during recording — the worker just waits
      `<-stopChan` (`:203`); a dead FFmpeg is noticed only at Stop().

## P3 — Maintainability
- [ ] Unify duplicated `globalIdx` → `jamcapture_rec:input_N` logic
      (`recordingWorker` `:168` vs `buildConnectionMap` `:726`).
- [ ] Split `server.go` (3060 lines, ~40 handlers) by domain.
- [ ] Bound/rotate FFmpeg stdout/stderr buffers (unbounded per-session growth).
