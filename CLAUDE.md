# Claude Code Instructions for JamCapture

## Project Context

- Git repository: `AudioLibreLab/JamCapture` (public), main branch `main`
- Go CLI + web server that records jam sessions through PipeWire/JACK and FFmpeg, mixes and
  plays them back. The web UI (`jamcapture serve`) is the primary interface, used mostly from a desktop browser,
  sometimes from a phone.
- No audio sample flows through Go: FFmpeg/JACK do all real-time work, Go only orchestrates.
- User documentation is in `README.md` (short), `docs/web-server-guide.md`,
  `docs/configuration.md` and `docs/guide/` (illustrated, published on the website from the latest release); the architecture audit
  backlog is in `REVIEW.TODO.md`.

## Architecture map

Read only what the task needs.

| Path | Role |
|---|---|
| `main.go`, `cmd/` | Cobra CLI: `record`, `mix`, `play`, `run`, `serve`, `config`, `sources`, `info` |
| `internal/service/` | Service layer shared by CLI and web server (record, mix, play, profiles) |
| `internal/server/` | HTTP server, REST endpoints, web UI handlers |
| `internal/audio/` | PipeWire/JACK backend: FFmpeg recorder, `pw-link` port management, playing app detection (`nodes.go`), live backing track linking (`backing.go`) |
| `internal/config/` | YAML config (format version 2), profiles and channel definitions, built-in backing sources, hardware registry, generation, config writers |
| `internal/mix/`, `internal/play/` | FFmpeg mixing and playback |
| `internal/links/` | Download of a backing track from a link (direct, or a page through the `yt-dlp` of the user) |
| `internal/systray/` | Tray icon (excluded with `-tags nosystray`, used for release builds) |
| `web/static/` | Embedded web UI (HTML/JS) |
| `tests/` | End-to-end shell tests (need real PipeWire and audio sources) |

Layering rule: recording, mixing and playback from `cmd/` and `internal/server/` go through
`internal/service/`. Only the detection commands (`cmd/config.go`, `cmd/config_sources.go`, `cmd/sources.go`) call
`internal/audio/` directly.

## Commands

| Command | What it does |
|---|---|
| `go build` | Build `./jamcapture` |
| `go vet ./...` | Static checks (run in CI) |
| `golangci-lint run ./...` | Lint, few rules (`.golangci.yml`); the CI also looks for unused functions, known vulnerabilities and shell mistakes |
| `go test -race -count=1 ./...` | Unit tests with the race detector (run in CI) |
| `./jamcapture serve --port 8080` | Start the web server |
| `JAMCAPTURE_WEB_DIR=web go run . serve` | Same, reading the pages from the folder at each request, to edit them; without it, a program shows its own pages |
| `./tests/e2e.sh` | Silent end-to-end tests on PipeWire null sinks (record, mix, auto takes, CLI); run in CI |
| `./tests/musician.sh [scenario...]` | A simulated musician in a real Chrome, in private PipeWire sessions; CI runs `takes`, `loops`, `trouble` and `volume` |
| `./tests/guide_screenshots.sh` | Takes the pictures of `docs/guide/` again, in about a minute |
| `./tests/phone.sh` | Every web page fits a phone screen (headless Chrome, Node 22+); run in CI |

CI (`.github/workflows/ci.yml`) runs vet, `go test -race` (with FFmpeg) and the `nosystray`
build, plus `tests/e2e.sh` on a headless PipeWire (job `e2e`, in three parts, ~3 min), `tests/musician.sh takes loops trouble volume` (job `musician`) and `tests/phone.sh` (job `phone`), on every push and pull request. Never report tests as passing without having run them.

## Recording rules (do not break)

1. JACK only: never use `-f pulse` with FFmpeg (clock drift).
2. FFmpeg runs as one multi-channel JACK client: `pw-jack ffmpeg -f jack -channels N -i jamcapture_rec`.
3. Ports are linked dynamically with `pw-link` after FFmpeg's JACK ports appear (wait + retries).
4. One track per channel in the MKV output, each with `title=<channel name>` metadata, in
   configuration order. The mixer reads tracks `[0:0]`, `[0:1]`, ...

## Concurrency

HTTP handlers, the source monitor and FFmpeg output readers run concurrently. Any shared state
(`cfg`, recorder, buffers, caches) needs a lock; a new concurrent path gets a `*_race_test.go`
style test run under `-race`. Open races are listed in `REVIEW.TODO.md`.

## Tests

- Every bug fix starts with a failing test that reproduces it, observed failing before the fix.
- Test observable behaviour; keep hardware-dependent checks in `tests/` (e2e), not in unit tests.

## Development guidelines

- Never add Claude as co-author
- Commit messages, logs and code comments are in English
- Do what has been asked; nothing more, nothing less
- Prefer editing an existing file to creating a new one; do not create documentation files
  unless asked
- Before merging a PR, and after a release, use the `update-docs` skill (`.claude/skills/update-docs/`)

Auto-approved operations are declared in `.claude/settings.json`, not in prose here.
