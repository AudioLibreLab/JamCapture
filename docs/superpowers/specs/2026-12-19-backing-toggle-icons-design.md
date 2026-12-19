# Backing track on/off and icon buttons: design

Issue: #32 (Backing track on/off and icon buttons). The looper is separate: #33 (Loop a part of the backing track).

## Why

Record something, then play and record over it at once, without a detour through the Recordings page.

## Goals

- **Icons.** Download, remix, backing track and delete are SVG icons with a tooltip and an accessible
  name, drawn in the colours of the current style. They must be clear without the tooltip: a phone has no hover.
- **Backing icon, on/off.** Lit when the recording has a copy in the backing tracks folder.
  - On: copies the mix and selects it for the next REC.
  - Off: moves the copy to the trash, and clears the selection if it was selected. The recording stays.
  - Only on rows that have a mix.
- **Single list on the Recordings page.** The "Backing tracks" section goes away. A file of the backing
  tracks folder that matches no recording is a row of the main list: play, download, lit icon, delete.
  Its icon cannot be turned off; delete moves the file to the trash.
- **Sort.** "Backing tracks first" is added to newest, oldest and name. Newest first inside each half. A song
  counts as a backing track when it or one of its takes is one.
- **Rename and delete.** Renaming a song also renames its backing copies and keeps the selection. Deleting a
  recording keeps its backing copy, which then shows as an added file.
- **Record page.** Latest takes get the same icons. Turning backing on also turns the backing switch on.
  Remix opens the Recordings page on that take. "change" still picks the track; "manage" opens
  Recordings with backing tracks first.

## Non-goals

- Looping, tempo, editing a file.
- Any change to recording or mixing.

## Constraints

- No latest takes (so no icons) while recording, as today.
- Every page still fits a phone (tests/phone.sh).
- Existing backing tracks keep working without migration.

## Approaches

1. **Keep copying the mix (picked).** Deleting a recording does not lose the backing track; existing folders
   work as they are. Costs disk space. A recording and its copy are matched by file name.
2. Only mark the recording. No copy, but deleting the recording loses the backing track, and files added
   by hand need a second mechanism anyway.

## Calls made here, not discussed

- If a rename would overwrite another backing track, the rename is refused and nothing is renamed.
- "Play a file from this device" stays, as one line at the bottom of the Recordings page.
- The icons are shared by both pages, in one script.
