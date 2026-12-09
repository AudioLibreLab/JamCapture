# Simple configuration: hardware profiles + automatic backing track

Status: approved by the user, 2026-12-09 (revised the same day: backing sources moved out of
profiles into one built-in list, recorded automatically).

## Why

First-time setup is confusing. `jamcapture serve` generates two identical profiles per
interface (`2i2_studio`, `2i2_hardware`), forgets the apps that are playing, and recording a
backing track needs a second command (`config initsoftware`) run while the music plays. The
result is a pile of hand-made "interface + app" profiles (the author's config has 9).

A regular user should not have to edit the config: plug the interface, play the backing
track in a common app, press REC.

A second problem: the config can't tell an instrument from a backing track. Carla (the
author's guitar through effects) and Chrome (the backing track) are both `software`
channels, so auto takes, which splits on the silences of `software` channels, also listens
to the guitar.

## Goals

- `jamcapture serve` is the only setup step: it detects the audio interfaces and writes one
  profile per interface.
- The backing track is recorded with no configuration and no choice to make: every known
  app that plays during the session feeds it automatically.
- One built-in list of backing apps (Chrome, Chromium, Firefox, Brave, Edge, Opera, VLC,
  Spotify, Rhythmbox, FluidSynth used by JJazzLab), all enabled by default; any of them can
  be unticked, and other apps added, in one place.
- Auto takes splits on the backing track only, whichever app played each song.
- Everything the web offers is also available from the CLI, for users without the server.

## Non-goals

- Keeping old configs working (decided by the user: the only user today, their config will
  be migrated by hand). The new format carries `version: 2`; a config without it is refused
  with a message telling the user to run `jamcapture config init` (which backs it up).
- A separate volume per backing app: apps are summed into one track live (see Design). The
  backing track as a whole keeps its own volume in the mix (Mix page slider, as any track).
- The profile editor is a **second phase** (separate PR): the Configuration tab's edit and
  clone are not implemented today (`handleUpdateConfig` returns 501). Phase 2: copy,
  rename, delete a profile; volume/delay per channel; add/remove an instrument; with CLI
  equivalents. Until then, profiles are edited in the YAML (`config edit`).

## Anti-goals

- Making the user pick, switch or configure a backing app before or during a session.
- Depending on exact app port names: they differ between systems (see Constraints).
- Stopping or pausing the recording when the backing track stops: the user stops the
  backing track between takes; auto takes removes the silences at STOP (decided by the user).
- Auto takes reacting to an instrument.

## Constraints

- An app exposes audio ports only while it has a stream: sources are recognised while
  READY waits and during the recording, not when the config is written.
- Port names are not stable across systems: they come from the PipeWire node name, which
  varies with packaging (Chrome vs Chromium, Flatpak, Snap), locale (e.g. VLC's name) and
  the number of streams (`-01` suffix).
- No single property identifies every app. Checked with `pw-dump` on the author's system:

  | Playing | Process binary | Node / JACK client name | Usable key |
  |---|---|---|---|
  | Chrome | `chrome` | `Google Chrome` | binary |
  | Carla | `python3.14` | `Carla` | JACK name |
  | FluidSynth (JJazzLab) | `java` | `fluidsynth` | JACK name |
  | JJazzLab via ALSA | `java` | `alsa_playback.java` | none |

  JACK clients (Carla, FluidSynth) have no `media.class`: they are found as JACK nodes, not
  as `Stream/Output/Audio`. Flatpak apps carry an app id (`pipewire.access.portal.app_id`).
  Audio output ports are the node's ports with `port.direction: out` and a `format.dsp`
  containing `audio` (Carla also has MIDI `events-out`), ordered by `port.id`, linked by
  their `port.alias` (`Google Chrome:output_FL`).
- Several PipeWire links into the same JACK input are summed: this is how several apps
  feed one backing track. Links carry no gain, hence one volume for the whole track.
- Recording rules in CLAUDE.md stay: JACK only, one FFmpeg JACK client, one MKV track per
  channel titled with the channel name, linking with `pw-link` after FFmpeg's ports appear.
- Tracks are fixed when FFmpeg starts: the backing track exists from the start of every
  session (silent until an app plays; silence costs almost nothing in FLAC).
- Chrome kept its stream `running` for a minute in a live check; whether apps close their
  stream on pause varies, so a stream that disappears and comes back must just be relinked.

## Approaches considered

- **A. Hardware profiles + one automatic `backing` track fed by every known app (chosen).**
  Zero configuration and nothing to choose; costs a per-app volume and records any listed
  app that makes sound.
- B. Profiles holding one or several backing sources, picked in a menu or with checkboxes.
  Per-app volume, but the user configures and chooses; switching apps mid-session needs
  relinking or pre-declared tracks.
- C. Backing chosen at REC in a menu, one app at a time. Simple, but no switching app
  between songs of an auto takes session.
- D. Keep `inithardware`/`initsoftware` and fix their bugs: the process stays confusing.
- Built-in apps with fixed port names: rejected, names differ between systems.

## Design

### Backing sources: one list, in one place

- **Built-in list** (code, not config): per app an id (`chrome`), a display name and match
  criteria, any one is enough: process binary (`binary:chrome`), JACK client name
  (`jack:^fluidsynth$`), node name (`node:^Google Chrome`), Flatpak app id
  (`flatpak:com.spotify.Client`). Best effort: Chrome and FluidSynth are verified; the
  others are marked unverified until checked on a real stream.
- **Config** (optional, top level), only for what differs from the defaults:

  ```yaml
  version: 2
  backing_sources:
    disabled: [spotify]          # unticked built-in apps
    custom:                      # apps the list doesn't know
      - id: myapp
        name: My App
        match: ["node:^MyApp$"]
  ```

- The web Configuration tab shows the list with a checkbox per app (playing ones marked
  "●"), and "Add a source" (below). CLI: `config sources` lists them,
  `config sources disable|enable <id>`, `config add-source`.

### Profiles: hardware (plus software instruments)

- A profile = its instrument channels (hardware, or software instruments like Carla, with
  `match:`) + the backing track's settings: `backing: {volume: 0.8, delay: 0}` (defaults),
  e.g. a `2i2_bluetooth` profile with `backing: {delay: 200}`. `backing: off` for a profile
  that never records a backing track.
- First run (`serve` with no config, or `config init`): one profile per detected **known**
  interface (device registry), named by the device prefix (`2i2`, `4i4`, `xr18`…), with its
  hardware channels and the registry volumes. `all_devices` when several known interfaces
  are present. No `_studio`/`_hardware` pair. Unknown inputs (laptop or headset mic, webcam,
  dock) get no profile when a known interface is present; with no known interface, a single
  `default` profile with the unknown inputs (as today). The active profile is a known
  interface's when there is one.
- Roles: the channels listed in a profile are instruments; the `backing` track is the only
  backing channel.

```yaml
definitions:
  channels:
    - id: 2i2_guitar
      type: hardware
      sources: [alsa_input.usb-Focusrite_Scarlett_2i2_…:capture_FR]
      volume: 4.0
    - id: carla                   # the guitar through Carla's effects
      type: software
      match: ["jack:^Carla$"]
configs:
  2i2:
    channels: [ref: 2i2_guitar, ref: 2i2_mic]
  2i2_bluetooth:
    channels: [ref: 2i2_guitar, ref: 2i2_mic]
    backing: {delay: 200}
```

### Recording

- The session's tracks = the profile's instruments + one stereo track named `backing`
  (unless `backing: off`). The mix applies the backing volume and delay (and the Mix page
  can change the backing track's volume like any track); auto takes splits on the
  `backing` track only (fixes the Carla case).
- READY waits for the instruments only (software instruments matched by their criteria),
  as today for missing sources; the status names what is missing ("Waiting for Carla…").
- From READY to STOP, every few seconds, every running node of an enabled backing app is
  linked to the backing track's inputs; a node that goes idle is disconnected and
  reconnected when it plays again (as today's connection monitor); a node that disappears
  is dropped and a new one linked when it appears. Several at once are summed. A mono node
  feeds both sides. JamCapture's own nodes and hardware nodes never match.
- The status shows which apps feed the backing track ("Backing: ● Chrome").
- Known effect, documented: any enabled app that makes sound is recorded, including the
  JamCapture page itself when a recording is replayed in it during a session.

### Adding a source

- Web, Configuration tab, "Add a source": lists the nodes producing sound now (name,
  binary or JACK name); the user picks one, names it, and chooses **backing track** (added
  to `backing_sources.custom`) or **instrument** (added as a channel, with a checkbox "add
  to the current profile", ticked by default). The match criterion is built from the node:
  JACK name for JACK clients, binary otherwise.
- CLI: `config add-source` does the same interactively; non-interactive:
  `--match "jack:^Carla$" --name carla --role instrument|backing [--profile 2i2]`.

### Web

- Main page: the profile selector (as today) and, during a session, "Backing: ● Chrome";
  no backing menu. Auto takes switch with the hint "splits on the backing track".
- Backingtracks tab: the file plays in the browser, which is a known app, so it is
  recorded with no setting (unless the browser was unticked: then a warning).

### CLI

- `config init` (replaces `inithardware`): detects the interfaces and writes the config
  (backup if one exists); `serve` runs it on first run.
- `config add-source` (replaces `initsoftware`), `config sources [enable|disable <id>]`.
- `inithardware` and `initsoftware` are removed, no aliases. `config show`, `config edit`,
  `sources` stay.

### Tests

- Fixed `sources:` stay legal for software channels (advanced use); the CI e2e tests feed
  the backing track from a null sink declared as a custom backing source
  (`node:^jc_backing$`).

### Docs

README quick start: `serve`, open the page, play your backing track, REC.
`docs/configuration.md` and the web guide: profiles, the backing source list, adding a
source, the known effect above.

## Left to the builder

- Match criteria per built-in app, checked on real streams where possible; unverified ones
  documented as such.
- Where node listing and matching live (audio package, fed by `pw-dump`), keeping the
  layering rule (server/cmd go through the service).
- How the status reports the linked apps.
- Splitting the work into independently testable steps.
