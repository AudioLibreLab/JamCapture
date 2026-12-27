# Hear A and hear the join: implementation plan

**Goal:** two buttons on the Practice page repeat the sound at A, or the join from B to A, while the markers move.

**Architecture:** the page works out what to repeat and gives it to the player. The player loops on the passage as usual,
so the jump from B to A is the engine's own, and goes back to "before B" itself. Nothing on the server.

**Spec:** `docs/superpowers/specs/2026-12-27-hear-loop-join-design.md`

## Constraints

- One setting: 1, 2, 3, 5 or 10 s, 2 at first, in `localStorage` (`jamcapture-hear-seconds`), read and written in try/catch.
- Labels: "Hear A", "Hear B → A". Never sent to the server.

## Review focus

- A at the very end of the track; a passage shorter than the two parts to hear.
- Moving a marker so that B disappears while the join repeats.
- Speed changed while it repeats: must not start again.
- The simple player: it must not stop at the end of the track.
- The sound refused by the browser: the button must not stay lit.

## Tasks

### 1. Player: `player.hear(part)`

`part`: `{ start, end, from, until }` or null. Loops from `end` to `start`, starts at `from`, and between `until` and
`from` goes back to `from`. Files: `web/static/player.js`, `testdata/player_harness.js`, `pages_test.go`.

- [x] Failing scenarios `hear-a`, `hear-join`, `hear-on-audio`
- [x] Implement, all player scenarios pass

### 2. Page: the row of buttons

`wave.focus(t, seconds)` zooms on a marker, `wave.unfocus()` shows what was shown before. Files:
`web/static/practice.html`, `practice.js`, `waveform.js`, `jc.css`, `testdata/practice_harness.js`, `pages_test.go`.

- [x] Failing scenarios `hear`, `hear-edges`, `hear-seconds`
- [x] Implement, all page scenarios pass

### 3. In a real browser

- [x] `tests/loop.sh`: the jump from B to A in the join mode is within 5 ms
- [x] `tests/phone.sh`: the page fits with the new row shown
- [x] `docs/web-server-guide.md`: the two buttons
