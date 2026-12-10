# Song names: dated files, remembered name, rename

**Why.** The song field goes back to "Jam" at every STOP, so the name is typed again for each
take. Takes recorded on a backing track carry no date (`cours251`, `cours251_take2`). A
recording with the wrong name cannot be fixed from the web UI.

**Behaviour**

1. REC on the web page records to `<name>_<YYYYMMDD>_<HHMMSS>`, whatever the name: typed,
   remembered or taken from the backing track. The song field shows the name without the date.
   The CLI and plain `POST /ready` calls keep the exact name they are given
   (`jamcapture record blues` then `mix blues`); the page asks for the date with `dated=true`.
2. The typed name is saved as `song_name` in the configuration file when the field is left, and
   suggested again after STOP, after a restart and on other devices. An empty field goes back to
   "Jam". A track's name used for a take does not replace it.
3. Click a song's name, on the Recordings page or in Latest takes, to edit it in place (Enter
   saves, Escape cancels; on an auto take the field holds its song's name). It
   renames the mix, the MKV and every take (`-takeNN`) together, or nothing. Refused: a name in
   use, a name ending in `-takeNN`, a song being recorded, split or mixed. Single takes have no
   rename: their number ties them to their song. Names keep their spaces, in the file names
   too (they used to become `_`).

4. While a song plays, a line under it shows the elapsed time, a bar to move in the song and the
   total time, on both pages.

**Approaches.** Remembering the name in the browser (localStorage) was simpler but differs per
device and is lost with the browser data; in server memory it is lost at restart. Chosen: the
configuration file, which the web UI already writes.

**Saving the name** changes only the `song_name` line, so hand-written comments are kept.

**Also needed.** `/api/recording/` is cached one year by the browser: after a rename, a reused
file name would play the old audio. The same cache kept
an empty file for a year when a mix was fetched while being written (seen on 2026-12-10: the take
never played again). It becomes `no-cache` with an ETag.
