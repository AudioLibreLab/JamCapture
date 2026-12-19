# Backing track on/off and icon buttons: design

Issue: #32 (Backing track on/off and icon buttons). The looper is separate: #33 (Loop a part of the backing track).

## Why

Record something, then play and record over it at once, without a detour through the Recordings page.

## Two notions, never mixed up

- **Backing track, on or off**: the song is in the list of backing tracks. Many can be on. Set with the
  icon, on the Recordings page and on the latest takes of the Record page (an extract of the recordings).
- **Current backing track**: the one REC plays. Only one. Chosen in the "Backing track" section of the
  Record page, and remembered by the server until the user sets another one.

## Behaviour

- **Turn on**: copies the mix to the backing tracks folder (as today), makes it the current one and turns the
  backing switch on. Message: "REC will play <name>".
- **Turn off**: moves the copy to the trash; the recording stays. If it was the current one, the most recent
  other backing track becomes current, and the message names it. With none left: "No track selected".
- **Change the current one**: "change" on the Record page lists the tracks that are on, the current one first
  and ticked, then the most recent. Past 5 tracks, a search field is above the list: it filters while typing, Enter
  picks the first match, Escape closes. The list scrolls past about 6 rows, so the page stays short.
- **No "manage" link**: it led to the section that goes away, and Recordings is in the top menu. With no backing
  track, the list says how to get one.
- **No mix** (auto_mix off, or the mix failed): the icon is there; clicking it says "Mix this take first".
- **Rename**: renaming a song also renames its backing copies, and the current one stays current. The existing
  "name already used" check also covers the copies.
- **Remix**: the backing copy of the recording is replaced by the new mix; the current track does not change.
- **Delete a recording**: its backing copy stays, shown as an added file.

## Recordings page

- A single list: no more "Backing tracks" section. Files added by hand to the backing tracks folder are rows of
  the list, always on; only delete removes them (to the trash).
- The current backing track has a small "current" label next to its name.
- Sort: "Backing tracks first", next to newest, oldest and name; newest first inside each half. A song counts
  when it or one of its takes is on.
- "Play a file from this device" stays, as one line at the bottom.

## Icons

- Same icons, same order on both pages: download, remix, backing track, delete (last, muted: the risky one).
- One set of shapes for all styles; a style only sets the colour and the line (classic: thin; jazzy: thin, soft
  ends; funky: thick, rounded), through CSS variables, so a later style (#16, music styles) has nothing to redraw.
- The backing track icon is a vinyl record: outline when off, filled when on.
- SVG in the colours of the current style, with a tooltip. The tooltip says what a click does: "Use as
  backing track" / "Remove from backing tracks".
- On and off differ by shape (filled / outline), not only by colour.
- A phone has no hover: recognisable symbols, accessible names, on/off state exposed (aria-pressed), and a
  touch area large enough for a finger.
- Remix on the Record page opens the Recordings page on that take.

## Non-goals

- Looping, tempo, editing a file, removing the auto_mix setting, any change to recording or mixing.

## Constraints

- No latest takes, so no icons, while recording, as today.
- Every page still fits a phone (tests/phone.sh).
- Existing backing tracks keep working without migration.

## Approaches

1. **Keep copying the mix (picked).** Deleting a recording does not lose the backing track; existing folders
   work as they are. Costs disk space. A recording and its copy are matched by file name.
2. Only mark the recording. No copy, but deleting the recording loses the backing track, and files added
   by hand need a second mechanism anyway.

## Left to the builder

- The drawing of each icon, and the script shared by both pages.
