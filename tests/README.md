<div align="center">
  <img src="../images/logo.png" alt="JamCapture Logo" width="100" height="100">
  <h1>JamCapture Tests</h1>
</div>

## Unit tests

```bash
go test -race -count=1 ./...
```

They need `ffmpeg` and `ffprobe` (the take splitting tests fail without them), but no
audio hardware.

## End-to-end tests

```bash
./tests/e2e.sh [number of random auto takes sessions, default 3]
```

`e2e.sh` is silent and self-contained: it creates PipeWire null sinks (`jc_guitar`,
`jc_backing`, `jc_late`), records their monitors with a temporary configuration, plays
generated tones into them with `pw-play` and checks the files written. Nothing is played
on the speakers, and the sinks are removed at the end.

It covers:

- plain recording through the web server: one MKV with a titled track per channel, auto-mixed;
- song name validation (`../escape` is rejected);
- a missing source: the session stays READY until the source appears, then records;
- auto takes: two songs, *Keep full recording*, a single song (no split), random sessions
  (songs, short noises, short pauses), each take auto-mixed;
- the CLI: `record --auto-takes`, stopped with Ctrl+C.

Needs a running PipeWire (with WirePlumber), `pw-cli`, `pw-link`, `pw-play`, `pw-jack`,
`ffmpeg`, `ffprobe`, `python3`, `curl` and `bc`. CI runs it on a headless PipeWire
(`.github/workflows/ci.yml`, job `e2e`).
