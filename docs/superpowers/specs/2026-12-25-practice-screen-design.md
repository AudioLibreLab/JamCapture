# Practice screen, loop a part of the backing track: design

Issue: #33 (Loop a part of the backing track). Transpose and tune are separate: #45 (Transpose the backing track, on hold).

## Why

Practise one passage of a backing track, slower if needed, then record over it, and find the same passage again
next time. SlowPlay does the practice part (#38, SlowPlay source); only JamCapture can start REC with the loop.

## Practice screen

Opened from the backing track section of the Record page ("adjust ›"), for the current backing track. Not in the
top menu.

    ‹ Record        Garota de Ipanema
    [ waveform: A and B lines, passage coloured, playback line ]
    ▶ Play   0:34.431   Loop [on]          Zoom − + loop all
    A here ‹ 0:33.505 ›       B here ‹ 1:17.039 ›      Clear
    Speed ━━━●━━ 70 %

- **By ear**: play, "A here" at the start, "B here" at the end. The loop starts once both are set.
- **By hand**: drag across the waveform to choose a passage, drag the A or B line to adjust, click to move the
  playback. Works with a finger; the lines have a touch area large enough for it.
- **Exact**: ‹ › move a point by 10 ms (100 with Shift, 1 with Alt); the time can be typed. Shown to the millisecond.
- **Loop off** keeps A and B, and plays on past B, to set B further. With no A and B, Loop repeats the whole
  track, as today.
- **Limits**: 0 <= A < B <= length, 50 ms apart at least. A alone or B alone does not loop.
- **Keys**: space, A, B, L, and the mouse wheel to zoom. Not while typing in a field.
- **Speed**: 50 to 100 % in 5 % steps, as today, changed live.
- While a recording runs, the screen says so and does not play: its sound would be recorded.

## Record page

- The speed slider and the Loop switch move to the Practice screen. One line replaces them:
  `Loop 0:33.505 – 1:17.039 · 70 %   adjust ›`, or `Whole track · 100 %   adjust ›`.
- ▶ and REC play the loop at the saved speed, from A. REC keeps the 2 seconds of preparation, then repeats until
  STOP. "Play from the start" (⏮) goes to A.
- **Auto takes** and a loop are exclusive. With a loop (whole track or passage) and the backing track switch on, Auto
  takes is greyed out, "off while looping", and the recording is one file. The saved Auto takes setting must not change:
  /ready saves the mode it receives, so the page tells the server about the loop instead of sending "off".
- Takes and recordings always play as recorded: no loop, no speed.

## What is saved

In `conf.yaml` of the backing tracks folder, per file name:

    selected_backingtrack: Garota de Ipanema.flac
    tracks:
      Garota de Ipanema.flac:
        loop: {enabled: true, start: 33.505, end: 77.039}   # seconds in the original track
        speed: 70

- Saved by the server when a change ends (button released, not at each move), and sent with the list of backing tracks.
  Other devices follow at rest, as they do now for the current track. The last change wins.
- Existing files are read as they are: no `tracks` means whole track, 100 %, loop off.
- Choosing a track rewrites this file today: it must keep `tracks`.
- Renaming a song moves the entry. A remix keeps it, including when the format (so the file name) changes. The trash drops it.
- The server refuses values outside the limits. A and B past the end of a shorter file (remix): ignored, not deleted.
- The audio file is never modified.

## Sound

- **Engine**: Signalsmith Stretch 1.3.2 (MIT), through Web Audio, for the backing track only, on both pages: what is
  heard while practising is what REC plays. Takes stay on the `<audio>` player.
- The library is one 114 kB JavaScript file with no dependency, embedded in the binary with its licence. Nothing is
  downloaded at run time.
- **Fallback**: AudioWorklet needs `localhost` or HTTPS. Elsewhere (a phone over http://), the `<audio>` player
  jumps from B to A: some 5 to 35 ms late at each repeat, said on the screen in one short line. The same fallback serves
  if the engine fails to load.
- The audio context is suspended when nothing plays, so that Chrome is not seen as a playing app.
- The track is decoded in memory: around 100 MB for 4 to 5 minutes. Only the current track is kept.

## Measured on 2026-12-25 (throwaway page, headless Chrome, test signal, 2 s loop)

| | Error at each repeat | Speed change |
|---|---|---|
| `<audio>` jump | 5 ms at 100 %, 33 to 36 ms slowed down | live |
| Web Audio + FFmpeg copy | 0.0 ms | about 7 s for a 2:24 track |
| Signalsmith | 2.1 ms at most, no drift | live |

## Approaches

1. **Signalsmith Stretch (picked).** Live speed, key kept, loop built in; the same engine can transpose later. Costs an
   embedded library and a fallback for plain http://. Slightly softens sharp attacks.
2. Web Audio playing copies prepared by FFmpeg. Exact loop, but several seconds of wait at each new speed. Stays the plan
   if Signalsmith does not sound good enough.
3. `<audio>` and a jump. Smallest change, but late at each repeat, most of all at slow speeds. Kept as the fallback.

A rich client in Go was set aside: every screen to redo, the phone lost, and the same sound problem to solve.

## Non-goals

- Transpose, tune, "save as a new backing track" (#45). Several loops per track. Looping takes or recordings.
- REC on the Practice screen. A YouTube downloader. Count-in, tempo detection, markers snapped to the beat.

## Checks

- Unit tests: `conf.yaml` (old file, choose, rename, remix, trash, refused values), Auto takes setting unchanged after a looped REC.
- Page tests: markers by key, drag and typing; loop off past B; REC starts at A; fallback without AudioWorklet.
- `tests/phone.sh` includes the Practice screen.
- By hand before merging: a real recording over a slowed-down loop, listened to at the repeats, and the phone over http://.

## Left to the builder

File layout, API route names, waveform drawing, how the two pages share the player.
