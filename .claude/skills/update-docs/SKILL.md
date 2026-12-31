---
name: update-docs
description: Use before merging any JamCapture pull request, and right after a JamCapture release - checks that the README, docs/, help texts and the website guide still say what the program does, and fixes them.
---

# Update the documentation

Two moments, two scopes. Readers of the website install releases, not `main`: never describe there
what is not released.

| When | Where | Goes in |
|---|---|---|
| Each PR, before the merge | This repository | The same PR |
| Each release, once published | `AudioLibreLab/AudioLibreLab.github.io` | Its own issue and PR there |

## At each PR

1. Read the whole change: `git diff origin/main...HEAD`. List what a user can notice: a label, a
   button, a default, a command option, a key of the configuration, an endpoint, a file name, a message.
   Nothing on the list (tests, refactoring)? Say "no documentation change" and stop.
2. Search each **old** word and each **new** one. A removed label is what gets forgotten:

   ```bash
   git grep -nF 'the old label' -- README.md CONTRIBUTING.md CLAUDE.md docs ':!docs/superpowers' web/static install.sh cmd
   ```

3. Fix what is now wrong or missing:

   | Change | Look at |
   |---|---|
   | Page, label, icon | `docs/web-server-guide.md`, the help texts (`popover`) of the pages, `web/static/lang-fr.js` |
   | Endpoint | *REST API Reference* in `docs/web-server-guide.md` |
   | Configuration, profile, source | `docs/configuration.md` |
   | Command or option | Its cobra help in `cmd/`, both guides, *Quick start* in `README.md` |
   | Requirement, installation | `README.md`, `install.sh` |
   | Package, test script, CI job | `CLAUDE.md`, `CONTRIBUTING.md` |

4. Check each sentence you write against the code or the running page, not against the PR description.
5. Run `go test ./internal/server -run 'I18n|Text|Help|Lang' -count=1` if a page or a text changed.
6. Say in the PR what was updated, or that nothing had to be.

`docs/superpowers/` holds dated designs and plans: never update them. Edit the existing sentence
rather than add one: the guides stay short, in a musician's words. No new documentation file.

Screenshots in `images/`: do not retake them silently. If one shows something that changed, say it in the PR.

## At each release

1. List what changed since the release before:
   `git log --merges --format='%s%n%b' <previous tag>..<new tag>`. Release candidates (`-rcN`) do not count.
2. In a clone of the website, up to date, read `content/projects/JamCapture.md` and the guide pages in
   `content/guide/`. Fix what the release changes. A new page only for a new thing a musician wants to do.
3. Take the screenshots again from the code of the tag, never from `main` and never from the recordings
   of the user. The script starts JamCapture in a temporary folder with invented songs:

   ```bash
   git worktree add --detach <temporary folder> <new tag>
   tools/guide_screenshots.sh <temporary folder>       # in the website clone
   git worktree remove <temporary folder>
   ```

   Look at every picture before you commit it: no real name, path or song.
4. Run `python3 tests/check_site.py` there (its header says how), then open the PR. Merging it
   publishes the site: the user decides.

If `content/guide/` or `tools/guide_screenshots.sh` is not on the `main` of the website yet, look for
an open PR that adds them, and say so instead of making them again.

## Permissions

This skill gives none: commits, pushes, PRs and merges keep the rules of the project and of the user.
