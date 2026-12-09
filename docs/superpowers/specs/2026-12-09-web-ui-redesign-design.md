# Web UI redesign: a light, one-screen recorder (issue #3)

Date: 2026-12-09. Status: approved 2026-12-09.
Mockups: `.superpowers/brainstorm/107714-1796826204/content/` (`visual-direction.html`,
`record-screen.html`, `record-mock-v5.html`).

## Intent

The web UI looks old school and does too much on one page. The user plays guitar with the
backing track in YouTube or JJazzLab and wants to use the computer **as little as possible**:
start/stop REC and the backing track, glance at the screen to check that it is recording,
then listen to what was recorded. Everything else (lists, upload, configuration, remix) is
occasional work and must not get in the way.

Success: from 1–2 m away, a glance tells "recording, for how long, and is sound coming in on
each track". A silent guitar track (2026-12-09: guitar on the wrong 2i2 input) is visible
during the take, not after.

## Goals

- One **Record** screen, no scrolling on a desktop browser (phone: one column, still usable).
- Modern, light and airy look (direction C, inspired by Apple Voice Memos / Notion).
- A **signal light** per track (green: sound coming in, grey: silent), during READY and
  RECORDING.
- Fewer blocks: what is not used during a jam moves to other pages.
- Fix the UX items of issue #3 on the way (dangerous Delete, fake profile field, search and
  pagination for 2 files, "No active session" block, wording).

## Non-goals

- Real level meters (bars, peaks, dB): a yes/no light is enough for now.
- Controlling YouTube or JJazzLab from JamCapture.
- MIDI pedal, hands-free control beyond the space bar.
- Changing the REST API beyond what the new pages need.

## Anti-goals (a failure even if it works)

- Anything in the metering path that can disturb the recording: added xruns, a second JACK
  client, an extra link per channel, a change to the recorded tracks.
- A build step or a JS framework for three pages.
- Losing a feature used today (see "Features to keep").

## Constraints

- Static files embedded in the binary (`web/static/`), served by `internal/server/`. No
  build step; no CDN at runtime is preferred (Pico CSS and htmx come from CDNs today).
- Recording rules of `CLAUDE.md`: JACK only, **one** multi-channel FFmpeg JACK client, ports
  linked with `pw-link`, one MKV track per channel. No audio sample flows through Go.
- Used mostly from a desktop browser, sometimes from a phone.
- The existing theme switch (auto/light/dark) stays: style C gets a dark variant.

## Approaches

### Page technology

1. **Rewrite the embedded pages with our own small stylesheet, vanilla JS (picked).**
   One CSS file of design tokens (colours, radius, spacing, type) implements style C and its
   dark variant; Pico CSS is dropped, htmx only where already handy. No build, no runtime CDN.
2. Keep Pico CSS and restyle on top. Less work at first, but Pico's look is what makes the
   pages feel "old school", and overriding it everywhere costs more than replacing it.
3. A framework (Svelte/React) with a build step. Rejected: anti-goal for three pages.

### Signal lights

1. **Measure inside the recording FFmpeg (picked).** In the existing `filter_complex`, each
   channel's stream is split with `asplit`: one branch is recorded unchanged, the other goes
   through a level filter (`astats` with `metadata=1` and a reset about every 0.5 s, then
   `ametadata=print` on the RMS level to a text output) into `anullsink`. Go reads that text
   output and keeps, per channel, "signal" when the RMS level is above a threshold
   (about -50 dBFS) in the last second. One JACK client, no extra link.
2. A second FFmpeg JACK client linked to the same ports, only for metering. Rejected: doubles
   the JACK clients and the `pw-link` work, adds xrun risk (anti-goal).
3. PipeWire tools (`pw-top`, `pw-dump`): they give no per-port audio level. Rejected.

During READY no FFmpeg runs yet: the lights stay grey with "waiting" until RECORDING starts.
(Whether READY should show signal too is left open: see "Left to the builder".)

## Design

### Pages

Three pages, one navigation bar: **Record · Recordings · Settings**, plus the theme switch.

| Page | Content | Replaces |
|---|---|---|
| Record (`/`) | everything used during a jam | today's main page, top part |
| Recordings (`/recordings`) | all songs and takes, play, download, delete with undo, remix | "All Recordings" tab + Mix page |
| Settings (`/config`) | profiles, backing sources, folders, audio player | today's Configuration page, restyled |

The backing track library (list, search, upload, convert a recording to a backing track)
opens from the "Backing track ›" row of the Record page, as a panel or its own view.

### Record screen (see `record-mock-v5.html`)

From top to bottom:

1. **Song**: an editable title (click to rename), not a form field. Same unique-name rule as
   today (`uniqueSongName`).
2. **The session card** (white card, the visual centre):
   - state in words: "Ready to record", "Waiting for carla…", "Recording · take 3", "Error: …";
   - timer, large (48 px while recording), tabular digits;
   - the round REC button on the card's right (circle = record, square = stop);
   - one light per track, named like the MKV tracks (`guitar`, `mic`, `backingtrack`):
     green = sound coming in, grey = silent; explained by an ⓘ after them;
   - at rest and READY: one line "Backing: JJazzLab playing" (or "no backing app playing"),
     from the running apps already returned by `/api/backing-sources`, polled every 2 s;
     during RECORDING the "Backing apps playing" section takes over (from `BackingApps`);
   - while recording: red border and light red halo around the card.
3. **Backing track section** (one grouped box, so its parts read together):
   - header row **Backing track** ⓘ with a switch. On: REC starts the selected track. Replaces today's rule "REC starts the selected
     backing track only when the Backingtracks tab is open";
   - under it, shown only when on: the chooser row, "▶ Murafa Desafinado 1 · change ›"
     (▶/❚❚ plays or pauses it in JamCapture's player, "change ›" opens the library);
4. **Auto takes section** (grouped box, same pattern as the backing track): header row
   **Auto takes** ⓘ with a switch; under
   it, shown only when on, **Keep full recording** with its own switch.
5. **Latest takes section** (grouped box): header "Latest takes" with "all recordings ›"
   (link to the Recordings page); under it, one row per take of the last session (several
   with auto takes): "▶ take 2 · 2:51", playing inline. Hidden while READY/RECORDING; the new
   takes appear after STOP.
   **Backing apps playing** (while recording only, e.g. "JJazzLab, Chrome", from
   `BackingApps`) takes its place during the take.
   **Profile section**: "Profile ⓘ · 2i2 ›", a label opening the profile choice (not a
   greyed input field). Hidden while READY/RECORDING.
6. **Inline help**: a small ⓘ icon after a label (Backing track, Auto takes, Keep full
   recording, the lights, Profile) shows one or two sentences on hover or tap (a popover,
   closed by a tap elsewhere or Escape). No help text is visible by default: no subtitles or
   hint lines under labels, the ⓘ carries the explanation (e.g. Backing track: "Plays the
   selected track from JamCapture and starts it with REC. Off: play it in YouTube or
   JJazzLab, it is recorded anyway.").
7. Keyboard: **space bar** = REC/STOP (not while typing the song name).

Removed from the Record page: "Recording Session: No active session" block, "Audio Sources
Status" and "Configuration Details" panels (the lights and the profile row replace them),
the three player tabs.

### Look (style C)

Light grey page (`#fafafa`), white cards with a 1 px border and a soft shadow, 16 px radius,
system font, one accent per meaning: red = recording / REC, green = signal / switches on,
blue = links and play. No emoji icons, no gradient, no glossy 3D button. Dark variant: same
layout, dark grey page and cards. Buttons: primary / secondary / danger only.

### Signal data flow

- `internal/audio`: the recorder builds the metering branches in `buildFilterComplex`, reads
  the levels output in a goroutine (like the existing FFmpeg output readers) and keeps a
  per-channel "last time above threshold" under its lock. Race test required
  (`*_race_test.go` style, `CLAUDE.md`).
- `SessionInfo` gets `Signal map[string]bool` (per channel name), filled by `GetStatus`.
- `/status` already returns the session: the page reads `signal` from the existing 500 ms
  poll during a session. No new endpoint.

### Recordings page

List of songs, newest first; a song with takes shows its takes under it. Per row: ▶ play,
download, remix (today's Mix page, opened in place or as a panel), delete. Delete is a small
icon; it moves the file to a trash folder and shows "Deleted · Undo" for a few seconds (no
confirmation dialog). Search and sort appear only past about 10 items; no pagination under 50.
**Changed 2026-12-09 (user):** delete moves to a trash folder with **no undo**, for recordings
and backing tracks alike.

### Wording

"Backing track" everywhere in the UI (one word, `backingtrack`, only as the technical track
name), "Recordings", "Settings". English UI.

## Features to keep (checklist for the builder)

Unique song names; READY waiting for an instrument ("Waiting for carla…"); duplicate-source
error; auto takes + keep full; backing track run started with REC; latest recording and the
takes of the last session; play/download/delete of recordings and backing tracks; upload of
a backing track and convert a recording into one; profile switch (refused during a session);
theme switch; audio player setting.

## Delivery

Three PRs, in this order, each usable on its own:

1. **Record page + signal lights** (stylesheet, Record page, metering in FFmpeg, `Signal` in
   status). The old lists stay reachable from a temporary "Recordings" link to the old view.
2. **Recordings page** (lists, delete with undo, Mix page merged in).
3. **Settings page** restyled with the same stylesheet; remove Pico CSS and the old pages.

## Calls made during design (not asked to the user, to check)

- The Backing track switch is **on** by default and remembered in the browser (localStorage),
  like the player tab today.
- While recording, the Profile and Latest takes sections are hidden (nothing
  to change mid-take); the song title is read-only.
- Space bar for REC/STOP (issue #3 "hands-free"), ignored while typing in a field.
- Delete with undo instead of a confirmation dialog.
- Three PRs (Record, Recordings, Settings) rather than one.

## Left to the builder

- Exact threshold and window for "signal" (start at -50 dBFS RMS over 1 s, tune on the 2i2).
- Format of the metering output (file, pipe, stderr lines) and how Go reads it, as long as
  the recording is never blocked by a slow reader.
- Whether READY shows signal (would need metering before FFmpeg records: probably not worth it).
- Trash folder location and retention for delete-with-undo.
- Phone layout details (one column).
