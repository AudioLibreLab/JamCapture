# Configuration

JamCapture reads `~/.config/jamcapture.yaml`. `jamcapture serve` writes it on first run;
this page explains how it is built, how to customize it, and how to check PipeWire.

## How it works

- A **profile** describes your hardware: which interface inputs to record (guitar, mic…),
  with their volume and delay. `jamcapture serve` (or `jamcapture config init`) writes one
  profile per known audio interface on first run, named after it (`2i2`, `xr18`…), or a
  `default` profile with the inputs it found. Without any input, it starts on `computer-only`
  (only what the computer plays) and looks for inputs again at the next `jamcapture serve`.
- The **backing track** needs no setup: every known app that plays (Chrome, Firefox,
  Brave, Edge, Opera, Chromium, VLC, Spotify, Rhythmbox, SlowPlay, FluidSynth/JJazzLab) is recorded
  on one stereo track named `backingtrack`. If several play, they are summed. If one stops and
  starts again (next song, new browser tab), it is linked again within half a second; the
  recording goes on meanwhile.
- **Auto takes** split on that `backingtrack` track only.

Generated on a system with a **Scarlett 2i2** (port names shortened):

```yaml
version: 2
active_config: 2i2
audio:
  backend: pipewire
  sample_rate: 48000
globals:
  output:
    recordings_directory: ~/Audio/JamCapture/Recordings
    backingtracks_directory: ~/Audio/JamCapture/BackingTracks
  lan: true      # open the web server to the network, for a phone (default: this computer only)
definitions:
  channels:
    - id: 2i2_guitar
      name: guitar
      audioMode: mono
      type: hardware
      volume: 4.0
      sources: ["alsa_input.usb-Focusrite_Scarlett_2i2_USB_…:capture_FR"]
    - id: 2i2_mic
      name: mic
      audioMode: mono
      type: hardware
      volume: 3.0
      sources: ["alsa_input.usb-Focusrite_Scarlett_2i2_USB_…:capture_FL"]
configs:
  2i2:
    auto_mix: true
    channels:
      - ref: 2i2_guitar
      - ref: 2i2_mic
    output:
      format: flac
supported_audio_extensions: [flac, wav, mp3]
```

A config without `version: 2` is refused: run `jamcapture config init` to write a new one
(the old file is backed up next to it).

## Backing sources

The built-in list is on by default. To leave an app out, or add one it doesn't know:

```yaml
backing_sources:
  disabled: [spotify]          # never record Spotify ("*" = every built-in app)
  custom:
    - id: audacious
      name: Audacious
      match: ["binary:audacious"]
```

Built-in ids, for `disabled`: `chrome`, `chromium`, `firefox`, `brave`, `edge`, `opera`, `vlc`,
`spotify`, `rhythmbox`, `slowplay`, `fluidsynth` (JJazzLab). `jamcapture config sources` lists them with
their state.

A `match` entry recognises an app by one of:

| Kind | Matches | Example |
|---|---|---|
| `binary:` | the process name, exactly (case ignored) | `binary:chrome` |
| `jack:` | a JACK client's name, regular expression | `jack:^Carla$` |
| `node:` | any PipeWire stream name, regular expression | `node:^Google Chrome` |
| `flatpak:` | a Flatpak app id, exactly | `flatpak:com.spotify.Client` |

`jamcapture config sources` lists the apps (`●` = playing now); `config sources disable
<id>` and `enable <id>` tick and untick them. The web Settings page does the same.

**Any enabled app that makes a sound is recorded**, including the JamCapture page itself
if you replay a take in the browser while recording. Untick the browser if you don't
want that, or play your backing track from another app.

## Per-profile backing settings

The backing track's volume (0.8) and delay (0 ms) can be changed per profile, e.g. to
compensate Bluetooth headphones, or the track left out:

```yaml
configs:
  2i2_bluetooth:
    channels: [{ref: 2i2_guitar}, {ref: 2i2_mic}]
    backing: {delay: 200}
  guitar_only:
    channels: [{ref: 2i2_guitar}]
    backing: {off: true}
```

The volume can also be changed at mix time, per track, with *remix* on the Recordings page.

## Software instruments (Carla…)

An app that plays *your* instrument (Carla running your guitar effects) gets its own track
instead of going to the backing track. It is recognised live with `match` instead of fixed
ports, and when it is not there, REC asks whether to record without it:

```yaml
definitions:
  channels:
    - id: carla
      type: software
      match: ["jack:^Carla$"]
      volume: 1.0
configs:
  2i2:
    channels: [{ref: 2i2_mic}, {ref: carla}]
```

## Commands

```bash
jamcapture config init          # detect the interfaces, write a new config (backs up the old one)
jamcapture config sources       # list the backing apps, ● = playing now
jamcapture config sources disable spotify
jamcapture config add-source    # pick an app playing now, as backing or instrument
jamcapture config add-source --match 'jack:^Carla$' --role instrument [--profile 2i2]
jamcapture config add-source --match binary:audacious --name Audacious --role backing
jamcapture sources              # list the audio ports PipeWire has now
jamcapture config show          # display the resolved active configuration
```

## Customizing the config

Edit `~/.config/jamcapture.yaml` to adjust volumes, delays, and add profiles.
To find available port names:

```bash
jamcapture sources      # list detected sources (recommended)
pw-link -io             # raw PipeWire port list
pw-link -io | grep -i scarlett
```

See `examples/pipewire.yaml` for a multi-profile configuration example.

## Profiles

- **Channel definitions** (`definitions.channels`): reusable inputs, referenced by id.
- **References** (`configs.<profile>.channels`): `ref` plus optional `name`, `volume`,
  `delay` overrides, so one definition serves several profiles.
- **Globals**: shared directories and audio player.

Profiles are switched in the web interface dropdown, or with `--profile` on the command
line.

`computer-only` (**Computer sound only** in the web interface) is built in: it records no
instrument, only what the computer plays, in the folder and format of your first profile.
It is not in the file; a profile of that name in the file replaces it.

## Song name

`song_name` is the name suggested for the next take, written by the **Record** page when you
type one (none: `Jam`). Only this line of the file changes; your comments are kept.

`language` is the language of the web pages (`en` or `fr`), written by the **Settings** page. Without it, the pages
follow the language of the computer, or English when it is not available.

## Files

- **Recordings**: `~/Audio/JamCapture/Recordings/{song}.mkv` (multi-track)
- **Mixed output**: `~/Audio/JamCapture/Recordings/{song}.flac` (auto-mixed)
- **Backing tracks**: `~/Audio/JamCapture/BackingTracks/`
- **Configuration**: `~/.config/jamcapture.yaml` (auto-generated on first run)

## Requirements

The packages to install on each distribution are in the [README](../README.md#install).

- **PipeWire**: Must be active and running on the system, with its tools (`pw-link`, `pw-dump`, `pw-metadata`)
- **FFmpeg**: For audio recording and mixing (`ffmpeg` with JACK support, and `ffprobe`)
- **PipeWire JACK support**: `pw-jack` command must be available
- **Modern web browser**: Chrome, Firefox or Safari, on desktop or phone
- **Audio interface**: Hardware with JACK-compatible drivers

## Checking PipeWire

Check that PipeWire is running before using JamCapture:

```bash
# Check PipeWire service status
systemctl --user status pipewire

# Verify PipeWire is processing audio
pw-cli list-objects

# Check JACK support is available
which pw-jack
```

If PipeWire is not running, start it:

```bash
# Start PipeWire service
systemctl --user start pipewire pipewire-pulse

# Enable auto-start on boot
systemctl --user enable pipewire pipewire-pulse
```
