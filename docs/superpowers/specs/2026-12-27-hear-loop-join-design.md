# Hear A and hear the join, to place a loop by ear: design

Issue: #71 (Practice page: select a loop that comes back in tempo). Saving several loops is separate: #72 (Practice
page: save several loops for a song).

## Why

A loop limps when A or B is a little off, and checking a change means waiting for the whole passage to come round.
The tracks are often live recordings whose tempo drifts, so the ear decides: the page makes the hunt quick.

## Practice page

    [A here]            ‹ 1:02.500 ›
    [B here]            ‹ 1:14.310 ›
    [Hear A] [Hear B → A]     [2 s ▾]

- **Hear A** repeats the 2 seconds after A.
- **Hear B → A** repeats the 2 seconds before B, then the 2 seconds after A: the join, as the loop will play it.
- **One setting for these times**: 1, 2, 3, 5 or 10 seconds, 2 at first, the same after A, before B and after the join. It
  can change while it plays, and this browser remembers it. One, not three: what matters is how much to hear
  around the marker, and the page stays simple.
- They have their own row: the A and B rows are already full on a phone. The row appears once A is set, and Hear B → A
  once B is set too: who only plays the track never sees them.
- The active one lights up, like the Loop switch.
- One sentence of help: "Hear B → A plays the end, then the beginning: move B until the beat carries on."
- Pressing one starts the sound if needed. Pressing it again goes back to the normal loop, still playing. Pressing the
  other one switches to it. Pause, or choosing another passage by dragging across the picture, ends it.
- While it repeats, ‹ ›, dragging a marker and typing a time work as usual: the change is heard at the next pass, which starts at once.
- The picture zooms on the marker being set when a mode starts, and shows what was shown before when it ends.
- Speed, key and tuning apply. Seconds are those of the track: at 50 %, 2 seconds last 4.

## Rules

- Hear A needs A; Hear B → A needs both. Without them, the button is not shown. Clearing a marker it needs ends the mode.
- They work with the Loop switch off, and do not change it.
- A passage shorter than the two parts to hear (4 seconds, with 2): Hear B → A repeats the whole passage.
- Hear A plays on past B if B is closer than the time chosen; it stops at the end of the track, and repeats.
- Never saved with the track, and never used by REC or the Record page. Not available while a recording runs.

## How

- The jump from B to A is the one of the normal loop, made by the engine, so exact. Only the way back to "before B" is
  made by the page: it may be some milliseconds late, which does not matter there.
- On the simple player (http:// from another device), the jump from B to A is a little late, as for the loop. The
  existing message says so.
- Only the web page changes: nothing on the server.

## Approaches

1. **Listen closely to A or to the join (picked).** Any music, any tempo; the user still hunts.
2. Draw the sound around B over the sound around A, and line them up by eye. Precise on drums, hard to read on a dense mix.
3. Markers that jump to the nearest attack. Quick, but the wrong one on busy music.

Finding the tempo and drawing the beats was set aside: often wrong when the tempo drifts.

## Non-goals

Tempo, beats, snapping, changing the audio, saving several loops, a separate time before B and after A.

## Tests

- Page tests: the buttons, their rules, the setting remembered, nothing saved with the track.
- Player tests: what repeats in each mode, a marker moved while it plays, short passages, the simple player.
- `tests/loop.sh`, in a real browser: in the join mode, the jump from B to A is as exact as in the normal loop.
- `tests/phone.sh`: the page still fits a phone.
- The guide explains the two buttons.
