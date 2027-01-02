<div align="center">
  <img src="../images/logo.png" alt="JamCapture Logo" width="150" height="150">
  <h1>JamCapture Web Interface</h1>
  <p><strong>Record, mix and listen from your browser</strong></p>
</div>

## Start

```bash
jamcapture serve                 # port 8080, with a tray icon
jamcapture serve --port 3000     # another port
jamcapture serve --no-tray       # no tray icon (headless)
jamcapture serve --lan           # open to the network, for a phone or tablet
jamcapture serve --lan=false     # this computer only, even with lan: true in the config
```

Open `http://localhost:8080` on the computer. By default the server listens on this
computer only. To control it from a phone or tablet, start it with `--lan` (or set
`lan: true` under `globals:` in the configuration), connect the phone to the same Wi-Fi
and open the `local_url` address the server prints:

```
INFO Starting JamCapture Web Server, open to the network port=8080
     local_url=http://192.168.1.15:8080
     localhost_url=http://localhost:8080
```

## Record

The **Record** page (`/`) holds everything for a jam on one screen. The menu at the top of every page leads to
**Record**, **Practice**, **Recordings** and **Settings**; the name JamCapture leads to Record too.

1. **Pick a profile** (your audio interface, e.g. `2i2`, at the bottom of the page) and
   **name your song** (`Jam` by default). The file gets the date and time after the name
   (`Jam_20261209_195837`), so takes never overwrite each other. The name you type is saved
   (`song_name` in the configuration file) and suggested again next time; empty the field to
   go back to `Jam`. Names may hold letters (accents too), digits, spaces, `-`, `_` and `'`, and the files are
   named exactly so. The names of your existing songs are suggested while you type. A take started with a backing track is named after the track
   (`cours251_20261210_112200`), unless you have just typed a name.
2. Press **REC** (or `Space`). JamCapture checks your instruments. If some are missing
   (interface unplugged, Carla not started), it asks: "guitar, mic: not connected."
   **Record without them** starts with what is there; an instrument that comes during the
   take joins it. Plug them in instead, and the recording starts by itself. **Cancel**, or
   the round button, gives up.
   To record only what the computer plays (YouTube, JJazzLab, a backing track), choose the
   profile **Computer sound only**: REC never waits.
   The backing track never makes it wait: every known app that plays (browser, Spotify,
   VLC…) is linked to the `backingtrack` track as soon as it sounds, and the session panel
   shows it ("Backing: Chrome playing").
   With the **Backing track** switch on, REC also starts the selected track: it plays muted
   until the recording runs, then restarts from the top after 2 seconds.
   It plays the whole song once. With the **Loop** switch on, it repeats until STOP, and the list beside it chooses what:
   one of the loops you saved, the passage set on the Practice page, or the whole song. Loop off, then on, comes back to
   the last loop. A loop comes with its **Speed**, and the whole song has its own; the list, the same on both pages, changes
   it for now. The saved speed is marked "saved"; **Save**, beside the list, keeps the new one for the loop or for the
   whole song (on the Practice page, **Update** does it for a loop).
   The backing tracks play at about the same loudness, wherever they come from: JamCapture measures each one when
   it loads it. The slider beside the **speaker** (volume) sets a track lower or louder (up to 200 %), for the whole song and all its loops, and is remembered. Both count
   in the recording too; the file is not modified.
   The **sliders** icon under it, like **Practice** in the menu, opens the Practice page, to loop a passage of the track and play it slower in the
   same key (100 % to 50 %) or in another key at the same speed. The list icon beside the name of the track chooses another one,
   for REC too. Play, then press the targets **A** and
   **B** around the passage; ‹ › move a marker by 10 ms (100 with Shift, 1 with Alt). On the
   picture of the track, click to play from there, sweep to zoom, and drag the A or B label to move it.
   **Undo** (or Ctrl+Z) brings A and B back, change by change. **Save this loop** keeps the
   loop and its speed under a name (Intro, Solo): choose it in the **Passage** list, or beside **Loop** on the Record page, to come back to it. To change a saved loop, move A
   or B, then press **Update**, or **Save as new loop** to keep both. To place them by ear, **Hear A** repeats the 2 seconds after A,
   and **Hear B → A** the end of the passage, then its beginning: move B until the beat carries on. The list
   beside them sets how much to hear, 1 to 10 seconds; press the button again to go back to the whole
   passage. **Transpose** changes the key by up to 12 semitones,
   **Tuning** by up to 50 cents, for a recording that is not at 440 Hz (+8 cents turns 440 into
   442 Hz); click a value to go back. All of it is saved for each track; the file is not
   modified. REC then starts at A and repeats the passage until STOP, in a single recording.
   From another device over `http://`, the loop comes back a few hundredths of a second late and
   the track keeps its original key and its own loudness (the volume works): browsers only allow better on `localhost` or over HTTPS.
3. Play, then press **STOP**. With `auto_mix` on in the profile (the default), the tracks
   are mixed into a FLAC file right away.

The computer does not go to sleep by itself during a recording. Closing the lid still puts it to sleep.

If a recording stops by itself (a full disk, a crash), the page says so at once, keeps and mixes what was
recorded, and waits for you to press REC again.

If JamCapture itself crashes, the page says that it does not answer. Start it again: what was recorded until
then is kept, without a mix. *Remix*, on the Recordings page, makes one.

One light per track shows its state: grey, input not found (interface unplugged, no
backing app playing); blue, input found; green, sound coming in (while recording). A track
that stays blue while you play: check the cable, the gain or the app volume.

Each recording is a multi-track `<song>.mkv` (one track per channel) plus the mixed
`<song>.flac`, in `~/Audio/JamCapture/Recordings/`. A name already used gets a suffix
(`_take2`…), so nothing is overwritten.

## Auto takes

For several songs played from another app (YouTube, JJazzLab…) in one session: turn on
**Auto takes** before pressing REC. It is not shown when REC plays a backing track of JamCapture:
press STOP, then REC, for a new take, in its own file.
At STOP, the recording is split into one file per song, `<song>-take01.mkv`,
`<song>-take02.mkv`…, and each take is mixed.

- Songs are found on the `backingtrack` track only (a software instrument such as Carla is
  not taken for music between songs): a take starts 2 s
  before the music (the count-in is kept) and ends 5 s after it. A pause under 5 s doesn't
  split a song; a sound under 10 s is ignored.
- The full recording goes to the trash once the takes are written, for 30 days, unless **Keep full
  recording** is on: what you played between the songs can still be found there. If the split fails, or finds fewer than two songs, the full recording is kept.
- The switches are remembered by the server: a session started or stopped from the tray
  icon uses them too. Each session keeps the setting it was started with.
- From the command line: `jamcapture record --auto-takes [--keep-full] my-session`.
- With `source <(jamcapture completion zsh)` in `~/.zshrc` (after `compinit`), Tab suggests the
  names of your songs after `record`, `mix`, `play`, `run` and `info`.

## Listen and manage

- **Record** page, *Latest takes*: the last session's mix, or every take of an auto takes
  session.
- **Recordings** page (`/recordings`): every song, newest first, with its takes under it.
  Per row: ▶ play, then four icons, also on *Latest takes*: download, remix, backing track
  (the record) and delete. Search and sort (newest, oldest, name, backing tracks first) show
  up past 10 rows.
- **Several at once**: the *Select several* button, above the list, shows checkboxes. Tick songs (with their takes),
  single takes or backing tracks, or *all* that the search shows; the bar at the bottom then
  downloads them as one zip, or moves them to the trash after one question.
- **A download has the mix only**, for one song or several: the multitrack MKV, which *remix* needs, is
  given only when there is no mix. Before deleting a song you may want to remix, copy its `.mkv`
  from the Recordings folder.
- While a song plays, the line under it shows the time; drag it to move in the song,
  or press ⏮ to play from the start.
- **Rename**: click a song's name ✎, here or in *Latest takes*, then Enter. The mix, the
  multitrack MKV and the takes of the song are renamed together. Not while the song is
  being recorded or mixed.
- **Remix** opens the mixer under the song, one at a time; the same icon closes it. One volume
  per track (0 to 200 %) and an overall volume, then **Save mix** replaces the recording's mix and plays it.
  The mixer opens with the volumes last saved for that recording (kept in `mixes.yaml`, in the
  recordings folder); **reset** goes back to the default ones. Needs the multitrack MKV, so it is
  not offered for a take whose MKV was removed.
- **Backing track** (the record icon): filled, the take is a backing track; outline, it is
  not. Turning it on copies the mix to the backing tracks and makes it the *current* one,
  which REC plays; turning it off moves that copy to the trash, the recording stays. Its saved
  loops are kept, and come back when you turn it on again. If it was
  the current one, the most recent other backing track takes over. A renamed or remixed song
  keeps its backing track up to date; a deleted one leaves it.
- **Current backing track**: the list icon on the Record page picks another one, with a search
  past 5 tracks. It is kept until you choose or turn on another one.
- **From this device**: at the top of that same list, or under the switch when there is no track yet, **Choose a file**
  copies an MP3, FLAC or WAV file of your computer or phone into the backing tracks. It becomes the current one.
- **Add from a link**: just below, paste the address of an MP3, FLAC or WAV
  file. With [yt-dlp](https://github.com/yt-dlp/yt-dlp) installed on the computer (not part of
  JamCapture), the page of a track works too, on the sites it knows. The track becomes the current
  one, and its name (with ↗) opens the page it comes from. Links to your own network are refused. Only add what you have the right to copy: the
  licence of the track and the terms of the site apply.
- Files you added, from your device, from a link or by hand in the backing tracks folder, are in the list too:
  they are always backing tracks, until you delete them. Their record icon is grey: it is not a
  switch. Added again under the same name, a deleted file gets its saved loops back.
- **Play a file from this device**: at the bottom of the Recordings page.

The icons at the top right change the look of every page, in this browser only: the music
style (classic, jazzy, funky, bluesy, hip-hop, electro), and light, dark or automatic.

Profiles and channels are described in [configuration.md](configuration.md).

### Deleted recordings: the trash

**delete** moves a song (its mix, its multitrack MKV and its takes), a single take or a
backing track to a `.trash` folder next to it, with no question asked (one, for several at once):
`~/Audio/JamCapture/Recordings/.trash/` for recordings, `.trash/` inside the backing tracks
folder for backing tracks. Files stay there 30 days after they were deleted, then go at the
next delete. A file deleted twice under the same name keeps both versions (`Blues.flac`,
`Blues-2.flac`).

There is no restore button. To get a recording back, move its files out of the trash
folder, for example:

```bash
cd ~/Audio/JamCapture/Recordings
mv .trash/Blues.mkv .trash/Blues.flac .
```

It shows up again on the Recordings page at the next reload. Rename a `-2` copy back
(`Blues-2.flac` → `Blues.flac`) if you restore it.

## About page

The version at the bottom of every page opens `/about`: version, documentation, source code
and where to report a problem. `jamcapture --version` gives the version too.

## Settings page

- **Profiles**: the active one first (✓); click a name to see its channels, *activate* to
  switch. *Advanced* shows the format, the folder and the file where profiles are edited,
  `~/.config/jamcapture.yaml` (see [Configuration](configuration.md#profiles)). The Record page
  shows the profile from two profiles on.
- Built-in inputs are shown as *Microphone* or *Headset microphone*, and songs without the date and
  time of their file name: the configuration and the files keep the full names.
- **Backing sources**: the apps recorded on the backing track, ticked by default; *playing*
  = playing now. Untick an app to never record it.
- **Add a source**: start the app, pick it in the list, then choose **Backing** (recorded on
  the backing track) or **Instrument** (its own track, e.g. Carla; *Add to the current
  profile* is ticked by default).
- **Folders**: where recordings and backing tracks are kept. The audio player used by the
  tray icon and `jamcapture play` is `globals.audio_player` in the YAML file.
- Changes are refused while a session is READY or RECORDING.

The same from the command line: `jamcapture config sources` and `jamcapture config
add-source` (see [Configuration](configuration.md)).

**Language** changes the language of the pages: English or French, by default the one of the computer. The choice is kept,
and is the same on the phone.

## REST API Reference

Every action of the web page is also an HTTP endpoint, for scripts and integrations:

### Recording Control

**Prepare Recording (STANDBY → READY)**
```bash
# Enter READY state with source validation
curl -X POST http://localhost:8080/ready \
  -d "song=my-awesome-song" \
  -d "profile=studio" \
  -d "auto_mix=true"

# Same, splitting into takes at STOP (keep_full keeps the full recording too);
# auto_takes/keep_full also set the application mode, see /api/takes-mode
curl -X POST http://localhost:8080/ready \
  -d "song=my-session" -d "auto_takes=true" -d "keep_full=false"

# dated=true adds the date and time to the name, as the web page does
curl -X POST http://localhost:8080/ready -d "song=blues" -d "dated=true"

# Save the name suggested on the Record page (empty: back to Jam)
curl -X POST http://localhost:8080/api/song-name -d "name=blues"

# Rename a song: its mix, its MKV and its takes
curl -X POST http://localhost:8080/api/recordings/rename \
  -d '{"name":"cours251","new_name":"Blues in A"}'
```

**Stop Recording**
```bash
curl -X POST http://localhost:8080/stop
# With auto takes, the JSON adds "takes": ["my-session-take01", ...],
# or "takes_error" when the split failed (full recording kept)
```

**Record Without the Missing Instruments** (READY → RECORDING)
```bash
curl -X POST http://localhost:8080/record-anyway
```

**Cancel Ready State**
```bash
curl -X POST http://localhost:8080/cancel
```

### Status and Configuration

**Get System Status**
```bash
curl http://localhost:8080/status
```

**List Available Profiles**
```bash
curl http://localhost:8080/config/profiles
```

**Change Active Profile**
```bash
curl -X POST http://localhost:8080/config/select \
  -d "profile=guitar-solo"
```

**Backing Sources**
```bash
curl http://localhost:8080/api/backing-sources            # every app, enabled, playing
curl -X POST http://localhost:8080/api/backing-sources/toggle -d "id=spotify&enabled=false"
curl http://localhost:8080/api/sources/playing            # apps with audio now
curl -X POST http://localhost:8080/api/sources/add \
  -d "name=Carla&role=instrument&match=jack:^Carla\$&add_to_profile=true"
```
Writes answer `409` while a session is READY or RECORDING.

**Audio Source Status**
```bash
curl http://localhost:8080/sources
```

**Status Response Structure**:
```json
{
  "status": "READY|RECORDING|STANDBY|ERROR",
  "message": "Human-readable status description",
  "session": {
    "song_name": "my-song",
    "start_time": "2026-02-23T10:00:00Z",
    "output_file": "/path/to/output.mkv",
    "channel_count": 4,
    "channel_names": ["guitar:[…]", "mic:[…]", "backing:[]"],
    "backing_apps": ["chrome"],
    "waiting_for": []
  },
  "resolved_config": {
    "active_profile": "studio",
    "output_dir": "/home/user/Audio/JamCapture",
    "auto_mix": true,
    "channels": [...],
    "sample_rate": 48000
  },
  "active_profile": "studio"
}
```

### File Management API

**List Recordings**
```bash
curl http://localhost:8080/api/files
```

**Stream Audio File**
```bash
# Direct streaming URL
http://localhost:8080/api/files/stream/my-song.flac
```

**Latest Recording**
```bash
curl http://localhost:8080/api/latest-recording
```

**Backing Tracks**
```bash
# List backing tracks
curl http://localhost:8080/api/backingtracks

# Select backing track
curl -X POST http://localhost:8080/api/backingtracks/select \
  -H "Content-Type: application/json" \
  -d '{"name": "backing-track-name"}'

# Add one from a link; GET follows it (running, percent, file, error), DELETE cancels it
curl -X POST http://localhost:8080/api/backingtracks/link \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com/song.flac"}'
curl http://localhost:8080/api/backingtracks/link

# Add a file; the answer has the name it got
curl -X POST --data-binary @song.flac "http://localhost:8080/api/backingtracks/file?name=song.flac"
```

## Troubleshooting

**The page doesn't open from the phone**
1. Start the server with `--lan` (or `lan: true` under `globals:`): without it, only the
   computer can open the page.
2. Both devices must be on the same network; use the `local_url` address the server printed.
   A name instead of the address works only if it starts with the computer's name
   (`studio.lan` for a computer called `studio`); others get "forbidden host".
3. Check the firewall lets port 8080 in.

**Recording fails or a track is silent**
1. Check PipeWire and its JACK support: `pw-jack jack_lsp` (see
   [Checking PipeWire](configuration.md#checking-pipewire)).
2. `jamcapture sources` lists the sources JamCapture can see; compare with your profile.
3. Restart the server with `--verbose 1` and read the logs.

**Auto takes didn't split**
The profile needs a `software` channel (the backing track), and the songs must be
separated by at least 5 s of silence on it; otherwise the full recording is kept.

## Security

JamCapture is made for one person on a private network: no password, plain HTTP. Don't
expose it to the internet.

- By default it listens on this computer only; `--lan` opens it to your network (keep that
  network private, behind your router's firewall).
- Other web sites can't use it through your browser: requests sent by a page of another
  site are refused (cross-site request protection), and so are host names other than
  `localhost`, an IP address or the computer's name, with any domain (`studio.local`,
  `studio.lan`...) (DNS rebinding protection).
- File names sent to the API can't leave the recordings and backing tracks folders, and
  the audio player is picked from a fixed list: no request can run another program.
