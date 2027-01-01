---
name: update-docs
description: Use before merging any JamCapture pull request, and right after a JamCapture release - checks that the README, docs/, help texts and the illustrated guide still say what the program does, and fixes them.
---

# Update the documentation

Two moments. The illustrated guide (`docs/guide/`) is published on the website from the latest
release, so it follows the code: change both in the same PR.

| When | Where | Goes in |
|---|---|---|
| Each PR, before the merge | This repository, `docs/guide/` included | The same PR |
| Each release, once published | `AudioLibreLab/AudioLibreLab.github.io` | Its own issue and PR there, if something has to change |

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
   | Page, label, icon | `docs/guide/` and its pictures, `docs/web-server-guide.md`, the help texts (`popover`) of the pages, `web/static/lang-fr.js` |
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

Pictures of the guide: when one shows something that changed, run `tests/guide_screenshots.sh` (invented
songs, about a minute), look at every picture (no real name, path or song) and commit only those that
changed for more than a date. Keep the names of `docs/guide/` pages: they are addresses on the website.

Screenshots in `images/`: do not retake them silently. If one shows something that changed, say it in the PR.

## At each release

1. List what changed since the release before:
   `git log --merges --format='%s%n%b' <previous tag>..<new tag>`. Release candidates (`-rcN`) do not count.
2. The release workflow asks the website to publish the guide. Check that its run passed and that
   https://audiolibrelab.github.io/guide/ shows the change; otherwise run that workflow by hand
   (`gh workflow run hugo.yml -R AudioLibreLab/AudioLibreLab.github.io`), which publishes: the user decides.
3. In a clone of the website, up to date, read `content/projects/JamCapture.md`. Fix what the release
   changes, run `python3 tests/check_site.py` there (its header says how), then open the PR. Merging it
   publishes the site: the user decides.

## Permissions

This skill gives none: commits, pushes, PRs and merges keep the rules of the project and of the user.
