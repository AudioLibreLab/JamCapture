# Configuration

JamCapture reads `~/.config/jamcapture.yaml`. `jamcapture serve` writes it on first run;
this page explains how it is built, how to customize it, and how to check PipeWire.

## Auto-generated config

Config is built in two steps:

1. **`jamcapture config inithardware`** — detects connected hardware interfaces using
   `pw-dump`, writes `~/.config/jamcapture.yaml` with a `_studio` profile per device (and an
   identical `_hardware` one, to customize freely).
2. **`jamcapture config initsoftware`** — detects running software sources (Chrome,
   Spotify…) and merges them non-destructively: for each `_studio` profile and each app, it
   adds a profile named after the app, e.g. `2i2_chrome` = the 2i2 inputs + Chrome.

After step 1 on a system with a **Scarlett 2i2**:

```yaml
active_config: 2i2_studio
audio:
  backend: pipewire
  sample_rate: 48000
globals:
  output:
    recordings_directory: ~/Audio/JamCapture/Recordings
    backingtracks_directory: ~/Audio/JamCapture/BackingTracks
definitions:
  channels:
    - id: 2i2_guitar
      name: guitar
      audioMode: mono
      type: hardware
      volume: 4.0
      sources:
        - alsa_input.usb-Focusrite_Scarlett_2i2_USB_Y814JK8264026F-00.analog-stereo:capture_FR
    - id: 2i2_mic
      name: mic
      audioMode: mono
      type: hardware
      volume: 3.0
      sources:
        - alsa_input.usb-Focusrite_Scarlett_2i2_USB_Y814JK8264026F-00.analog-stereo:capture_FL
configs:
  2i2_studio:
    auto_mix: true
    channels:
      - ref: 2i2_guitar
      - ref: 2i2_mic
    output:
      format: flac
supported_audio_extensions: [flac, wav, mp3]
```

After step 2 with **Chrome playing**, `initsoftware` merges Chrome and adds a
`2i2_chrome` profile:

```yaml
definitions:
  channels:
    # … hardware channels above …
    - id: chrome_stereo
      name: chrome
      audioMode: stereo
      type: software
      volume: 0.8
      sources:
        - Google Chrome:output_FL
        - Google Chrome:output_FR
configs:
  2i2_studio:        # hardware only — clean recording
    …
  2i2_chrome:        # hardware + Chrome — record the backing track too
    auto_mix: true
    channels:
      - ref: 2i2_guitar
      - ref: 2i2_mic
      - ref: chrome_stereo
    output:
      format: flac
```

To regenerate or inspect it:

```bash
# Step 1 — detect hardware (sound cards, audio interfaces)
jamcapture config inithardware

# Step 2 — detect software sources (start Chrome/Spotify first, then run)
jamcapture config initsoftware
jamcapture config initsoftware --timeout 20s      # longer detection window
jamcapture config initsoftware --no-wait          # detect only what's playing right now
jamcapture config initsoftware --profile 2i2_studio  # add app profiles for this device only

jamcapture sources       # list currently available audio sources
jamcapture config show   # display the resolved active configuration
```

## Customizing the config

Edit `~/.config/jamcapture.yaml` to adjust volumes, delays, and add profiles.
To find available port names:

```bash
# Install PipeWire utilities if needed (Ubuntu/Debian)
sudo apt-get install pipewire-utils

jamcapture sources      # list detected sources (recommended)
pw-link -io             # raw PipeWire port list
pw-link -io | grep -i scarlett
```

See `examples/pipewire.yaml` for a multi-profile configuration example.

## Profiles

JamCapture supports multiple recording profiles managed through the web interface:

- **Channel Definitions**: Reusable audio source configurations
- **Profile Inheritance**: Override specific settings per recording setup
- **Global Settings**: Shared audio backend and directories
- **Volume/Delay Overrides**: Customize per profile without duplicating definitions

Profiles are automatically loaded and can be switched in the web interface dropdown.

## Files

- **Recordings**: `~/Audio/JamCapture/Recordings/{song}.mkv` (multi-track)
- **Mixed output**: `~/Audio/JamCapture/Recordings/{song}.flac` (auto-mixed)
- **Backing tracks**: `~/Audio/JamCapture/BackingTracks/`
- **Configuration**: `~/.config/jamcapture.yaml` (auto-generated on first run)

## Requirements

- **PipeWire**: Must be active and running on the system
- **FFmpeg**: For audio recording and mixing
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
