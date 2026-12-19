# Backing Track On/Off and Icon Buttons Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every recording has icon buttons, one of which turns it on or off as a backing track, on the Recordings page and on the latest takes of the Record page.

**Architecture:** The server keeps copying mixes to the backing tracks folder; "on" means that a file with the same name as the mix is there, and `conf.yaml` there holds the current track. The service gains the fallback of the current track, the rename of the copies and their refresh after a remix. A new script, `icons.js`, draws the buttons for both pages.

**Tech Stack:** Go standard library, plain JavaScript and CSS (no build step), node harnesses in `internal/server/testdata`.

**Spec:** `docs/superpowers/specs/2026-12-19-backing-toggle-icons-design.md`

## Global Constraints

- Branch `32-backing-toggle-icons`, issue #32 (Backing track on/off and icon buttons). English everywhere. Never add Claude as co-author.
- No new dependency. No change to recording or mixing, nor to the `auto_mix` setting.
- Existing backing tracks work without migration; a recording and its copy are matched by exact file name.
- Order of the buttons on both pages: download, remix, backing track, delete.
- Tooltips: `Download`, `Remix`, `Use as backing track`, `Remove from backing tracks`, `Delete`. Same text in `aria-label`.
- Messages: `REC will play <name>`, `No track selected`, `Mix this take first`. `<name>` is the file name without its extension.
- Every page fits a phone (`tests/phone.sh`); touch area of a button at least 40 x 40 px.
- Text put in HTML goes through `escapeHtml`; file names in URLs through `encodeURIComponent`.

## Review Focus

1. A recording that is on is remixed: REC should play the new mix, not the old copy, and the current track must not change. (Task 2)
2. The Record page is open on the computer while a track is turned on from the phone: coming back to the page, REC should play the new current track. (Task 5)
3. The track being turned off or deleted is playing: the player stops. (Tasks 4 and 5)
4. Names with spaces, quotes, `#` or `%`: every button still works on the right file. (Task 3)
5. The icon is pressed twice quickly: one request only. (Tasks 4 and 5)

---

### Task 1: The current track after a track is turned off

**Files:**
- Modify: `internal/service/recordings.go` (`TrashBackingtrack`)
- Test: `internal/service/recordings_test.go`

**Interfaces:**
- Produces: `TrashBackingtrack(name string) (string, error)`, same signature. After it, `GetSelectedBackingtrack()` returns the most recent other track if `name` was the current one.

- [ ] **Step 1: Write the failing tests**

`TestTrashCurrentBackingtrackFallsBack`: files `Old.flac`, `Mid.flac`, `New.flac` in `cfg.BackingtracksDir()`, with modification times 3 h, 2 h and 1 h ago (`os.Chtimes`).

```go
// current New, trash New: the most recent other one
// current Old, trash Mid: the current one stays
// last one trashed: nil, and no error
```

Assert `GetSelectedBackingtrack()` gives `Mid.flac`, then (after `SetSelectedBackingtrack("Old.flac")` and trashing `Mid.flac`) `Old.flac`, then `nil` after trashing `Old.flac`.

- [ ] **Step 2: Run** `go test ./internal/service -run TestTrashCurrentBackingtrack -v`. Expected: FAIL on `Mid.flac`.

- [ ] **Step 3: Implement**

Hold `s.backingtrackMutex` (write) for the whole function; it takes no lock today. `ListBackingtracks` takes the same lock, so move its body to `listBackingtracksLocked() ([]BackingtrackInfo, error)` and call that. If `name` was the selected one, save a `BackingtrackConfig` with the first remaining track (the list is newest first), or `""` if none is left.

- [ ] **Step 4: Run** `go test -race -count=1 ./internal/service`. Expected: PASS.

- [ ] **Step 5: Commit** `Turn off the current backing track: the most recent other one takes over (#32)`

### Task 2: Copies follow a rename and a remix

**Files:**
- Modify: `internal/service/song_names.go` (`RenameRecording`), `internal/service/service.go` (`MixWithTrackAndGlobalVolumes`)
- Test: `internal/service/song_names_test.go`, `internal/service/service_test.go`

**Interfaces:**
- Produces: `func (s *JamCaptureService) refreshBackingCopy(mixed string) error`: copies the mix over the file of the same name in the backing tracks folder, if there is one; never changes the current track.

- [ ] **Step 1: Write the failing tests**

- `TestRenameRecordingRenamesBackingCopies`: recordings `Jam.mkv`, `Jam.flac`, `Jam-take01.flac`; backing `Jam.flac`, `Jam-take01.flac`, `Other.mp3`; current `Jam-take01.flac`. Rename `Jam` to `Blues`. Assert the backing folder holds `Blues-take01.flac,Blues.flac,Other.mp3,conf.yaml` and the current one is `Blues-take01.flac`.
- `TestRenameRecordingRefusedByBackingtrack`: recordings `Jam.flac`; backing `Used.mp3`. Rename `Jam` to `Used` is refused, and both folders are unchanged.
- `TestRefreshBackingCopy`: backing `Jam.flac` ("old") and `Other.flac` (current), recording `Jam.flac` ("new"). After `refreshBackingCopy("Jam.flac")` the copy holds "new" and the current one is still `Other.flac`. `refreshBackingCopy("Absent.flac")` returns nil and creates nothing.

- [ ] **Step 2: Run** `go test ./internal/service -run 'Backing' -v`. Expected: FAIL (build error on `refreshBackingCopy`, then the rename assertions).

- [ ] **Step 3: Implement**

In `RenameRecording`, take `s.backingtrackMutex` after `s.songMu` (always in that order). Collect the moves of the backing folder with the same `songOf` rules, into the same `moves` slice, so the existing undo covers both folders. A missing backing folder is not an error. A backing file whose song is `newName` gives the existing `the name %q is already used` error. If no recording has the old name, keep today's `no recording named` error, even when a backing file matches. After the moves, save the new current name if it was renamed.

`refreshBackingCopy` uses `copyFile` under `s.backingtrackMutex`. Call it at the end of a successful `MixWithTrackAndGlobalVolumes` with the song name and `s.getOutputExtension()`; a failure is logged with `slog.Warn` and does not fail the mix.

- [ ] **Step 4: Run** `go test -race -count=1 ./internal/service`. Expected: PASS.

- [ ] **Step 5: Commit** `Backing copies follow the rename and the remix of their song (#32)`

### Task 3: The icon buttons

**Files:**
- Create: `web/static/icons.js`, `internal/server/testdata/icons_harness.js`
- Modify: `web/static/jc.css`, `internal/server/server.go` (`staticAssetTypes`), `web/static/index.html`, `web/static/recordings.html` (load `icons.js` before the page script)
- Test: `internal/server/pages_test.go`

**Interfaces:**
- Produces: `window.JCIcons` with
  - `actions(r, options) -> html`: `r` is `{ name, mixed, mkv }` as sent by `/api/recordings`; `options` is `{ backing: Set of file names, remixLink: boolean }`.
  - `addedActions(bt) -> html`: buttons of a file added by hand; `bt` is an item of `/api/backingtracks`.
- Attributes the pages listen to (the value is the file or recording name):

| Button | Markup |
|---|---|
| download | `<a class="icon" href="/api/files/download/..." download>`; for an added file, `/api/backingtracks/download/...` |
| remix, only with an MKV | `<button data-remix="<mkv>">`, or with `remixLink` `<a href="/recordings?remix=<mkv>">` |
| backing off | `<button data-backing-on="<mixed>" aria-pressed="false">` |
| backing on | `<button data-backing-off="<mixed>" aria-pressed="true">` |
| no mix | `<button data-backing-nomix="<name>" aria-pressed="false">` |
| delete | `<button class="icon del" data-delete="<name>">` |
| added file | download, then a lit vinyl that is not a button (`<span class="icon on" title="Added to the backing tracks folder">`), then `<button class="icon del" data-trash-backing="<name>">` |

- [ ] **Step 1: Write the failing tests**

`TestIconButtons` runs `icons_harness.js` (same form as `TestRecordingsPageBehaviour`) with these scenarios:
- `order`: download, remix, backing, delete, in that order in the HTML.
- `on-off`: `data-backing-off`, `aria-pressed="true"` and `Remove from backing tracks` when `mixed` is in the set; otherwise `data-backing-on`, `"false"` and `Use as backing track`.
- `no-mkv`: no remix. `no-mix`: `data-backing-nomix`; download gives the MKV.
- `remix-link`: `href="/recordings?remix=My%20%231.mkv"` for `My #1.mkv`.
- `escaping`: for `A "b" #1 100%.flac`, attributes hold `&quot;` and the download URL holds `%22b%22%20%231%20100%25`.
- `added`: one `data-trash-backing`, no `data-remix`, no `data-delete`, no `data-backing-off`.

Also `TestIconsScriptServed`, like `TestRecordingsScriptServed`.

- [ ] **Step 2: Run** `go test ./internal/server -run Icon -v`. Expected: FAIL (no file, 404).

- [ ] **Step 3: Implement**

SVG 24x24 viewBox, displayed at 20 px, `fill="none" stroke="currentColor"`, `aria-hidden="true"`. Download: arrow to a tray. Remix: three vertical faders. Delete: bin. Backing: vinyl (outer circle, label circle, centre hole); with `.on` the disc is filled.

In `jc.css`, `--icon-line` and `--icon-cap` in each style: classic `1.6` / `butt`, jazzy `1.4` / `round`, funky `2.6` / `round`. `.icon`: 40 x 40 px, centred, colour `var(--muted)`; `.icon.on` and hover `var(--blue)`; `.icon.del:hover` `var(--red)`; a visible `:focus-visible` outline. Set the gap of `.acts` to 0 when it holds icons, so that four of them fit a phone.

- [ ] **Step 4: Run** `go test ./internal/server`. Expected: PASS, including the colour tests of the styles.

- [ ] **Step 5: Commit** `Icon buttons shared by the Record and Recordings pages (#32)`

### Task 4: Recordings page, a single list

**Files:**
- Modify: `web/static/recordings.js`, `web/static/recordings.html`, `web/static/jc.css`
- Test: `internal/server/testdata/recordings_harness.js`, `internal/server/pages_test.go`

**Interfaces:**
- Consumes: `JCIcons.actions`, `JCIcons.addedActions` and their attributes (Task 3).
- Produces: `/recordings?remix=<mkv>`, used by the Record page.

- [ ] **Step 1: Write the failing tests**

The harness loads `icons.js` first, gives backing items a `mod_time`, gets a `location.search` and records `localStorage.setItem`. Its fake server selects on convert and falls back on trash, as Task 1. Remove the scenarios `backing-list-select`, `backing-delete-to-trash`, `convert-recording` and `manage-link-scrolls`; add:
- `backing-on`: click `backing-on` = `Blues.flac`. One post `convert Blues.flac`; the row then has `data-backing-off="Blues.flac"` and the label `current`; the note is `REC will play Blues`; `jamcapture-backing-on` is saved as `true`.
- `backing-off`: current `Blues.flac`, other `A.wav`; click `backing-off`. Post `trash Blues.flac`, Blues still listed, note `REC will play A`. With nothing left, the note is `No track selected`.
- `backing-off-other`: turning off a track that is not the current one leaves `current` where it was; note `Blues removed from the backing tracks`.
- `backing-no-mix`: click `backing-nomix`: note `Mix this take first`, no post.
- `backing-off-stops-player`: added file `A.wav` is playing, click `trash-backing`: the player has no source.
- `backing-click-twice`: two clicks before the answer: one post.
- `added-files-listed`: `A.wav`, with no recording, is a row with its date; `Blues.flac`, a copy of a recording, is not a second row.
- `sort-backing-first`: sort menu on `backing`, songs `New` (off), `Split` (only its take 1 is on) and `Old` (off), added file `A.wav`, oldest of all: order `Split`, `A`, `New`, `Old`.
- `remix-from-link`: `?remix=Blues.mkv` opens the remix panel; `?remix=Gone.mkv` opens nothing.
- `delete-keeps-backing`: deleting `Blues` while it is on shows `Blues` as an added file.

- [ ] **Step 2: Run** `go test ./internal/server -run TestRecordingsPage -v`. Expected: FAIL on the first new scenario.

- [ ] **Step 3: Implement**

- `recordings.html`: remove the "Backing tracks" label and `#backing-list`; keep the "Play a file from this device" row in its own group; add `<option value="backing">Backing tracks first</option>`.
- `recordings.js`: one list of rows made of the recordings and of the backing tracks whose name is the `mixed` of no song or take. Added files play with `data-play="bt:<name>"` and their `stream_url`, as today, and cannot be renamed. Search and the 11-row limit count them.
- Read the lists again (`load()` and `loadBacking()`) after on, off, delete, rename and remix. The note comes from the list read after the click, not from a guess.
- One `busy` flag for on and off.
- `current` is `<span class="current">current</span>` after the name, small, in the accent colour.

- [ ] **Step 4: Run** `go test ./internal/server`. Expected: PASS.

- [ ] **Step 5: Commit** `Recordings page: one list, backing tracks on and off (#32)`

### Task 5: Record page, buttons on the latest takes

**Files:**
- Modify: `web/static/record.js`, `web/static/index.html`, `web/static/jc.css`
- Test: `internal/server/testdata/record_harness.js`, `internal/server/pages_test.go`

**Interfaces:**
- Consumes: `JCIcons.actions(r, { backing, remixLink: true })` (Task 3); `/recordings?remix=<mkv>` (Task 4).

- [ ] **Step 1: Write the failing tests**

The harness loads `icons.js` first and gets fake routes for convert, trash and `/api/recordings/delete`. Scenarios:
- `latest-actions`: the latest take `Blues.flac`, whose recording has an MKV, shows the four buttons; remix is a link to `/recordings?remix=Blues.mkv`.
- `latest-backing-on`: switch off at first; click `backing-on` = `Blues.flac`: posts convert, `backing-name` is `Blues`, the switch is on and saved, the note is `REC will play Blues`. REC then plays its stream.
- `latest-backing-off`: the current one is turned off: `backing-name` is the fallback, and so is the note; the player stops if it was playing it.
- `latest-backing-twice`: two clicks, one post.
- `latest-delete`: posts the delete, and the row goes.
- `backing-search-hidden`: 5 tracks, "change": no search field. `backing-search`: 6 tracks, "change": the field is shown, empty; typing `blu` leaves only the names that hold it, whatever the case; `zzz` shows `No match`; Enter selects the first match and closes the list; with no match, Enter does nothing.
- `backing-search-keys`: Escape closes the list; Space in the field does not start a recording.
- `backing-refreshed-on-return`: the server's current track changes, then `visibilitychange` with the page visible: `backing-name` is the new one. During READY or RECORDING, nothing is read again.

- [ ] **Step 2: Run** `go test ./internal/server -run TestRecordPage -v`. Expected: FAIL on `latest-actions`.

- [ ] **Step 3: Implement**

- `index.html`: `<div class="note flash hidden" id="note"></div>` in `#latest-group`; remove the "manage" link; add `<input type="search" id="backing-search" class="field" placeholder="Search" aria-label="Search backing tracks">` above `#backing-list`, hidden with it; the help of "Latest takes" also says: `The record icon makes a take a backing track: REC then plays it.`
- `record.js`: `loadSongNames` already reads `/api/recordings`: keep its answer, and find the `{ name, mixed, mkv }` of each latest file there, songs and takes. Until it is in, the row shows the play button and the name only.
- The search field is outside `#backing-list`, so drawing the list again keeps the focus. It is emptied each time the list opens, and takes the focus only with a mouse (`matchMedia('(pointer: fine)')`), so the phone keyboard does not hide the list. `#backing-list` gets `max-height: 260px; overflow-y: auto` in `jc.css`.
- With no backing track, the list says `No backing track yet: press the record icon of a take, here or in Recordings`.
- Draw the latest takes again when the backing tracks are read, but not during a rename (as `loadLatest` does).
- Keep the duration of each take. Messages use `showNote`; errors keep `showError`.

- [ ] **Step 4: Run** `go vet ./... && go test -race -count=1 ./...`. Expected: PASS.

- [ ] **Step 5: Commit** `Record page: icon buttons on the latest takes (#32)`

### Task 6: Phone, documentation, real browser

**Files:**
- Modify: `tests/phone.sh`, `tests/phone.mjs`, `docs/web-server-guide.md`

- [ ] **Step 1: Extend the phone test.** In `phone.sh`, create a recording with a long name (`.mkv` and `.flac`), its copy in the backing tracks folder and one added file; empty files are enough. In `phone.mjs`, also fail when no `.icon` is on `/` and `/recordings`, or when a visible one is smaller than 40 x 40 px.

- [ ] **Step 2: Run** `./tests/phone.sh`. Expected: `ok` for every page. To see the check fail, set `.icon` to 30 px once, then put it back.

- [ ] **Step 3: Update `docs/web-server-guide.md`**: the Recordings list (icons, on/off, current, sort), the search when changing the track, the former "Backing tracks" paragraph, and the trash paragraph (turning a track off moves the copy to the trash).

- [ ] **Step 4: Look at both pages in Chrome**, on a test server with its own folders (never the user's recordings): three styles, light and dark, at desktop and phone widths. Check that on and off differ without the colour, and that keyboard focus is visible.

- [ ] **Step 5: Run everything:** `go vet ./... && go test -race -count=1 ./... && ./tests/phone.sh`. `./tests/e2e.sh` runs in CI.

- [ ] **Step 6: Commit** `Phone test and guide for the backing track icons (#32)`
