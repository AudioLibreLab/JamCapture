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
./tests/e2e.sh [number of random auto takes sessions, default 3; CI runs 1]
```

`JAMCAPTURE_E2E_PART=session` (or `takes`, `random`) runs one part; the CI runs the three side by side.

`e2e.sh` is silent and self-contained: it creates PipeWire null sinks (`jc_guitar`,
`jc_backing`, `jc_backing2`, `jc_late`), records their monitors with a temporary
configuration (`jc_backing*` are custom backing sources, every built-in app is disabled so
a browser playing on the machine is never recorded), plays
generated tones into them with `pw-play` and checks the files written. Nothing is played
on the speakers, and the sinks are removed at the end.

It covers:

- plain recording through the web server: one MKV with a titled track per channel, auto-mixed;
- a recording that breaks (FFmpeg is killed): noticed, kept, mixed, and REC works again;
- JamCapture closed during a take (log out, closed terminal): the take is mixed, nothing is left recording;
- song name validation (`../escape` is rejected);
- a missing software instrument (`jc_late`, matched live): the session stays READY until
  it appears, then records;
- two backing apps in one session (`two_apps`): both summed on the backing track, split
  into two takes;
- auto takes: two songs with the music running until STOP (last take to the end of the
  file), a break inside a song and a noise between songs, random sessions (CI runs one,
  pass a number to run more), each take auto-mixed. *Keep full recording*, a single song
  and take boundaries are covered by the Go tests;
- the CLI: `record --auto-takes`, stopped with Ctrl+C.

Needs a running PipeWire (with WirePlumber), `pw-cli`, `pw-link`, `pw-play`, `pw-jack`,
`ffmpeg`, `ffprobe`, `python3`, `curl` and `bc`. CI runs it on a headless PipeWire
(`.github/workflows/ci.yml`, job `e2e`).

## A simulated musician

```bash
./tests/musician.sh                  # every scenario, three at a time, about two minutes
./tests/musician.sh takes loops      # some of them; the CI runs these two and trouble
JAMCAPTURE=~/go/bin/jamcapture ./tests/musician.sh   # an installed program, not this folder
```

Real clicks and keys in a real Chrome (headless), a fake guitar and mic, real recordings whose
sound is measured. Each scenario (`musician/*.mjs`) has its own PipeWire session and folders: the
sound card, the apps and the recordings of the computer are not touched, and nothing is heard.

| Scenario | What the musician does |
|---|---|
| `takes` | records, plays over a take, double clicks, uses two tabs, loses the cable of the guitar |
| `loops` | sets A and B, saves loops, listens, records over one, on a phone too |
| `recordings` | listens, renames, remixes, makes backing tracks, downloads and deletes several songs |
| `apps` | adds a player in Settings, records two songs with auto takes, changes the language |
| `trouble` | wrong names and links, a computer that freezes, a folder that cannot be written, JamCapture crashes during a take |

A scenario that fails says where its folder is: pictures of the pages, logs, recordings.
Needs what `e2e.sh` needs, with `pipewire-pulse`, `dbus-run-session`, Chrome and Node 22+.
Not covered: a real sound card, a real phone, a recording of an hour.

`./tests/guide_screenshots.sh` borrows this musician to take the pictures of the illustrated guide
(`docs/guide/img`) again, with invented songs.
