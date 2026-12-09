# Simple configuration: profiles of instruments + a backing track, apps recognised live

Status: proposed, 2026-12-09.

## Why

First-time setup is confusing. `jamcapture serve` generates two identical profiles per
interface (`2i2_studio`, `2i2_hardware`), forgets the apps that are playing, and recording a
backing track needs a second command (`config initsoftware`) run while the music plays. The
result is a pile of hand-made "interface + app" profiles (the author's config has 9). The
README promises `serve` and REC; the setup should deliver that.

A second problem showed up while designing: the config can't tell an instrument from a
backing track. Both Carla (the author's guitar through effects) and Chrome (the backing
track) are `software` channels, so auto takes, which splits on the silences of `software`
channels, also listens to the guitar in a profile that records Carla.

## Goals

- `jamcapture serve` is the only setup step: it detects the audio interfaces and writes a
  profile per interface.
- Choosing the backing track needs no command: a **Backing track** menu next to REC.
- Common apps work out of the box: Chrome, Chromium, Firefox, Brave, Edge, Opera, VLC,
  Spotify, Rhythmbox, FluidSynth (used by JJazzLab), as backing tracks.
- Any other source (Carla, an app not in the list) can be added from the web Configuration
  tab or the CLI, as an instrument or a backing track, by picking it among the sources
  playing now.
- Profiles stay, for what they do well: one setting per listening/recording situation,
  e.g. the same guitar and backing track with Bluetooth headphones need a delay.
- Auto takes splits on the backing track only.
- Everything the web offers is also available from the CLI, for users without the server.

## Non-goals

- Keeping old configs working (decided by the user: the only user today, their config will be
  migrated by hand). The new format carries `version: 2`; a config without it is refused
  with a message telling the user to run `jamcapture config init` (which backs it up).
- Several backing tracks in one profile from the menu (possible in the YAML).
- The profile editor is a **second phase** (separate PR): the Configuration tab's edit and
  clone are not implemented today (`handleUpdateConfig` returns 501). Phase 2 scope, decided
  by the user: copy, rename, delete a profile; set its backing; volume/delay per channel;
  add/remove an instrument; with CLI equivalents. Until then profiles are edited in the
  YAML (`config edit`).

## Anti-goals

- Recording without the chosen backing track because it wasn't found: READY keeps waiting
  for it, as today with a missing source.
- Depending on exact app port names: they differ between systems (see Constraints).
- Auto takes reacting to an instrument.

## Constraints

- An app exposes audio ports only while it plays: it can't be detected at startup if it is
  silent. Sources are therefore recognised when READY starts, not when the config is written.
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
- Recording rules in CLAUDE.md stay: JACK only, one FFmpeg JACK client, one MKV track per
  channel titled with the channel name, linking with `pw-link` after FFmpeg's ports appear.
- Per-profile volume/delay overrides already exist (`ChannelReference.volume/delay`).

## Approaches considered

- **A. Profiles of instruments + backing track, sources recognised live (chosen).**
  Channels get a role; software sources are matched by criteria when READY starts; the
  backing track is a menu next to REC that edits the active profile.
- B. No profiles, tick inputs and pick the backing before REC. Simplest UI, but loses the
  per-situation volume/delay (Bluetooth latency, another interface): rejected by the user.
- C. Continuous detection adding `2i2_chrome`-style profiles by itself. Profiles pile up and
  the user still has to pick the right one.
- D. Keep `inithardware`/`initsoftware` and fix their bugs. Least work; the process stays
  as confusing.
- Built-in apps with fixed port names: rejected, names differ between systems.

## Design

### Channels

- Every channel has a **role**: `instrument` (default for hardware) or `backing`.
- A hardware channel keeps fixed `sources:` (ports of the interface, stable).
- A software channel has **`match:`** instead of `sources:`: criteria, any one is enough,
  e.g. `binary:chrome`, `jack:^Carla$`, `node:^Google Chrome`, `flatpak:com.spotify.Client`.
  Its ports are resolved when READY starts (below).
- **Built-in catalog** (code, not config): backing channels for the common apps, with an id
  (`chrome`), a display name, match criteria, stereo, volume 0.8. Best effort: Chrome and
  FluidSynth are verified; the others are marked unverified until checked on a real stream.
  A config channel with the same id overrides the built-in one.

```yaml
definitions:
  channels:
    - id: 2i2_guitar              # role: instrument (hardware default)
      type: hardware
      sources: [alsa_input.usb-Focusrite_Scarlett_2i2_…:capture_FR]
      volume: 4.0
    - id: carla                   # the guitar through Carla's effects
      type: software
      role: instrument
      match: ["jack:^Carla$"]
configs:
  2i2:
    channels: [ref: 2i2_guitar, ref: 2i2_mic]
    backing: chrome               # built-in, or a config channel with role backing
  2i2_bluetooth:
    channels: [ref: 2i2_guitar, ref: 2i2_mic]
    backing: chrome
    overrides: {chrome: {delay: 200}}   # exact shape: builder's call, reuse ChannelReference
```

### Profiles

- A profile = its instrument channels + one backing channel (or none) + per-channel
  volume/delay overrides, plus `auto_mix` and the output format as today.
- First run (`serve` with no config, or `config init`): one profile per detected **known**
  interface (device registry), named by the device prefix (`2i2`, `4i4`, `xr18`…), with its
  hardware channels and the registry volumes; backing `none`. `all_devices` when several
  known interfaces are present. No `_studio`/`_hardware` pair. Unknown inputs (laptop or
  headset mic, webcam, dock) get no profile when a known interface is present; with no known
  interface, a single `default` profile with the unknown inputs (as today). The active
  profile is a known interface's when there is one.
- The session's channels = the profile's instrument channels + its backing channel; one MKV
  track each; the mix applies the volumes/delays; auto takes splits on the **backing role**
  only (fixes the Carla case).

### Resolution of software sources

When READY starts and while it waits, JamCapture lists the audio output nodes (`pw-dump`:
`Stream/Output/Audio` streams and JACK client nodes, with their client's properties), finds
the node matching each software channel, and uses its output ports. Until every channel is
found, READY waits, as for any missing source today. Several matching nodes: blocked with a
clear message, like today's duplicate ports.

During RECORDING, matching continues in the connection monitor (it replaces today's
name-based reconnection for software channels). Some apps drop and recreate their stream
normally (Chrome after a pause, a playlist between videos), which is exactly the auto takes
case, so a lost stream does not stop the recording: the track records silence, the status
shows a visible warning ("Backing track lost: waiting for Chrome…") and logs it, and the
next matching node is linked when it appears. Several matching nodes mid-take: keep the
linked one while it exists, otherwise take the first. (Proposed to the user instead of an
error, which would stop a multi-song session.)

Fixed `sources:` stay legal for software channels (advanced use; the CI e2e tests use them
on null sinks) — or the tests match their null sinks by node name: builder's call.

### Web

- Next to REC: the **profile** selector (as today) and a **Backing track** menu: *None*,
  the built-in and custom backing channels, those playing now marked (e.g. "● Chrome").
  Changing it updates the active profile's `backing`. Both are disabled during a session.
  With *None*, the Auto takes switch is disabled.
- **Backingtracks tab** (plays a file in the page, so through the user's browser): pressing
  REC from it while the active profile has no backing shows a warning: the file won't be
  recorded, pick a profile whose backing track is your browser (or set it in the menu).
- **Configuration** tab:
  - "Save as new profile" (copy of the active one, then rename and adjust volumes/delays);
  - "Add a source": lists the sources playing now (name, binary or JACK name); the user
    picks one, gives a name and a role; it is saved as a channel with a `match:` criterion
    built from the node (JACK name for JACK clients, binary otherwise). An instrument is
    then added to profiles from the profile editor.

### CLI

- `config init` (replaces `inithardware`): detects the interfaces and writes the config
  (backup if one exists); `serve` runs it on first run.
- `config add-source` (replaces `initsoftware`): lists the sources playing now, asks name
  and role, saves the channel. Non-interactive: `--match "jack:^Carla$" --name carla
  --role instrument`.
- `record --profile 2i2 --backing chrome|none my-song` (without `--backing`: the profile's).
- `inithardware` and `initsoftware` are removed, no aliases. `config show`, `config edit`,
  `sources` stay.

### Docs

README quick start: `serve`, open the page, pick the backing track, REC.
`docs/configuration.md` and the web guide: profiles, roles, the catalog, adding a source.

## Left to the builder

- Match criteria per catalog app, checked on real streams where possible; unverified ones
  documented as such.
- Exact YAML shape for per-profile overrides of the backing channel (reuse
  `ChannelReference` volume/delay).
- Where resolution lives (recorder's source check vs. service), keeping the layering rule
  (server/cmd go through the service).
- Port pair mapping per node (`output_FL/FR`, `audio-out1/2`, `left/right`, mono).
- How the menu learns what is playing (an endpoint listing matched backing channels).
- Splitting the work: this is large (config format, generation, resolution in the
  recorder, web UI, CLI, docs); the plan should deliver it in independently testable steps.
