<div align="center">
  <img src="images/logo.png" alt="JamCapture Logo" width="200" height="200">
  <h1>JamCapture</h1>
  <p><strong>Play along with anything, press REC, get every track.</strong></p>
  <p><em>Record your jam sessions from your browser: one click, every track, mixed for you.</em></p>
</div>

JamCapture records your instruments and the backing track you play along with (a browser,
Spotify, VLC, or any app playing through PipeWire) as separate tracks, then mixes them into a FLAC file. You control
everything from a web page, at your desk or from your phone.

<div align="center">
  <img src="images/screenshot-with-backing-track.png" alt="JamCapture recording a YouTube backing track" width="800">
</div>

## What you need

- A computer running Linux with PipeWire, the default sound server of recent distributions.
- A way to get your instrument or voice into it:
  - an audio interface (sound card) for a guitar, bass, keyboard or microphone;
  - or a USB microphone, for singers;
  - the built-in microphone of a laptop works too, for a quick try.
- Optional: a phone or tablet on the same network, to control recording while you play.

The backing track needs no hardware: JamCapture records what an app plays (browser, Spotify, VLC…).

## Install

JamCapture runs on Linux with PipeWire, the default sound server of recent distributions.

1. Install what it needs: FFmpeg and the PipeWire tools, with their JACK support.

```bash
# Ubuntu, Debian
sudo apt install curl ffmpeg pipewire-bin pipewire-jack

# Fedora
sudo dnf install curl ffmpeg-free pipewire-utils pipewire-jack-audio-connection-kit

# Arch
sudo pacman -S curl ffmpeg pipewire pipewire-jack
```

2. Install JamCapture:

```bash
curl -fsSL https://raw.githubusercontent.com/AudioLibreLab/JamCapture/main/install.sh | bash
```

It goes to `/usr/local/bin`, which needs your password. To install it for you only, without `sudo`
(`~/.local/bin` must be in your `PATH`):

```bash
curl -fsSL https://raw.githubusercontent.com/AudioLibreLab/JamCapture/main/install.sh | INSTALL_DIR=~/.local/bin bash
```

Other options: binaries on the [releases page](https://github.com/AudioLibreLab/JamCapture/releases),
or `go build` from source.

## Quick start

1. Run `jamcapture serve`. On first run it detects your audio interface and writes
   `~/.config/jamcapture.yaml`. To use the command line only, run `jamcapture config init` instead.
2. Open `http://localhost:8080`. To control it from your phone, start it with
   `jamcapture serve --lan` and open the `local_url` address it prints: by default only this
   computer can reach it.
3. On the **Record** page, name your song (or keep *Jam*), press **REC** (or `Space`), play along with your backing track in the
   browser, Spotify, VLC… and press **STOP**.

Your interface inputs (guitar, mic) each get a track, and whatever known app plays goes to
a `backingtrack` track, with no setup. An app it doesn't know, or Carla playing your guitar:
**Settings** page → *Add a source*, or `jamcapture config add-source`.

Recordings and their mixes land in `~/Audio/JamCapture/Recordings/`.

## Auto takes

Playing several songs in a row? Turn on **Auto takes**: at STOP, the
recording is split into one file per song on the backing track's silences, and each
take is mixed. *Latest takes* on the Record page lists them all.
From the command line: `jamcapture record --auto-takes my-session`.

## Learn more

- [Illustrated guide](https://audiolibrelab.github.io/guide/): five short pages, one for each thing you want to do
- [Web interface and REST API](docs/web-server-guide.md), including auto takes in detail
- [Configuration, profiles and PipeWire troubleshooting](docs/configuration.md)
- [Contributing: build and tests](CONTRIBUTING.md)
