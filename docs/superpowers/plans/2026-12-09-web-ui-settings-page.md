# Settings Page Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Restyle the Settings page (`/config`) in style C and remove the old pages, Pico CSS
and htmx (issue #3, PR 3 of 3).

**Architecture:** `web/static/config.html` is rewritten on `jc.css` like `index.html` and
`recordings.html`, with its script in a new `web/static/settings.js` (vanilla JS, no CDN).
It calls only the existing endpoints. Then `mix.html`, `theme.css`, the built-in fallback
pages and the `/mix` page go; `/mix` redirects to `/recordings`.

**Tech Stack:** Go `net/http`, embedded static files, vanilla JS, node harness for page tests.

**Spec:** `docs/superpowers/specs/2026-12-09-web-ui-redesign-design.md` (Pages, Look,
Wording, Features to keep, Delivery item 3).

## Global Constraints

- No build step, no JS framework, no runtime CDN (`cdn.jsdelivr.net`, `unpkg.com` gone).
- Style C from `web/static/jc.css`: cards, one accent per meaning, no emoji icons, no
  gradient; dark variant through the existing theme switch (`theme.js`).
- Nav on every page: `Record · Recordings · Settings` (Settings has class `on`).
- Wording: "Backing track", "Recordings", "Settings". English UI.
- Profile switch refused during a session (server answers 409; the page shows the error).
- Features kept: audio player setting, folders shown, backing sources on/off with "playing"
  mark, add a source (backing or instrument, optionally to the current profile), profile
  list with details and activation, theme switch.
- Not kept: the profile Create / Edit / Clone / Delete buttons. Today they only show
  "not yet implemented"; profiles are edited in the YAML file. The page says so in one
  line, with a link to the profiles section of `docs/configuration.md` on GitHub (the
  docs are not served by JamCapture).

## Review Focus

1. Activating a profile while recording: the 409 error text is shown, the active mark does
   not move. (Task 1 test `activate-refused`.)
2. A profile whose details fail to load (broken YAML): listed with its error, the page still
   works. (Task 1 test `profile-error`.)
3. Names with quotes or `<` (profiles, sources, channels): escaped, clicks still work
   (data attributes, no inline `onclick` with names). (Task 1 test `escapes-names`.)
4. No app playing when adding a source: the select says so and Add is disabled. (Task 1
   test `add-source-none-playing`.)
5. Old bookmarks: `/mix` lands on the Recordings page, not a 404. (Task 2 test.)

---

### Task 1: Settings page in style C

**Files:**
- Rewrite: `web/static/config.html`
- Create: `web/static/settings.js`
- Modify: `web/static/jc.css` (only what the page needs: form rows, radio row)
- Modify: `internal/server/server.go` (`staticAssetTypes` gains `settings.js`)
- Create: `internal/server/testdata/settings_harness.js` (copy the pattern of
  `recordings_harness.js`: fake DOM, fake fetch with routes below, scenario by argv)
- Test: `internal/server/pages_test.go`

**Interfaces (all existing, request formats as the old `config.html`):**
- `GET /api/config/globals` → `{success, audio_player, recordings_directory, backingtracks_directory}`;
  `POST` form `audio_player`.
- `GET /api/backing-sources` → `{sources:[{id,name,enabled,custom,verified,playing}]}`;
  `POST /api/backing-sources/toggle` form `id`, `enabled` (`"true"`/`"false"`).
- `GET /api/sources/playing` → apps playing now (fields as used by the old page:
  `name`, `suggested_match`); `POST /api/sources/add` form `name`, `role`
  (`backing`|`instrument`), `match`, `add_to_profile`.
- `GET /config/profiles` → `{profiles:[...]}`; `GET /config/active` → `{active_profile}`;
  `GET /config/details/<name>` → `{config:{channels:[{name,type,role,sources,match,volume,delay}], output_dir, format, sample_rate, auto_mix}}`
  or an error; `POST /config/select` form `profile` (409 during a session).

**Page layout (cards, top to bottom):** Profiles (active one first with a ✓, others with
"activate"; click a name to show its channels: name, role, sources, volume, delay; one
line "Profiles are edited in ~/.config/jamcapture.yaml" with a link "How to edit profiles ›" to
`https://github.com/AudioLibreLab/JamCapture/blob/main/docs/configuration.md#profiles`, opened in a new tab), Backing
sources (checkbox per app, "playing" in green when playing), Add a source (select of
playing apps + refresh, name, Backing/Instrument, "add to the current profile" for
instruments, Add), General (audio player + Save, folders read-only). One `#note` flash for
success and errors, as on the Recordings page.

- [ ] **Step 1: Write the failing tests**

`TestSettingsPageServed`: GET `/config` → 200, body contains `/static/settings.js`,
`/static/jc.css`, `class="on"` on the Settings link, and none of `pico`, `htmx`, `cdn.`, `unpkg`.
`TestSettingsScriptServed`: GET `/static/settings.js` → 200, `text/javascript`.
`TestSettingsPageBehaviour`: runs the harness per scenario, expects `ok`:
- `profiles-listed`: active profile first, marked ✓; others have `data-activate`.
- (in `TestSettingsPageServed`) the page links to `docs/configuration.md#profiles` with `target="_blank"`.
- `activate-profile`: click `data-activate="2i2"` → posts `profile=2i2`, ✓ moves to 2i2.
- `activate-refused`: `/config/select` answers 409 `{success:false,error:"a recording session is active..."}`
  → `#note` shows that text, ✓ stays.
- `profile-error`: details of one profile answer `{success:false,error:"bad yaml"}` → its
  row shows "bad yaml", other rows render.
- `toggle-backing-source`: click the Firefox checkbox → posts `id=firefox&enabled=false`.
- `save-audio-player`: set `vlc`, click Save → posts `audio_player=vlc`.
- `add-source`: playing app `Carla`, role instrument, profile box on → posts
  `name=Carla&role=instrument&match=<suggested>&add_to_profile=true`; backing sources reload.
- `add-source-none-playing`: no playing app → select shows "No app playing", Add disabled.
- `escapes-names`: profile `a"<b` → no raw `<b` in the HTML, its activate click posts `profile=a"<b`.

- [ ] **Step 2: Run** `go test -count=1 -run 'TestSettings' ./internal/server/` — Expected: FAIL.

- [ ] **Step 3: Write `config.html` and `settings.js`** (IIFE like `recordings.js`; one
  delegated click handler reading `data-*`; `escapeHtml` on every interpolation).

- [ ] **Step 4: Run** `go test -count=1 -run 'TestSettings' ./internal/server/` — Expected: PASS.

- [ ] **Step 5: Browser check** on an isolated server (temp config and folders, port 8099,
  started outside the repo): light and dark, phone width, activate a profile, toggle a source.

- [ ] **Step 6: Commit** `feat(web): Settings page in style C`

### Task 2: Remove the old pages, Pico and htmx

**Files:**
- Delete: `web/static/mix.html`, `web/static/theme.css`
- Modify: `internal/server/server.go`: `/mix` → `http.Redirect(..., "/recordings", http.StatusMovedPermanently)`;
  remove `handleMixPage`, `getDefaultMixHTML`, `getDefaultConfigHTML` (pages are embedded:
  a missing page is a build error, so `handleConfigPage` returns 500 on error);
  `staticAssetTypes` loses `theme.css`.
- Modify: `internal/server/server_test.go` (static types list), `README.md`,
  `docs/web-server-guide.md` ("Configuration tab" → "Settings page"; no Mix page).
- Test: `internal/server/pages_test.go`

- [ ] **Step 1: Write the failing tests**

`TestMixRedirectsToRecordings`: GET `/mix` → 301, `Location: /recordings`.
`TestNoPageUsesACDN`: for `/`, `/recordings`, `/config`: body has none of `cdn.`,
`unpkg`, `pico`, `htmx`.
`TestThemeCSSGone`: GET `/static/theme.css` → 404.

- [ ] **Step 2: Run** `go test -count=1 -run 'TestMix|TestNoPage|TestThemeCSS' ./internal/server/` — Expected: FAIL.

- [ ] **Step 3: Remove** the files and code listed above; update docs.

- [ ] **Step 4: Run** `go vet ./... && go test -race -count=1 ./...` — Expected: all ok.

- [ ] **Step 5: Commit** `refactor(web): drop the Mix page, Pico CSS and htmx`
