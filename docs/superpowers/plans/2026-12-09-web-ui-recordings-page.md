# Recordings Page (PR 2 of #3) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the old `/recordings` page with a style C page listing songs and their takes (play, download, remix, delete to a trash folder) and the backing track library.

**Architecture:** The server groups the output directory into songs and takes (`GET /api/recordings`) and moves deleted recordings and backing tracks to a trash folder (`POST /api/recordings/delete`, `POST /api/backingtracks/trash`); no undo in the UI, the files stay recoverable by hand. A new `recordings.html` + `recordings.js` on `jc.css` renders the list; the remix panel calls the existing `/api/mix/*` endpoints; the backing track section calls the existing `/api/backingtracks*` endpoints.

**Tech Stack:** Go (net/http, stdlib), vanilla JS, `web/static/jc.css`, node for page tests (`internal/server/testdata/record_harness.js` pattern).

**Spec:** `docs/superpowers/specs/2026-12-09-web-ui-redesign-design.md` (sections "Recordings page", "Features to keep", "Delivery" item 2).

## Global Constraints

- Static files embedded in the binary (`web/static/`), no build step, no runtime CDN.
- Style C via `jc.css` only (no Pico CSS on the new page); light and dark themes.
- Delete is a small icon, no confirmation dialog and no undo (user decision 2026-12-09 20:33, overrides the spec's "Deleted · Undo"): files move to a `.trash` folder next to them, and a short note says where.
- Search and sort only past 10 items; no pagination under 50.
- English UI; "Backing track" in the UI, `backingtrack` only as the technical track name.
- Layering (`CLAUDE.md`): file grouping and trash live in `internal/service/`, handlers in `internal/server/`.
- Every bug fix starts with a failing test; page behaviour tested in node like `TestRecordPageBehaviour`.
- Keep working for the old pages until PR 3: `/api/files*`, `/mix` and `mix.html`, `config.html` stay as they are.

## Review Focus

1. A song name containing `-take` or `_takeN` (e.g. `Blues_take2`, a manual rename, `My-take01-final.mkv`): grouping must not invent takes or drop files.
2. Deleting a name already in the trash (record "Blues", delete, record "Blues" again, delete): the older trashed file must not be overwritten.
3. Path traversal in delete names (`../`, `/`, `.trash/...`): refused.
4. A file only as `.mkv` (mix failed) or only as `.flac` (mkv deleted by auto takes, keep_full off): the song still lists, play uses what exists, remix needs the mkv.
5. Delete while that song is playing in the page player: the player stops, no 404 loop.

---

### Task 1: Songs and takes from the output directory

**Files:**
- Create: `internal/service/recordings.go`, `internal/service/recordings_test.go`
- Modify: `internal/service/service.go` (interface), `internal/server/server.go` (route), `internal/server/recordings_api_test.go` (create)

**Interfaces:**
- Produces: `type Recording struct { Name string; Mixed string; MKV string; ModTime time.Time; Takes []Recording }` (JSON `name, mixed, mkv, mod_time, takes`), `func GroupRecordings(names []string, modTimes map[string]time.Time, mixedExt string) []Recording`, `func (s *JamCaptureService) ListRecordings() ([]Recording, error)`; route `GET /api/recordings` → `{"success": true, "recordings": [...]}` newest first.

- [ ] **Step 1: Write the failing tests** `TestGroupRecordingsSongsAndTakes`: inputs `Blues.mkv, Blues.flac, Jam_20261209_195837-take01.mkv, Jam_20261209_195837-take01.flac, Jam_20261209_195837-take02.flac, Solo_take2.mkv, notes.txt` → 3 songs: `Blues` (mixed+mkv), `Jam_20261209_195837` (no own files, 2 takes; take02 has no mkv), `Solo_take2` (a song, not a take: only `-takeNN` before the extension is a take); `notes.txt` ignored; order by newest mod time of the song or its takes. `TestListRecordingsEndpoint` in server: JSON shape and newest first.
- [ ] **Step 2: Run** `go test ./internal/service/ -run TestGroupRecordings` → FAIL (undefined).
- [ ] **Step 3: Implement** `GroupRecordings` (take pattern `^(.*)-take(\d{2})$` on the base name, same as `internal/takes` naming), `ListRecordings` (reads `Output.Directory`, mixed extension from config format), the handler.
- [ ] **Step 4: Run** `go test -race ./internal/service/ ./internal/server/` → PASS.
- [ ] **Step 5: Commit** `feat(service): list recordings grouped into songs and takes`.

### Task 2: Delete to a trash folder

**Files:**
- Modify: `internal/service/recordings.go`, `internal/service/recordings_test.go`, `internal/server/server.go`, `internal/server/recordings_api_test.go`

**Interfaces:**
- Produces: `func moveToTrash(dir, file string) (string, error)` — moves `dir/file` to `dir/.trash/`, adding `-2`, `-3`… before the extension when the name is taken, returns the trashed path; `func (s *JamCaptureService) TrashRecording(name string) ([]string, error)` — trashes `name.*` (mkv and mixed, and for a song every `name-takeNN.*`), returns the trashed paths; `func (s *JamCaptureService) TrashBackingtrack(name string) (string, error)`. Routes `POST /api/recordings/delete` `{"name"}` → `{"success", "files": [...]}`, `POST /api/backingtracks/trash` `{"name"}`. Files trashed more than 30 days ago are removed at each delete (the trash date is the file's mtime, set on delete).

- [ ] **Step 1: Failing tests** `TestTrashRecordingMovesSongAndTakes` (song with 2 takes: all files land in `.trash`, content unchanged, the list no longer shows it), `TestTrashKeepsOlderTrashedFile` (same name trashed twice: both kept, second gets `-2`), `TestTrashRejectsPathTraversal` (`../x`, `a/b`, `.trash`), `TestTrashBackingtrack`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** (`os.Rename`; validate names with the existing `validateSafeFilename`). **Step 4: Run** `go test -race ./internal/...` → PASS.
- [ ] **Step 5: Commit** `feat(service): delete recordings and backing tracks to a trash folder`.

### Task 3: Recordings page (list, play, download, delete)

**Files:**
- Create: `web/static/recordings.js`; replace `web/static/recordings.html` with the style C page (the old one is deleted: its backing track part moves in Task 4).
- Modify: `internal/server/server.go` (`staticAssetTypes` += `recordings.js`), `internal/server/pages_test.go`, `internal/server/testdata/recordings_harness.js` (create, same fake page/server pattern as `record_harness.js`).

**Interfaces:**
- Consumes: `GET /api/recordings`, `POST /api/recordings/delete` (Tasks 1–2), `/api/recording/<file>` (stream), `/api/files/download/<file>`.

- [ ] **Step 1: Failing tests** `TestRecordingsPageServed` (has `jc.css`, `recordings.js`, nav Record · Recordings (active) · Settings, no pico), harness scenarios: `list-newest-first` (takes under their song), `delete-to-trash` (no dialog, the row disappears, a note "Moved to trash" names the folder), `search-only-past-10` (no search field with 10 songs, present with 11), `delete-stops-player`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** the page: one `.group` per song (▶, name, date, duration from metadata probes as on the Record page, download, remix, delete icon), takes as `.row.sub`; one shared `<audio>`; note 6 s. **Step 4: Run** `go test ./internal/server/` → PASS.
- [ ] **Step 5: Browser check** on an isolated server (port 8099, temp config and output dir): list, play, delete (files in `.trash`), theme, 390 px width. **Step 6: Commit** `feat(web): Recordings page in style C`.

### Task 4: Backing track library on the Recordings page

**Files:**
- Modify: `web/static/recordings.html`, `web/static/recordings.js`, `web/static/index.html` ("manage ›" link next to "change ›" → `/recordings#backing`), harness and `pages_test.go`.

**Interfaces:**
- Consumes (unchanged): `GET /api/backingtracks`, `POST /api/backingtracks/select`, `POST /api/backingtracks/trash` (Task 2), `POST /api/backingtracks/convert {"recording_name"}`, `POST /api/upload-local-file` (multipart `audio_file`, plays from `/api/backingtrack/`).

- [ ] **Step 1: Failing scenarios** `backing-list-select` (✓ on the selected one, select calls the API), `convert-recording` (a song's "use as backing track" calls convert and the library refreshes), `play-local-file` (upload then plays it).
- [ ] **Step 2–4:** implement a "Backing tracks" `.group` with id `backing`; delete moves to trash behind a small icon (scenario `backing-delete-to-trash`); tests PASS.
- [ ] **Step 5: Commit** `feat(web): backing track library on the Recordings page`.

### Task 5: Remix panel (Mix page merged in)

**Files:**
- Modify: `web/static/recordings.html`, `web/static/recordings.js`, harness, `pages_test.go`.

**Interfaces:**
- Consumes (unchanged): `GET /api/mix/analyze/<mkv>` (tracks with titles and default volumes), `POST /api/mix/render {"filename","track_volumes","global_volume"}`, `/api/mix/stream/<file>`.

- [ ] **Step 1: Failing scenarios** `remix-opens-panel` (one slider per MKV track, named by title, initial values from analyze), `remix-render` (render posts the slider values, the new mix plays, the list refreshes), `remix-needs-mkv` (no remix button when the song has no mkv).
- [ ] **Step 2–4:** panel opens in place under the row (one at a time); tests PASS.
- [ ] **Step 5: Commit** `feat(web): remix a recording in place on the Recordings page`.

### Task 6: Navigation, docs, end-to-end

**Files:**
- Modify: `web/static/config.html`, `web/static/mix.html` (nav: Mix link removed from new pages only), `docs/web-server-guide.md` ("Listen and manage"), `README.md` if it names the old tabs, `tests/e2e.sh` (one check: `/api/recordings` lists the plain recording; delete puts its files in `.trash`).

- [ ] **Step 1:** e2e check written first, run against the branch → passes only with Tasks 1–2 (verify by running it). Never run e2e while the user records (shared `jamcapture_rec` name).
- [ ] **Step 2:** docs and nav. **Step 3:** `go vet ./...`, `go test -race -count=1 ./...`, `./tests/e2e.sh` → all green.
- [ ] **Step 4: Commit** `docs: Recordings page`.

## Decisions

- 2026-12-09 20:33, user: trash with no undo, for recordings and backing tracks.
- 2026-12-09 20:39, user: trashed files are removed 30 days after the delete (purged at the next delete); no restore button, the user guide explains how to restore by hand.
- `/mix` page: kept until PR 3 (removes old pages), only unlinked from the new pages.
